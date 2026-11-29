package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// physicalEthernet devuelve las interfaces cableadas físicas (no wifi, no virtuales).
func physicalEthernet() []string {
	entries, _ := os.ReadDir("/sys/class/net")
	var out []string
	for _, e := range entries {
		base := filepath.Join("/sys/class/net", e.Name())
		if _, err := os.Stat(filepath.Join(base, "device")); err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(base, "wireless")); err == nil {
			continue
		}
		out = append(out, e.Name())
	}
	return out
}

func pickInterface(name string) (string, error) {
	if name != "" {
		if _, err := os.Stat("/sys/class/net/" + name); err != nil {
			return "", fmt.Errorf("la interfaz %q no existe", name)
		}
		return name, nil
	}
	if ifs := physicalEthernet(); len(ifs) > 0 {
		return ifs[0], nil
	}
	return "", fmt.Errorf("no se encontró ninguna interfaz Ethernet física")
}

func macOf(ifc string) string {
	b, _ := os.ReadFile("/sys/class/net/" + ifc + "/address")
	return strings.TrimSpace(string(b))
}

// ethtoolWol devuelve (soportado, actual). Requiere root para tener datos.
func ethtoolWol(ifc string) (string, string) {
	out, _ := exec.Command("ethtool", ifc).CombinedOutput()
	var sup, cur string
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if v, ok := strings.CutPrefix(l, "Supports Wake-on:"); ok {
			sup = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(l, "Wake-on:"); ok {
			cur = strings.TrimSpace(v)
		}
	}
	return sup, cur
}

func hasNM() bool {
	return exec.Command("nmcli", "-t", "general", "status").Run() == nil
}

func nmConnection(ifc string) string {
	out, _ := exec.Command("nmcli", "-g", "GENERAL.CONNECTION", "device", "show", ifc).Output()
	return strings.TrimSpace(string(out))
}

func nmWol(conn string) string {
	out, err := exec.Command("nmcli", "-g", "802-3-ethernet.wake-on-lan", "connection", "show", conn).Output()
	if err != nil {
		return "?"
	}
	return strings.TrimSpace(string(out))
}

// ipsFor devuelve las IPv4 de la interfaz, o del bridge al que pertenezca.
func ipsFor(ifc string) []string {
	name := ifc
	if link, err := os.Readlink("/sys/class/net/" + ifc + "/master"); err == nil {
		name = filepath.Base(link)
	}
	nic, err := net.InterfaceByName(name)
	if err != nil {
		return nil
	}
	addrs, _ := nic.Addrs()
	var out []string
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
			out = append(out, ipn.String()+" ("+name+")")
		}
	}
	return out
}

func wolEstado() error {
	ifs := physicalEthernet()
	if len(ifs) == 0 {
		fmt.Println("No hay interfaces Ethernet físicas.")
		return nil
	}
	nm := hasNM()
	for _, ifc := range ifs {
		fmt.Printf("%s  MAC %s", ifc, macOf(ifc))
		if ips := ipsFor(ifc); len(ips) > 0 {
			fmt.Printf("  IP %s", strings.Join(ips, ", "))
		}
		fmt.Println()
		if sup, cur := ethtoolWol(ifc); sup != "" {
			fmt.Printf("  ethtool: soporta=%s actual=%s\n", sup, cur)
		}
		if nm {
			if c := nmConnection(ifc); c != "" {
				fmt.Printf("  NetworkManager %q: wake-on-lan=%s\n", c, nmWol(c))
			}
		}
	}
	return nil
}

func wolSet(name string, enable bool) error {
	if err := needRoot(); err != nil {
		return err
	}
	ifc, err := pickInterface(name)
	if err != nil {
		return err
	}
	if sup, _ := ethtoolWol(ifc); enable && sup != "" && !strings.Contains(sup, "g") {
		return fmt.Errorf("%s no soporta paquete mágico (soporta %q)", ifc, sup)
	}
	flag, nmVal := "d", "ignore"
	if enable {
		flag, nmVal = "g", "magic"
	}
	if out, err := exec.Command("ethtool", "-s", ifc, "wol", flag).CombinedOutput(); err != nil {
		return fmt.Errorf("ethtool: %v: %s", err, out)
	}
	fmt.Printf("✓ ethtool: %s wol=%s\n", ifc, flag)
	if !hasNM() {
		fmt.Println("⚠️  NetworkManager no está activo: el cambio no sobrevivirá un reinicio.")
		return nil
	}
	conn := nmConnection(ifc)
	if conn == "" {
		return fmt.Errorf("NetworkManager no tiene conexión activa para %s", ifc)
	}
	if out, err := exec.Command("nmcli", "connection", "modify", conn, "802-3-ethernet.wake-on-lan", nmVal).CombinedOutput(); err != nil {
		return fmt.Errorf("nmcli: %v: %s", err, out)
	}
	fmt.Printf("✓ NetworkManager %q: wake-on-lan=%s (persistente)\n", conn, nmVal)
	if enable {
		fmt.Printf("\nPara encenderlo desde otro equipo: hogar wol despertar %s\n", macOf(ifc))
	}
	return nil
}

func wolDespertar(args []string) error {
	mac, bcast, port := "", "255.255.255.255", "9"
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-b", "--broadcast", "-p", "--port":
			if i+1 >= len(args) {
				return fmt.Errorf("falta valor para %s", args[i])
			}
			if strings.HasPrefix(args[i], "-b") || args[i] == "--broadcast" {
				bcast = args[i+1]
			} else {
				port = args[i+1]
			}
			i++
		default:
			mac = args[i]
		}
	}
	hw, err := net.ParseMAC(strings.ReplaceAll(mac, "-", ":"))
	if err != nil || len(hw) != 6 {
		return fmt.Errorf("uso: hogar wol despertar <MAC> [-b broadcast] [-p puerto]")
	}
	pkt := []byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}
	for i := 0; i < 16; i++ {
		pkt = append(pkt, hw...)
	}
	conn, err := net.Dial("udp4", net.JoinHostPort(bcast, port))
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.Write(pkt); err != nil {
		return err
	}
	fmt.Printf("✓ Paquete mágico enviado a %s vía %s:%s\n", hw, bcast, port)
	return nil
}
