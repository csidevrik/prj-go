package main

// Música por artista: hogar arma una lista de canciones de los canales
// OFICIALES de cada artista (configurados en "musica.artistas") y la reproduce
// desde el panel, mezclada y sin fin. Solo canciones (1:30 a 8:00), no los
// "mix" de horas que suben otros canales.
//
// La lista se guarda en ~/.config/hogar/musica.json y se renueva una vez al día.

import (
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Artista struct {
	Nombre  string `json:"nombre"`
	CanalID string `json:"canal_id"`
}

type Cancion struct {
	ID      string `json:"id"`
	Titulo  string `json:"titulo"`
	Artista string `json:"artista"`
}

type CatalogoMusica struct {
	// Por id de artista (ver idArtista).
	Canciones   map[string][]Cancion `json:"canciones"`
	Actualizado time.Time            `json:"actualizado"`
}

var muMusica sync.Mutex

func rutaMusica() string { return filepath.Join(filepath.Dir(configPath()), "musica.json") }

func cargarMusica() *CatalogoMusica {
	c := &CatalogoMusica{Canciones: map[string][]Cancion{}}
	if b, err := os.ReadFile(rutaMusica()); err == nil {
		json.Unmarshal(b, c)
	}
	if c.Canciones == nil {
		c.Canciones = map[string][]Cancion{}
	}
	return c
}

// idArtista: "José José" → "jose-jose" (para URLs).
func idArtista(nombre string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(nombre) {
		if sin, ok := sinTilde[r]; ok {
			r = sin
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			if s := b.String(); s != "" && !strings.HasSuffix(s, "-") {
				b.WriteByte('-')
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

var sinTilde = map[rune]rune{'á': 'a', 'é': 'e', 'í': 'i', 'ó': 'o', 'ú': 'u', 'ü': 'u', 'ñ': 'n', 'à': 'a', 'è': 'e', 'ì': 'i', 'ò': 'o', 'ù': 'u', 'ç': 'c'}

// ── Buscar canciones ──────────────────────────────────────────────────────

var (
	reDuracion = regexp.MustCompile(`"lengthText":\{"accessibility":\{"accessibilityData":\{"label":"[^"]*"\}\},"simpleText":"([\d:]+)"`)
	// Títulos que no son una canción.
	reNoCancion = regexp.MustCompile(`(?i)\b(entrevista|interview|documental|trailer|tr[aá]iler|teaser|mix|enganchados|popurr[ií]|medley|karaoke|reacci[oó]n|making of|detr[aá]s de)\b`)
)

const (
	minSegCancion = 90
	maxSegCancion = 8 * 60
)

func segundosDe(d string) int {
	t := 0
	for _, p := range strings.Split(d, ":") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0
		}
		t = t*60 + n
	}
	return t
}

type resultadoBusqueda struct {
	id, titulo string
	segundos   int
}

// resultadosDeCanal: los videos de una página de búsqueda que son del canal.
func resultadosDeCanal(pagina, canal string) []resultadoBusqueda {
	idx := reVideoBusq.FindAllStringSubmatchIndex(pagina, -1)
	var out []resultadoBusqueda
	for i, m := range idx {
		fin := len(pagina)
		if i+1 < len(idx) {
			fin = idx[i+1][0]
		}
		bloque := pagina[m[1]:fin]
		// El dueño aparece en ownerText/longBylineText antes que otros canales mencionados.
		dueno := strings.Index(bloque, `"ownerText"`)
		if dueno < 0 || !strings.Contains(bloque[dueno:min(len(bloque), dueno+800)], `"browseId":"`+canal+`"`) {
			continue
		}
		t := reTituloBusq.FindStringSubmatch(bloque)
		d := reDuracion.FindStringSubmatch(bloque)
		if t == nil || d == nil {
			continue
		}
		out = append(out, resultadoBusqueda{pagina[m[2]:m[3]], desescapar(t[1]), segundosDe(d[1])})
	}
	return out
}

// claveCancion agrupa versiones de la misma canción ("El Triste (Letra)" y
// "El Triste (Video Oficial)") para no repetirla.
var reEntreParentesis = regexp.MustCompile(`\(.*?\)|\[.*?\]`)

func claveCancion(artista, titulo string) string {
	t := strings.ToLower(reEntreParentesis.ReplaceAllString(titulo, ""))
	t = strings.ReplaceAll(t, strings.ToLower(artista), "")
	return idArtista(t)
}

// buscarCanciones junta canciones del canal oficial con varias búsquedas.
func buscarCanciones(a Artista) ([]Cancion, error) {
	consultas := []string{"%s canciones", "%s éxitos", "%s video oficial", "%s letra oficial"}
	vistas := map[string]bool{}
	var out []Cancion
	var ultimoErr error
	for _, q := range consultas {
		pagina, err := descargar("https://www.youtube.com/results?search_query=" + url.QueryEscape(fmt.Sprintf(q, a.Nombre)))
		if err != nil {
			// Si Google pide "no eres un robot", parar: se reintenta más tarde.
			ultimoErr = err
			if strings.Contains(err.Error(), "google.com/sorry") {
				ultimoErr = errBloqueado
				break
			}
			continue
		}
		for _, r := range resultadosDeCanal(pagina, a.CanalID) {
			clave := claveCancion(a.Nombre, r.titulo)
			if r.segundos < minSegCancion || r.segundos > maxSegCancion || reNoCancion.MatchString(r.titulo) ||
				vistas[r.id] || vistas[clave] {
				continue
			}
			vistas[r.id], vistas[clave] = true, true
			out = append(out, Cancion{ID: r.id, Titulo: limpiarTituloCancion(a.Nombre, r.titulo), Artista: a.Nombre})
		}
		time.Sleep(4 * time.Second) // no saturar a YouTube
	}
	return out, ultimoErr
}

var errBloqueado = fmt.Errorf("YouTube pidió una pausa por muchas búsquedas; se reintenta en una hora")

// "José José - La Nave del Olvido (Revisitado [Lyric Video])" → "La Nave del Olvido"
func limpiarTituloCancion(artista, titulo string) string {
	t := reEntreParentesis.ReplaceAllString(titulo, "")
	for _, sep := range []string{" - ", " – ", " | "} {
		if i := strings.Index(t, sep); i >= 0 && strings.Contains(strings.ToLower(t[:i]), strings.ToLower(artista)) {
			t = t[i+len(sep):]
		}
	}
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(t), "-–|"))
}

// actualizarMusica renueva el catálogo si tiene más de un día (o si forzar).
// Un artista sin resultados conserva lo que ya tenía.
func actualizarMusica(cfg *Config, forzar bool) error {
	muMusica.Lock()
	c := cargarMusica()
	muMusica.Unlock()
	faltan := false
	for _, a := range cfg.Musica.Artistas {
		if len(c.Canciones[idArtista(a.Nombre)]) == 0 {
			faltan = true
		}
	}
	if !forzar && !faltan && time.Since(c.Actualizado) < 24*time.Hour {
		return nil
	}
	viejo := time.Since(c.Actualizado) >= 24*time.Hour
	nuevas := map[string][]Cancion{}
	for _, a := range cfg.Musica.Artistas {
		if a.CanalID == "" {
			continue
		}
		// Sin forzar y con la lista al día: buscar solo los artistas sin canciones.
		if !forzar && !viejo && len(c.Canciones[idArtista(a.Nombre)]) > 0 {
			continue
		}
		cs, err := buscarCanciones(a)
		// Lo encontrado se suma a lo que ya había (aunque la búsqueda haya
		// fallado a medias); nunca se quitan canciones.
		if len(cs) > 0 {
			nuevas[idArtista(a.Nombre)] = cs
		}
		if err != nil {
			log.Printf("⚠️  Música de %s: %v", a.Nombre, err)
		}
		if err == errBloqueado {
			break // no seguir con los demás artistas ahora
		}
	}
	muMusica.Lock()
	defer muMusica.Unlock()
	c = cargarMusica()
	for k, v := range nuevas {
		antes := len(c.Canciones[k])
		c.Canciones[k] = sumarCanciones(c.Canciones[k], v)
		log.Printf("🎵 %s: %d canciones (%+d)", k, len(c.Canciones[k]), len(c.Canciones[k])-antes)
	}
	completo := true
	for _, a := range cfg.Musica.Artistas {
		if len(c.Canciones[idArtista(a.Nombre)]) == 0 {
			completo = false
		}
	}
	if completo {
		c.Actualizado = time.Now()
	}
	return escribirJSON(rutaMusica(), c)
}

// sumarCanciones: las que ya había, en su orden, más las nuevas que no estén
// repetidas (mismo id o mismo título). Nunca quita ninguna.
func sumarCanciones(viejas, nuevas []Cancion) []Cancion {
	out := append([]Cancion(nil), viejas...)
	vistos := map[string]bool{}
	for _, c := range viejas {
		vistos[c.ID] = true
		vistos[claveCancion(c.Artista, c.Titulo)] = true
	}
	for _, c := range nuevas {
		clave := claveCancion(c.Artista, c.Titulo)
		if vistos[c.ID] || vistos[clave] {
			continue
		}
		vistos[c.ID], vistos[clave] = true, true
		out = append(out, c)
	}
	return out
}

// cancionesDe: las de un artista, o de todos si id == "todos".
func cancionesDe(cfg *Config, id string) []Cancion {
	muMusica.Lock()
	c := cargarMusica()
	muMusica.Unlock()
	var out []Cancion
	for _, a := range cfg.Musica.Artistas {
		if id == "todos" || idArtista(a.Nombre) == id {
			out = append(out, c.Canciones[idArtista(a.Nombre)]...)
		}
	}
	return out
}

// ── Reproductor ───────────────────────────────────────────────────────────

var plantillaMusica = template.Must(template.New("musica").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8">
<meta name="referrer" content="strict-origin-when-cross-origin">
<title>{{.Titulo}}</title>
<style>html,body{margin:0;height:100%;background:#000;overflow:hidden;color:#fff;
font-family:'Adwaita Sans',Cantarell,sans-serif}#p{width:100vw;height:100vh;display:block;border:0}
#aviso{position:fixed;inset:0;display:none;align-items:center;justify-content:center;
text-align:center;font-size:4vw;padding:5vw;background:#000}
#cartel{position:fixed;left:3vw;bottom:14vh;font-size:clamp(20px,2.6vw,44px);font-weight:800;
background:rgba(0,0,0,.7);padding:1.5vh 2.5vw;border-radius:1vw;transition:opacity 1.5s;pointer-events:none}
#cartel small{display:block;font-weight:600;opacity:.8;font-size:.65em}
#siguiente{position:fixed;top:2vh;left:2vw;z-index:9;font-family:inherit;font-weight:700;font-size:clamp(18px,2vw,32px);
color:#fff;background:rgba(0,0,0,.65);border:2px solid rgba(255,255,255,.5);border-radius:14px;
padding:.5em 1.1em;cursor:pointer}#siguiente:hover{background:#3584e4}
` + estiloVolver + `</style></head>
<body><div id="p"></div><div id="aviso"></div><div id="cartel"></div>
<a id="volver" href="{{.Volver}}">← Volver</a>
<button id="siguiente" onclick="siguiente()">Siguiente canción ⏭</button>
<script>
var canciones = {{.Canciones}};
var i = 0, player, fallos = 0, tCartel;
// Mezclar (Fisher-Yates) para que no suene siempre en el mismo orden.
for (var k = canciones.length - 1; k > 0; k--) { var j = Math.floor(Math.random() * (k + 1)); var x = canciones[k]; canciones[k] = canciones[j]; canciones[j] = x; }
function cartel(){var c=document.getElementById('cartel'),s=canciones[i];
  c.innerHTML='';var t=document.createElement('span');t.textContent='🎵 '+s.titulo;
  var a=document.createElement('small');a.textContent=s.artista;c.appendChild(t);c.appendChild(a);
  c.style.opacity=1;clearTimeout(tCartel);tCartel=setTimeout(function(){c.style.opacity=0},10000)}
function siguiente(){i=(i+1)%canciones.length;player.loadVideoById(canciones[i].id);cartel()}
function onYouTubeIframeAPIReady(){
  if(!canciones.length){var a=document.getElementById('aviso');a.textContent='Estoy buscando las canciones… vuelve a intentarlo en un minuto.';a.style.display='flex';return}
  player=new YT.Player('p',{width:'100%',height:'100%',videoId:canciones[0].id,
    playerVars:{autoplay:1,rel:0,origin:location.origin},
    events:{onReady:function(e){e.target.playVideo();cartel()},
      onStateChange:function(e){if(e.data===YT.PlayerState.ENDED)siguiente();
        if(e.data===YT.PlayerState.PLAYING)fallos=0},
      // Algunos videos no se pueden ver fuera de YouTube: saltarlos.
      onError:function(){if(++fallos<canciones.length)siguiente()}}});
}
window.pausarVideo=function(){if(player&&player.pauseVideo)player.pauseVideo()};
</script>
<script src="https://www.youtube.com/iframe_api"></script>
` + avisoAlarmaHTML + `
</body></html>
`))

// paginaMusica: /musica/<artista|todos>/
func paginaMusica(cfg *Config, volver string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.Trim(r.URL.Path, "/")
		if id == "" {
			id = "todos"
		}
		titulo := "Música"
		for _, a := range cfg.Musica.Artistas {
			if idArtista(a.Nombre) == id {
				titulo = a.Nombre
			}
		}
		if id != "todos" && titulo == "Música" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		plantillaMusica.Execute(w, struct {
			Titulo    string
			Canciones []Cancion
			Volver    string
		}{titulo, cancionesDe(cfg, id), volver})
	})
}

// ── Comando ───────────────────────────────────────────────────────────────

func cmdMusica(cfg *Config, args []string) error {
	log.SetFlags(log.Ltime)
	switch sub := argAt(args, 0); sub {
	case "", "lista":
		if err := actualizarMusica(cfg, false); err != nil {
			return err
		}
	case "actualizar":
		if err := actualizarMusica(cfg, true); err != nil {
			return err
		}
	default:
		return unknown("musica " + sub)
	}
	c := cargarMusica()
	for _, a := range cfg.Musica.Artistas {
		cs := c.Canciones[idArtista(a.Nombre)]
		fmt.Printf("\n%s (%d canciones)\n", a.Nombre, len(cs))
		for _, s := range cs {
			fmt.Printf("  https://youtu.be/%s  %s\n", s.ID, s.Titulo)
		}
	}
	if cfg.Musica.ListaYouTube != "" {
		fmt.Println("\nLista de su cuenta:", cfg.Musica.ListaYouTube)
	}
	return nil
}
