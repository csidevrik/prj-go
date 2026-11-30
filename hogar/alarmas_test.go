package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAlarmaValidarYCalendario(t *testing.T) {
	a := Alarma{Hora: "7:05", Mensaje: "  Mamá, la pastilla  ", Dias: []int{3, 1, 1}}
	if err := a.validar(); err != nil {
		t.Fatal(err)
	}
	if a.Hora != "07:05" || a.Mensaje != "Mamá, la pastilla" || a.ID == "" {
		t.Fatalf("%+v", a)
	}
	if got := onCalendar(a); got != "Mon,Wed *-*-* 07:05:00" {
		t.Fatalf("OnCalendar = %q", got)
	}
	todos := Alarma{Hora: "22:00", Mensaje: "x", Dias: []int{0, 1, 2, 3, 4, 5, 6}}
	todos.validar()
	if got := onCalendar(todos); got != "*-*-* 22:00:00" {
		t.Fatalf("OnCalendar = %q", got)
	}
	for _, mala := range []Alarma{{Hora: "25:00", Mensaje: "x"}, {Hora: "22:00"}, {Hora: "22:00", Mensaje: "x", Dias: []int{7}}} {
		if mala.validar() == nil {
			t.Errorf("debía fallar: %+v", mala)
		}
	}
}

func TestGrabacion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	a := Alarma{Hora: "22:00", Mensaje: "x", Activa: false}
	a.validar()
	escribirJSON(rutaAlarmas(), []Alarma{a})
	if guardarGrabacion(a.ID, []byte("no soy un wav")) == nil {
		t.Fatal("aceptó algo que no es WAV")
	}
	wav := append([]byte("RIFF\x00\x00\x00\x00WAVE"), make([]byte, 64)...)
	if err := guardarGrabacion(a.ID, wav); err != nil {
		t.Fatal(err)
	}
	if l := cargarAlarmas(); !l[0].Grabacion {
		t.Fatal("no marca que tiene grabación")
	}
	if guardarGrabacion("../../etc", wav) == nil {
		t.Fatal("aceptó un id inexistente")
	}
	borrarGrabacion(a.ID)
	if l := cargarAlarmas(); l[0].Grabacion {
		t.Fatal("la grabación no se borró")
	}
}

func TestTimbres(t *testing.T) {
	if timbreAlarma(sinTimbre).ruta != "" {
		t.Error("ninguno debe ser silencio")
	}
	if len(timbresDisponibles()) > 0 && timbreAlarma("no-existe").ruta != timbreAlarma("").ruta {
		t.Error("un timbre que no existe debe usar el de siempre")
	}
	a := Alarma{Hora: "22:00", Mensaje: "x", Timbre: "inventado"}
	if a.validar() == nil {
		t.Error("aceptó un timbre desconocido")
	}
}

func TestSubirTimbre(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sin ffmpeg")
	}
	// Un tono de 20 s hecho con ffmpeg, en mp3.
	mp3 := filepath.Join(t.TempDir(), "cancion.mp3")
	if out, err := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=20", mp3).CombinedOutput(); err != nil {
		t.Skipf("no pude crear el mp3: %s", out)
	}
	tim, err := subirTimbre("Milo J <script>", 3, 9.5, mp3)
	if err != nil {
		t.Fatal(err)
	}
	if tim.Nombre != "🎵 Milo J script" || !tim.Propio {
		t.Fatalf("%+v", tim)
	}
	if got, ok := buscarTimbre(tim.ID); !ok || got.maxSegundos() != segundosFragmento {
		t.Fatal("no aparece en la lista")
	}
	if d := duracionAudio(tim.ruta); d < 6 || d > 7 {
		t.Errorf("el fragmento debía durar 6,5 s y dura %.2f", d)
	}
	if _, err := subirTimbre("x", 999, 0, mp3); err == nil {
		t.Error("debía fallar si empieza después del final")
	}
	if err := borrarTimbre("despertador"); err == nil {
		t.Error("no debe borrar sonidos del sistema")
	}
	if err := borrarTimbre(tim.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := buscarTimbre(tim.ID); ok {
		t.Error("sigue en la lista")
	}
}
