package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const serviceName = "hogar-parlante.service"

// Entradas de autoarranque antiguas que hogar reemplaza.
var antiguos = []string{"bt-connect.desktop", "unsion-launcher.desktop", "hogar-tv.desktop"}

func home() string { h, _ := os.UserHomeDir(); return h }

func paths() (bin, svc, desktop, autostart, respaldo string) {
	h := home()
	autostart = filepath.Join(h, ".config", "autostart")
	return filepath.Join(h, ".local", "bin", "hogar"),
		filepath.Join(h, ".config", "systemd", "user", serviceName),
		filepath.Join(autostart, "hogar-inicio.desktop"),
		autostart,
		filepath.Join(h, ".config", "hogar", "autostart-respaldo")
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	out.Close()
	return os.Rename(tmp, dst) // rename: funciona aunque el binario esté en uso
}

func userctl(args ...string) error {
	out, err := exec.Command("systemctl", append([]string{"--user"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

func cmdInstalar() error {
	if os.Geteuid() == 0 {
		return fmt.Errorf("ejecuta 'hogar instalar' SIN sudo (se instala para tu usuario)")
	}
	bin, svc, desktop, autostart, respaldo := paths()

	// 1) Binario
	self, err := os.Executable()
	if err != nil {
		return err
	}
	os.MkdirAll(filepath.Dir(bin), 0o755)
	if self != bin {
		if err := copyFile(self, bin, 0o755); err != nil {
			return fmt.Errorf("copiando binario: %w", err)
		}
	}
	fmt.Println("✓ Binario:", bin)

	// 2) Servicio que mantiene el parlante conectado
	os.MkdirAll(filepath.Dir(svc), 0o755)
	unit := fmt.Sprintf(`[Unit]
Description=hogar: mantener conectado el parlante Bluetooth

[Service]
ExecStart=%s parlante vigilar
Restart=always
RestartSec=10

[Install]
WantedBy=default.target
`, bin)
	if err := os.WriteFile(svc, []byte(unit), 0o644); err != nil {
		return err
	}
	if err := userctl("daemon-reload"); err != nil {
		return err
	}
	if err := userctl("enable", "--now", serviceName); err != nil {
		return err
	}
	userctl("restart", serviceName) // por si ya existía con un binario viejo
	fmt.Println("✓ Servicio:", serviceName, "(activo y se inicia en cada sesión)")

	// 3) Servicio del panel (independiente del parlante y de los apagados)
	svcPanel := filepath.Join(filepath.Dir(svc), servicioPanel)
	unitPanel := fmt.Sprintf(`[Unit]
Description=hogar: panel de inicio (http://%s)

[Service]
ExecStart=%s panel servir
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`, direccionPanel, bin)
	if err := os.WriteFile(svcPanel, []byte(unitPanel), 0o644); err != nil {
		return err
	}
	userctl("daemon-reload")
	if err := userctl("enable", "--now", servicioPanel); err != nil {
		return err
	}
	userctl("restart", servicioPanel)
	fmt.Println("✓ Servicio:", servicioPanel)

	// 4) Al iniciar sesión: el panel (o YouTube directo, según la config)
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	que, nombre := "panel", "Inicio"
	if !cfg.Panel.AbrirAlIniciar {
		que, nombre = "tv", "Hogar TV"
	}
	os.MkdirAll(autostart, 0o755)
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=%s
Comment=Se abre al iniciar sesión
Exec=%s %s
Icon=user-home
Terminal=false
X-GNOME-Autostart-enabled=true
X-GNOME-Autostart-Delay=5
`, nombre, bin, que)
	if err := os.WriteFile(desktop, []byte(entry), 0o644); err != nil {
		return err
	}
	fmt.Println("✓ Autoarranque:", desktop)

	// 5) Ícono "Inicio" (menú de aplicaciones y escritorio)
	if err := instalarIcono(bin); err != nil {
		fmt.Println("⚠️  Ícono:", err)
	}

	// 6) Retirar los lanzadores antiguos (se guardan, no se borran)
	for _, f := range antiguos {
		src := filepath.Join(autostart, f)
		if _, err := os.Stat(src); err == nil {
			os.MkdirAll(respaldo, 0o755)
			if err := os.Rename(src, filepath.Join(respaldo, f)); err == nil {
				fmt.Printf("✓ Retirado %s (respaldo en %s)\n", f, respaldo)
			}
		}
	}

	fmt.Println("\nListo. Próximo paso para quitar la pregunta del keyring: hogar keyring")
	return nil
}

func cmdDesinstalar() error {
	bin, svc, desktop, autostart, respaldo := paths()
	_ = bin
	userctl("disable", "--now", serviceName)
	os.Remove(svc)
	userctl("disable", "--now", servicioPanel)
	os.Remove(filepath.Join(filepath.Dir(svc), servicioPanel))
	userctl("daemon-reload")
	os.Remove(desktop)
	for _, p := range rutasIcono(iconoInicio) {
		os.Remove(p)
	}
	fmt.Println("✓ Servicio, autoarranque e ícono de hogar eliminados")
	for _, f := range antiguos {
		src := filepath.Join(respaldo, f)
		if _, err := os.Stat(src); err == nil {
			if os.Rename(src, filepath.Join(autostart, f)) == nil {
				fmt.Println("✓ Restaurado", f)
			}
		}
	}
	fmt.Println("(El binario", bin, "y la configuración se conservan)")
	return nil
}

func autoarranqueEstado() {
	_, _, desktop, autostart, _ := paths()
	out, _ := exec.Command("systemctl", "--user", "is-active", serviceName).Output()
	fmt.Printf("Servicio %s: %s\n", serviceName, strings.TrimSpace(string(out)))
	out, _ = exec.Command("systemctl", "--user", "is-active", servicioPanel).Output()
	fmt.Printf("Servicio %s: %s\n", servicioPanel, strings.TrimSpace(string(out)))
	if b, err := os.ReadFile(desktop); err == nil {
		fmt.Println("Al iniciar sesión:", iniLinea(string(b), "Exec"))
	} else {
		fmt.Println("Al iniciar sesión: nada (ejecuta: hogar instalar)")
	}
	for _, f := range antiguos {
		if _, err := os.Stat(filepath.Join(autostart, f)); err == nil {
			fmt.Printf("⚠️  Lanzador antiguo aún activo: %s\n", f)
		}
	}
}

func servicioActivo() bool {
	out, _ := exec.Command("systemctl", "--user", "is-active", serviceName).Output()
	return strings.TrimSpace(string(out)) == "active"
}

const iconoInicio = "hogar-inicio.desktop"

// Ícono de una versión anterior (abría solo MasterChef); el panel lo reemplaza.
const iconoSerieViejo = "hogar-serie.desktop"

// rutasIcono: menú de aplicaciones y, si existe, la carpeta Escritorio.
func rutasIcono(nombre string) []string {
	h := home()
	r := []string{filepath.Join(h, ".local", "share", "applications", nombre)}
	for _, d := range []string{"Escritorio", "Desktop"} {
		if st, err := os.Stat(filepath.Join(h, d)); err == nil && st.IsDir() {
			r = append(r, filepath.Join(h, d, nombre))
		}
	}
	return r
}

func instalarIcono(bin string) error {
	for _, p := range rutasIcono(iconoSerieViejo) {
		os.Remove(p)
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Inicio
Comment=MasterChef, música y el parlante, en una sola pantalla
Exec=%s panel
Icon=user-home
Terminal=false
Categories=AudioVideo;
`, bin)
	for _, p := range rutasIcono(iconoInicio) {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(entry), 0o755); err != nil {
			return err
		}
		// GNOME pide "permitir ejecutar" a los íconos del escritorio.
		exec.Command("gio", "set", p, "metadata::trusted", "true").Run()
	}
	fmt.Println("✓ Ícono \"Inicio\" en el menú de aplicaciones")
	return nil
}

func iniLinea(contenido, clave string) string {
	for _, l := range strings.Split(contenido, "\n") {
		if v, ok := strings.CutPrefix(l, clave+"="); ok {
			return v
		}
	}
	return ""
}
