package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	secretsBus   = "org.freedesktop.secrets"
	secretsPath  = dbus.ObjectPath("/org/freedesktop/secrets")
	loginKeyring = dbus.ObjectPath("/org/freedesktop/secrets/collection/login")
	// Interfaz propia de gnome-keyring para cambiar/abrir llaveros sin ventanas.
	gkInternal = "org.gnome.keyring.InternalUnsupportedGuiltRiddenInterface"
)

// secret es la estructura (oayays) de la API Secret Service.
type secret struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

// leerClave pide la contraseña sin mostrarla en pantalla.
func leerClave(prompt string) (string, error) {
	fmt.Print(prompt)
	stty := func(arg string) {
		c := exec.Command("stty", arg)
		c.Stdin = os.Stdin
		c.Run()
	}
	stty("-echo")
	defer func() { stty("echo"); fmt.Println() }()
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func respaldarLlavero() (string, error) {
	src := filepath.Join(home(), ".local", "share", "keyrings", "login.keyring")
	dst := src + ".respaldo-" + time.Now().Format("20060102-150405")
	in, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	return dst, os.WriteFile(dst, in, 0o600)
}

// cmdKeyringSinClave cambia la contraseña del llavero "Inicio de sesión" a vacía.
// Con el inicio de sesión automático, GNOME lo abre solo y nadie vuelve a ver
// la ventana que pide la contraseña.
func cmdKeyringSinClave() error {
	if os.Geteuid() == 0 {
		return fmt.Errorf("ejecútalo SIN sudo, como el usuario de la sesión")
	}
	conn, err := dbus.SessionBus()
	if err != nil {
		return fmt.Errorf("no hay sesión gráfica/D-Bus: %w", err)
	}
	svc := conn.Object(secretsBus, secretsPath)

	var out dbus.Variant
	var session dbus.ObjectPath
	if err := svc.Call("org.freedesktop.Secret.Service.OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&out, &session); err != nil {
		return fmt.Errorf("no se pudo hablar con gnome-keyring: %w", err)
	}
	defer conn.Object(secretsBus, session).Call("org.freedesktop.Secret.Session.Close", 0)

	fmt.Println(`Esto dejará el llavero "Inicio de sesión" SIN contraseña para que nunca más se pida.`)
	actual, err := leerClave("Contraseña actual de tu usuario (no se mostrará): ")
	if err != nil {
		return err
	}
	if actual == "" {
		return fmt.Errorf("no escribiste ninguna contraseña; no se cambió nada")
	}

	bak, err := respaldarLlavero()
	if err != nil {
		return fmt.Errorf("no pude respaldar el llavero: %w", err)
	}
	fmt.Println("✓ Respaldo:", bak)

	orig := secret{session, []byte{}, []byte(actual), "text/plain"}
	vacia := secret{session, []byte{}, []byte{}, "text/plain"}
	if call := svc.Call(gkInternal+".ChangeWithMasterPassword", 0, loginKeyring, orig, vacia); call.Err != nil {
		os.Remove(bak) // nada cambió, el respaldo sobra
		return fmt.Errorf("no se pudo cambiar (¿contraseña incorrecta?): %v", call.Err)
	}
	fmt.Println("✓ Contraseña del llavero cambiada a vacía")

	// Verificación: bloquear y abrir con clave vacía, como hará GNOME al arrancar.
	var unlocked []dbus.ObjectPath
	var prompt dbus.ObjectPath
	svc.Call("org.freedesktop.Secret.Service.Lock", 0, []dbus.ObjectPath{loginKeyring}).Store(&unlocked, &prompt)
	if call := svc.Call(gkInternal+".UnlockWithMasterPassword", 0, loginKeyring, vacia); call.Err != nil {
		return fmt.Errorf("el cambio se hizo, pero no pude verificarlo: %v", call.Err)
	}
	fmt.Println("✓ Verificado: el llavero se abre sin contraseña")
	fmt.Println("\nListo. En el próximo arranque Chrome ya no pedirá nada.")
	return nil
}
