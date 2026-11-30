package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarcarSalidaNormal(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	chromeAbierto = func() bool { return false }
	dir := filepath.Join(h, ".config", "google-chrome", "Profile 2")
	os.MkdirAll(dir, 0o755)
	p := filepath.Join(dir, "Preferences")
	os.WriteFile(p, []byte(`{"profile":{"exit_type":"Crashed","name":"Usuaria"},"otro":{"x":1}}`), 0o600)
	marcarSalidaNormal("Profile 2")
	b, _ := os.ReadFile(p)
	s := string(b)
	for _, want := range []string{`"exit_type":"Normal"`, `"exited_cleanly":true`, `"name":"Usuaria"`, `"x":1`} {
		if !strings.Contains(s, want) {
			t.Fatalf("falta %s en %s", want, s)
		}
	}
}

func TestURLReproductor(t *testing.T) {
	casos := map[string]string{
		"https://www.youtube.com/watch?v=LJaSBWHvOd0&list=PLabc": "https://www.youtube.com/embed/LJaSBWHvOd0?autoplay=1&list=PLabc&loop=1&rel=0",
		"https://www.youtube.com/watch?v=LJaSBWHvOd0":            "https://www.youtube.com/embed/LJaSBWHvOd0?autoplay=1&rel=0",
		"https://youtu.be/LJaSBWHvOd0":                           "https://www.youtube.com/embed/LJaSBWHvOd0?autoplay=1&rel=0",
		"https://www.youtube.com/playlist?list=PLabc":            "https://www.youtube.com/embed/videoseries?autoplay=1&list=PLabc&listType=playlist&loop=1&rel=0",
		"https://www.youtube.com/@canal":                         "https://www.youtube.com/@canal",
	}
	for in, want := range casos {
		if got := urlReproductor(in); got != want {
			t.Errorf("%s\n got  %s\n want %s", in, got, want)
		}
	}
}

func TestPaginaTV(t *testing.T) {
	rec := httptest.NewRecorder()
	paginaTV(`https://www.youtube.com/embed/x?a=1&b="2"`, "").ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `src="https://www.youtube.com/embed/x?a=1&amp;b=%222%22"`) || !strings.Contains(body, marcaTV) {
		t.Fatalf("página inesperada: %s", body)
	}
}
