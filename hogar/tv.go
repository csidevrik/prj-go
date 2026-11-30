package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func findChrome() (string, error) {
	for _, b := range []string{"google-chrome-stable", "google-chrome", "chromium-browser", "chromium"} {
		if p, err := exec.LookPath(b); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no se encontró Chrome/Chromium")
}

// marcarSalidaNormal evita el aviso "Chrome no se cerró correctamente / Restaurar"
// que aparece porque el PC se apaga con Chrome abierto.
var chromeAbierto = func() bool { return exec.Command("pgrep", "-x", "chrome").Run() == nil }

func marcarSalidaNormal(perfil string) {
	if chromeAbierto() {
		return // Chrome abierto: no tocar sus archivos
	}
	p := filepath.Join(os.Getenv("HOME"), ".config", "google-chrome", perfil, "Preferences")
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var prefs map[string]any
	if json.Unmarshal(data, &prefs) != nil {
		return
	}
	prof, _ := prefs["profile"].(map[string]any)
	if prof == nil || (prof["exit_type"] == "Normal" && prof["exited_cleanly"] == true) {
		return
	}
	prof["exit_type"] = "Normal"
	prof["exited_cleanly"] = true
	out, err := json.Marshal(prefs)
	if err != nil {
		return
	}
	tmp := p + ".hogar-tmp"
	if os.WriteFile(tmp, out, 0o600) == nil {
		if os.Rename(tmp, p) == nil {
			log.Println("✓ Perfil de Chrome marcado como cerrado correctamente")
		}
	}
}

func cmdTV(cfg *Config) error {
	if cfg.TV.PantallaCompleta {
		// YouTube no deja abrir su reproductor directo (Error 153): tiene que
		// ir dentro de una página web. hogar sirve esa página en localhost y
		// Chrome la muestra a pantalla completa: el video ocupa toda la pantalla.
		return abrirPagina(cfg, direccionTV, marcaTV, paginaTV(urlReproductor(cfg.TV.URL), ""), cfg.TV.URL)
	}
	return abrirChrome(cfg, cfg.TV.URL, nil)
}

// esperarParlante espera al parlante para que el sonido salga por él desde el principio.
func esperarParlante(cfg *Config) {
	if s := cfg.TV.EsperarParlanteSeg; s > 0 && !btAudioOK(cfg) {
		log.Printf("⏳ Esperando hasta %ds al parlante...", s)
		limite := time.Now().Add(time.Duration(s) * time.Second)
		for time.Now().Before(limite) && !btAudioOK(cfg) {
			time.Sleep(2 * time.Second)
		}
	}
}

// abrirPagina sirve h en dir (localhost) y la abre en Chrome a pantalla
// completa. Sigue sirviendo mientras Chrome esté abierto.
func abrirPagina(cfg *Config, dir, marca string, h http.Handler, que string) error {
	ln, err := net.Listen("tcp", dir)
	if err != nil && !servidorActivo(dir, marca) {
		return fmt.Errorf("no puedo abrir el puerto %s para el reproductor: %w", dir, err)
	}
	if ln != nil {
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
		go srv.Serve(ln)
	}
	log.Printf("📺 Abriendo %s", que)
	return abrirChrome(cfg, "http://"+dir+"/", ln)
}

// abrirChrome abre destino en el perfil configurado. Con ln != nil (página
// local a pantalla completa) espera a que Chrome se cierre.
func abrirChrome(cfg *Config, destino string, ln net.Listener) error {
	log.SetFlags(log.Ltime)
	chrome, err := findChrome()
	if err != nil {
		return err
	}
	esperarParlante(cfg)
	marcarSalidaNormal(cfg.TV.Perfil)

	args := []string{
		"--profile-directory=" + cfg.TV.Perfil,
		"--new-window",
		"--no-first-run",
		"--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required",
	}
	if ln != nil {
		args = append(args, "--start-fullscreen")
	} else {
		args = append(args, "--start-maximized")
		log.Printf("📺 Abriendo %s", destino)
	}
	if cfg.TV.SinKeyring {
		args = append(args, "--password-store=basic")
	}
	args = append(args, destino)

	cmd := exec.Command(chrome, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo abrir Chrome: %w", err)
	}
	if ln == nil {
		return cmd.Process.Release()
	}

	// Seguir sirviendo la página mientras Chrome esté abierto (si la recarga,
	// la necesita). Si Chrome ya estaba abierto, este proceso termina enseguida
	// pero la ventana nueva vive en el otro: por eso se mira con pgrep.
	cmd.Wait()
	time.Sleep(30 * time.Second)
	for chromeAbierto() {
		time.Sleep(30 * time.Second)
	}
	log.Println("Chrome se cerró; reproductor detenido")
	return nil
}

const direccionTV = "127.0.0.1:8765"

const marcaTV = "hogar-tv"

var plantillaTV = template.Must(template.New("tv").Parse(`<!doctype html>
<html lang="es"><head><meta charset="utf-8">
<meta name="referrer" content="strict-origin-when-cross-origin">
<meta name="generator" content="` + marcaTV + `">
<title>TV</title>
<style>html,body{margin:0;height:100%;background:#000;overflow:hidden}
iframe{border:0;width:100vw;height:100vh;display:block}
` + estiloVolver + `</style></head>
<body>{{if .Volver}}<a id="volver" href="{{.Volver}}">← Volver</a>
<script>/* pausar la música (necesita enablejsapi=1 en el enlace) */
window.pausarVideo=function(){var f=document.querySelector('iframe');f&&f.contentWindow.postMessage(
  '{"event":"command","func":"pauseVideo","args":[]}','*')};</script>` + avisoAlarmaHTML + `{{end}}<iframe src="{{.Embed}}" allow="autoplay; encrypted-media; fullscreen; picture-in-picture"
 allowfullscreen referrerpolicy="strict-origin-when-cross-origin"></iframe></body></html>
`))

// avisoAlarmaHTML: dentro de los reproductores del panel, si suena una alarma
// pausa el video (window.pausarVideo) y muestra el aviso con la luz de alerta.
const avisoAlarmaHTML = `<style>
#alerta{position:fixed;inset:0;z-index:20;display:flex;flex-direction:column;align-items:center;
justify-content:center;gap:4vh;background:rgba(10,0,20,.8);color:#fff;text-align:center;
font-family:'Adwaita Sans',Cantarell,sans-serif;padding:4vw}
#alerta[hidden]{display:none}
#alerta-luz{position:fixed;inset:0;pointer-events:none;opacity:0;
box-shadow:inset 0 0 14vw 5vw var(--luz,#9141ac)}
#alerta-luz.latido{animation:latido 1.6s ease-in-out infinite}
#alerta-luz.calma{opacity:.45}
@keyframes latido{0%,100%{opacity:.2}50%{opacity:1}}
#alerta-campana{font-size:clamp(60px,9vw,140px)}
#alerta-msg{font-weight:800;font-size:clamp(28px,4vw,64px);line-height:1.25;max-width:30ch;margin:0}
#alerta-ok{font-family:inherit;font-weight:800;font-size:clamp(24px,3vw,48px);color:#fff;background:#2ec27e;border:0;
border-radius:18px;padding:.5em 1.2em;cursor:pointer;position:relative}
</style>
<div id="alerta" hidden><div id="alerta-luz"></div><div id="alerta-campana">⏰</div>
<p id="alerta-msg"></p><button id="alerta-ok">✓ Sí, ya lo hice</button></div>
<script>(function(){
var el=document.getElementById('alerta'),luz=document.getElementById('alerta-luz'),
    msg=document.getElementById('alerta-msg'),ok=document.getElementById('alerta-ok'),aviso=0;
ok.onclick=function(){ok.disabled=true;fetch('/api/alarma/confirmar',{method:'POST'})
  .catch(function(){}).then(function(){el.hidden=true;ok.disabled=false})};
function revisar(){fetch('/api/alarma',{cache:'no-store'}).then(function(r){return r.json()}).then(function(a){
  if(!a||!a.mensaje){el.hidden=true;aviso=0;return}
  msg.textContent=a.mensaje;el.hidden=false;
  if(a.aviso!==aviso){aviso=a.aviso;if(window.pausarVideo)window.pausarVideo()}
  var t=(Date.now()-Date.parse(a.ultimo_aviso||a.desde))/1000;
  luz.style.setProperty('--luz',a.color||'#9141ac');
  luz.className=!a.luz?'':(t<a.luz_segundos?'latido':'calma');
}).catch(function(){})}
setInterval(revisar,2000);revisar();})();</script>`

// estiloVolver: botón grande y visible para regresar al panel.
const estiloVolver = `#volver{position:fixed;top:2vh;right:2vw;z-index:9;font:700 clamp(18px,2vw,32px) sans-serif;
color:#fff;background:rgba(0,0,0,.65);border:2px solid rgba(255,255,255,.5);border-radius:14px;
padding:.5em 1.1em;text-decoration:none}#volver:hover{background:#3584e4}`

func paginaTV(embed, volver string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		plantillaTV.Execute(w, struct{ Embed, Volver string }{embed, volver})
	})
}

// servidorActivo: ¿otro hogar ya está sirviendo la página en dir?
func servidorActivo(dir, marca string) bool {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + dir + "/")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	return strings.Contains(string(b), marca)
}

func cmdKeyring() error {
	fmt.Print(`La pregunta del keyring aparece porque el equipo inicia sesión automáticamente
(sin escribir contraseña), así que el llavero "Inicio de sesión" queda bloqueado
y Chrome lo necesita.

Opción A (recomendada para este equipo): dejar el llavero sin contraseña.
  Ejecuta en una terminal:   hogar keyring sin-clave
  (pide tu contraseña actual una sola vez). Ningún programa volverá a pedirla.
  Contra: las contraseñas guardadas quedan sin
  cifrar en el disco (aceptable en un PC de casa sin datos sensibles).

Opción B: que solo Chrome deje de usar el llavero.
  Pon "sin_keyring": true en ` + configPath() + `.
  Contra: la primera vez puede cerrarse la sesión de Google/YouTube del perfil.

`)
	return nil
}

// urlReproductor convierte un enlace normal de YouTube (watch?v=...&list=...)
// en el del reproductor solo (/embed/...), que llena toda la ventana.
// Si no reconoce el enlace, lo devuelve tal cual.
func urlReproductor(enlace string) string {
	u, err := url.Parse(enlace)
	if err != nil || u.Path == "" {
		return enlace
	}
	q := u.Query()
	video, lista := q.Get("v"), q.Get("list")
	switch {
	case u.Host == "youtu.be":
		video = strings.Trim(u.Path, "/")
	case strings.HasPrefix(u.Path, "/embed/"):
		return enlace
	case u.Path != "/watch" && u.Path != "/playlist":
		return enlace
	}
	out := url.Values{}
	out.Set("autoplay", "1")
	out.Set("rel", "0")
	if lista != "" {
		out.Set("list", lista)
		out.Set("loop", "1") // al terminar la lista, vuelve a empezar
	}
	switch {
	case video != "":
		return "https://www.youtube.com/embed/" + video + "?" + out.Encode()
	case lista != "":
		out.Set("listType", "playlist")
		return "https://www.youtube.com/embed/videoseries?" + out.Encode()
	}
	return enlace
}
