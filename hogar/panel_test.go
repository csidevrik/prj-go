package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDiaRelativo(t *testing.T) {
	loc := time.FixedZone("EC", -5*3600)
	ahora := time.Date(2026, 11, 29, 21, 0, 0, 0, loc) // domingo
	casos := map[time.Time]string{
		time.Date(2026, 11, 29, 23, 30, 0, 0, loc): "Hoy",
		time.Date(2026, 11, 30, 0, 30, 0, 0, loc):  "Esta noche",
		time.Date(2026, 11, 30, 10, 0, 0, 0, loc):  "Mañana",
		time.Date(2026, 12, 2, 10, 0, 0, 0, loc):   "El miércoles",
		time.Date(2026, 12, 20, 10, 0, 0, 0, loc):  "20/12",
	}
	for t2, want := range casos {
		if got := diaRelativo(ahora, t2); got != want {
			t.Errorf("%v: %q, quería %q", t2, got, want)
		}
	}
}

func TestPanelRutas(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	h := manejadorPanel(defaultConfig())
	get := func(ruta string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", ruta, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %d", ruta, rec.Code)
		}
		return rec.Body.String()
	}
	if !strings.Contains(get("/"), marcaPanel) {
		t.Error("el panel React no está embebido")
	}
	if b := get("/serie/"); !strings.Contains(b, `href="/"`) || !strings.Contains(b, "fetch('progreso'") {
		t.Error("al reproductor de la serie le falta el botón Volver")
	}
	if !strings.Contains(get("/musica/jose-jose/"), `id="volver"`) {
		t.Error("a la música le falta el botón Volver")
	}
	// Apagar: solo por POST y desde el propio panel.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/apagar", nil))
	if rec.Code != 405 {
		t.Errorf("GET /api/apagar = %d", rec.Code)
	}
	req := httptest.NewRequest("POST", "/api/apagar", nil)
	req.Header.Set("Origin", "https://pagina-ajena.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Errorf("POST ajeno /api/apagar = %d", rec.Code)
	}
}
