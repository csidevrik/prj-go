package main

// hogar serie: reproduce los capítulos de una serie de YouTube EN ORDEN
// (01, 02, 03...) y recuerda por dónde se quedó. Los canales publican los
// capítulos mezclados con clips y YouTube los muestra del más nuevo al más
// viejo; hogar arma su propia lista leyendo el número de capítulo del título.
//
// Fuentes (todas páginas públicas, sin clave de API):
//   1. El feed RSS del canal (los últimos 15 videos).
//   2. La pestaña "Videos" del canal (los últimos ~30).
//   3. Si falta algún capítulo intermedio, una búsqueda de YouTube por él.
// Lo encontrado se guarda en ~/.config/hogar/serie.json, así que un capítulo
// visto una vez no se pierde aunque ya no salga en el feed.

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
	"strconv"
	"strings"
	"sync"
	"time"
)

const direccionSerie = "127.0.0.1:8766"
const marcaSerie = "hogar-serie"

type Episodio struct {
	ID        string `json:"id"`
	Titulo    string `json:"titulo"`
	Temporada int    `json:"temporada"`
	Capitulo  int    `json:"capitulo"`
}

type EstadoSerie struct {
	Episodios []Episodio `json:"episodios"`
	// Capítulo que se está viendo y segundo donde se quedó.
	Actual  string `json:"actual"`
	Segundo int    `json:"segundo"`
}

func rutaEstadoSerie() string { return filepath.Join(filepath.Dir(configPath()), "serie.json") }

func cargarEstadoSerie() *EstadoSerie {
	e := &EstadoSerie{}
	if b, err := os.ReadFile(rutaEstadoSerie()); err == nil {
		json.Unmarshal(b, e)
	}
	return e
}

func (e *EstadoSerie) guardar() error {
	b, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	p := rutaEstadoSerie()
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ── Leer el título ────────────────────────────────────────────────────────

var (
	reCapitulo  = regexp.MustCompile(`(?i)cap[ií]tulo\s*0*(\d+)`)
	reTemporada = regexp.MustCompile(`(?i)\btemp(?:orada)?\.?\s*0*(\d+)`)
)

// analizarTitulo devuelve el episodio si el título es un capítulo completo de
// la temporada pedida (temporada 0 = cualquiera).
func analizarTitulo(cfg *Config, id, titulo string) (Episodio, bool) {
	bajo := strings.ToLower(titulo)
	for _, x := range cfg.Serie.Excluir {
		if x != "" && strings.Contains(bajo, strings.ToLower(x)) {
			return Episodio{}, false
		}
	}
	m := reCapitulo.FindStringSubmatch(titulo)
	if m == nil {
		return Episodio{}, false
	}
	cap, _ := strconv.Atoi(m[1])
	temp := 0
	if t := reTemporada.FindStringSubmatch(titulo); t != nil {
		temp, _ = strconv.Atoi(t[1])
	}
	if cfg.Serie.Temporada > 0 && temp != cfg.Serie.Temporada {
		return Episodio{}, false
	}
	return Episodio{ID: id, Titulo: titulo, Temporada: temp, Capitulo: cap}, true
}

// ── Fuentes ───────────────────────────────────────────────────────────────

type videoVisto struct{ id, titulo string }

var clienteWeb = &http.Client{Timeout: 20 * time.Second}

func descargar(u string) (string, error) {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64)")
	req.Header.Set("Accept-Language", "es")
	r, err := clienteWeb.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return "", fmt.Errorf("%s: %s", u, r.Status)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	return string(b), err
}

func leerRSS(canal string) ([]videoVisto, error) {
	s, err := descargar("https://www.youtube.com/feeds/videos.xml?channel_id=" + url.QueryEscape(canal))
	if err != nil {
		return nil, err
	}
	var feed struct {
		Entradas []struct {
			ID     string `xml:"http://www.youtube.com/xml/schemas/2015 videoId"`
			Titulo string `xml:"title"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal([]byte(s), &feed); err != nil {
		return nil, err
	}
	var out []videoVisto
	for _, e := range feed.Entradas {
		out = append(out, videoVisto{e.ID, e.Titulo})
	}
	return out, nil
}

// cadenaJSON reconoce un texto JSON entre comillas (con escapes).
const cadenaJSON = `"((?:[^"\\]|\\.)*)"`

var (
	reContenido    = regexp.MustCompile(`"contentId":"([\w-]{11})"`)
	reTituloLockup = regexp.MustCompile(`"title":\{"content":` + cadenaJSON)
	reVideoBusq    = regexp.MustCompile(`"videoRenderer":\{"videoId":"([\w-]{11})"`)
	reTituloBusq   = regexp.MustCompile(`"title":\{"runs":\[\{"text":` + cadenaJSON)
)

func desescapar(s string) string {
	var out string
	if json.Unmarshal([]byte(`"`+s+`"`), &out) != nil {
		return s
	}
	return out
}

// extraer recorre los bloques que empiezan en cada coincidencia de reID y
// toma el primer título dentro del bloque. Si canal != "", el bloque debe
// mencionar ese canal.
func extraer(pagina string, reID, reTit *regexp.Regexp, canal string) []videoVisto {
	idx := reID.FindAllStringSubmatchIndex(pagina, -1)
	var out []videoVisto
	vistos := map[string]bool{}
	for i, m := range idx {
		fin := len(pagina)
		if i+1 < len(idx) {
			fin = idx[i+1][0]
		}
		bloque := pagina[m[1]:fin]
		id := pagina[m[2]:m[3]]
		if vistos[id] {
			continue
		}
		if canal != "" && !strings.Contains(bloque, `"browseId":"`+canal+`"`) {
			continue
		}
		t := reTit.FindStringSubmatch(bloque)
		if t == nil {
			continue
		}
		vistos[id] = true
		out = append(out, videoVisto{id, desescapar(t[1])})
	}
	return out
}

func leerPaginaCanal(canal string) ([]videoVisto, error) {
	s, err := descargar("https://www.youtube.com/channel/" + url.PathEscape(canal) + "/videos")
	if err != nil {
		return nil, err
	}
	return extraer(s, reContenido, reTituloLockup, ""), nil
}

func buscarEnYouTube(consulta, canal string) ([]videoVisto, error) {
	s, err := descargar("https://www.youtube.com/results?search_query=" + url.QueryEscape(consulta))
	if err != nil {
		return nil, err
	}
	return extraer(s, reVideoBusq, reTituloBusq, canal), nil
}

// ── Catálogo ──────────────────────────────────────────────────────────────

// agregar suma los videos que sean capítulos; devuelve cuántos son nuevos.
func (e *EstadoSerie) agregar(cfg *Config, videos []videoVisto) int {
	ya := map[string]bool{}
	for _, ep := range e.Episodios {
		ya[fmt.Sprint(ep.Temporada, "/", ep.Capitulo)] = true
		ya[ep.ID] = true
	}
	nuevos := 0
	for _, v := range videos {
		ep, ok := analizarTitulo(cfg, v.id, v.titulo)
		clave := fmt.Sprint(ep.Temporada, "/", ep.Capitulo)
		if !ok || ya[v.id] || ya[clave] {
			continue
		}
		ya[v.id], ya[clave] = true, true
		e.Episodios = append(e.Episodios, ep)
		nuevos++
	}
	sort.Slice(e.Episodios, func(i, j int) bool {
		a, b := e.Episodios[i], e.Episodios[j]
		if a.Temporada != b.Temporada {
			return a.Temporada < b.Temporada
		}
		return a.Capitulo < b.Capitulo
	})
	return nuevos
}

// lista: los capítulos de la temporada configurada, en orden.
func (e *EstadoSerie) lista(cfg *Config) []Episodio {
	var out []Episodio
	for _, ep := range e.Episodios {
		if cfg.Serie.Temporada == 0 || ep.Temporada == cfg.Serie.Temporada {
			out = append(out, ep)
		}
	}
	return out
}

// faltantes: números de capítulo que no están entre el 1 y el último conocido.
func faltantes(eps []Episodio) []int {
	hay := map[int]bool{}
	max := 0
	for _, ep := range eps {
		hay[ep.Capitulo] = true
		if ep.Capitulo > max {
			max = ep.Capitulo
		}
	}
	var out []int
	for n := 1; n < max; n++ {
		if !hay[n] {
			out = append(out, n)
		}
	}
	return out
}

// buscarVideos consulta YouTube (puede tardar; no toca el estado).
// conocidos sirve para saber qué capítulos intermedios faltan.
func buscarVideos(cfg *Config, conocidos []Episodio) []videoVisto {
	canal := cfg.Serie.CanalID
	var todos []videoVisto
	if v, err := leerRSS(canal); err != nil {
		log.Println("⚠️  No pude leer el feed del canal:", err)
	} else {
		todos = append(todos, v...)
	}
	if v, err := leerPaginaCanal(canal); err != nil {
		log.Println("⚠️  No pude leer la página del canal:", err)
	} else {
		todos = append(todos, v...)
	}
	// Buscar los capítulos que faltan en medio (máximo 10 búsquedas por vez).
	tmp := &EstadoSerie{Episodios: append([]Episodio(nil), conocidos...)}
	tmp.agregar(cfg, todos)
	falta := faltantes(tmp.lista(cfg))
	if len(falta) > 10 {
		falta = falta[:10]
	}
	for _, n := range falta {
		q := fmt.Sprintf("%s Capítulo %d", cfg.Serie.Nombre, n)
		if cfg.Serie.Temporada > 0 {
			q = fmt.Sprintf("%s Temporada %d Capítulo %d", cfg.Serie.Nombre, cfg.Serie.Temporada, n)
		}
		v, err := buscarEnYouTube(q, canal)
		if err != nil {
			log.Println("⚠️  Búsqueda fallida:", err)
			break
		}
		// Solo el capítulo buscado (evita confundir otros resultados).
		for _, x := range v {
			if ep, ok := analizarTitulo(cfg, x.id, x.titulo); ok && ep.Capitulo == n {
				todos = append(todos, x)
			}
		}
	}
	return todos
}

// muSerie protege serie.json dentro de este proceso (panel y reproductor).
var muSerie sync.Mutex

// actualizarSerie busca capítulos nuevos y los guarda. Lee y escribe el
// archivo bajo candado para no pisar el progreso que llegue mientras tanto.
func actualizarSerie(cfg *Config) error {
	muSerie.Lock()
	conocidos := cargarEstadoSerie().Episodios
	muSerie.Unlock()

	videos := buscarVideos(cfg, conocidos)

	muSerie.Lock()
	defer muSerie.Unlock()
	e := cargarEstadoSerie()
	if n := e.agregar(cfg, videos); n > 0 {
		log.Printf("✓ %d capítulo(s) nuevo(s) de %s", n, cfg.Serie.Nombre)
	}
	return e.guardar()
}

// ── Reproductor ───────────────────────────────────────────────────────────

var plantillaSerie = template.Must(template.New("serie").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8">
<meta name="referrer" content="strict-origin-when-cross-origin">
<meta name="generator" content="` + marcaSerie + `">
<title>{{.Nombre}}</title>
<style>html,body{margin:0;height:100%;background:#000;overflow:hidden;color:#fff;
font-family:sans-serif}#p{width:100vw;height:100vh;display:block;border:0}
#aviso{position:fixed;inset:0;display:none;align-items:center;justify-content:center;
text-align:center;font-size:4vw;padding:5vw;background:#000}
#cartel{position:fixed;top:3vh;left:3vw;font-size:3vw;background:rgba(0,0,0,.7);
padding:1vh 2vw;border-radius:1vw;transition:opacity 1s;pointer-events:none}
` + estiloVolver + `</style></head>
<body><div id="p"></div><div id="aviso"></div><div id="cartel"></div>{{if .Volver}}
<a id="volver" href="{{.Volver}}">← Volver</a>` + avisoAlarmaHTML + `{{end}}
<script>
var eps = {{.Episodios}};
var i = {{.Inicio}}, seg = {{.Segundo}}, player;
function cartel(t){var c=document.getElementById('cartel');c.textContent=t;c.style.opacity=1;
  setTimeout(function(){c.style.opacity=0},8000)}
function avisar(t){var a=document.getElementById('aviso');a.textContent=t;a.style.display='flex'}
function enviar(datos){fetch('progreso',{method:'POST',body:JSON.stringify(datos)}).catch(function(){})}
function onYouTubeIframeAPIReady(){
  if(!eps.length){avisar('Todavía no hay capítulos de {{.Nombre}}.');return}
  if(i>=eps.length){avisar('Ya viste todos los capítulos de {{.Nombre}}. 🎉 El siguiente aparecerá aquí cuando lo publiquen.');return}
  player=new YT.Player('p',{width:'100%',height:'100%',videoId:eps[i].id,
    playerVars:{autoplay:1,rel:0,start:seg,origin:location.origin},
    events:{onReady:function(e){e.target.playVideo();cartel('Capítulo '+eps[i].capitulo)},
      onStateChange:function(e){
        if(e.data===YT.PlayerState.ENDED){
          enviar({id:eps[i].id,terminado:true});
          i++;
          if(i<eps.length){player.loadVideoById(eps[i].id);cartel('Capítulo '+eps[i].capitulo)}
          else avisar('Ya viste todos los capítulos de {{.Nombre}}. 🎉 El siguiente aparecerá aquí cuando lo publiquen.')
        }}}});
  setInterval(function(){
    if(player&&player.getPlayerState&&player.getPlayerState()===YT.PlayerState.PLAYING)
      enviar({id:eps[i].id,segundo:Math.floor(player.getCurrentTime())});
  },15000);
}
window.pausarVideo=function(){if(player&&player.pauseVideo)player.pauseVideo()};
/* Control remoto (tablet): consulta las órdenes y cuenta qué está sonando.
   Solo funciona dentro del panel; en "hogar serie" suelto las rutas no existen. */
var ultSeq=null;
function reportar(){
  if(!player||!player.getPlayerState||!eps[i])return;
  var s=player.getPlayerState();
  fetch('/api/control/reproductor',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({capitulo:eps[i].capitulo,titulo:eps[i].titulo,
      estado:s===1?'reproduciendo':s===2?'pausa':s===0?'fin':'cargando',
      segundo:Math.floor(player.getCurrentTime()||0),duracion:Math.floor(player.getDuration()||0)})}).catch(function(){})}
function ejecutar(o){
  if(o.orden==='capitulo'){location.reload();return}
  if(o.orden==='ir'&&o.ruta){if(o.ruta!==location.pathname+location.search)location.href=o.ruta;return}
  if(!player||!player.playVideo)return;
  var t=player.getCurrentTime()||0;
  switch(o.orden){
    case 'play':player.playVideo();break;
    case 'pausa':player.pauseVideo();break;
    case 'adelantar':player.seekTo(t+30,true);break;
    case 'retroceder':player.seekTo(Math.max(0,t-15),true);break;
    case 'siguiente':if(i+1<eps.length){i++;player.loadVideoById(eps[i].id);cartel('Capítulo '+eps[i].capitulo)}break;
    case 'anterior':if(i>0){i--;player.loadVideoById(eps[i].id);cartel('Capítulo '+eps[i].capitulo)}break;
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

type datosPagina struct {
	Nombre    string
	Episodios []Episodio
	Inicio    int
	Segundo   int
	Volver    string
}

// siguiente: índice y segundo donde debe empezar. Si había terminado todo y
// salió un capítulo nuevo, empieza por él; si no hay nada nuevo, len(eps).
func (e *EstadoSerie) siguiente(cfg *Config) (int, int) {
	eps := e.lista(cfg)
	ini, seg := e.inicio(eps)
	if e.Actual == "fin" && e.Segundo < len(eps) {
		ini, seg = e.Segundo, 0
	}
	return ini, seg
}

// inicio: el capítulo donde se quedó (o el primero).
func (e *EstadoSerie) inicio(eps []Episodio) (int, int) {
	for i, ep := range eps {
		if ep.ID == e.Actual {
			s := e.Segundo - 5 // retroceder un poco para recordar
			if s < 0 {
				s = 0
			}
			return i, s
		}
	}
	if e.Actual == "fin" {
		return len(eps), 0 // ya vio todo lo que había
	}
	return 0, 0
}

// paginaSerie sirve el reproductor en "/" y recibe el progreso en "/progreso"
// (rutas relativas: funciona montada en otra ruta con http.StripPrefix).
// volver != "" muestra un botón para regresar a esa dirección.
func paginaSerie(cfg *Config, volver string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/", "":
			muSerie.Lock()
			e := cargarEstadoSerie()
			muSerie.Unlock()
			ini, seg := e.siguiente(cfg)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			plantillaSerie.Execute(w, datosPagina{cfg.Serie.Nombre, e.lista(cfg), ini, seg, volver})
		case "/progreso":
			if r.Method != http.MethodPost {
				http.Error(w, "solo POST", http.StatusMethodNotAllowed)
				return
			}
			var p struct {
				ID        string `json:"id"`
				Segundo   int    `json:"segundo"`
				Terminado bool   `json:"terminado"`
			}
			if json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&p) != nil {
				http.Error(w, "datos inválidos", http.StatusBadRequest)
				return
			}
			muSerie.Lock()
			e := cargarEstadoSerie()
			e.registrar(cfg, p.ID, p.Segundo, p.Terminado)
			err := e.guardar()
			muSerie.Unlock()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
}

// registrar anota el progreso. Al terminar un capítulo pasa al siguiente; si
// era el último, queda "fin" y Segundo guarda cuántos había (para detectar
// capítulos nuevos la próxima vez).
func (e *EstadoSerie) registrar(cfg *Config, id string, segundo int, terminado bool) {
	eps := e.lista(cfg)
	for i, ep := range eps {
		if ep.ID != id {
			continue
		}
		switch {
		case !terminado:
			e.Actual, e.Segundo = id, segundo
		case i+1 < len(eps):
			e.Actual, e.Segundo = eps[i+1].ID, 0
		default:
			e.Actual, e.Segundo = "fin", len(eps)
		}
		return
	}
}

// elegirCapitulo: la próxima vez (o al abrir /serie/) empieza en el capítulo n.
func elegirCapitulo(cfg *Config, n int) error {
	muSerie.Lock()
	defer muSerie.Unlock()
	e := cargarEstadoSerie()
	for _, ep := range e.lista(cfg) {
		if ep.Capitulo == n {
			e.Actual, e.Segundo = ep.ID, 0
			return e.guardar()
		}
	}
	return fmt.Errorf("no tengo el capítulo %d", n)
}

// ── Comandos ──────────────────────────────────────────────────────────────

func cmdSerie(cfg *Config, args []string) error {
	log.SetFlags(log.Ltime)
	if cfg.Serie.CanalID == "" {
		return fmt.Errorf("falta \"serie.canal_id\" en %s", configPath())
	}
	sub := argAt(args, 0)
	switch sub {
	case "", "ver":
		if err := actualizarSerie(cfg); err != nil {
			return err
		}
		return abrirPagina(cfg, direccionSerie, marcaSerie, paginaSerie(cfg, ""), cfg.Serie.Nombre)
	case "lista", "actualizar":
		if err := actualizarSerie(cfg); err != nil {
			return err
		}
		return serieLista(cfg, cargarEstadoSerie())
	case "desde":
		n, err := strconv.Atoi(argAt(args, 1))
		if err != nil {
			return fmt.Errorf("uso: hogar serie desde <número de capítulo>")
		}
		if err := elegirCapitulo(cfg, n); err != nil {
			return fmt.Errorf("%w (mira: hogar serie lista)", err)
		}
		fmt.Printf("✓ La próxima vez empieza en el capítulo %d\n", n)
		return nil
	default:
		return unknown("serie " + sub)
	}
}

func serieLista(cfg *Config, e *EstadoSerie) error {
	eps := e.lista(cfg)
	titulo := cfg.Serie.Nombre
	if cfg.Serie.Temporada > 0 {
		titulo += fmt.Sprintf(" — Temporada %d", cfg.Serie.Temporada)
	}
	fmt.Println(titulo)
	if len(eps) == 0 {
		fmt.Println("  (todavía no hay capítulos)")
		return nil
	}
	for _, ep := range eps {
		marca := "  "
		if ep.ID == e.Actual {
			marca = "▶ "
		}
		fmt.Printf("%s%02d  https://youtu.be/%s  %s\n", marca, ep.Capitulo, ep.ID, ep.Titulo)
	}
	if e.Actual == "fin" {
		fmt.Println("\n✓ Ya vio todos los capítulos.")
	}
	if f := faltantes(eps); len(f) > 0 {
		fmt.Printf("\n⚠️  No encontré los capítulos: %v (YouTube aún no los muestra)\n", f)
	}
	return nil
}
