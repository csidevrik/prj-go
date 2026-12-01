package main

// control.go: control remoto desde la tablet (u otro equipo de la casa).
//
//   - Un segundo servidor escucha en la red local (cfg.Remoto.Direccion, por
//     defecto :8771) y exige el PIN de cfg.Remoto.PIN en la cabecera X-PIN.
//     Solo acepta equipos de la red local y solo expone acciones de control.
//   - El reproductor de la serie (la página /serie/ del panel, en el PC)
//     consulta las órdenes en /api/control/orden y cuenta qué está sonando en
//     /api/control/reproductor.
//
//   hogar remoto              estado, direcciones y PIN
//   hogar remoto activar      lo enciende (y crea un PIN si no hay)
//   hogar remoto desactivar   lo apaga
//   hogar remoto pin          cambia el PIN

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed control.html
var paginaControl []byte

type ordenControl struct {
	Seq   int64  `json:"seq"`
	Orden string `json:"orden"`
	N     int    `json:"n,omitempty"`
	// Ruta: para la orden "ir" (cambiar de programa); la pone el servidor.
	Ruta string `json:"ruta,omitempty"`
}

type estadoReproductor struct {
	Programa string `json:"programa,omitempty"` // vacío = la serie
	Etiqueta string `json:"etiqueta,omitempty"` // p. ej. "Primera emisión"; vacío = "Capítulo N"
	Capitulo int    `json:"capitulo"`
	Titulo   string `json:"titulo"`
	Estado   string `json:"estado"` // reproduciendo | pausa | fin | cargando
	Segundo  int    `json:"segundo"`
	Duracion int    `json:"duracion"`
}

// control guarda la última orden y lo último que contó el reproductor. Vive en
// memoria: si el servidor se reinicia, no hay órdenes pendientes que repetir.
var control struct {
	sync.Mutex
	orden ordenControl
	repro estadoReproductor
	visto time.Time // última vez que el reproductor consultó
	// abriendo: cuándo se mandó abrir el reproductor y todavía no responde.
	// Chrome tarda en arrancar; mientras tanto no se abre otra ventana.
	abriendo time.Time
}

// esperaApertura: cuánto se espera a que el reproductor recién abierto responda
// antes de permitir abrir otra ventana.
const esperaApertura = 45 * time.Second

// reservarApertura: true si hay que abrir el reproductor ahora; false si ya
// está abierto o se está abriendo (p. ej. tocaron el botón varias veces).
func reservarApertura() bool {
	control.Lock()
	defer control.Unlock()
	if time.Since(control.visto) < 6*time.Second {
		return false
	}
	if !control.abriendo.IsZero() && time.Since(control.abriendo) < esperaApertura {
		return false
	}
	control.abriendo = time.Now()
	return true
}

func cancelarApertura() {
	control.Lock()
	control.abriendo = time.Time{}
	control.Unlock()
}

// ordenesValidas: las que entiende el reproductor (ver plantillaSerie).
var ordenesValidas = map[string]bool{
	"play": true, "pausa": true, "siguiente": true, "anterior": true,
	"adelantar": true, "retroceder": true, "capitulo": true,
}

func publicarOrden(o ordenControl) ordenControl {
	control.Lock()
	defer control.Unlock()
	o.Seq = control.orden.Seq + 1
	control.orden = o
	return o
}

// reproductorAbierto: ¿la página de la serie está abierta en el PC?
func reproductorAbierto() bool {
	control.Lock()
	defer control.Unlock()
	return time.Since(control.visto) < 6*time.Second
}

// rutasReproductor: las que usa la página de la serie dentro del panel (local).
func rutasReproductor(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/control/orden", func(w http.ResponseWriter, r *http.Request) {
		control.Lock()
		control.visto = time.Now()
		control.abriendo = time.Time{} // ya abrió
		o := control.orden
		control.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(o)
	})
	mux.HandleFunc("/api/control/reproductor", soloPost(func(w http.ResponseWriter, r *http.Request) {
		var e estadoReproductor
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&e); err != nil {
			http.Error(w, "datos inválidos", http.StatusBadRequest)
			return
		}
		control.Lock()
		control.repro, control.visto = e, time.Now()
		control.abriendo = time.Time{}
		control.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
}

// ── Volumen (del sistema: sube y baja el parlante, no solo YouTube) ────────

var reVolumen = regexp.MustCompile(`(\d+)%`)

func leerVolumen() int {
	out, err := exec.Command("pactl", "get-sink-volume", "@DEFAULT_SINK@").Output()
	if err != nil {
		return -1
	}
	m := reVolumen.FindSubmatch(out)
	if m == nil {
		return -1
	}
	v, _ := strconv.Atoi(string(m[1]))
	return v
}

func cambiarVolumen(cambio int) (int, error) {
	v := leerVolumen()
	if v < 0 {
		return -1, fmt.Errorf("no pude leer el volumen del PC")
	}
	v = min(max(v+cambio, 0), 100)
	if out, err := exec.Command("pactl", "set-sink-volume", "@DEFAULT_SINK@", fmt.Sprintf("%d%%", v)).CombinedOutput(); err != nil {
		return -1, fmt.Errorf("no pude cambiar el volumen: %s", strings.TrimSpace(string(out)))
	}
	return v, nil
}

// abrirEnPC abre en el PC una página del panel (p. ej. "/serie/"), si no hay
// un reproductor abierto. Es una variable para reemplazarla en las pruebas.
var abrirEnPC = func(cfg *Config, ruta string) error {
	encenderPantalla()
	if !reservarApertura() {
		return nil
	}
	chrome, err := findChrome()
	if err != nil {
		cancelarApertura()
		return err
	}
	marcarSalidaNormal(cfg.TV.Perfil)
	args := []string{"--profile-directory=" + cfg.TV.Perfil,
		"--app=http://" + direccionPanel + ruta, "--start-fullscreen",
		"--no-first-run", "--no-default-browser-check",
		"--autoplay-policy=no-user-gesture-required"}
	if cfg.TV.SinKeyring {
		args = append(args, "--password-store=basic")
	}
	cmd := exec.Command(chrome, args...)
	if err := cmd.Start(); err != nil {
		cancelarApertura()
		return fmt.Errorf("no se pudo abrir Chrome en el PC: %w", err)
	}
	return cmd.Process.Release()
}

func abrirSerieEnPC(cfg *Config) error { return abrirEnPC(cfg, "/serie/") }

var reIDVideo = regexp.MustCompile(`^[\w-]{11}$`)

// rutaDe: la página del panel para "serie" o el id de un programa.
func rutaDe(cfg *Config, que string) (string, string, bool) {
	if que == "" || que == "serie" {
		return "/serie/", cfg.Serie.Nombre, true
	}
	for _, p := range cfg.Programas {
		if p.ID == que {
			return "/programa/" + url.PathEscape(p.ID) + "/", p.Nombre, true
		}
	}
	return "", "", false
}

// verEnPC pone un programa en la TV: si ya hay un reproductor abierto, le
// pide que cambie de página; si no, abre Chrome. extra: "?v=..." o
// "?lista=N" para empezar en una emisión o parte (ver paginaPrograma).
func verEnPC(cfg *Config, que, extra string) error {
	ruta, nombre, ok := rutaDe(cfg, que)
	if !ok {
		return fmt.Errorf("no conozco el programa %q", que)
	}
	ruta += extra
	log.Printf("📱 Ver %s (pedido desde la tablet)", nombre)
	if reproductorAbierto() {
		publicarOrden(ordenControl{Orden: "ir", Ruta: ruta})
		return nil
	}
	return abrirEnPC(cfg, ruta)
}

// ── Servidor remoto (red local) ───────────────────────────────────────────

type estadoRemoto struct {
	Panel       estadoPanel        `json:"panel"`
	Reproductor *estadoReproductor `json:"reproductor"` // null = no está abierto
	Volumen     int                `json:"volumen"`     // -1 = no se sabe
}

// deRedLocal: solo el propio PC o equipos de la red de la casa, es decir,
// de una red conectada directamente a una interfaz física del PC. No basta
// con que la IP sea "privada": hay routers que usan rangos públicos (p. ej.
// 192.169.x.x) y las VPN entregan IPs privadas de otras redes.
func deRedLocal(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	return ipDeLaCasa(net.ParseIP(host), redesDeLaCasa())
}

func ipDeLaCasa(ip net.IP, redes []*net.IPNet) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, n := range redes {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// redesCasa: las redes de las interfaces de red reales (cable o WiFi), sin
// loopback, VPN (punto a punto) ni redes virtuales de Docker o libvirt.
// redesDeLaCasa se reemplaza en las pruebas.
var redesDeLaCasa = redesCasa

func redesCasa() []*net.IPNet {
	var redes []*net.IPNet
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if interfazVirtual(i.Name) {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.IsLinkLocalUnicast() {
				continue
			}
			if uno, bits := n.Mask.Size(); uno == bits {
				continue // /32 o /128: típico de VPN
			}
			redes = append(redes, n)
		}
	}
	return redes
}

func interfazVirtual(nombre string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "podman", "cni", "flannel", "tun", "tap", "wg", "gpd"} {
		if strings.HasPrefix(nombre, p) {
			return true
		}
	}
	return false
}

func manejadorRemoto(cfg *Config) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(paginaControl)
	})

	api := http.NewServeMux()
	responderJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(v)
	}
	api.HandleFunc("GET /api/remoto/estado", func(w http.ResponseWriter, r *http.Request) {
		e := estadoRemoto{Panel: leerEstadoPanel(cfg), Volumen: leerVolumen()}
		if reproductorAbierto() {
			control.Lock()
			rep := control.repro
			control.Unlock()
			e.Reproductor = &rep
		}
		responderJSON(w, e)
	})
	api.HandleFunc("POST /api/remoto/orden", func(w http.ResponseWriter, r *http.Request) {
		var o ordenControl
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&o); err != nil || !ordenesValidas[o.Orden] {
			http.Error(w, "orden inválida", http.StatusBadRequest)
			return
		}
		if o.Orden == "capitulo" {
			// Se guarda aquí; el reproductor (si está abierto) se recarga y
			// empieza en ese capítulo. Si no está abierto, se abre.
			if err := elegirCapitulo(cfg, o.N); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if !reproductorAbierto() {
				if err := abrirSerieEnPC(cfg); err != nil {
					http.Error(w, err.Error(), http.StatusBadGateway)
					return
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		} else if !reproductorAbierto() {
			http.Error(w, "No hay nada abierto en la TV. Toca un programa para empezar.", http.StatusConflict)
			return
		}
		log.Printf("📱 Orden remota: %s %d", o.Orden, o.N)
		responderJSON(w, publicarOrden(o))
	})
	api.HandleFunc("POST /api/remoto/ver-serie", func(w http.ResponseWriter, r *http.Request) {
		if err := verEnPC(cfg, "serie", ""); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Ver un programa: {"que": "serie"} o {"que": "<id del programa>"}.
	api.HandleFunc("POST /api/remoto/ver", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Que   string `json:"que"`
			V     string `json:"v"`     // noticiero: id de la emisión
			Lista *int   `json:"lista"` // en_orden: parte desde donde empezar
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 512)).Decode(&p); err != nil {
			http.Error(w, "datos inválidos", http.StatusBadRequest)
			return
		}
		if _, _, ok := rutaDe(cfg, p.Que); !ok {
			http.Error(w, "no conozco ese programa", http.StatusBadRequest)
			return
		}
		extra := ""
		switch {
		case p.V != "" && reIDVideo.MatchString(p.V):
			extra = "?v=" + p.V
		case p.V != "":
			http.Error(w, "emisión inválida", http.StatusBadRequest)
			return
		case p.Lista != nil && *p.Lista >= 0 && *p.Lista < 100:
			extra = fmt.Sprintf("?lista=%d", *p.Lista)
		}
		if err := verEnPC(cfg, p.Que, extra); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	api.HandleFunc("POST /api/remoto/volumen", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Cambio int `json:"cambio"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&p); err != nil || p.Cambio < -20 || p.Cambio > 20 || p.Cambio == 0 {
			http.Error(w, "cambio de volumen inválido", http.StatusBadRequest)
			return
		}
		v, err := cambiarVolumen(p.Cambio)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		responderJSON(w, map[string]int{"volumen": v})
	})
	api.HandleFunc("POST /api/remoto/alarma/confirmar", func(w http.ResponseWriter, r *http.Request) {
		if err := confirmarAlarma(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	api.HandleFunc("POST /api/remoto/parlante/conectar", func(w http.ResponseWriter, r *http.Request) {
		hecho := make(chan error, 1)
		go func() { hecho <- btConectar(cfg, 2) }()
		select {
		case err := <-hecho:
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case <-time.After(40 * time.Second):
			http.Error(w, "el parlante no respondió", http.StatusGatewayTimeout)
		}
	})
	mux.Handle("/api/", conPIN(cfg, api))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !deRedLocal(r) {
			http.Error(w, "solo desde la red de la casa", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// conPIN exige el PIN en la cabecera X-PIN (la página lo guarda en la tablet).
func conPIN(cfg *Config, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pin := r.Header.Get("X-PIN")
		if cfg.Remoto.PIN == "" || subtle.ConstantTimeCompare([]byte(pin), []byte(cfg.Remoto.PIN)) != 1 {
			time.Sleep(700 * time.Millisecond) // frena a quien pruebe PINs
			http.Error(w, "PIN incorrecto", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// remotoServir arranca el servidor remoto si está activo (lo llama panelServir).
func remotoServir(cfg *Config) {
	if !cfg.Remoto.Activo {
		return
	}
	if cfg.Remoto.PIN == "" {
		log.Println("⚠️  Control remoto activo pero sin PIN: corre «hogar remoto pin»")
		return
	}
	ln, err := net.Listen("tcp", cfg.Remoto.Direccion)
	if err != nil {
		log.Printf("⚠️  Control remoto: no puedo abrir %s: %v", cfg.Remoto.Direccion, err)
		return
	}
	log.Printf("📱 Control remoto en %s", cfg.Remoto.Direccion)
	srv := &http.Server{Handler: manejadorRemoto(cfg), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
}

// ── Comandos ──────────────────────────────────────────────────────────────

func nuevoPIN() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%06d", n.Int64())
}

func ipsLocales() []string {
	var ips []string
	for _, n := range redesCasa() {
		if n.IP.To4() != nil {
			ips = append(ips, n.IP.String())
		}
	}
	return ips
}

func cmdRemoto(cfg *Config, args []string) error {
	cambio := true
	switch sub := argAt(args, 0); sub {
	case "", "estado":
		cambio = false
	case "activar":
		cfg.Remoto.Activo = true
		if cfg.Remoto.PIN == "" {
			cfg.Remoto.PIN = nuevoPIN()
		}
	case "desactivar":
		cfg.Remoto.Activo = false
	case "pin":
		cfg.Remoto.PIN = nuevoPIN()
	default:
		return unknown("remoto " + sub)
	}
	if cambio {
		if err := saveConfig(cfg); err != nil {
			return err
		}
		if servicioPanelInstalado() {
			fmt.Println("Reiniciando el panel para aplicar el cambio…")
			userctl("restart", servicioPanel)
		} else {
			fmt.Println("Reinicia «hogar panel servir» para aplicar el cambio.")
		}
	}

	if !cfg.Remoto.Activo {
		fmt.Println("Control remoto: desactivado  (actívalo con «hogar remoto activar»)")
		return nil
	}
	_, puerto, _ := net.SplitHostPort(cfg.Remoto.Direccion)
	fmt.Println("Control remoto: activo")
	fmt.Println("PIN:", cfg.Remoto.PIN)
	fmt.Println("Ábrelo en la tablet:")
	for _, ip := range ipsLocales() {
		fmt.Printf("  http://%s:%s/\n", ip, puerto)
	}
	fmt.Printf("\nSi la tablet no conecta, abre el puerto en el firewall (Fedora):\n"+
		"  sudo firewall-cmd --permanent --add-port=%s/tcp && sudo firewall-cmd --reload\n", puerto)
	return nil
}
