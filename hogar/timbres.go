package main

// Sonidos que pueden sonar antes del mensaje de una alarma. Son los que ya
// trae el sistema (Reloj de GNOME y freedesktop); se muestran solo los que
// existen en este equipo.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Timbre struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"`
	Propio bool   `json:"propio"` // subido por el usuario (se puede borrar)
	ruta   string
}

// maxSegundos: cuánto puede sonar antes del mensaje.
func (t Timbre) maxSegundos() int {
	if t.Propio {
		return segundosFragmento
	}
	return maxSegundosTimbre
}

const (
	dirAlarmasGnome = "/usr/share/sounds/gnome/default/alarms"
	dirFreedesktop  = "/usr/share/sounds/freedesktop/stereo"
	// "" = el de siempre; "ninguno" = directo al mensaje.
	timbrePorDefecto = "despertador"
	sinTimbre        = "ninguno"
	// Máximo que suena el timbre (algunos de GNOME duran más de 20 s).
	maxSegundosTimbre = 8
)

var catalogoTimbres = []Timbre{
	{"despertador", "Despertador (el de siempre)", false, filepath.Join(dirFreedesktop, "alarm-clock-elapsed.oga")},
	{"telefono", "Teléfono", false, filepath.Join(dirFreedesktop, "phone-incoming-call.oga")},
	{"listo", "Aviso corto", false, filepath.Join(dirFreedesktop, "complete.oga")},
	{"mensaje", "Mensaje nuevo", false, filepath.Join(dirFreedesktop, "message-new-instant.oga")},
	{"pajaros", "Pájaros", false, filepath.Join(dirAlarmasGnome, "bird.oga")},
	{"fogata", "Fogata", false, filepath.Join(dirAlarmasGnome, "bonfire.oga")},
	{"suave", "Suave", false, filepath.Join(dirAlarmasGnome, "boudoir.oga")},
	{"rebote", "Rebote", false, filepath.Join(dirAlarmasGnome, "bouncing.oga")},
	{"pasos", "Pasos", false, filepath.Join(dirAlarmasGnome, "cautious-steps.oga")},
	{"elegante", "Elegante", false, filepath.Join(dirAlarmasGnome, "class-act.oga")},
	{"ensueno", "Ensueño", false, filepath.Join(dirAlarmasGnome, "daydreaming.oga")},
	{"digital", "Digital", false, filepath.Join(dirAlarmasGnome, "digitone.oga")},
	{"encantador", "Encantador", false, filepath.Join(dirAlarmasGnome, "enchanting.oga")},
	{"cristal", "Campana de cristal", false, filepath.Join(dirAlarmasGnome, "glass-bell.oga")},
	{"guitarra", "Guitarra", false, filepath.Join(dirAlarmasGnome, "guitar.oga")},
	{"alegre", "Alegre", false, filepath.Join(dirAlarmasGnome, "jolly.oga")},
	{"misterio", "Misterio", false, filepath.Join(dirAlarmasGnome, "mystery.oga")},
	{"ping", "Ping ping", false, filepath.Join(dirAlarmasGnome, "ping-ping.oga")},
	{"escuela", "Timbre de escuela", false, filepath.Join(dirAlarmasGnome, "school-bell.oga")},
	{"sonar", "Sonar", false, filepath.Join(dirAlarmasGnome, "sonar.oga")},
	{"chispas", "Chispeante", false, filepath.Join(dirAlarmasGnome, "sparkling.oga")},
	{"cascabel", "Cascabel", false, filepath.Join(dirAlarmasGnome, "tingling.oga")},
	{"juguetes", "Juguetes", false, filepath.Join(dirAlarmasGnome, "toys.oga")},
}

// timbresDisponibles: los subidos por el usuario y el catálogo del sistema
// (solo con los archivos que existen).
func timbresDisponibles() []Timbre {
	out := timbresPropios()
	for _, t := range catalogoTimbres {
		if _, err := os.Stat(t.ruta); err == nil {
			out = append(out, t)
		}
	}
	return out
}

func buscarTimbre(id string) (Timbre, bool) {
	if id == "" {
		id = timbrePorDefecto
	}
	for _, t := range timbresDisponibles() {
		if t.ID == id {
			return t, true
		}
	}
	return Timbre{}, false
}

// timbreAlarma: el sonido a reproducir (ruta "" = ninguno). Si el elegido ya
// no existe, usa el de siempre.
func timbreAlarma(id string) Timbre {
	if id == sinTimbre {
		return Timbre{}
	}
	if t, ok := buscarTimbre(id); ok {
		return t
	}
	t, _ := buscarTimbre("")
	return t
}

// ── Sonidos propios (p. ej. una canción) ──────────────────────────────────

// Fragmento de una canción subida: largo máximo (y el usado si no se indica final).
const (
	segundosFragmento    = 30
	segundosFragmentoDef = 15
)

var muTimbres sync.Mutex

func dirTimbresPropios() string { return filepath.Join(filepath.Dir(configPath()), "timbres") }
func rutaListaPropios() string  { return filepath.Join(dirTimbresPropios(), "lista.json") }

func timbresPropios() []Timbre {
	var lista []struct{ ID, Nombre string }
	if b, err := os.ReadFile(rutaListaPropios()); err == nil {
		json.Unmarshal(b, &lista)
	}
	var out []Timbre
	for _, x := range lista {
		p := filepath.Join(dirTimbresPropios(), x.ID+".oga")
		if _, err := os.Stat(p); err == nil {
			out = append(out, Timbre{ID: x.ID, Nombre: x.Nombre, Propio: true, ruta: p})
		}
	}
	return out
}

func guardarListaPropios(l []Timbre) error {
	var lista []struct{ ID, Nombre string }
	for _, t := range l {
		lista = append(lista, struct{ ID, Nombre string }{t.ID, t.Nombre})
	}
	return escribirJSON(rutaListaPropios(), lista)
}

var reNombreLimpio = regexp.MustCompile(`[\p{L}\p{N} .,()'¿?¡!&-]+`)

// subirTimbre convierte un audio (mp3, m4a, wav...) con ffmpeg: toma el
// fragmento entre "desde" y "hasta" (segundos; hasta <= desde = 15 s), con
// entrada y salida suaves y el volumen normalizado, y lo guarda como un
// sonido más para las alarmas.
func subirTimbre(nombre string, desde, hasta float64, original string) (Timbre, error) {
	nombre = strings.TrimSpace(strings.Join(reNombreLimpio.FindAllString(nombre, -1), ""))
	if nombre == "" {
		nombre = "Mi sonido"
	}
	if len(nombre) > 60 {
		nombre = nombre[:60]
	}
	if desde < 0 {
		desde = 0
	}
	dur := hasta - desde
	if hasta <= desde {
		dur = segundosFragmentoDef
	}
	if dur < 1 {
		dur = 1
	}
	if dur > segundosFragmento {
		dur = segundosFragmento
	}
	salida := 2.0 // segundos de salida suave
	if dur < 6 {
		salida = dur / 3
	}
	t := Timbre{ID: "propio-" + nuevoID(), Nombre: "🎵 " + nombre, Propio: true}
	t.ruta = filepath.Join(dirTimbresPropios(), t.ID+".oga")
	os.MkdirAll(dirTimbresPropios(), 0o755)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-y",
		"-ss", fmt.Sprintf("%.2f", desde), "-t", fmt.Sprintf("%.2f", dur), "-i", original,
		"-vn", "-af", fmt.Sprintf("afade=t=in:d=0.3,afade=t=out:st=%.2f:d=%.2f,loudnorm=I=-14:TP=-1.5", dur-salida, salida),
		"-ar", "48000", "-c:a", "libvorbis", "-q:a", "5", t.ruta)
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(t.ruta)
		return t, fmt.Errorf("no pude convertir el audio (¿es un archivo de sonido?): %s", strings.TrimSpace(string(out)))
	}
	if duracionAudio(t.ruta) < 1 {
		os.Remove(t.ruta)
		return t, fmt.Errorf("el audio salió vacío (¿el segundo de inicio es mayor que la canción?)")
	}

	muTimbres.Lock()
	defer muTimbres.Unlock()
	return t, guardarListaPropios(append(timbresPropios(), t))
}

// duracionAudio en segundos (0 si no se puede leer).
func duracionAudio(p string) float64 {
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "csv=p=0", p).Output()
	if err != nil {
		return 0
	}
	var d float64
	fmt.Sscan(strings.TrimSpace(string(out)), &d)
	return d
}

func borrarTimbre(id string) error {
	muTimbres.Lock()
	defer muTimbres.Unlock()
	var queda []Timbre
	encontrado := false
	for _, t := range timbresPropios() {
		if t.ID == id {
			encontrado = true
			os.Remove(t.ruta)
			continue
		}
		queda = append(queda, t)
	}
	if !encontrado {
		return fmt.Errorf("solo se pueden borrar los sonidos que subiste")
	}
	return guardarListaPropios(queda)
}
