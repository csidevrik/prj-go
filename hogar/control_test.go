package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// reiniciarControl deja el estado del control como recién arrancado.
func reiniciarControl() {
	control.Lock()
	control.orden, control.repro, control.visto, control.abriendo = ordenControl{}, estadoReproductor{}, time.Time{}, time.Time{}
	control.Unlock()
}

func cfgRemoto(t *testing.T) *Config {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	reiniciarControl()
	_, casa, _ := net.ParseCIDR("192.168.1.0/24")
	redesDeLaCasa = func() []*net.IPNet { return []*net.IPNet{casa} }
	cfg := defaultConfig()
	cfg.Remoto.Activo, cfg.Remoto.PIN = true, "123456"
	return cfg
}

// pedir hace una petición al servidor remoto desde un equipo de la casa.
func pedir(h http.Handler, metodo, ruta, pin, cuerpo string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo))
	req.RemoteAddr = "192.168.1.50:40000"
	if pin != "" {
		req.Header.Set("X-PIN", pin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRemotoPINyRedLocal(t *testing.T) {
	h := manejadorRemoto(cfgRemoto(t))

	// La página se ve sin PIN (es la que lo pide).
	if rec := pedir(h, "GET", "/", "", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "hogar-control") {
		t.Fatalf("GET / = %d", rec.Code)
	}
	if rec := pedir(h, "GET", "/api/remoto/estado", "", ""); rec.Code != 401 {
		t.Errorf("sin PIN = %d, quería 401", rec.Code)
	}
	if rec := pedir(h, "POST", "/api/remoto/orden", "000000", `{"orden":"pausa"}`); rec.Code != 401 {
		t.Errorf("PIN malo = %d, quería 401", rec.Code)
	}
	if rec := pedir(h, "GET", "/api/remoto/estado", "123456", ""); rec.Code != 200 {
		t.Errorf("con PIN = %d: %s", rec.Code, rec.Body)
	}

	// Desde fuera de la red de la casa: nada, ni siquiera la página.
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "8.8.8.8:5000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("desde internet = %d, quería 403", rec.Code)
	}
}

func TestRemotoSinPINConfigurado(t *testing.T) {
	cfg := cfgRemoto(t)
	cfg.Remoto.PIN = ""
	h := manejadorRemoto(cfg)
	// Un PIN vacío nunca debe dejar pasar, aunque la petición tampoco traiga PIN.
	if rec := pedir(h, "GET", "/api/remoto/estado", "", ""); rec.Code != 401 {
		t.Errorf("PIN vacío = %d, quería 401", rec.Code)
	}
}

func TestRemotoOrdenesLleganAlReproductor(t *testing.T) {
	cfg := cfgRemoto(t)
	remoto, panel := manejadorRemoto(cfg), manejadorPanel(cfg)
	leerOrden := func() ordenControl {
		rec := httptest.NewRecorder()
		panel.ServeHTTP(rec, httptest.NewRequest("GET", "/api/control/orden", nil))
		var o ordenControl
		json.NewDecoder(rec.Body).Decode(&o)
		return o
	}

	// Sin el reproductor abierto, las órdenes no tienen a quién llegar.
	if rec := pedir(remoto, "POST", "/api/remoto/orden", "123456", `{"orden":"pausa"}`); rec.Code != 409 {
		t.Fatalf("sin reproductor = %d, quería 409", rec.Code)
	}

	inicial := leerOrden() // el reproductor consulta: ya está "abierto"
	for _, c := range []struct {
		cuerpo string
		code   int
	}{
		{`{"orden":"pausa"}`, 200},
		{`{"orden":"borrar-todo"}`, 400},
		{`{"orden":`, 400},
		{`{"orden":"capitulo","n":999}`, 400}, // no existe
	} {
		if rec := pedir(remoto, "POST", "/api/remoto/orden", "123456", c.cuerpo); rec.Code != c.code {
			t.Errorf("%s = %d, quería %d: %s", c.cuerpo, rec.Code, c.code, rec.Body)
		}
	}
	o := leerOrden()
	if o.Orden != "pausa" || o.Seq != inicial.Seq+1 {
		t.Errorf("el reproductor recibió %+v", o)
	}
	if rec := pedir(remoto, "POST", "/api/remoto/orden", "123456", `{"orden":"play"}`); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if o2 := leerOrden(); o2.Orden != "play" || o2.Seq != o.Seq+1 {
		t.Errorf("segunda orden: %+v", o2)
	}
}

func TestRemotoEstadoDelReproductor(t *testing.T) {
	cfg := cfgRemoto(t)
	remoto, panel := manejadorRemoto(cfg), manejadorPanel(cfg)
	estado := func() estadoRemoto {
		rec := pedir(remoto, "GET", "/api/remoto/estado", "123456", "")
		var e estadoRemoto
		if err := json.NewDecoder(rec.Body).Decode(&e); err != nil {
			t.Fatal(err)
		}
		return e
	}
	if estado().Reproductor != nil {
		t.Error("sin reproductor abierto debería ser null")
	}
	req := httptest.NewRequest("POST", "/api/control/reproductor",
		strings.NewReader(`{"capitulo":12,"titulo":"La prueba","estado":"pausa","segundo":30,"duracion":2400}`))
	rec := httptest.NewRecorder()
	panel.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("reportar = %d", rec.Code)
	}
	if r := estado().Reproductor; r == nil || r.Capitulo != 12 || r.Estado != "pausa" {
		t.Errorf("reproductor = %+v", r)
	}
	// Una página ajena no puede hacerse pasar por el reproductor.
	req = httptest.NewRequest("POST", "/api/control/reproductor", strings.NewReader(`{}`))
	req.Header.Set("Origin", "https://pagina-ajena.com")
	rec = httptest.NewRecorder()
	panel.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("origen ajeno = %d", rec.Code)
	}
}

func TestRemotoVerSerieYVolumen(t *testing.T) {
	cfg := cfgRemoto(t)
	abiertas := 0
	antes := abrirEnPC
	abrirEnPC = func(*Config, string) error { abiertas++; return nil }
	defer func() { abrirEnPC = antes }()

	h := manejadorRemoto(cfg)
	if rec := pedir(h, "POST", "/api/remoto/ver-serie", "123456", ""); rec.Code != 204 || abiertas != 1 {
		t.Errorf("ver-serie = %d, abiertas = %d", rec.Code, abiertas)
	}
	for _, c := range []string{`{"cambio":0}`, `{"cambio":50}`, `{"cambio":-90}`, `nada`} {
		if rec := pedir(h, "POST", "/api/remoto/volumen", "123456", c); rec.Code != 400 {
			t.Errorf("volumen %s = %d, quería 400", c, rec.Code)
		}
	}
}

func TestReproductorTieneControlRemoto(t *testing.T) {
	cfgRemoto(t)
	rec := httptest.NewRecorder()
	manejadorPanel(defaultConfig()).ServeHTTP(rec, httptest.NewRequest("GET", "/serie/", nil))
	b := rec.Body.String()
	if !strings.Contains(b, "/api/control/orden") || !strings.Contains(b, "/api/control/reproductor") {
		t.Error("el reproductor no consulta las órdenes de la tablet")
	}
}

func TestNuevoPIN(t *testing.T) {
	re := regexp.MustCompile(`^\d{6}$`)
	for range 50 {
		if p := nuevoPIN(); !re.MatchString(p) {
			t.Fatalf("PIN %q no tiene 6 dígitos", p)
		}
	}
}

func TestIPDeLaCasa(t *testing.T) {
	_, casa, _ := net.ParseCIDR("192.169.100.187/24") // router con rango no privado
	redes := []*net.IPNet{casa}
	casos := map[string]bool{
		"192.169.100.50": true, // tablet en el WiFi de la casa
		"127.0.0.1":      true, // el propio PC
		"::1":            true,
		"fe80::1":        true,
		"10.200.200.9":   false, // alguien de la VPN
		"192.168.1.20":   false, // red privada que no es la de la casa
		"8.8.8.8":        false,
	}
	for ip, want := range casos {
		if got := ipDeLaCasa(net.ParseIP(ip), redes); got != want {
			t.Errorf("ipDeLaCasa(%s) = %v, quería %v", ip, got, want)
		}
	}
	if ipDeLaCasa(nil, redes) {
		t.Error("IP nula aceptada")
	}
}

// Tocar "Ver la serie" varias veces seguidas abre una sola ventana.
func TestReservarAperturaUnaSolaVentana(t *testing.T) {
	reiniciarControl()
	defer reiniciarControl()
	if !reservarApertura() {
		t.Fatal("la primera vez debe abrir")
	}
	for i := 0; i < 3; i++ {
		if reservarApertura() {
			t.Fatalf("toque %d: abrió otra ventana mientras Chrome arrancaba", i+2)
		}
	}
	// El reproductor responde: está abierto, tampoco se abre otra.
	mux := http.NewServeMux()
	rutasReproductor(mux)
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/control/orden", nil))
	if reservarApertura() {
		t.Fatal("abrió otra ventana con el reproductor ya abierto")
	}
	// La cerraron hace rato: se puede volver a abrir.
	control.Lock()
	control.visto = time.Now().Add(-time.Minute)
	control.Unlock()
	if !reservarApertura() {
		t.Fatal("no deja volver a abrir después de cerrarla")
	}
	// Si Chrome no llegó a abrir (falló), se puede intentar de nuevo.
	cancelarApertura()
	if !reservarApertura() {
		t.Fatal("no deja reintentar después de un fallo")
	}
}

func TestRemotoVerPrograma(t *testing.T) {
	cfg := cfgRemoto(t)
	var rutas []string
	antes := abrirEnPC
	abrirEnPC = func(_ *Config, ruta string) error { rutas = append(rutas, ruta); return nil }
	defer func() { abrirEnPC = antes }()
	h := manejadorRemoto(cfg)

	// Nada abierto: abre Chrome en la página del programa.
	if rec := pedir(h, "POST", "/api/remoto/ver", "123456", `{"que":"unsion-noticias"}`); rec.Code != 204 {
		t.Fatalf("ver = %d %s", rec.Code, rec.Body)
	}
	if len(rutas) != 1 || rutas[0] != "/programa/unsion-noticias/" {
		t.Fatalf("rutas = %v", rutas)
	}
	// Una emisión en particular (nada abierto todavía: abre en esa).
	reiniciarControl()
	if rec := pedir(h, "POST", "/api/remoto/ver", "123456", `{"que":"unsion-noticias","v":"qlcIKN6U36g"}`); rec.Code != 204 || rutas[len(rutas)-1] != "/programa/unsion-noticias/?v=qlcIKN6U36g" {
		t.Fatalf("ver emisión = %d, rutas = %v", rec.Code, rutas)
	}
	reiniciarControl()
	if rec := pedir(h, "POST", "/api/remoto/ver", "123456", `{"que":"la-voz-kids","lista":2}`); rec.Code != 204 || rutas[len(rutas)-1] != "/programa/la-voz-kids/?lista=2" {
		t.Fatalf("ver parte = %d, rutas = %v", rec.Code, rutas)
	}
	rutas = rutas[:1]
	reiniciarControl()
	// Programa desconocido, ruta inventada o emisión rara: rechazado.
	for _, c := range []string{`{"que":"../api/apagar"}`, `{"que":"otro"}`, `x`, `{"que":"unsion-noticias","v":"a&b=../x"}`} {
		if rec := pedir(h, "POST", "/api/remoto/ver", "123456", c); rec.Code != 400 {
			t.Errorf("ver %s = %d, quería 400", c, rec.Code)
		}
	}
	// Con un reproductor abierto: no abre otra ventana, le manda "ir".
	control.Lock()
	control.visto = time.Now()
	control.Unlock()
	if rec := pedir(h, "POST", "/api/remoto/ver", "123456", `{"que":"serie"}`); rec.Code != 204 {
		t.Fatalf("ver serie = %d", rec.Code)
	}
	control.Lock()
	o := control.orden
	control.Unlock()
	if len(rutas) != 1 || o.Orden != "ir" || o.Ruta != "/serie/" {
		t.Fatalf("orden = %+v, rutas = %v", o, rutas)
	}
	// La tablet no puede mandar "ir" con una ruta cualquiera.
	if rec := pedir(h, "POST", "/api/remoto/orden", "123456", `{"orden":"ir","ruta":"/api/apagar"}`); rec.Code != 400 {
		t.Errorf("orden ir = %d, quería 400", rec.Code)
	}
}
