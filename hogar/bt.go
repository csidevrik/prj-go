package main

// El parlante se maneja hablando directo con BlueZ por D-Bus, indicando
// siempre el adaptador. Con bluetoothctl a secas se usa el adaptador
// "predeterminado", y si el PC tiene más de uno, ese puede cambiar en cada
// arranque: entonces se intenta conectar desde un adaptador donde el parlante
// no está emparejado y falla con br-connection-key-missing.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
)

// errEmparejamientoPerdido: el parlante no está emparejado con el adaptador,
// o el parlante "olvidó" al PC (se reseteó o se emparejó con demasiados
// aparatos). Reintentar no sirve: hay que emparejar de nuevo.
var errEmparejamientoPerdido = errors.New("el parlante no está emparejado con este PC (o lo olvidó)")

const ayudaEmparejar = "pon el parlante en modo emparejamiento (mantén el botón ᛒ hasta que parpadee) y ejecuta: hogar parlante emparejar"

const (
	bluez      = "org.bluez"
	ifAdapter  = "org.bluez.Adapter1"
	ifDevice   = "org.bluez.Device1"
	ifProps    = "org.freedesktop.DBus.Properties"
	objManager = "org.freedesktop.DBus.ObjectManager.GetManagedObjects"
)

// btDisp es el parlante visto desde un adaptador concreto.
type btDisp struct {
	Adaptador    dbus.ObjectPath // p. ej. /org/bluez/hci1
	AdaptadorMAC string
	Ruta         dbus.ObjectPath // "" si el adaptador no conoce al parlante
	Paired       bool
	Bonded       bool // la clave está guardada (sobrevive a reinicios)
	Trusted      bool
	Connected    bool
	NAdaptadores int
}

type objetos = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func sysBus() (*dbus.Conn, error) {
	c, err := dbus.SystemBus()
	if err != nil {
		return nil, fmt.Errorf("no puedo hablar con Bluetooth (D-Bus): %w", err)
	}
	return c, nil
}

func vStr(v dbus.Variant) string           { s, _ := v.Value().(string); return s }
func vBool(v dbus.Variant) bool            { b, _ := v.Value().(bool); return b }
func vPath(v dbus.Variant) dbus.ObjectPath { p, _ := v.Value().(dbus.ObjectPath); return p }

func btObjetos() (objetos, error) {
	c, err := sysBus()
	if err != nil {
		return nil, err
	}
	var objs objetos
	if err := c.Object(bluez, "/").Call(objManager, 0).Store(&objs); err != nil {
		return nil, fmt.Errorf("no puedo leer el estado de Bluetooth: %w", err)
	}
	return objs, nil
}

// btBuscar elige el adaptador y devuelve el estado del parlante en él:
// el de la config si hay uno; si no, aquel donde el parlante tiene la clave
// guardada; si no, el primero.
func btBuscar(cfg *Config) (*btDisp, error) {
	objs, err := btObjetos()
	if err != nil {
		return nil, err
	}
	adaptadores := map[dbus.ObjectPath]string{}
	var cands []*btDisp
	for p, ifs := range objs {
		if a, ok := ifs[ifAdapter]; ok {
			adaptadores[p] = vStr(a["Address"])
		}
		if d, ok := ifs[ifDevice]; ok && strings.EqualFold(vStr(d["Address"]), cfg.Parlante.MAC) {
			cands = append(cands, &btDisp{
				Adaptador: vPath(d["Adapter"]), Ruta: p,
				Paired: vBool(d["Paired"]), Bonded: vBool(d["Bonded"]),
				Trusted: vBool(d["Trusted"]), Connected: vBool(d["Connected"]),
			})
		}
	}
	if len(adaptadores) == 0 {
		return nil, errors.New("no hay ningún adaptador Bluetooth (¿está enchufado?)")
	}

	var elegido *btDisp
	if want := cfg.Parlante.Adaptador; want != "" {
		for p, mac := range adaptadores {
			if strings.EqualFold(mac, want) {
				elegido = &btDisp{Adaptador: p}
			}
		}
		if elegido == nil {
			return nil, fmt.Errorf("no encuentro el adaptador Bluetooth %s de la config (¿lo desenchufaron?)", want)
		}
		for _, c := range cands {
			if c.Adaptador == elegido.Adaptador {
				elegido = c
			}
		}
	} else {
		puntaje := func(d *btDisp) int {
			n := 0
			if d.Bonded {
				n += 4
			}
			if d.Paired {
				n += 2
			}
			if d.Connected {
				n++
			}
			return n
		}
		sort.Slice(cands, func(i, j int) bool {
			if a, b := puntaje(cands[i]), puntaje(cands[j]); a != b {
				return a > b
			}
			return cands[i].Adaptador < cands[j].Adaptador
		})
		if len(cands) > 0 {
			elegido = cands[0]
		} else {
			rutas := make([]string, 0, len(adaptadores))
			for p := range adaptadores {
				rutas = append(rutas, string(p))
			}
			sort.Strings(rutas)
			elegido = &btDisp{Adaptador: dbus.ObjectPath(rutas[0])}
		}
	}
	elegido.AdaptadorMAC = adaptadores[elegido.Adaptador]
	elegido.NAdaptadores = len(adaptadores)
	return elegido, nil
}

func btSetProp(ruta dbus.ObjectPath, iface, prop string, val any) error {
	c, err := sysBus()
	if err != nil {
		return err
	}
	return c.Object(bluez, ruta).Call(ifProps+".Set", 0, iface, prop, dbus.MakeVariant(val)).Err
}

func btLlamar(ruta dbus.ObjectPath, timeout time.Duration, metodo string, args ...any) error {
	c, err := sysBus()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return c.Object(bluez, ruta).CallWithContext(ctx, metodo, 0, args...).Err
}

func btEncender(d *btDisp) {
	c, err := sysBus()
	if err != nil {
		return
	}
	v, err := c.Object(bluez, d.Adaptador).GetProperty(ifAdapter + ".Powered")
	if err == nil && !vBool(v) {
		btSetProp(d.Adaptador, ifAdapter, "Powered", true)
		time.Sleep(2 * time.Second)
	}
}

func btConnected(cfg *Config) bool {
	d, err := btBuscar(cfg)
	return err == nil && d.Connected
}

// btSink devuelve el nombre de la salida de audio de PipeWire del parlante,
// o "" si no existe. Que exista es la prueba real de que el audio funciona:
// el Bluetooth puede decir "conectado" aunque el perfil de audio falle.
func btSink(mac string) string {
	out, err := exec.Command("pactl", "list", "short", "sinks").Output()
	if err != nil {
		return ""
	}
	id := "bluez_output." + strings.ReplaceAll(strings.ToUpper(mac), ":", "_")
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && strings.HasPrefix(f[1], id) {
			return f[1]
		}
	}
	return ""
}

// btAudioOK: conectado por Bluetooth y con salida de audio disponible.
func btAudioOK(cfg *Config) bool { return btConnected(cfg) && btSink(cfg.Parlante.MAC) != "" }

// btUsarComoSalida deja el parlante como salida predeterminada y mueve ahí
// lo que ya esté sonando (p. ej. YouTube abierto antes de que conectara).
func btUsarComoSalida(mac string) {
	sink := btSink(mac)
	if sink == "" {
		return
	}
	exec.Command("pactl", "set-default-sink", sink).Run()
	out, _ := exec.Command("pactl", "list", "short", "sink-inputs").Output()
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) > 0 {
			exec.Command("pactl", "move-sink-input", f[0], sink).Run()
		}
	}
}

// esperarAudio espera hasta d a que aparezca la salida de audio del parlante.
func esperarAudio(cfg *Config, d time.Duration) bool {
	limite := time.Now().Add(d)
	for {
		if btAudioOK(cfg) {
			return true
		}
		if time.Now().After(limite) {
			return false
		}
		time.Sleep(1 * time.Second)
	}
}

// btTryConnect hace un intento: enciende el adaptador si hace falta, conecta
// y comprueba que el audio funcione de verdad.
func btTryConnect(cfg *Config) error {
	d, err := btBuscar(cfg)
	if err != nil {
		return err
	}
	if d.Ruta == "" || !d.Paired {
		return errEmparejamientoPerdido
	}
	btEncender(d)
	if !d.Trusted {
		btSetProp(d.Ruta, ifDevice, "Trusted", true)
	}
	err = btLlamar(d.Ruta, 25*time.Second, ifDevice+".Connect")
	var de dbus.Error
	if errors.As(err, &de) && strings.Contains(fmt.Sprint(de.Body...), "key-missing") {
		btLlamar(d.Ruta, 5*time.Second, ifDevice+".Disconnect")
		return errEmparejamientoPerdido
	}
	if esperarAudio(cfg, 8*time.Second) {
		btUsarComoSalida(cfg.Parlante.MAC)
		return nil
	}
	if err == nil {
		return errors.New("conectó pero sin audio")
	}
	if errors.As(err, &de) {
		return fmt.Errorf("%s %v", de.Name, de.Body)
	}
	return err
}

func btEstado(cfg *Config) error {
	d, err := btBuscar(cfg)
	if err != nil {
		return err
	}
	nombre, mac := cfg.Parlante.Nombre, cfg.Parlante.MAC
	if d.Ruta == "" {
		fmt.Printf("%s (%s): ❌ no está emparejado con el adaptador %s\n  → %s\n", nombre, mac, d.AdaptadorMAC, ayudaEmparejar)
		return nil
	}
	estado := "❌ desconectado"
	switch {
	case d.Connected && btSink(mac) != "":
		estado = "✅ conectado, con audio"
	case d.Connected:
		estado = "⚠️  conectado por Bluetooth pero SIN audio"
	}
	si := func(b bool) string {
		if b {
			return "sí"
		}
		return "no"
	}
	fmt.Printf("%s (%s): %s\n  adaptador %s · emparejado=%s · clave guardada=%s · confiable=%s\n",
		nombre, mac, estado, d.AdaptadorMAC, si(d.Paired), si(d.Bonded), si(d.Trusted))
	if !d.Bonded {
		fmt.Println("  ⚠️  La clave no está guardada: dejará de conectar tras reiniciar.\n  → " + ayudaEmparejar)
	}
	if d.NAdaptadores > 1 && cfg.Parlante.Adaptador == "" {
		fmt.Printf("  ℹ️  Hay %d adaptadores Bluetooth; se usa el que tiene al parlante emparejado.\n", d.NAdaptadores)
	}
	return nil
}

func btConectar(cfg *Config, intentos int) error {
	if btAudioOK(cfg) {
		btUsarComoSalida(cfg.Parlante.MAC)
		fmt.Printf("✅ %s ya está conectado\n", cfg.Parlante.Nombre)
		return nil
	}
	for i := 1; i <= intentos; i++ {
		fmt.Printf("Intento %d/%d conectando %s...\n", i, intentos, cfg.Parlante.Nombre)
		err := btTryConnect(cfg)
		switch {
		case err == nil:
			fmt.Printf("✅ %s conectado\n", cfg.Parlante.Nombre)
			return nil
		case errors.Is(err, errEmparejamientoPerdido):
			return fmt.Errorf("%v: %s", err, ayudaEmparejar)
		case i == intentos:
			return fmt.Errorf("no se pudo conectar (¿está encendido?): %v", err)
		}
		time.Sleep(3 * time.Second)
	}
	return nil
}

// btEmparejar borra todo emparejamiento viejo del parlante (en todos los
// adaptadores) y lo empareja de nuevo en uno solo, guardando la clave. El
// parlante tiene que estar en modo emparejamiento.
func btEmparejar(cfg *Config) error {
	mac, nombre := cfg.Parlante.MAC, cfg.Parlante.Nombre
	d, err := btBuscar(cfg)
	if err != nil {
		return err
	}
	adaptador := d.Adaptador

	// El vigilante intentaría conectar en medio del emparejamiento.
	if servicioActivo() {
		exec.Command("systemctl", "--user", "stop", serviceName).Run()
		defer exec.Command("systemctl", "--user", "start", serviceName).Run()
	}
	btEncender(d)

	fmt.Printf("Borrando emparejamientos viejos de %s...\n", nombre)
	objs, err := btObjetos()
	if err != nil {
		return err
	}
	for p, ifs := range objs {
		if dev, ok := ifs[ifDevice]; ok && strings.EqualFold(vStr(dev["Address"]), mac) {
			btLlamar(vPath(dev["Adapter"]), 10*time.Second, ifAdapter+".RemoveDevice", p)
		}
	}

	// bluetoothctl queda abierto como "agente": BlueZ solo guarda la clave
	// (Bonded) si hay un agente atendiendo el emparejamiento.
	btc := exec.Command("bluetoothctl")
	stdin, err := btc.StdinPipe()
	if err != nil {
		return err
	}
	btc.Stdout, btc.Stderr = io.Discard, io.Discard
	if err := btc.Start(); err != nil {
		return fmt.Errorf("no pude abrir bluetoothctl: %w", err)
	}
	defer func() {
		io.WriteString(stdin, "scan off\nquit\n")
		stdin.Close()
		btc.Wait()
	}()
	io.WriteString(stdin, "select "+d.AdaptadorMAC+"\nagent NoInputNoOutput\ndefault-agent\npairable on\nscan on\n")

	fmt.Printf("Buscando %s con el adaptador %s (hasta 40s)... la luz debe parpadear rápido\n", nombre, d.AdaptadorMAC)
	var ruta dbus.ObjectPath
	for limite := time.Now().Add(40 * time.Second); time.Now().Before(limite) && ruta == ""; time.Sleep(1 * time.Second) {
		if nd, err := btBuscar(cfg); err == nil && nd.Adaptador == adaptador {
			ruta = nd.Ruta
		}
	}
	if ruta == "" {
		return fmt.Errorf("no encontré %s. ¿Está en modo emparejamiento? Si un celular está conectado a él, apágale el Bluetooth y vuelve a intentar", nombre)
	}
	io.WriteString(stdin, "scan off\n")

	fmt.Println("Emparejando...")
	if err := btLlamar(ruta, 40*time.Second, ifDevice+".Pair"); err != nil && !strings.Contains(err.Error(), "AlreadyExists") {
		return fmt.Errorf("falló el emparejamiento: %v", err)
	}
	btSetProp(ruta, ifDevice, "Trusted", true)
	time.Sleep(1 * time.Second)

	nd, err := btBuscar(cfg)
	if err != nil {
		return err
	}
	if !nd.Bonded {
		return errors.New("se emparejó pero la clave no quedó guardada; vuelve a intentar")
	}

	// Fijar el adaptador en la config para no depender del "predeterminado".
	if cfg.Parlante.Adaptador == "" && nd.NAdaptadores > 1 {
		cfg.Parlante.Adaptador = nd.AdaptadorMAC
		if err := saveConfig(cfg); err == nil {
			fmt.Printf("Adaptador %s guardado en la config\n", nd.AdaptadorMAC)
		}
	}

	fmt.Println("Conectando...")
	if err := btTryConnect(cfg); err != nil {
		return fmt.Errorf("se emparejó pero no conectó el audio: %v", err)
	}
	fmt.Printf("✅ %s emparejado y conectado; el sonido ya sale por él\n", nombre)
	return nil
}

// btVigilar corre para siempre: si el parlante se desconecta (porque se apagó,
// se quedó sin batería o se encendió después que el PC), lo vuelve a conectar.
// Solo registra cambios de estado para no llenar el journal.
func btVigilar(cfg *Config) error {
	log.SetFlags(0) // journald ya pone la hora
	nombre := cfg.Parlante.Nombre
	intervalo := time.Duration(cfg.Parlante.IntervaloSeg) * time.Second
	if d, err := btBuscar(cfg); err == nil {
		log.Printf("🔊 Vigilando %s (%s) desde el adaptador %s, cada %v", nombre, cfg.Parlante.MAC, d.AdaptadorMAC, intervalo)
	} else {
		log.Printf("🔊 Vigilando %s (%s) cada %v (%v)", nombre, cfg.Parlante.MAC, intervalo, err)
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGTERM, syscall.SIGINT)

	conectado := false
	fallos := 0
	sinEmparejar := false
	for {
		ahora := btAudioOK(cfg)
		switch {
		case ahora && !conectado:
			log.Printf("✅ %s conectado", nombre)
			btUsarComoSalida(cfg.Parlante.MAC)
			fallos, sinEmparejar = 0, false
		case !ahora && conectado:
			log.Printf("⚠️  %s se desconectó, intentaré reconectar", nombre)
		}
		conectado = ahora

		// Si no está emparejado, reintentar cada 20s solo molesta al parlante;
		// se prueba cada ~5 min por si alguien lo emparejó.
		if !conectado && (!sinEmparejar || fallos%15 == 0) {
			err := btTryConnect(cfg)
			switch {
			case err == nil:
				log.Printf("✅ %s reconectado", nombre)
				conectado, fallos, sinEmparejar = true, 0, false
			case errors.Is(err, errEmparejamientoPerdido):
				if !sinEmparejar {
					log.Printf("❌ %v. Para arreglarlo: %s", err, ayudaEmparejar)
				}
				sinEmparejar = true
			default:
				if fallos == 0 || fallos%30 == 0 { // ~cada 10 min si sigue apagado
					log.Printf("… %s no responde (probablemente apagado): %v", nombre, err)
				}
			}
		}
		if !conectado {
			fallos++
		}

		select {
		case <-stop:
			log.Println("Vigilancia detenida")
			return nil
		case <-time.After(intervalo):
		}
	}
}
