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
	log.SetFlags(log.Ltime)
	chrome, err := findChrome()
	if err != nil {
		return err
	}

	// Esperar al parlante para que el sonido salga por él desde el principio.
	if s := cfg.TV.EsperarParlanteSeg; s > 0 && !btAudioOK(cfg) {
		log.Printf("⏳ Esperando hasta %ds al parlante...", s)
		limite := time.Now().Add(time.Duration(s) * time.Second)
		for time.Now().Before(limite) && !btAudioOK(cfg) {
			time.Sleep(2 * time.Second)
		}
	}

	marcarSalidaNormal(cfg.TV.Perfil)

	args := []string{
		"--profile-directory=" + cfg.TV.Perfil,
		"--new-window",
		"--no-first-run",
		"--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required",
	}
	destino := cfg.TV.URL
	var ln net.Listener
	if cfg.TV.PantallaCompleta {
		// YouTube no deja abrir su reproductor directo (Error 153): tiene que
		// ir dentro de una página web. hogar sirve esa página en localhost y
		// Chrome la muestra a pantalla completa: el video ocupa toda la pantalla.
		args = append(args, "--start-fullscreen")
		destino = "http://" + direccionTV + "/"
		ln, err = net.Listen("tcp", direccionTV)
		if err != nil && !servidorTVActivo() {
			return fmt.Errorf("no puedo abrir el puerto %s para el reproductor: %w", direccionTV, err)
		}
		if ln != nil {
			srv := &http.Server{Handler: paginaTV(urlReproductor(cfg.TV.URL)), ReadHeaderTimeout: 10 * time.Second}
			go srv.Serve(ln)
		}
	} else {
		args = append(args, "--start-maximized")
	}
	if cfg.TV.SinKeyring {
		args = append(args, "--password-store=basic")
	}
	args = append(args, destino)

	log.Printf("📺 Abriendo %s (%s)", destino, cfg.TV.URL)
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
iframe{border:0;width:100vw;height:100vh;display:block}</style></head>
<body><iframe src="{{.}}" allow="autoplay; encrypted-media; fullscreen; picture-in-picture"
 allowfullscreen referrerpolicy="strict-origin-when-cross-origin"></iframe></body></html>
`))

func paginaTV(embed string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		plantillaTV.Execute(w, embed)
	})
}

// servidorTVActivo: ¿otro "hogar tv" ya está sirviendo la página?
func servidorTVActivo() bool {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + direccionTV + "/")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
	return strings.Contains(string(b), marcaTV)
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
