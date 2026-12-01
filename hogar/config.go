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

	// Serie que se ve en orden de capítulos ("hogar serie").
	Serie struct {
		Nombre  string `json:"nombre"`
		CanalID string `json:"canal_id"`
		// Solo capítulos de esta temporada (0 = todas).
		Temporada int `json:"temporada"`
		// Videos cuyo título contenga alguno de estos textos se ignoran.
		Excluir []string `json:"excluir"`
	} `json:"serie"`

	// Otros programas de YouTube para el panel (ver programas.go): La Voz
	// Kids, noticieros... Cada uno es una tarjeta en la pantalla de inicio.
	Programas []Programa `json:"programas"`

	// Pantalla de inicio ("hogar panel").
	Panel struct {
		Nombre       string `json:"nombre"`        // a quién saluda
		TituloMusica string `json:"titulo_musica"` // tarjeta que abre tv.url
		// true = al iniciar sesión se abre el panel; false = directo tv.url.
		AbrirAlIniciar bool `json:"abrir_al_iniciar"`
	} `json:"panel"`

	// Música por artista ("hogar musica"): canciones de sus canales oficiales.
	Musica struct {
		Artistas []Artista `json:"artistas"`
		// Enlace a una lista de reproducción de SU cuenta de YouTube (opcional).
		ListaYouTube string `json:"lista_youtube"`
	} `json:"musica"`

	// Cómo suenan las alarmas ("hogar alarma"). Las alarmas en sí están en
	// alarmas.json y se manejan desde el panel.
	Alarmas struct {
		Voz                string `json:"voz"`       // voz de espeak-ng
		Velocidad          int    `json:"velocidad"` // palabras por minuto
		LecturasPorAviso   int    `json:"lecturas_por_aviso"`
		Repeticiones       int    `json:"repeticiones"` // si no confirma
		MinutosEntreAvisos int    `json:"minutos_entre_avisos"`
		ColorLuz           string `json:"color_luz"`    // luz de alerta, p. ej. "#9141ac"
		LuzSegundos        int    `json:"luz_segundos"` // cuánto pulsa en cada aviso
	} `json:"alarmas"`

	// Control remoto desde la tablet u otro equipo de la casa ("hogar remoto").
	// Escucha en la red local y pide el PIN; apagado por defecto.
	Remoto struct {
		Activo    bool   `json:"activo"`
		Direccion string `json:"direccion"` // p. ej. ":8771" (todas las interfaces)
		PIN       string `json:"pin"`
	} `json:"remoto"`
}

func defaultConfig() *Config {
	c := &Config{}
	c.Parlante.Nombre = "JBL Clip 4"
	c.Parlante.MAC = "F8:5C:7E:4A:C2:54"
	c.Parlante.IntervaloSeg = 20
	c.TV.URL = "https://www.youtube.com/watch?v=LJaSBWHvOd0&list=PLwtmRZw8oM40isWfAIltx-0aH0_phi4QO"
	c.TV.Perfil = "Profile 2"
	c.TV.EsperarParlanteSeg = 30
	c.Serie.Nombre = "MasterChef Ecuador"
	c.Serie.CanalID = "UCrL_oQsZTxxVcwBBrS1fVlw" // @MasterChefEcuador
	c.Serie.Temporada = 5
	c.Serie.Excluir = []string{"celebrity", "mejores momentos"}
	c.Programas = programasPorDefecto()
	c.Panel.Nombre = "" // a quién saluda; se pone en config.json
	c.Panel.TituloMusica = "Mi música"
	c.Panel.AbrirAlIniciar = true
	c.Musica.Artistas = []Artista{
		{Nombre: "José José", CanalID: "UCSPwNgHHyAtHanVaGN2LLWA"},
		{Nombre: "Julio Iglesias", CanalID: "UCRdbdzGS_oGvT1CttIUzPFA"},
	}
	c.Alarmas.Voz = "es-419"
	c.Alarmas.Velocidad = 135
	c.Alarmas.LecturasPorAviso = 2
	c.Alarmas.Repeticiones = 3
	c.Alarmas.MinutosEntreAvisos = 5
	c.Alarmas.ColorLuz = "#9141ac" // púrpura de GNOME
	c.Alarmas.LuzSegundos = 90
	c.Remoto.Direccion = ":8771"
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
	// Configuración de una versión anterior: guardarla con las secciones nuevas
	// para que se vean y se puedan editar.
	if (!bytes.Contains(data, []byte(`"serie"`)) || !bytes.Contains(data, []byte(`"panel"`)) || !bytes.Contains(data, []byte(`"alarmas"`)) || !bytes.Contains(data, []byte(`"musica"`)) || !bytes.Contains(data, []byte(`"remoto"`)) || !bytes.Contains(data, []byte(`"programas"`))) && os.Geteuid() != 0 {
		_ = saveConfig(cfg)
	}
	if cfg.Alarmas.LecturasPorAviso < 1 {
		cfg.Alarmas.LecturasPorAviso = 1
	}
	if cfg.Alarmas.ColorLuz == "" {
		cfg.Alarmas.ColorLuz = "#9141ac"
	}
	if cfg.Alarmas.LuzSegundos <= 0 {
		cfg.Alarmas.LuzSegundos = 90
	}
	if cfg.Alarmas.MinutosEntreAvisos < 1 {
		cfg.Alarmas.MinutosEntreAvisos = 1
	}
	if cfg.Remoto.Direccion == "" {
		cfg.Remoto.Direccion = ":8771"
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
	// 0600: guarda el PIN del control remoto.
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		return err
	}
	return os.Chmod(p, 0o600)
}

func cmdConfig(cfg *Config) error {
	data, err := os.ReadFile(configPath())
	if err != nil {
		return err
	}
	fmt.Printf("Archivo: %s\n\n%s", configPath(), data)
	return nil
}
