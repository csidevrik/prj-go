package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func cfgPrueba() *Config {
	c := defaultConfig()
	return c
}

func TestAnalizarTitulo(t *testing.T) {
	cfg := cfgPrueba()
	casos := []struct {
		titulo string
		ok     bool
		cap    int
	}{
		{"MasterChef Ecuador: 10 cocineros enfrentan el primer reto de eliminación | Temporada 5 | Capítulo 3", true, 3},
		{"Capítulo 2: Una sopa, una historia y una oportunidad para salvarse | Temporada 5 |MasterChef Ecuador", true, 2},
		{"¡Comienza MasterChef Ecuador! 24 aficionados |Temporada 5|Capítulo 1", true, 1},
		{"CAPÍTULO 12: Algo | TEMPORADA 05 | MASTERCHEF ECUADOR", true, 12},
		{"El reto de la sopa | Mejores Momentos | MasterChef Ecuador | Temporada 05", false, 0},
		{"CAPÍTULO 84: Semifinal | TEMP 03 | MASTERCHEF CELEBRITY ECUADOR", false, 0},
		{"Capítulo 7 | Temporada 4 | MasterChef Ecuador", false, 0},
	}
	for _, c := range casos {
		ep, ok := analizarTitulo(cfg, "x", c.titulo)
		if ok != c.ok || ep.Capitulo != c.cap {
			t.Errorf("%q: ok=%v cap=%d, quería ok=%v cap=%d", c.titulo, ok, ep.Capitulo, c.ok, c.cap)
		}
	}
}

func TestOrdenYProgreso(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	cfg := cfgPrueba()
	e := &EstadoSerie{}
	// Llegan del más nuevo al más viejo, mezclados con clips y repetidos.
	e.agregar(cfg, []videoVisto{
		{"c3", "Temporada 5 | Capítulo 3"},
		{"clip", "Mejores Momentos | Temporada 5"},
		{"c1", "Temporada 5 | Capítulo 1"},
		{"c3", "Temporada 5 | Capítulo 3"},
	})
	if f := faltantes(e.lista(cfg)); len(f) != 1 || f[0] != 2 {
		t.Fatalf("faltantes = %v", f)
	}
	e.agregar(cfg, []videoVisto{{"c2", "Capítulo 2 | Temporada 5"}})
	var ids []string
	for _, ep := range e.lista(cfg) {
		ids = append(ids, ep.ID)
	}
	if strings.Join(ids, ",") != "c1,c2,c3" {
		t.Fatalf("orden = %v", ids)
	}
	if i, _ := e.inicio(e.lista(cfg)); i != 0 {
		t.Fatalf("sin progreso debe empezar en el 1, empieza en %d", i)
	}
	e.registrar(cfg, "c2", 600, false)
	if i, s := e.inicio(e.lista(cfg)); i != 1 || s != 595 {
		t.Fatalf("reanudar: %d %d", i, s)
	}
	e.registrar(cfg, "c2", 0, true)
	if e.Actual != "c3" {
		t.Fatalf("tras terminar el 2 debe seguir el 3, es %s", e.Actual)
	}
	e.registrar(cfg, "c3", 0, true)
	if e.Actual != "fin" {
		t.Fatalf("estado %s", e.Actual)
	}
	// Sale el capítulo 4: la página debe empezar por él.
	e.agregar(cfg, []videoVisto{{"c4", "Temporada 5 | Capítulo 4"}})
	rec := httptest.NewRecorder()
	if err := e.guardar(); err != nil {
		t.Fatal(err)
	}
	paginaSerie(cfg, "/").ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(rec.Body.String(), "var i =  3 ,") {
		t.Fatalf("debería empezar en el índice 3:\n%s", rec.Body.String())
	}
}

func TestExtraerBusqueda(t *testing.T) {
	pag := `"videoRenderer":{"videoId":"AAAAAAAAAAA","title":{"runs":[{"text":"Capítulo 2 | Temporada 5"}]},"browseId":"UCotro"}` +
		`"videoRenderer":{"videoId":"BBBBBBBBBBB","title":{"runs":[{"text":"Capítulo 2 | Temporada 5"}]},"browseId":"UCbueno"}`
	v := extraer(pag, reVideoBusq, reTituloBusq, "UCbueno")
	if len(v) != 1 || v[0].id != "BBBBBBBBBBB" || v[0].titulo != "Capítulo 2 | Temporada 5" {
		t.Fatalf("%+v", v)
	}
}
