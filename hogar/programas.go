package main

// programas.go: otros programas de YouTube que se ven desde el panel, además
// de la serie (MasterChef). Cada uno se arma con listas de reproducción del
// canal oficial. Hay dos tipos:
//
//   "en_orden"   las listas se ven una tras otra, cada una del primer video al
//                último, y se recuerda por dónde iba (p. ej. La Voz Kids:
//                audiciones → batallas → rescates → final). Algunos canales
//                ordenan sus listas del más nuevo al más viejo; hogar lo
//                detecta con las fechas del feed y las da vuelta.
//   "noticiero"  junta las emisiones recientes de sus listas y abre la más
//                nueva (p. ej. Unsion Noticias: primera, segunda y tercera
//                emisión). Recuerda cuáles ya vio y dónde se quedó.
//
// Fuente: el feed RSS público de cada lista (sin clave de API). Lo que
// cambia (títulos de listas, emisiones, progreso) se guarda en
// ~/.config/hogar/programas.json.

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	TipoEnOrden   = "en_orden"
	TipoNoticiero = "noticiero"
)

type Programa struct {
	ID     string   `json:"id"` // va en la dirección: /programa/<id>/
	Nombre string   `json:"nombre"`
	Icono  string   `json:"icono"` // un emoji para la tarjeta
	Tipo   string   `json:"tipo"`  // en_orden | noticiero
	Listas []string `json:"listas"`
	// Noticiero: también los videos nuevos del canal cuyo título contenga
	// Filtro (las listas a veces se actualizan con días de retraso).
	Canal  string `json:"canal,omitempty"`
	Filtro string `json:"filtro,omitempty"`
}

func programasPorDefecto() []Programa {
	return []Programa{
		{
			ID: "la-voz-kids", Nombre: "La Voz Kids", Icono: "🎤", Tipo: TipoEnOrden,
			// Canal oficial @LaVozKidsColombia, temporada 2024: audiciones a
			// ciegas, batallas, rescates, semifinal y recta final (con la final).
			Listas: []string{
				"PLWEUJ_rvW_7aBf-jNQpjpHnIkQJSsYY16",
				"PLWEUJ_rvW_7aKJk7qFBX-6vtcD9ORLMUM",
				"PLWEUJ_rvW_7ag8oEIJqqiXeuouYglrFtG",
				"PLWEUJ_rvW_7aEMJnqxDoQu8kgbJ9h8yjv",
				"PLWEUJ_rvW_7Yd1cxL3RS94oMCygwxVzxh",
			},
		},
		{
			ID: "unsion-noticias", Nombre: "Unsion Noticias", Icono: "📰", Tipo: TipoNoticiero,
			// Canal @TVUnsion: primera, segunda y tercera emisión.
			Listas: []string{
				"PLUAEMEYMa89rGu7fSmHV_gMZaasbe3wen",
				"PLUAEMEYMa89o2-A_JgKQ6tuDV5ZvvZt0-",
				"PLUAEMEYMa89oX6gRrFBZmc1oV0vhBTNiF",
			},
			Canal: "UCOw8ehobkl3mW8PE1GqkIrQ", Filtro: "emisión",
		},
	}
}

// ── Estado guardado ───────────────────────────────────────────────────────

type InfoLista struct {
	ID       string `json:"id"`
	Titulo   string `json:"titulo"`
	Invertir bool   `json:"invertir"` // la lista va del más nuevo al más viejo
	Total    int    `json:"total"`    // lo cuenta el reproductor (0 = no se sabe)
}

type Emision struct {
	ID     string    `json:"id"`
	Titulo string    `json:"titulo"`
	Fecha  time.Time `json:"fecha"`
}

type EstadoPrograma struct {
	Listas []InfoLista `json:"listas,omitempty"`
	// en_orden: lista e índice (ya dado vuelta si hace falta) donde va.
	Lista  int  `json:"lista"`
	Indice int  `json:"indice"`
	Fin    bool `json:"fin,omitempty"` // vio todo
	// noticiero: las emisiones recientes (la más nueva primero) y las vistas.
	Emisiones []Emision `json:"emisiones,omitempty"`
	Vistos    []string  `json:"vistos,omitempty"`
	// Video que estaba viendo y segundo donde se quedó.
	Video   string `json:"video,omitempty"`
	Segundo int    `json:"segundo,omitempty"`

	Actualizado time.Time `json:"actualizado"`
}

const maxEmisiones = 30

func rutaProgramas() string { return filepath.Join(filepath.Dir(configPath()), "programas.json") }

// muProgramas protege programas.json dentro de este proceso.
var muProgramas sync.Mutex

func cargarProgramas() map[string]*EstadoPrograma {
	m := map[string]*EstadoPrograma{}
	if b, err := os.ReadFile(rutaProgramas()); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func guardarProgramas(m map[string]*EstadoPrograma) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	p := rutaProgramas()
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// estadoDe devuelve una copia del estado de un programa (vacío si no hay).
func estadoDe(id string) EstadoPrograma {
	muProgramas.Lock()
	defer muProgramas.Unlock()
	if e := cargarProgramas()[id]; e != nil {
		return *e
	}
	return EstadoPrograma{}
}

// cambiarEstado lee, modifica y guarda el estado de un programa bajo candado.
func cambiarEstado(id string, f func(e *EstadoPrograma)) error {
	muProgramas.Lock()
	defer muProgramas.Unlock()
	m := cargarProgramas()
	e := m[id]
	if e == nil {
		e = &EstadoPrograma{}
		m[id] = e
	}
	f(e)
	return guardarProgramas(m)
}

func (e *EstadoPrograma) visto(id string) bool {
	for _, v := range e.Vistos {
		if v == id {
			return true
		}
	}
	return false
}

func (e *EstadoPrograma) marcarVisto(id string) {
	if e.visto(id) {
		return
	}
	e.Vistos = append(e.Vistos, id)
	if len(e.Vistos) > 3*maxEmisiones {
		e.Vistos = e.Vistos[len(e.Vistos)-3*maxEmisiones:]
	}
}

// ── Feeds ─────────────────────────────────────────────────────────────────

type videoFeed struct {
	ID     string
	Titulo string
	Fecha  time.Time
}

func parsearFeed(b []byte) (titulo string, videos []videoFeed, err error) {
	var feed struct {
		Titulo   string `xml:"title"`
		Entradas []struct {
			ID      string `xml:"http://www.youtube.com/xml/schemas/2015 videoId"`
			Titulo  string `xml:"title"`
			Publica string `xml:"published"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(b, &feed); err != nil {
		return "", nil, err
	}
	for _, e := range feed.Entradas {
		f, _ := time.Parse(time.RFC3339, e.Publica)
		videos = append(videos, videoFeed{e.ID, e.Titulo, f})
	}
	return feed.Titulo, videos, nil
}

func leerFeedLista(lista string) (string, []videoFeed, error) {
	s, err := descargar("https://www.youtube.com/feeds/videos.xml?playlist_id=" + url.QueryEscape(lista))
	if err != nil {
		return "", nil, err
	}
	return parsearFeed([]byte(s))
}

func leerFeedCanal(canal string) (string, []videoFeed, error) {
	s, err := descargar("https://www.youtube.com/feeds/videos.xml?channel_id=" + url.QueryEscape(canal))
	if err != nil {
		return "", nil, err
	}
	return parsearFeed([]byte(s))
}

// alReves: ¿los videos van del más nuevo al más viejo? Cuenta los saltos de
// fecha (de más de 6 horas) que bajan contra los que suben; el feed trae los
// primeros 15. Los saltos chicos no cuentan: los canales suben cada programa
// en tanda y la tanda queda en orden de subida aunque la lista vaya al revés.
func alReves(v []videoFeed) bool {
	const salto = 6 * time.Hour
	bajan, suben := 0, 0
	for i := 1; i < len(v); i++ {
		switch d := v[i].Fecha.Sub(v[i-1].Fecha); {
		case d < -salto:
			bajan++
		case d > salto:
			suben++
		}
	}
	return bajan > suben
}

// tituloCorto: "Audiciones a ciegas - La Voz Kids Colombia 2024 - Temporada 7"
// → "Audiciones a ciegas"; "Semifinal | La Voz Kids 2024" → "Semifinal".
func tituloCorto(t string) string {
	for _, sep := range []string{" - ", " | ", " – "} {
		if i := strings.Index(t, sep); i > 0 {
			t = t[:i]
		}
	}
	return strings.TrimSpace(t)
}

// actualizarPrograma consulta los feeds y guarda lo nuevo. No pisa el progreso.
func actualizarPrograma(p Programa) error {
	type resultado struct {
		titulo string
		videos []videoFeed
		err    error
	}
	res := make([]resultado, len(p.Listas))
	for i, l := range p.Listas {
		t, v, err := leerFeedLista(l)
		res[i] = resultado{t, v, err}
		if err != nil {
			log.Printf("⚠️  %s: no pude leer la lista %s: %v", p.Nombre, l, err)
		}
	}
	var delCanal []videoFeed
	if p.Tipo == TipoNoticiero && p.Canal != "" {
		if _, v, err := leerFeedCanal(p.Canal); err != nil {
			log.Printf("⚠️  %s: no pude leer el canal: %v", p.Nombre, err)
		} else {
			for _, x := range v {
				if strings.Contains(strings.ToLower(x.Titulo), strings.ToLower(p.Filtro)) {
					delCanal = append(delCanal, x)
				}
			}
		}
	}
	return cambiarEstado(p.ID, func(e *EstadoPrograma) {
		// Listas: conservar el total que contó el reproductor.
		viejas := map[string]InfoLista{}
		for _, l := range e.Listas {
			viejas[l.ID] = l
		}
		e.Listas = nil
		for i, l := range p.Listas {
			info := viejas[l]
			info.ID = l
			if res[i].err == nil {
				info.Titulo = tituloCorto(res[i].titulo)
				info.Invertir = alReves(res[i].videos)
			}
			if info.Titulo == "" {
				info.Titulo = fmt.Sprintf("Parte %d", i+1)
			}
			e.Listas = append(e.Listas, info)
		}
		if e.Lista >= len(e.Listas) {
			e.Lista, e.Indice = 0, 0
		}
		if p.Tipo == TipoNoticiero {
			var todos []videoFeed
			for _, r := range res {
				todos = append(todos, r.videos...)
			}
			todos = append(todos, delCanal...)
			e.Emisiones = juntarEmisiones(e.Emisiones, todos)
		}
		e.Actualizado = time.Now()
	})
}

// juntarEmisiones suma las nuevas a las conocidas, la más nueva primero, y
// se queda con las últimas maxEmisiones. Si el canal sube dos veces la misma
// emisión (mismo nombre y fecha), queda una sola.
func juntarEmisiones(conocidas []Emision, nuevas []videoFeed) []Emision {
	ya := map[string]bool{}
	out := append([]Emision(nil), conocidas...)
	for _, e := range out {
		ya[e.ID], ya[claveEmision(e)] = true, true
	}
	for _, v := range nuevas {
		em := Emision{v.ID, v.Titulo, v.Fecha}
		if v.ID == "" || ya[v.ID] || ya[claveEmision(em)] {
			continue
		}
		ya[v.ID], ya[claveEmision(em)] = true, true
		out = append(out, em)
	}
	sort.SliceStable(out, func(i, j int) bool { return masNueva(out[i], out[j]) })
	if len(out) > maxEmisiones {
		out = out[:maxEmisiones]
	}
	return out
}

func claveEmision(e Emision) string {
	if reEmision.MatchString(e.Titulo) && reFechaTitu.MatchString(e.Titulo) {
		return nombreEmision(e.Titulo) + " " + fechaEmision(e).Format("2006-01-02")
	}
	return e.ID
}

// masNueva ordena por la fecha del noticiero (la del título) y, el mismo día,
// tercera > segunda > primera. Sin esos datos, por fecha de publicación.
func masNueva(a, b Emision) bool {
	fa, fb := fechaEmision(a), fechaEmision(b)
	da, db := fa.Format("2006-01-02"), fb.Format("2006-01-02")
	if da != db {
		return da > db
	}
	if na, nb := numeroEmision(a.Titulo), numeroEmision(b.Titulo); na != nb {
		return na > nb
	}
	return a.Fecha.After(b.Fecha)
}

func numeroEmision(t string) int {
	if m := reEmision.FindStringSubmatch(t); m != nil {
		return map[string]int{"primera": 1, "segunda": 2, "tercera": 3, "cuarta": 4}[strings.ToLower(m[1])]
	}
	return 0
}

// actualizarProgramas: todos los programas (lo llama el panel cada hora).
func actualizarProgramas(cfg *Config) {
	for _, p := range cfg.Programas {
		if err := actualizarPrograma(p); err != nil {
			log.Printf("⚠️  %s: %v", p.Nombre, err)
		}
	}
}

// ── Noticiero: qué emisión abrir ──────────────────────────────────────────

var (
	reEmision   = regexp.MustCompile(`(?i)\b(primera|segunda|tercera|cuarta)\s+emisi[oó]n`)
	reFechaTitu = regexp.MustCompile(`\b(\d{1,2})[ /.-](\d{1,2})[ /.-](20\d\d)\b`)
)

// nombreEmision: "Unsion Noticias Primera Emisión 27 11 2026" → "Primera emisión".
func nombreEmision(titulo string) string {
	if m := reEmision.FindStringSubmatch(titulo); m != nil {
		return strings.ToUpper(m[1][:1]) + strings.ToLower(m[1][1:]) + " emisión"
	}
	return titulo
}

// fechaEmision: la fecha del título (la del noticiero), o la de publicación.
func fechaEmision(e Emision) time.Time {
	if m := reFechaTitu.FindStringSubmatch(e.Titulo); m != nil {
		if f, err := time.ParseInLocation("2/1/2006", m[1]+"/"+m[2]+"/"+m[3], time.Local); err == nil {
			return f
		}
	}
	return e.Fecha.In(time.Local)
}

// emisionInicial: la que se abre al tocar la tarjeta. Si estaba viendo una
// y no la terminó, esa (si sigue entre las 3 más nuevas); si no, la más nueva.
func (e *EstadoPrograma) emisionInicial() (int, int) {
	for i, em := range e.Emisiones {
		if i >= 3 {
			break
		}
		if em.ID == e.Video && !e.visto(em.ID) {
			return i, max(e.Segundo-5, 0)
		}
	}
	return 0, 0
}

// ── Reproductor ───────────────────────────────────────────────────────────

var plantillaPrograma = template.Must(template.New("programa").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8">
<meta name="referrer" content="strict-origin-when-cross-origin">
<title>{{.Nombre}}</title>
<style>html,body{margin:0;height:100%;background:#000;overflow:hidden;color:#fff;
font-family:sans-serif}#p{width:100vw;height:100vh;display:block;border:0}
#aviso{position:fixed;inset:0;display:none;align-items:center;justify-content:center;
text-align:center;font-size:4vw;padding:5vw;background:#000}
#cartel{position:fixed;top:3vh;left:3vw;max-width:70vw;font-size:2.6vw;background:rgba(0,0,0,.7);
padding:1vh 2vw;border-radius:1vw;transition:opacity 1s;pointer-events:none}
` + estiloVolver + `</style></head>
<body><div id="p"></div><div id="aviso"></div><div id="cartel"></div>{{if .Volver}}
<a id="volver" href="{{.Volver}}">← Volver</a>` + avisoAlarmaHTML + `{{end}}
<script>
var TIPO = {{.Tipo}}, NOMBRE = {{.Nombre}};
var listas = {{.Listas}};      /* en_orden: [{id,titulo,invertir}] */
var emisiones = {{.Emisiones}}; /* noticiero: [{id,titulo,nombre}] */
var k = {{.Lista}}, i = {{.Indice}}, seg = {{.Segundo}}, video = {{.Video}};
var player, ids = null, ultimoVideo = '';
function cartel(t){var c=document.getElementById('cartel');c.textContent=t;c.style.opacity=1;
  setTimeout(function(){c.style.opacity=0},8000)}
function avisar(t){var a=document.getElementById('aviso');a.textContent=t;a.style.display='flex'}
function enviar(d){fetch('progreso',{method:'POST',body:JSON.stringify(d)}).catch(function(){})}
function idActual(){return TIPO==='noticiero'?(emisiones[i]&&emisiones[i].id)
  :(player&&player.getVideoData?player.getVideoData().video_id:'')}
function indiceActual(){return TIPO==='noticiero'?i:(player&&player.getPlaylistIndex?player.getPlaylistIndex():i)}

/* en_orden: carga la lista k (dada vuelta si hace falta) y empieza en el
   video "inicio" (o en "buscar" si sigue en la lista). */
function cargarLista(inicio, desde, buscar){
  if(k>=listas.length){enviar({lista:k,fin:true});avisar('Ya viste todo '+NOMBRE+'. 🎉');return}
  ids=null;
  player.cuePlaylist({listType:'playlist',list:listas[k].id});
  var intentos=0;
  (function esperar(){
    var l=player.getPlaylist&&player.getPlaylist();
    if(!l||!l.length){if(++intentos<40){setTimeout(esperar,250)}else{k++;cargarLista(0,0,'')}return}
    l=l.slice();if(listas[k].invertir)l.reverse();
    if(buscar&&l.indexOf(buscar)>=0)inicio=l.indexOf(buscar);
    if(inicio>=l.length){k++;cargarLista(0,0,'');return}
    ids=l;i=inicio;
    player.loadPlaylist(ids,i,desde);
    cartel(listas[k].titulo);
    enviar({lista:k,indice:i,video:ids[i],segundo:desde,total:ids.length});
  })();
}

function verEmision(n, desde){
  if(n<0||n>=emisiones.length)return;
  i=n;player.loadVideoById({videoId:emisiones[i].id,startSeconds:desde||0});
  cartel(emisiones[i].nombre);
}

function alTerminar(){
  if(TIPO==='noticiero'){
    enviar({video:emisiones[i].id,terminado:true});
    avisar('Terminó la '+emisiones[i].nombre.toLowerCase()+'. 👋');
    return}
  if(!ids)return;
  var n=indiceActual();
  if(n>=ids.length-1){enviar({lista:k,terminado:true,total:ids.length});k++;cargarLista(0,0,'')}
}

function onYouTubeIframeAPIReady(){
  if(TIPO==='noticiero'&&!emisiones.length){avisar('Todavía no hay noticieros. Prueba en un rato.');return}
  if(TIPO!=='noticiero'&&!listas.length){avisar('Este programa no tiene listas.');return}
  player=new YT.Player('p',{width:'100%',height:'100%',
    playerVars:{autoplay:1,rel:0,origin:location.origin},
    events:{onReady:function(){
        if(TIPO==='noticiero')verEmision(i,seg);else cargarLista(i,seg,video)},
      onStateChange:function(e){
        if(e.data===YT.PlayerState.ENDED)alTerminar();
        if(e.data===YT.PlayerState.PLAYING&&TIPO!=='noticiero'){
          var v=idActual();
          if(v&&v!==ultimoVideo){ultimoVideo=v;i=indiceActual();
            var d=player.getVideoData();if(d&&d.title)cartel(d.title)}}
      }}});
  setInterval(function(){
    if(!player||!player.getPlayerState||player.getPlayerState()!==YT.PlayerState.PLAYING)return;
    var d={video:idActual(),segundo:Math.floor(player.getCurrentTime())};
    if(TIPO!=='noticiero'){d.lista=k;d.indice=indiceActual();if(ids)d.total=ids.length}
    enviar(d);
  },15000);
}
window.pausarVideo=function(){if(player&&player.pauseVideo)player.pauseVideo()};

/* Control remoto (tablet): mismas órdenes que el reproductor de la serie. */
var ultSeq=null;
function reportar(){
  if(!player||!player.getPlayerState)return;
  var s=player.getPlayerState(),d=player.getVideoData?player.getVideoData():{};
  fetch('/api/control/reproductor',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({programa:NOMBRE,capitulo:indiceActual()+1,titulo:(d&&d.title)||NOMBRE,
      etiqueta:TIPO==='noticiero'?(emisiones[i]&&emisiones[i].nombre)||'':(listas[k]?listas[k].titulo+' · video '+(indiceActual()+1):''),
      estado:s===1?'reproduciendo':s===2?'pausa':s===0?'fin':'cargando',
      segundo:Math.floor(player.getCurrentTime()||0),duracion:Math.floor(player.getDuration()||0)})}).catch(function(){})}
function ejecutar(o){
  if(o.orden==='capitulo'){location.href='/serie/';return} /* capítulo de la serie */
  if(o.orden==='ir'&&o.ruta){if(o.ruta!==location.pathname+location.search)location.href=o.ruta;else location.reload();return}
  if(!player||!player.playVideo)return;
  var t=player.getCurrentTime()||0;
  switch(o.orden){
    case 'play':player.playVideo();break;
    case 'pausa':player.pauseVideo();break;
    case 'adelantar':player.seekTo(t+30,true);break;
    case 'retroceder':player.seekTo(Math.max(0,t-15),true);break;
    /* En el noticiero "siguiente" es la emisión anterior (más vieja). */
    case 'siguiente':if(TIPO==='noticiero')verEmision(i+1,0);else player.nextVideo();break;
    case 'anterior':if(TIPO==='noticiero')verEmision(i-1,0);else player.previousVideo();break;
  }
  setTimeout(reportar,800)}
setInterval(function(){fetch('/api/control/orden',{cache:'no-store'}).then(function(r){return r.ok?r.json():null})
  .then(function(o){if(!o)return;if(ultSeq===null){ultSeq=o.seq;return}
    if(o.seq!==ultSeq){ultSeq=o.seq;ejecutar(o)}}).catch(function(){})},1500);
setInterval(reportar,5000);
</script>
<script src="https://www.youtube.com/iframe_api"></script>
</body></html>
`))

type listaPagina struct {
	ID       string `json:"id"`
	Titulo   string `json:"titulo"`
	Invertir bool   `json:"invertir"`
}

type emisionPagina struct {
	ID     string `json:"id"`
	Titulo string `json:"titulo"`
	Nombre string `json:"nombre"`
}

type datosPrograma struct {
	Tipo, Nombre, Video, Volver string
	Listas                      []listaPagina
	Emisiones                   []emisionPagina
	Lista, Indice, Segundo      int
}

// refrescoNoticiero: si las emisiones son más viejas que esto, se consultan
// los feeds antes de abrir el reproductor.
const refrescoNoticiero = 20 * time.Minute

// paginaPrograma: el reproductor de un programa ("/") y su progreso
// ("/progreso"). Rutas relativas: se monta con http.StripPrefix.
//
//	?lista=N   (en_orden) empezar desde el principio de la parte N
//	?v=ID      (noticiero) ver esa emisión
func paginaPrograma(cfg *Config, p Programa, volver string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "":
			e := estadoDe(p.ID)
			if len(e.Listas) == 0 || (p.Tipo == TipoNoticiero && time.Since(e.Actualizado) > refrescoNoticiero) {
				if err := actualizarPrograma(p); err != nil {
					log.Printf("⚠️  %s: %v", p.Nombre, err)
				}
				e = estadoDe(p.ID)
			}
			d := datosPrograma{Tipo: p.Tipo, Nombre: p.Nombre, Volver: volver,
				Listas: []listaPagina{}, Emisiones: []emisionPagina{}}
			for _, l := range e.Listas {
				d.Listas = append(d.Listas, listaPagina{l.ID, l.Titulo, l.Invertir})
			}
			for _, em := range e.Emisiones {
				d.Emisiones = append(d.Emisiones, emisionPagina{em.ID, em.Titulo, nombreEmision(em.Titulo)})
			}
			q := r.URL.Query()
			if p.Tipo == TipoNoticiero {
				d.Indice, d.Segundo = e.emisionInicial()
				if v := q.Get("v"); v != "" {
					for i, em := range e.Emisiones {
						if em.ID == v {
							d.Indice, d.Segundo = i, 0
							if em.ID == e.Video && !e.visto(v) {
								d.Segundo = max(e.Segundo-5, 0)
							}
						}
					}
				}
			} else {
				d.Lista, d.Indice, d.Video = e.Lista, e.Indice, e.Video
				d.Segundo = max(e.Segundo-5, 0)
				if e.Fin {
					d.Lista, d.Indice, d.Video, d.Segundo = 0, 0, "", 0 // volver a empezar
				}
				var n int
				if _, err := fmt.Sscan(q.Get("lista"), &n); err == nil && n >= 0 && n < len(e.Listas) {
					d.Lista, d.Indice, d.Video, d.Segundo = n, 0, "", 0
				}
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			plantillaPrograma.Execute(w, d)
		case "/progreso":
			if r.Method != http.MethodPost {
				http.Error(w, "solo POST", http.StatusMethodNotAllowed)
				return
			}
			var pr progresoPrograma
			if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&pr) != nil {
				http.Error(w, "datos inválidos", http.StatusBadRequest)
				return
			}
			if err := cambiarEstado(p.ID, func(e *EstadoPrograma) { e.registrar(p, pr) }); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
}

type progresoPrograma struct {
	Video     string `json:"video"`
	Segundo   int    `json:"segundo"`
	Lista     *int   `json:"lista"`
	Indice    int    `json:"indice"`
	Total     int    `json:"total"`
	Terminado bool   `json:"terminado"`
	Fin       bool   `json:"fin"`
}

func (e *EstadoPrograma) registrar(p Programa, pr progresoPrograma) {
	if p.Tipo == TipoNoticiero {
		if pr.Video == "" {
			return
		}
		e.Video, e.Segundo = pr.Video, pr.Segundo
		if pr.Terminado {
			e.marcarVisto(pr.Video)
			e.Segundo = 0
		}
		return
	}
	if pr.Lista == nil {
		return
	}
	k := *pr.Lista
	if pr.Fin || k >= len(e.Listas) {
		e.Fin, e.Lista, e.Indice, e.Video, e.Segundo = true, 0, 0, "", 0
		return
	}
	if k < 0 {
		return
	}
	if pr.Total > 0 {
		e.Listas[k].Total = pr.Total
	}
	e.Fin = false
	if pr.Terminado { // terminó la parte k: la próxima vez, la siguiente
		e.Lista, e.Indice, e.Video, e.Segundo = k+1, 0, "", 0
		if k+1 >= len(e.Listas) {
			e.Fin, e.Lista = true, 0
		}
		return
	}
	e.Lista, e.Indice, e.Video, e.Segundo = k, pr.Indice, pr.Video, pr.Segundo
}

// manejadorProgramas monta /programa/<id>/ para cada programa configurado.
func manejadorProgramas(cfg *Config, volver string) http.Handler {
	mux := http.NewServeMux()
	for _, p := range cfg.Programas {
		if p.ID == "" {
			continue
		}
		pref := "/" + url.PathEscape(p.ID)
		mux.Handle(pref+"/", http.StripPrefix(pref, paginaPrograma(cfg, p, volver)))
	}
	return mux
}

// ── Lo que muestra el panel ───────────────────────────────────────────────

type parteProgramaPanel struct {
	Titulo string `json:"titulo"`
	Total  int    `json:"total"`
	Vista  bool   `json:"vista"`
	Actual bool   `json:"actual"`
}

type emisionProgramaPanel struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"` // "Primera emisión"
	Fecha  string `json:"fecha"`  // AAAA-MM-DD (la del noticiero)
	Visto  bool   `json:"visto"`
	Empez  bool   `json:"empezada"` // la dejó a medias
}

type programaPanel struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"`
	Icono  string `json:"icono"`
	Tipo   string `json:"tipo"`
	// en_orden
	Partes []parteProgramaPanel `json:"partes,omitempty"`
	Parte  int                  `json:"parte"`  // índice de la parte actual
	Video  int                  `json:"video"`  // número de video dentro de la parte (desde 1)
	Seguir bool                 `json:"seguir"` // ya había empezado
	Fin    bool                 `json:"fin"`
	// noticiero
	Emisiones []emisionProgramaPanel `json:"emisiones,omitempty"`
}

func programasPanel(cfg *Config) []programaPanel {
	muProgramas.Lock()
	todos := cargarProgramas()
	muProgramas.Unlock()
	out := []programaPanel{}
	for _, p := range cfg.Programas {
		e := todos[p.ID]
		if e == nil {
			e = &EstadoPrograma{}
		}
		pp := programaPanel{ID: p.ID, Nombre: p.Nombre, Icono: p.Icono, Tipo: p.Tipo}
		if pp.Icono == "" {
			pp.Icono = "📺"
		}
		if p.Tipo == TipoNoticiero {
			pp.Emisiones = []emisionProgramaPanel{}
			for _, em := range e.Emisiones {
				pp.Emisiones = append(pp.Emisiones, emisionProgramaPanel{
					ID: em.ID, Nombre: nombreEmision(em.Titulo), Fecha: fechaEmision(em).Format("2006-01-02"),
					Visto: e.visto(em.ID), Empez: em.ID == e.Video && e.Segundo > 0 && !e.visto(em.ID),
				})
			}
		} else {
			pp.Partes = []parteProgramaPanel{}
			for i, l := range e.Listas {
				pp.Partes = append(pp.Partes, parteProgramaPanel{l.Titulo, l.Total, e.Fin || i < e.Lista, !e.Fin && i == e.Lista})
			}
			pp.Parte, pp.Video, pp.Fin = e.Lista, e.Indice+1, e.Fin
			pp.Seguir = !e.Fin && (e.Lista > 0 || e.Indice > 0 || e.Segundo > 0)
		}
		out = append(out, pp)
	}
	return out
}
