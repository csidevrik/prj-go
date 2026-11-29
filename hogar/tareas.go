package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const unitDir = "/etc/systemd/system"

// iniValue devuelve el primer valor de clave "key=" en un archivo de unidad systemd.
func iniValue(path, key string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(s.Text()), key+"="); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func systemctlOut(args ...string) string {
	out, _ := exec.Command("systemctl", args...).Output()
	return strings.TrimSpace(string(out))
}

// tareasLista muestra los timers instalados por el administrador en /etc/systemd/system.
func tareasLista() error {
	timers, _ := filepath.Glob(filepath.Join(unitDir, "*.timer"))
	if len(timers) == 0 {
		fmt.Println("No hay tareas programadas propias.")
		return nil
	}
	fmt.Printf("%-22s %-20s %-9s %-27s %s\n", "NOMBRE", "CUÁNDO", "ESTADO", "PRÓXIMA", "QUÉ HACE")
	for _, t := range timers {
		name := strings.TrimSuffix(filepath.Base(t), ".timer")
		svc := filepath.Join(unitDir, name+".service")
		cuando := iniValue(t, "OnCalendar")
		activa := systemctlOut("is-enabled", name+".timer")
		next := systemctlOut("show", "-P", "NextElapseUSecRealtime", name+".timer")
		que := iniValue(svc, "ExecStart")
		if next == "" {
			next = "-"
		}
		if len(que) > 60 {
			que = que[:57] + "..."
		}
		fmt.Printf("%-22s %-20s %-9s %-27s %s\n", name, cuando, activa, next, que)
	}
	return nil
}

var horaRe = regexp.MustCompile(`^([01]?\d|2[0-3]):([0-5]\d)$`)

func tareasApagar(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("uso: sudo hogar tareas apagar HH:MM [minutos-de-aviso]")
	}
	m := horaRe.FindStringSubmatch(args[0])
	if m == nil {
		return fmt.Errorf("hora inválida %q, usa HH:MM (24 h), p.ej. 10:00", args[0])
	}
	aviso := 2
	if len(args) > 1 {
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 0 || n > 60 {
			return fmt.Errorf("minutos de aviso inválidos: %q", args[1])
		}
		aviso = n
	}
	if err := needRoot(); err != nil {
		return err
	}
	hh, _ := strconv.Atoi(m[1])
	hora := fmt.Sprintf("%02d:%s", hh, m[2])
	name := fmt.Sprintf("hogar-apagar-%02d%s", hh, m[2])

	service := fmt.Sprintf(`[Unit]
Description=hogar: apagar el equipo a las %[1]s

[Service]
Type=oneshot
ExecStart=/usr/sbin/shutdown -h +%[2]d "El computador se apagará en %[2]d minutos"
`, hora, aviso)
	timer := fmt.Sprintf(`[Unit]
Description=hogar: apagar el equipo a las %[1]s

[Timer]
OnCalendar=*-*-* %[1]s:00

[Install]
WantedBy=timers.target
`, hora)

	if err := os.WriteFile(filepath.Join(unitDir, name+".service"), []byte(service), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(unitDir, name+".timer"), []byte(timer), 0o644); err != nil {
		return err
	}
	exec.Command("systemctl", "daemon-reload").Run()
	if out, err := exec.Command("systemctl", "enable", "--now", name+".timer").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl: %v: %s", err, out)
	}
	fmt.Printf("✓ Tarea %s: apagado diario a las %s (aviso %d min)\n", name, hora, aviso)
	return nil
}

func tareasQuitar(name string) error {
	name = strings.TrimSuffix(name, ".timer")
	if name == "" {
		return fmt.Errorf("uso: sudo hogar tareas quitar <nombre>  (ver nombres con: hogar tareas)")
	}
	timer := filepath.Join(unitDir, name+".timer")
	if _, err := os.Stat(timer); err != nil {
		return fmt.Errorf("no existe la tarea %q", name)
	}
	if err := needRoot(); err != nil {
		return err
	}
	if out, err := exec.Command("systemctl", "disable", "--now", name+".timer").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl: %v: %s", err, out)
	}
	// Solo borramos archivos creados por hogar; las demás tareas quedan desactivadas.
	if strings.HasPrefix(name, "hogar-") {
		os.Remove(timer)
		os.Remove(filepath.Join(unitDir, name+".service"))
		exec.Command("systemctl", "daemon-reload").Run()
		fmt.Printf("✓ Tarea %s eliminada\n", name)
	} else {
		fmt.Printf("✓ Tarea %s desactivada (archivos conservados; reactivar: sudo systemctl enable --now %s.timer)\n", name, name)
	}
	return nil
}
