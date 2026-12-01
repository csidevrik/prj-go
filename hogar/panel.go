package main

// hogar panel: pantalla de inicio sencilla para la casa (React, en panel/),
// servida por Go en 127.0.0.1:8770.
//
//   hogar panel servir  → servidor (lo corre el servicio hogar-panel.service)
//   hogar panel         → abre el panel en Chrome a pantalla completa
//
// El panel es independiente de las tareas programadas: solo las consulta.
// Si el panel se cae, el parlante y los apagados siguen funcionando.

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed all:panel/dist
var panelWeb embed.FS

const direccionPanel = "127.0.0.1:8770"
const marcaPanel = "hogar-panel"
const servicioPanel = "hogar-panel.service"

type estadoPanel struct {
	Nombre string `json:"nombre"`
	Serie  struct {
		Nombre    string          `json:"nombre"`
		Estado    string          `json:"estado"` // seguir | empezar | fin | vacio
		Capitulo  int             `json:"capitulo"`
		Titulo    string          `json:"titulo"`
		Total     int             `json:"total"`
		Capitulos []capituloPanel `json:"capitulos"`
	} `json:"serie"`
	Musica struct {
		Titulo string `json:"titulo"`
	} `json:"musica"`
	Programas []programaPanel `json:"programas"`
	Parlante  struct {
		Nombre    string `json:"nombre"`
		Conectado bool   `json:"conectado"`
	} `json:"parlante"`
	Apagado *apagadoPanel `json:"apagado"`
	// La alarma que está sonando (o null).
	Alarma      *AlarmaSonando `json:"alarma"`
	Alarmas     []Alarma       `json:"alarmas"`
	MusicaPanel struct {
		Titulo      string         `json:"titulo"`
		Artistas    []artistaPanel `json:"artistas"`
		ListaCuenta bool           `json:"lista_cuenta"` // hay lista de su cuenta de YouTube
	} `json:"musica_panel"`
}

type artistaPanel struct {
	ID        string `json:"id"`
	Nombre    string `json:"nombre"`
	Canciones int    `json:"canciones"`
}

type capituloPanel struct {
	Capitulo int    `json:"capitulo"`
	Titulo   string `json:"titulo"`
	Visto    bool   `json:"visto"`
	Actual   bool   `json:"actual"`
}

type apagadoPanel struct {
	Hora string `json:"hora"`
	Dia  string `json:"dia"`
}

func leerEstadoPanel(cfg *Config) estadoPanel {
	var p estadoPanel
	p.Nombre = cfg.Panel.Nombre
	p.Musica.Titulo = cfg.Panel.TituloMusica
	p.Parlante.Nombre = cfg.Parlante.Nombre
	p.Parlante.Conectado = btConnected(cfg)

	muSerie.Lock()
	e := cargarEstadoSerie()
	muSerie.Unlock()
	eps := e.lista(cfg)
	ini, seg := e.siguiente(cfg)
	p.Serie.Nombre = cfg.Serie.Nombre
	p.Serie.Total = len(eps)
	for i, ep := range eps {
		p.Serie.Capitulos = append(p.Serie.Capitulos, capituloPanel{ep.Capitulo, ep.Titulo, i < ini, i == ini})
	}
	switch {
	case len(eps) == 0:
		p.Serie.Estado = "vacio"
	case ini >= len(eps):
		p.Serie.Estado = "fin"
	default:
		p.Serie.Capitulo, p.Serie.Titulo = eps[ini].Capitulo, eps[ini].Titulo
		p.Serie.Estado = "empezar"
		if seg > 0 {
			p.Serie.Estado = "seguir"
		}
	}
	p.Programas = programasPanel(cfg)
	p.Apagado = proximoApagado(time.Now())
	p.MusicaPanel.Titulo = cfg.Panel.TituloMusica
	p.MusicaPanel.ListaCuenta = cfg.Musica.ListaYouTube != ""
	p.MusicaPanel.Artistas = []artistaPanel{}
	for _, a := range cfg.Musica.Artistas {
		p.MusicaPanel.Artistas = append(p.MusicaPanel.Artistas, artistaPanel{idArtista(a.Nombre), a.Nombre, len(cancionesDe(cfg, idArtista(a.Nombre)))})
	}
	p.Alarma = alarmaSonandoAhora()
	p.Alarmas = cargarAlarmas()
	if p.Alarmas == nil {
		p.Alarmas = []Alarma{}
	}
	return p
}

// proximoApagado: el timer de apagado (de /etc/systemd/system) que toca antes.
func proximoApagado(ahora time.Time) *apagadoPanel {
	timers, _ := filepath.Glob(filepath.Join(unitDir, "*.timer"))
	var mejor time.Time
	for _, t := range timers {
		svc := strings.TrimSuffix(t, ".timer") + ".service"
		if que := iniValue(svc, "ExecStart"); !strings.Contains(que, "shutdown") && !strings.Contains(que, "poweroff") {
			continue
		}
		v := systemctlOut("show", "-P", "NextElapseUSecRealtime", "--timestamp=unix", filepath.Base(t))
		n, err := strconv.ParseInt(strings.TrimPrefix(v, "@"), 10, 64)
		if err != nil || n <= 0 {
			continue
		}
		if c := time.Unix(n, 0); mejor.IsZero() || c.Before(mejor) {
			mejor = c
		}
	}
	if mejor.IsZero() {
		return nil
	}
	return &apagadoPanel{Hora: mejor.Format("15:04"), Dia: diaRelativo(ahora, mejor)}
}

var diasSemana = []string{"El domingo", "El lunes", "El martes", "El miércoles", "El jueves", "El viernes", "El sábado"}

func diaRelativo(ahora, t time.Time) string {
	y1, m1, d1 := ahora.Date()
	hoy := time.Date(y1, m1, d1, 0, 0, 0, 0, ahora.Location())
	y2, m2, d2 := t.In(ahora.Location()).Date()
	dias := int(time.Date(y2, m2, d2, 0, 0, 0, 0, ahora.Location()).Sub(hoy).Hours() / 24)
	switch {
	case dias <= 0:
		return "Hoy"
	case dias == 1 && t.In(ahora.Location()).Hour() < 5 && ahora.Hour() >= 12:
		return "Esta noche" // p. ej. 00:30: para ella todavía es "hoy en la noche"
	case dias == 1:
		return "Mañana"
	case dias < 7:
		return diasSemana[t.Weekday()]
	}
	return t.Format("02/01")
}

// soloPost evita que un enlace o una página ajena dispare acciones: exige
// POST y que la petición venga del propio panel.
func soloPost(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "solo POST", http.StatusMethodNotAllowed)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+direccionPanel && !strings.HasPrefix(o, "http://localhost:") && !strings.HasPrefix(o, "http://127.0.0.1:") {
			http.Error(w, "origen no permitido", http.StatusForbidden)
			return
		}
		h(w, r)
	}
}

func manejadorPanel(cfg *Config) http.Handler {
	mux := http.NewServeMux()
	web, _ := fs.Sub(panelWeb, "panel/dist")
	mux.Handle("/", http.FileServerFS(web))

	mux.Handle("/serie/", http.StripPrefix("/serie", paginaSerie(cfg, "/")))
	// Otros programas: /programa/la-voz-kids/, /programa/unsion-noticias/...
	mux.Handle("/programa/", http.StripPrefix("/programa", manejadorProgramas(cfg, "/")))
	// Canciones por artista (/musica/jose-jose/, /musica/todos/) y la lista
	// de su cuenta de YouTube (/musica/cuenta/), si está configurada.
	mux.Handle("/musica/", http.StripPrefix("/musica", paginaMusica(cfg, "/")))
	if l := cfg.Musica.ListaYouTube; l != "" {
		embed := urlReproductor(l)
		if strings.Contains(embed, "/embed/") {
			embed += "&enablejsapi=1" // para poder pausarla cuando suena una alarma
		}
		mux.Handle("/musica/cuenta/", http.StripPrefix("/musica/cuenta", paginaTV(embed, "/")))
	}

	responderJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(v)
	}
	responderErr := func(w http.ResponseWriter, err error) {
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	// Las páginas del panel consultan /api/alarma cada pocos segundos; así se
	// sabe si hay una ventana abierta (y no abrir otra cuando suena una alarma).
	var ultimaConsulta atomic.Int64
	mux.HandleFunc("GET /api/alarma", func(w http.ResponseWriter, r *http.Request) {
		ultimaConsulta.Store(time.Now().Unix())
		responderJSON(w, alarmaSonandoAhora())
	})
	mux.HandleFunc("GET /api/pantalla", func(w http.ResponseWriter, r *http.Request) {
		hace := time.Now().Unix() - ultimaConsulta.Load()
		responderJSON(w, map[string]bool{"abierta": hace <= 10})
	})
	mux.HandleFunc("/api/alarma/confirmar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		responderErr(w, confirmarAlarma())
	}))
	mux.HandleFunc("/api/alarmas", soloPost(func(w http.ResponseWriter, r *http.Request) {
		var a Alarma
		if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&a); err != nil {
			http.Error(w, "datos inválidos", http.StatusBadRequest)
			return
		}
		a, err := guardarAlarma(a)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		responderJSON(w, a)
	}))
	mux.HandleFunc("/api/alarmas/{id}/borrar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		responderErr(w, borrarAlarma(r.PathValue("id")))
	}))
	mux.HandleFunc("/api/alarmas/{id}/probar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		responderErr(w, probarAlarma(r.PathValue("id")))
	}))
	mux.HandleFunc("GET /api/timbres", func(w http.ResponseWriter, r *http.Request) {
		responderJSON(w, timbresDisponibles())
	})
	// Subir una canción: el cuerpo es el archivo; ?nombre=...&desde=segundos
	mux.HandleFunc("POST /api/timbres", soloPost(func(w http.ResponseWriter, r *http.Request) {
		tmp, err := os.CreateTemp("", "hogar-subida-*")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer os.Remove(tmp.Name())
		_, err = io.Copy(tmp, io.LimitReader(r.Body, 60<<20))
		tmp.Close()
		if err != nil {
			http.Error(w, "no pude recibir el archivo", http.StatusBadRequest)
			return
		}
		desde, _ := strconv.ParseFloat(r.URL.Query().Get("desde"), 64)
		hasta, _ := strconv.ParseFloat(r.URL.Query().Get("hasta"), 64)
		t, err := subirTimbre(r.URL.Query().Get("nombre"), desde, hasta, tmp.Name())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		responderJSON(w, t)
	}))
	mux.HandleFunc("/api/timbres/{id}/borrar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		responderErr(w, borrarTimbre(r.PathValue("id")))
	}))
	mux.HandleFunc("GET /api/timbres/{id}", func(w http.ResponseWriter, r *http.Request) {
		t, ok := buscarTimbre(r.PathValue("id"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/ogg")
		http.ServeFile(w, r, t.ruta)
	})
	mux.HandleFunc("GET /api/alarmas/{id}/grabacion", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := buscarAlarma(r.PathValue("id")); !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, rutaGrabacion(r.PathValue("id")))
	})
	mux.HandleFunc("POST /api/alarmas/{id}/grabacion", soloPost(func(w http.ResponseWriter, r *http.Request) {
		wav, err := io.ReadAll(io.LimitReader(r.Body, 12<<20)) // ~2 min en mono 48 kHz
		if err != nil {
			http.Error(w, "no pude leer la grabación", http.StatusBadRequest)
			return
		}
		responderErr(w, guardarGrabacion(r.PathValue("id"), wav))
	}))
	mux.HandleFunc("/api/alarmas/{id}/grabacion/borrar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		responderErr(w, borrarGrabacion(r.PathValue("id")))
	}))
	mux.HandleFunc("/api/serie/capitulo/{n}", soloPost(func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil {
			http.Error(w, "capítulo inválido", http.StatusBadRequest)
			return
		}
		responderErr(w, elegirCapitulo(cfg, n))
	}))

	// Órdenes de la tablet para el reproductor de la serie (ver control.go).
	rutasReproductor(mux)

	mux.HandleFunc("GET /api/estado", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(leerEstadoPanel(cfg))
	})
	mux.HandleFunc("/api/parlante/conectar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		hecho := make(chan error, 1)
		go func() { hecho <- btConectar(cfg, 2) }()
		select {
		case err := <-hecho:
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case <-ctx.Done():
			http.Error(w, "el parlante no respondió", http.StatusGatewayTimeout)
		}
	}))
	mux.HandleFunc("/api/apagar", soloPost(func(w http.ResponseWriter, r *http.Request) {
		log.Println("⏻ Apagado pedido desde el panel")
		w.WriteHeader(http.StatusNoContent)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go func() {
			time.Sleep(2 * time.Second) // que se alcance a ver "¡Hasta pronto!"
			if out, err := exec.Command("systemctl", "poweroff").CombinedOutput(); err != nil {
				log.Printf("⚠️  No se pudo apagar: %v %s", err, out)
			}
		}()
	}))
	return mux
}

func panelServir(cfg *Config) error {
	log.SetFlags(log.Ltime)
	ln, err := net.Listen("tcp", direccionPanel)
	if err != nil {
		return fmt.Errorf("no puedo abrir %s (¿ya está corriendo?): %w", direccionPanel, err)
	}
	// Buscar capítulos nuevos al arrancar y luego cada hora.
	go func() {
		for {
			if err := actualizarSerie(cfg); err != nil {
				log.Println("⚠️  Serie:", err)
			}
			actualizarProgramas(cfg)
			if err := actualizarMusica(cfg, false); err != nil {
				log.Println("⚠️  Música:", err)
			}
			time.Sleep(time.Hour)
		}
	}()
	log.Printf("Panel en http://%s/", direccionPanel)
	remotoServir(cfg)
	srv := &http.Server{Handler: manejadorPanel(cfg), ReadHeaderTimeout: 10 * time.Second}
	return srv.Serve(ln)
}

// panelAbrir: asegura que el servidor esté arriba y abre Chrome en modo app.
func panelAbrir(cfg *Config) error {
	log.SetFlags(log.Ltime)
	if !servidorActivo(direccionPanel, marcaPanel) {
		if servicioPanelInstalado() {
			userctl("start", servicioPanel)
		} else {
			// Sin servicio (p. ej. pruebas): servir desde este mismo proceso.
			go panelServir(cfg)
		}
		for i := 0; i < 40 && !servidorActivo(direccionPanel, marcaPanel); i++ {
			time.Sleep(250 * time.Millisecond)
		}
		if !servidorActivo(direccionPanel, marcaPanel) {
			return fmt.Errorf("el panel no arrancó (mira: journalctl --user -u %s)", servicioPanel)
		}
	}
	chrome, err := findChrome()
	if err != nil {
		return err
	}
	marcarSalidaNormal(cfg.TV.Perfil)
	args := []string{
		"--profile-directory=" + cfg.TV.Perfil,
		"--app=http://" + direccionPanel + "/",
		"--start-fullscreen",
		"--no-first-run",
		"--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required",
	}
	if cfg.TV.SinKeyring {
		args = append(args, "--password-store=basic")
	}
	log.Println("🏠 Abriendo el panel")
	cmd := exec.Command(chrome, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("no se pudo abrir Chrome: %w", err)
	}
	if !servicioPanelInstalado() {
		return cmd.Wait() // el servidor vive en este proceso
	}
	return cmd.Process.Release()
}

func servicioPanelInstalado() bool {
	return exec.Command("systemctl", "--user", "cat", servicioPanel).Run() == nil
}

func cmdPanel(cfg *Config, args []string) error {
	switch sub := argAt(args, 0); sub {
	case "", "abrir":
		return panelAbrir(cfg)
	case "servir":
		return panelServir(cfg)
	default:
		return unknown("panel " + sub)
	}
}
