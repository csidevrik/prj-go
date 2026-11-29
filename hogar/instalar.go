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
var antiguos = []string{"bt-connect.desktop", "unsion-launcher.desktop"}

func home() string { h, _ := os.UserHomeDir(); return h }

func paths() (bin, svc, desktop, autostart, respaldo string) {
	h := home()
	autostart = filepath.Join(h, ".config", "autostart")
	return filepath.Join(h, ".local", "bin", "hogar"),
		filepath.Join(h, ".config", "systemd", "user", serviceName),
		filepath.Join(autostart, "hogar-tv.desktop"),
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

	// 3) YouTube al iniciar sesión
	os.MkdirAll(autostart, 0o755)
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Hogar TV
Comment=Abre YouTube con el canal favorito al iniciar sesión
Exec=%s tv
Icon=video-television
Terminal=false
X-GNOME-Autostart-enabled=true
X-GNOME-Autostart-Delay=5
`, bin)
	if err := os.WriteFile(desktop, []byte(entry), 0o644); err != nil {
		return err
	}
	fmt.Println("✓ Autoarranque:", desktop)

	// 4) Retirar los lanzadores antiguos (se guardan, no se borran)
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
	userctl("daemon-reload")
	os.Remove(desktop)
	fmt.Println("✓ Servicio y autoarranque de hogar eliminados")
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
	if _, err := os.Stat(desktop); err == nil {
		fmt.Println("YouTube al iniciar sesión: sí")
	} else {
		fmt.Println("YouTube al iniciar sesión: no (ejecuta: hogar instalar)")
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
