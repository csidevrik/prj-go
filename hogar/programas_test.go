package main

import (
	"fmt"
	"testing"
	"time"
)

func TestAlReves(t *testing.T) {
	d := func(s string) videoFeed { f, _ := time.Parse("2006-01-02", s); return videoFeed{Fecha: f} }
	sube := []videoFeed{d("2024-01-10"), d("2024-01-10"), d("2024-01-11"), d("2024-01-12")}
	baja := []videoFeed{d("2024-03-01"), d("2024-03-01"), d("2024-02-29"), d("2024-02-28")}
	// Recta final: casi todo baja, con un salto.
	mezcla := []videoFeed{d("2024-03-23"), d("2024-03-23"), d("2024-03-19"), d("2024-03-15"), d("2024-03-13"), d("2024-03-14")}
	// Semifinal: tandas por día de la más nueva a la más vieja, cada tanda en
	// orden de subida (segundos que suben).
	h := func(s string) videoFeed { f, _ := time.Parse(time.RFC3339, s); return videoFeed{Fecha: f} }
	tandas := []videoFeed{h("2024-03-21T02:48:14Z"), h("2024-03-21T02:48:24Z"), h("2024-03-21T02:48:32Z"),
		h("2024-03-20T02:36:32Z"), h("2024-03-20T02:36:42Z"), h("2024-03-20T02:36:52Z"), h("2024-03-19T02:39:20Z")}
	if alReves(sube) || !alReves(baja) || !alReves(mezcla) || !alReves(tandas) {
		t.Fatal("alReves no detecta el orden")
	}
}

func TestTituloCorto(t *testing.T) {
	casos := map[string]string{
		"Audiciones a ciegas - La Voz Kids Colombia 2024 - Temporada 7": "Audiciones a ciegas",
		"Semifinal | La Voz Kids Colombia 2024":                         "Semifinal",
		"Recta Final - La Voz Kids 2024":                                "Recta Final",
		"UNSION NOTICIAS PRIMERA EMISIÓN":                               "UNSION NOTICIAS PRIMERA EMISIÓN",
	}
	for in, want := range casos {
		if got := tituloCorto(in); got != want {
			t.Errorf("tituloCorto(%q) = %q, quería %q", in, got, want)
		}
	}
}

func TestEmision(t *testing.T) {
	e := Emision{Titulo: "Unsion Noticias Tercera Emisión 27/11/2026", Fecha: time.Date(2026, 11, 28, 12, 50, 0, 0, time.UTC)}
	if n := nombreEmision(e.Titulo); n != "Tercera emisión" {
		t.Errorf("nombre = %q", n)
	}
	if f := fechaEmision(e).Format("2006-01-02"); f != "2026-11-27" {
		t.Errorf("fecha = %s", f)
	}
	e.Titulo = "Unsion Noticias Primera Emisión 3 12 2026"
	if f := fechaEmision(e).Format("2006-01-02"); f != "2026-12-03" {
		t.Errorf("fecha = %s", f)
	}
}

func TestJuntarEmisiones(t *testing.T) {
	h := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	viejas := []Emision{{ID: "a", Fecha: h}}
	nuevas := []videoFeed{{ID: "b", Fecha: h.Add(time.Hour)}, {ID: "a", Fecha: h}, {ID: "c", Fecha: h.Add(-time.Hour)}}
	got := juntarEmisiones(viejas, nuevas)
	if len(got) != 3 || got[0].ID != "b" || got[1].ID != "a" || got[2].ID != "c" {
		t.Fatalf("orden incorrecto: %+v", got)
	}
}

func TestRegistrarEnOrden(t *testing.T) {
	p := Programa{Tipo: TipoEnOrden}
	e := &EstadoPrograma{Listas: []InfoLista{{ID: "L1"}, {ID: "L2"}}}
	k := func(n int) *int { return &n }
	e.registrar(p, progresoPrograma{Lista: k(0), Indice: 4, Video: "v5", Segundo: 30, Total: 10})
	if e.Lista != 0 || e.Indice != 4 || e.Video != "v5" || e.Listas[0].Total != 10 {
		t.Fatalf("progreso: %+v", e)
	}
	e.registrar(p, progresoPrograma{Lista: k(0), Terminado: true})
	if e.Lista != 1 || e.Indice != 0 || e.Fin {
		t.Fatalf("debía pasar a la parte 2: %+v", e)
	}
	e.registrar(p, progresoPrograma{Lista: k(1), Terminado: true})
	if !e.Fin {
		t.Fatalf("debía terminar: %+v", e)
	}
	// Empieza de nuevo: el progreso borra "fin".
	e.registrar(p, progresoPrograma{Lista: k(0), Indice: 1, Video: "v2"})
	if e.Fin || e.Indice != 1 {
		t.Fatalf("debía volver a empezar: %+v", e)
	}
	// Lista fuera de rango no rompe nada.
	e.registrar(p, progresoPrograma{Lista: k(-1)})
}

func TestNoticiero(t *testing.T) {
	p := Programa{Tipo: TipoNoticiero}
	e := &EstadoPrograma{Emisiones: []Emision{{ID: "hoy"}, {ID: "ayer"}}}
	if i, s := e.emisionInicial(); i != 0 || s != 0 {
		t.Fatal("debía abrir la más nueva")
	}
	e.registrar(p, progresoPrograma{Video: "ayer", Segundo: 100})
	if i, s := e.emisionInicial(); i != 1 || s != 95 {
		t.Fatalf("debía seguir la de ayer: %d %d", i, s)
	}
	e.registrar(p, progresoPrograma{Video: "ayer", Terminado: true})
	if i, _ := e.emisionInicial(); i != 0 || !e.visto("ayer") {
		t.Fatal("al terminar, vuelve a la más nueva")
	}
}

func TestOrdenEmisiones(t *testing.T) {
	pub := func(s string) time.Time { f, _ := time.Parse(time.RFC3339, s); return f }
	feed := []videoFeed{
		{ID: "t30", Titulo: "Unsion Noticias Tercera Emisión 30/11/2026", Fecha: pub("2026-12-01T12:39:04Z")},
		{ID: "p01", Titulo: "Unsion Noticias Primera Emisión 01 12 2026", Fecha: pub("2026-12-01T11:30:28Z")},
		{ID: "s30b", Titulo: "Unsion Noticias Segunda Emisión 30 11 2026", Fecha: pub("2026-12-01T06:53:55Z")},
		{ID: "s30a", Titulo: "Unsion Noticias Segunda Emisión 30 11 2026", Fecha: pub("2026-11-30T19:03:00Z")},
	}
	got := juntarEmisiones(nil, feed)
	var ids []string
	for _, e := range got {
		ids = append(ids, e.ID)
	}
	if fmt.Sprint(ids) != "[p01 t30 s30b]" {
		t.Fatalf("orden = %v", ids)
	}
}
