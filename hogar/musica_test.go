package main

import (
	"strings"
	"testing"
)

func TestMusicaUtilidades(t *testing.T) {
	if got := idArtista("José José"); got != "jose-jose" {
		t.Errorf("idArtista = %q", got)
	}
	casos := map[string]string{
		"José José - La Nave del Olvido (Revisitado [Lyric Video])": "La Nave del Olvido",
		"Julio Iglesias - Soy un Truhán, Soy un Señor":              "Soy un Truhán, Soy un Señor",
		"Gozar La Vida": "Gozar La Vida",
	}
	for in, want := range casos {
		artista := "José José"
		if strings.Contains(in, "Julio") {
			artista = "Julio Iglesias"
		}
		if got := limpiarTituloCancion(artista, in); got != want {
			t.Errorf("%q → %q, quería %q", in, got, want)
		}
	}
	if claveCancion("José José", "José José - El Triste (Letra Oficial)") != claveCancion("José José", "José José - El Triste (Video Oficial)") {
		t.Error("dos versiones de la misma canción deberían tener la misma clave")
	}
	if segundosDe("4:02") != 242 || segundosDe("1:27:38") != 5258 {
		t.Error("segundosDe")
	}
}

func TestResultadosDeCanal(t *testing.T) {
	bloque := func(id, titulo, dur, canal string) string {
		return `"videoRenderer":{"videoId":"` + id + `","title":{"runs":[{"text":"` + titulo +
			`"}]},"ownerText":{"runs":[{"text":"x","navigationEndpoint":{"browseEndpoint":{"browseId":"` + canal +
			`"}}}]},"lengthText":{"accessibility":{"accessibilityData":{"label":"l"}},"simpleText":"` + dur + `"}`
	}
	pag := bloque("AAAAAAAAAAA", `José José - El Triste`, "4:02", "UCoficial") +
		bloque("BBBBBBBBBBB", "Mix 2 horas", "2:00:00", "UCotro")
	r := resultadosDeCanal(pag, "UCoficial")
	if len(r) != 1 || r[0].id != "AAAAAAAAAAA" || r[0].segundos != 242 || r[0].titulo != "José José - El Triste" {
		t.Fatalf("%+v", r)
	}
}

func TestSumarCancionesNoQuita(t *testing.T) {
	viejas := []Cancion{
		{ID: "a", Titulo: "El Triste", Artista: "José José"},
		{ID: "b", Titulo: "Almohada", Artista: "José José"},
	}
	nuevas := []Cancion{
		{ID: "b", Titulo: "Almohada", Artista: "José José"},  // mismo id
		{ID: "x", Titulo: "El triste", Artista: "José José"}, // mismo título, otro video
		{ID: "c", Titulo: "Lo Dudo", Artista: "José José"},   // nueva
	}
	got := sumarCanciones(viejas, nuevas)
	ids := []string{}
	for _, c := range got {
		ids = append(ids, c.ID)
	}
	if strings.Join(ids, ",") != "a,b,c" {
		t.Errorf("sumarCanciones = %v, quería a,b,c", ids)
	}
	if got := sumarCanciones(viejas, nil); len(got) != 2 {
		t.Errorf("con búsqueda vacía quedaron %d, quería 2", len(got))
	}
}
