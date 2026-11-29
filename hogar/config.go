package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config se guarda en ~/.config/hogar/config.json y se puede editar a mano.
type Config struct {
	Parlante struct {
		Nombre string `json:"nombre"`
		MAC    string `json:"mac"`
		// Cada cuántos segundos revisa si sigue conectado.
		IntervaloSeg int `json:"intervalo_seg"`
		// MAC del adaptador Bluetooth del PC a usar. Vacío = el adaptador donde
		// el parlante está emparejado. Importa si hay más de un adaptador: el
		// "predeterminado" de bluetoothctl puede cambiar en cada arranque.
		Adaptador string `json:"adaptador"`
	} `json:"parlante"`

	TV struct {
		URL    string `json:"url"`
		Perfil string `json:"perfil_chrome"`
		// Segundos que espera al parlante antes de abrir YouTube (0 = no espera).
		EsperarParlanteSeg int  `json:"esperar_parlante_seg"`
		PantallaCompleta   bool `json:"pantalla_completa"`
		// true = Chrome no usa el keyring de GNOME (evita la pregunta, pero puede
		// cerrar la sesión de Google del perfil una vez). Ver "hogar keyring".
		SinKeyring bool `json:"sin_keyring"`
	} `json:"tv"`
}

func defaultConfig() *Config {
	c := &Config{}
	c.Parlante.Nombre = "JBL Clip 4"
	c.Parlante.MAC = "F8:5C:7E:4A:C2:54"
	c.Parlante.IntervaloSeg = 20
	c.TV.URL = "https://www.youtube.com/watch?v=LJaSBWHvOd0&list=PLwtmRZw8oM40isWfAIltx-0aH0_phi4QO"
	c.TV.Perfil = "Profile 2"
	c.TV.EsperarParlanteSeg = 30
	return c
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "hogar", "config.json")
}

// loadConfig lee la configuración; si no existe la crea con los valores por defecto.
// Con sudo no se escribe nada (evita archivos de root en el home del usuario).
func loadConfig() (*Config, error) {
	cfg := defaultConfig()
	p := configPath()
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		if os.Geteuid() != 0 {
			_ = saveConfig(cfg)
		}
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("config inválida en %s: %w", p, err)
	}
	if cfg.Parlante.IntervaloSeg < 5 {
		cfg.Parlante.IntervaloSeg = 5
	}
	return cfg, nil
}

func saveConfig(cfg *Config) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // que la URL se lea bien (& en vez de \u0026)
	enc.SetIndent("", "  ")
	if err := enc.Encode(cfg); err != nil {
		return err
	}
	return os.WriteFile(p, buf.Bytes(), 0o644)
}

func cmdConfig(cfg *Config) error {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return err
	}
	fmt.Printf("Archivo: %s\n\n%s", configPath(), data)
	return nil
}
