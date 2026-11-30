package main

// Alarmas con voz: a la hora indicada suena un timbre, la computadora LEE el
// mensaje en voz alta (espeak-ng) y el panel muestra el aviso en grande con
// un botón "Ya lo hice". Si no se confirma, insiste cada pocos minutos.
//
// Cada alarma es un timer de usuario de systemd (hogar-alarma-<id>.timer),
// así suena aunque el panel esté cerrado. Se administran desde el panel o con
// "hogar alarma ...". La lista vive en ~/.config/hogar/alarmas.json.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Alarma struct {
	ID      string `json:"id"`
	Hora    string `json:"hora"` // "22:00"
	Mensaje string `json:"mensaje"`
	// Días de la semana: 0=domingo ... 6=sábado. Vacío = todos los días.
	Dias   []int `json:"dias"`
	Activa bool  `json:"activa"`
	// true = repite el aviso hasta que confirme "Ya lo hice".
	Insistir bool `json:"insistir"`
	// true = sin la luz púrpura intermitente (solo el aviso y la voz).
	SinLuz bool `json:"sin_luz"`
	// Sonido antes del mensaje (ver timbres.go). "" = el de siempre.
	Timbre string `json:"timbre"`
	// Hay una grabación de voz propia (se calcula al leer; ver rutaGrabacion).
	Grabacion bool `json:"grabacion"`
}

// AlarmaSonando: la alarma que está sonando ahora (alarma-activa.json).
type AlarmaSonando struct {
	ID         string    `json:"id"`
	Mensaje    string    `json:"mensaje"`
	Desde      time.Time `json:"desde"`
	Confirmada bool      `json:"confirmada"`
	Terminada  bool      `json:"terminada"`
	// Luz de alerta: pulsa LuzSegundos después de cada aviso, luego queda fija.
	Luz         bool      `json:"luz"`
	Color       string    `json:"color"`
	LuzSegundos int       `json:"luz_segundos"`
	Aviso       int       `json:"aviso"` // 1, 2, 3... (cada vez que vuelve a avisar)
	UltimoAviso time.Time `json:"ultimo_aviso"`
}

var muAlarmas sync.Mutex

func rutaAlarmas() string { return filepath.Join(filepath.Dir(configPath()), "alarmas.json") }
func rutaAlarmaActiva() string {
	return filepath.Join(filepath.Dir(configPath()), "alarma-activa.json")
}
func dirUnidadesUsuario() string {
	return filepath.Join(home(), ".config", "systemd", "user")
}

func escribirJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func cargarAlarmas() []Alarma {
	var a []Alarma
	if b, err := os.ReadFile(rutaAlarmas()); err == nil {
		json.Unmarshal(b, &a)
	}
	sort.Slice(a, func(i, j int) bool { return a[i].Hora < a[j].Hora })
	for i := range a {
		_, err := os.Stat(rutaGrabacion(a[i].ID))
		a[i].Grabacion = err == nil
	}
	return a
}

// rutaGrabacion: la voz grabada (WAV) que reemplaza a la voz de la computadora.
func rutaGrabacion(id string) string {
	return filepath.Join(filepath.Dir(configPath()), "grabaciones", id+".wav")
}

// esWAV revisa la cabecera RIFF/WAVE (no aceptar cualquier archivo).
func esWAV(b []byte) bool {
	return len(b) > 44 && string(b[0:4]) == "RIFF" && string(b[8:12]) == "WAVE"
}

func guardarGrabacion(id string, wav []byte) error {
	if _, ok := buscarAlarma(id); !ok {
		return fmt.Errorf("no existe la alarma %s", id)
	}
	if !esWAV(wav) {
		return fmt.Errorf("la grabación no es un archivo WAV válido")
	}
	p := rutaGrabacion(id)
	os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, wav, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func borrarGrabacion(id string) error {
	if _, ok := buscarAlarma(id); !ok {
		return fmt.Errorf("no existe la alarma %s", id)
	}
	if err := os.Remove(rutaGrabacion(id)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func buscarAlarma(id string) (Alarma, bool) {
	for _, a := range cargarAlarmas() {
		if a.ID == id {
			return a, true
		}
	}
	return Alarma{}, false
}

func nuevoID() string {
	b := make([]byte, 4)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// validar normaliza y revisa una alarma antes de guardarla.
func (a *Alarma) validar() error {
	m := horaRe.FindStringSubmatch(strings.TrimSpace(a.Hora))
	if m == nil {
		return fmt.Errorf("hora inválida %q (usa HH:MM, p. ej. 22:00)", a.Hora)
	}
	a.Hora = fmt.Sprintf("%02s:%s", m[1], m[2])
	a.Mensaje = strings.TrimSpace(a.Mensaje)
	if a.Mensaje == "" {
		return fmt.Errorf("falta el mensaje que se va a leer")
	}
	if len(a.Mensaje) > 500 {
		return fmt.Errorf("el mensaje es muy largo (máximo 500 letras)")
	}
	vistos := map[int]bool{}
	var dias []int
	for _, d := range a.Dias {
		if d < 0 || d > 6 {
			return fmt.Errorf("día inválido: %d", d)
		}
		if !vistos[d] {
			vistos[d] = true
			dias = append(dias, d)
		}
	}
	if a.Timbre != "" && a.Timbre != sinTimbre {
		if _, ok := buscarTimbre(a.Timbre); !ok {
			return fmt.Errorf("sonido desconocido: %s", a.Timbre)
		}
	}
	sort.Ints(dias)
	if len(dias) == 7 {
		dias = nil
	}
	a.Dias = dias
	if a.ID == "" {
		a.ID = nuevoID()
	}
	return nil
}

// guardarAlarma crea o reemplaza (por ID) y reprograma los timers.
func guardarAlarma(nueva Alarma) (Alarma, error) {
	if err := nueva.validar(); err != nil {
		return nueva, err
	}
	muAlarmas.Lock()
	defer muAlarmas.Unlock()
	lista := cargarAlarmas()
	reemplazada := false
	for i := range lista {
		if lista[i].ID == nueva.ID {
			lista[i], reemplazada = nueva, true
		}
	}
	if !reemplazada {
		lista = append(lista, nueva)
	}
	if err := escribirJSON(rutaAlarmas(), lista); err != nil {
		return nueva, err
	}
	return nueva, sincronizarAlarmas(lista)
}

func borrarAlarma(id string) error {
	muAlarmas.Lock()
	defer muAlarmas.Unlock()
	lista := cargarAlarmas()
	var queda []Alarma
	for _, a := range lista {
		if a.ID != id {
			queda = append(queda, a)
		}
	}
	if len(queda) == len(lista) {
		return fmt.Errorf("no existe la alarma %s", id)
	}
	if err := escribirJSON(rutaAlarmas(), queda); err != nil {
		return err
	}
	os.Remove(rutaGrabacion(id))
	return sincronizarAlarmas(queda)
}

var diasSystemd = []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}

func onCalendar(a Alarma) string {
	dias := "*-*-*"
	if len(a.Dias) > 0 {
		var n []string
		for _, d := range a.Dias {
			n = append(n, diasSystemd[d])
		}
		dias = strings.Join(n, ",") + " *-*-*"
	}
	return dias + " " + a.Hora + ":00"
}

func unidadAlarma(id string) string { return "hogar-alarma-" + id }

// sincronizarAlarmas deja un timer de usuario por cada alarma activa y borra
// los que sobran.
func sincronizarAlarmas(lista []Alarma) error {
	bin, _, _, _, _ := paths()
	dir := dirUnidadesUsuario()
	os.MkdirAll(dir, 0o755)
	quiero := map[string]Alarma{}
	for _, a := range lista {
		if a.Activa {
			quiero[unidadAlarma(a.ID)] = a
		}
	}
	existentes, _ := filepath.Glob(filepath.Join(dir, "hogar-alarma-*.timer"))
	for _, t := range existentes {
		nombre := strings.TrimSuffix(filepath.Base(t), ".timer")
		if _, ok := quiero[nombre]; !ok {
			userctl("disable", "--now", nombre+".timer")
			os.Remove(t)
			os.Remove(filepath.Join(dir, nombre+".service"))
		}
	}
	for nombre, a := range quiero {
		svc := fmt.Sprintf(`[Unit]
Description=hogar: alarma %s

[Service]
Type=simple
ExecStart=%s alarma sonar %s
`, a.Hora, bin, a.ID)
		tim := fmt.Sprintf(`[Unit]
Description=hogar: alarma %s

[Timer]
OnCalendar=%s
AccuracySec=1s

[Install]
WantedBy=timers.target
`, a.Hora, onCalendar(a))
		if err := os.WriteFile(filepath.Join(dir, nombre+".service"), []byte(svc), 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, nombre+".timer"), []byte(tim), 0o644); err != nil {
			return err
		}
	}
	if err := userctl("daemon-reload"); err != nil {
		return err
	}
	for nombre := range quiero {
		if err := userctl("enable", nombre+".timer"); err != nil {
			return err
		}
		userctl("restart", nombre+".timer") // toma la hora nueva si cambió
	}
	return nil
}

// ── Sonar ─────────────────────────────────────────────────────────────────

func leerAlarmaSonando() *AlarmaSonando {
	b, err := os.ReadFile(rutaAlarmaActiva())
	if err != nil {
		return nil
	}
	var s AlarmaSonando
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

// alarmaSonandoAhora: la que hay que mostrar en pantalla (sin confirmar y de
// la última hora; protege contra un archivo viejo si el PC se apagó sonando).
func alarmaSonandoAhora() *AlarmaSonando {
	s := leerAlarmaSonando()
	if s == nil || s.Confirmada || s.Terminada || time.Since(s.Desde) > time.Hour {
		return nil
	}
	return s
}

func confirmarAlarma() error {
	muAlarmas.Lock()
	defer muAlarmas.Unlock()
	s := leerAlarmaSonando()
	if s == nil {
		return nil
	}
	s.Confirmada = true
	return escribirJSON(rutaAlarmaActiva(), s)
}

// decir: timbre + mensaje en voz alta. Se corta si ctx se cancela.
// timbre: lo que suena antes (ruta "" = nada). Si grabacion != "" y
// existe, se reproduce esa voz en vez de espeak-ng.
func decir(ctx context.Context, cfg *Config, mensaje string, timbre Timbre, grabacion string) {
	if timbre.ruta != "" {
		ct, cancel := context.WithTimeout(ctx, time.Duration(timbre.maxSegundos())*time.Second)
		exec.CommandContext(ct, "pw-play", timbre.ruta).Run()
		cancel()
	}
	if grabacion != "" {
		if _, err := os.Stat(grabacion); err != nil {
			grabacion = ""
		}
	}
	for i := 0; i < cfg.Alarmas.LecturasPorAviso && ctx.Err() == nil; i++ {
		cmd := exec.CommandContext(ctx, "espeak-ng", "-v", cfg.Alarmas.Voz,
			"-s", fmt.Sprint(cfg.Alarmas.Velocidad), "-a", "200", "--", mensaje)
		if grabacion != "" {
			cmd = exec.CommandContext(ctx, "pw-play", grabacion)
		}
		if out, err := cmd.CombinedOutput(); err != nil && ctx.Err() == nil {
			log.Printf("⚠️  voz: %v %s", err, out)
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func alarmaSonar(cfg *Config, id string) error {
	log.SetFlags(log.Ltime)
	a, ok := buscarAlarma(id)
	if !ok {
		return fmt.Errorf("no existe la alarma %s", id)
	}
	s := &AlarmaSonando{ID: a.ID, Mensaje: a.Mensaje, Desde: time.Now(),
		Luz: !a.SinLuz, Color: cfg.Alarmas.ColorLuz, LuzSegundos: cfg.Alarmas.LuzSegundos}
	muAlarmas.Lock()
	err := escribirJSON(rutaAlarmaActiva(), s)
	muAlarmas.Unlock()
	if err != nil {
		return err
	}
	log.Printf("⏰ Alarma %s: %s", a.Hora, a.Mensaje)

	// Un solo aviso en pantalla: si ya hay una ventana del panel abierta (ella
	// la verá ahí, con la luz), no se abre otra.
	encenderPantalla()
	if servidorActivo(direccionPanel, marcaPanel) && !pantallaPanelAbierta() {
		if chrome, err := findChrome(); err == nil {
			exec.Command(chrome, "--profile-directory="+cfg.TV.Perfil,
				"--app=http://"+direccionPanel+"/?alarma="+a.ID, "--start-fullscreen").Start()
		}
	}

	confirmada := func() bool {
		x := leerAlarmaSonando()
		return x == nil || x.ID != a.ID || x.Confirmada
	}
	avisos := 1
	if a.Insistir {
		avisos = 1 + cfg.Alarmas.Repeticiones
	}
	for n := 0; n < avisos; n++ {
		if !marcarAviso(a.ID, n+1) {
			log.Println("✓ Confirmada")
			return nil
		}
		// Hablar, cortando la voz si confirma mientras habla.
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			for ctx.Err() == nil {
				if confirmada() {
					cancel()
				}
				time.Sleep(time.Second)
			}
		}()
		decir(ctx, cfg, a.Mensaje, timbreAlarma(a.Timbre), rutaGrabacion(a.ID))
		cancel()
		if confirmada() {
			log.Println("✓ Confirmada")
			return nil
		}
		if n+1 < avisos {
			limite := time.Now().Add(time.Duration(cfg.Alarmas.MinutosEntreAvisos) * time.Minute)
			for time.Now().Before(limite) && !confirmada() {
				time.Sleep(2 * time.Second)
			}
			if confirmada() {
				log.Println("✓ Confirmada")
				return nil
			}
		}
	}
	// Sin confirmar: deja de sonar pero el aviso sigue visible un rato
	// (alarmaSonandoAhora lo oculta después de una hora).
	log.Println("⚠️  Nadie confirmó la alarma")
	return nil
}

// marcarAviso anota que empieza el aviso n (la luz vuelve a pulsar).
// Devuelve false si ya se confirmó.
func marcarAviso(id string, n int) bool {
	muAlarmas.Lock()
	defer muAlarmas.Unlock()
	s := leerAlarmaSonando()
	if s == nil || s.ID != id || s.Confirmada {
		return false
	}
	s.Aviso, s.UltimoAviso = n, time.Now()
	escribirJSON(rutaAlarmaActiva(), s)
	return true
}

// encenderPantalla, por si se apagó por inactividad.
func encenderPantalla() {
	exec.Command("gdbus", "call", "--session", "--dest", "org.gnome.ScreenSaver",
		"--object-path", "/org/gnome/ScreenSaver", "--method",
		"org.gnome.ScreenSaver.SetActive", "false").Run()
}

// pantallaPanelAbierta: ¿alguna ventana del panel (inicio, serie o música)
// consultó hace poco? Esas páginas revisan la alarma cada 2-3 segundos.
func pantallaPanelAbierta() bool {
	c := http.Client{Timeout: 3 * time.Second}
	r, err := c.Get("http://" + direccionPanel + "/api/pantalla")
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var p struct {
		Abierta bool `json:"abierta"`
	}
	return json.NewDecoder(r.Body).Decode(&p) == nil && p.Abierta
}

// probarAlarma la hace sonar ahora mismo (por medio de su servicio, para que
// el panel no se quede esperando).
func probarAlarma(id string) error {
	a, ok := buscarAlarma(id)
	if !ok {
		return fmt.Errorf("no existe la alarma %s", id)
	}
	bin, _, _, _, _ := paths()
	return exec.Command("systemd-run", "--user", "--collect",
		"--unit=hogar-alarma-prueba-"+a.ID+"-"+fmt.Sprint(time.Now().Unix()),
		bin, "alarma", "sonar", a.ID).Run()
}

// ── Comandos ──────────────────────────────────────────────────────────────

func cmdAlarma(cfg *Config, args []string) error {
	switch sub := argAt(args, 0); sub {
	case "", "lista":
		lista := cargarAlarmas()
		if len(lista) == 0 {
			fmt.Println("No hay alarmas. Crea una con: hogar alarma agregar 22:00 \"mensaje\"")
			return nil
		}
		for _, a := range lista {
			estado := "activa"
			if !a.Activa {
				estado = "apagada"
			}
			fmt.Printf("%s  %s  %-8s %-14s %s\n", a.ID, a.Hora, estado, textoDias(a.Dias), a.Mensaje)
		}
		return nil
	case "agregar":
		if len(args) < 3 {
			return fmt.Errorf("uso: hogar alarma agregar HH:MM \"mensaje\"")
		}
		a, err := guardarAlarma(Alarma{Hora: args[1], Mensaje: strings.Join(args[2:], " "), Activa: true, Insistir: true})
		if err != nil {
			return err
		}
		fmt.Printf("✓ Alarma %s creada (%s, todos los días)\n", a.ID, a.Hora)
		return nil
	case "quitar":
		return borrarAlarma(argAt(args, 1))
	case "probar":
		return alarmaSonar(cfg, argAt(args, 1))
	case "sonar":
		return alarmaSonar(cfg, argAt(args, 1))
	case "decir":
		if len(args) < 2 {
			return fmt.Errorf("uso: hogar alarma decir \"texto\"")
		}
		decir(context.Background(), cfg, strings.Join(args[1:], " "), timbreAlarma(""), "")
		return nil
	default:
		return unknown("alarma " + sub)
	}
}

var nombresDias = []string{"Dom", "Lun", "Mar", "Mié", "Jue", "Vie", "Sáb"}

func textoDias(d []int) string {
	if len(d) == 0 {
		return "todos los días"
	}
	var n []string
	for _, x := range d {
		n = append(n, nombresDias[x])
	}
	return strings.Join(n, ",")
}
