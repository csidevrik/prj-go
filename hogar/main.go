// hogar: administra el computador de la casa (parlante Bluetooth, YouTube,
// Wake-on-LAN y tareas programadas) desde una sola herramienta.
package main

import (
	"fmt"
	"os"
	"strings"
)

const usage = `hogar - administra el computador de la casa

Uso:
  hogar estado                     Resumen de todo (parlante, WoL, tareas, autoarranque)

  hogar instalar                   Instala hogar y lo deja arrancando solo al iniciar sesión
  hogar desinstalar                Quita el autoarranque de hogar

  hogar parlante estado            ¿Está conectado el parlante?
  hogar parlante conectar          Conecta el parlante ahora
  hogar parlante emparejar         Empareja de nuevo (si el parlante "olvidó" al PC;
                                   ponlo antes en modo emparejamiento)
  hogar parlante vigilar           Mantiene el parlante conectado (lo usa el servicio)

  hogar tv                         Abre YouTube con el canal favorito
  hogar panel                      Abre la pantalla de inicio (MasterChef, música, parlante...)
  hogar panel servir               Servidor del panel (lo usa el servicio hogar-panel)

  hogar serie                      Ve la serie (MasterChef) EN ORDEN: 01, 02, 03...
                                   y sigue donde se quedó
  hogar serie lista                Busca capítulos nuevos y muestra la lista en orden
  hogar serie desde <N>            La próxima vez empieza en el capítulo N

  hogar musica                     Lista las canciones por artista (José José, Julio Iglesias...)
  hogar musica actualizar          Vuelve a buscar las canciones ahora

  hogar alarma                     Lista las alarmas con voz
  hogar alarma agregar HH:MM "mensaje"   Crea una alarma diaria que lee el mensaje
  hogar alarma quitar <id>         Borra una alarma
  hogar alarma probar <id>         La hace sonar ahora
  hogar alarma decir "texto"       Prueba la voz

  hogar keyring                    Explica por qué aparece la pregunta del keyring
  hogar keyring sin-clave          Deja el llavero sin contraseña (no vuelve a preguntar)

  hogar wol estado                 Estado de Wake-on-LAN
  hogar wol activar|desactivar     Activa/desactiva Wake-on-LAN          (sudo)
  hogar wol despertar <MAC> [-b broadcast] [-p puerto]

  hogar tareas                     Lista las tareas programadas (apagados)
  hogar tareas apagar HH:MM [min]  Programa un apagado diario, avisando [min] minutos antes (sudo)
  hogar tareas quitar <nombre>     Quita una tarea programada              (sudo)

  hogar remoto                     Control remoto desde la tablet: estado, dirección y PIN
  hogar remoto activar|desactivar  Lo enciende o lo apaga (escucha en la red de la casa)
  hogar remoto pin                 Cambia el PIN

  hogar config                     Muestra la ruta y el contenido de la configuración
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(1)
	}
	cfg, err := loadConfig()
	if err != nil {
		fatal(err)
	}
	args := os.Args[2:]
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}

	switch os.Args[1] {
	case "estado", "status":
		err = cmdEstado(cfg)
	case "instalar":
		err = cmdInstalar()
	case "desinstalar":
		err = cmdDesinstalar()
	case "parlante", "bt":
		switch sub {
		case "", "estado":
			err = btEstado(cfg)
		case "conectar":
			err = btConectar(cfg, 15)
		case "vigilar":
			err = btVigilar(cfg)
		case "emparejar":
			err = btEmparejar(cfg)
		default:
			err = unknown("parlante " + sub)
		}
	case "tv":
		err = cmdTV(cfg)
	case "musica", "música":
		err = cmdMusica(cfg, args)
	case "alarma", "alarmas":
		err = cmdAlarma(cfg, args)
	case "panel", "inicio":
		err = cmdPanel(cfg, args)
	case "serie", "masterchef":
		err = cmdSerie(cfg, args)
	case "keyring":
		switch sub {
		case "":
			err = cmdKeyring()
		case "sin-clave":
			err = cmdKeyringSinClave()
		default:
			err = unknown("keyring " + sub)
		}
	case "wol":
		switch sub {
		case "", "estado":
			err = wolEstado()
		case "activar":
			err = wolSet(argAt(args, 1), true)
		case "desactivar":
			err = wolSet(argAt(args, 1), false)
		case "despertar", "wake":
			err = wolDespertar(args[1:])
		default:
			err = unknown("wol " + sub)
		}
	case "tareas":
		switch sub {
		case "", "lista":
			err = tareasLista()
		case "apagar":
			err = tareasApagar(args[1:])
		case "quitar":
			err = tareasQuitar(argAt(args, 1))
		default:
			err = unknown("tareas " + sub)
		}
	case "remoto", "control":
		err = cmdRemoto(cfg, args)
	case "config":
		err = cmdConfig(cfg)
	case "help", "ayuda", "-h", "--help":
		fmt.Print(usage)
	default:
		err = unknown(os.Args[1])
	}
	if err != nil {
		fatal(err)
	}
}

func argAt(a []string, i int) string {
	if len(a) > i {
		return a[i]
	}
	return ""
}

func unknown(c string) error {
	return fmt.Errorf("comando desconocido: %s\n\n%s", strings.TrimSpace(c), usage)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Error:", err)
	os.Exit(1)
}

func needRoot() error {
	if os.Geteuid() != 0 {
		return fmt.Errorf("este comando necesita root: sudo %s", strings.Join(os.Args, " "))
	}
	return nil
}

func cmdEstado(cfg *Config) error {
	fmt.Println("── Parlante ──")
	_ = btEstado(cfg)
	fmt.Println("\n── Autoarranque ──")
	autoarranqueEstado()
	fmt.Println("\n── Wake-on-LAN ──")
	_ = wolEstado()
	fmt.Println("\n── Tareas programadas ──")
	return tareasLista()
}
