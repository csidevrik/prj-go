# Prompt: app de escritorio con Go + React (arquitectura de "hogar")

> **Cómo usarlo:** copia todo lo que está debajo de la línea en una sesión nueva
> de Claude Code, en la carpeta del proyecto nuevo. Completa la sección
> **"Mi proyecto"** al final con lo que quieres construir (o con la ruta del
> proyecto en Python que quieres migrar).

---

Quiero construir una aplicación con la misma arquitectura que ya usé con éxito en
otro proyecto ("hogar": un panel de inicio para una PC de casa, con backend en Go
y pantalla en React). Respeta esta arquitectura salvo que el problema exija otra
cosa; si crees que algo no encaja, dímelo antes de cambiarlo.

## Idea central

**Un solo ejecutable.** El backend en Go sirve una API JSON y, además, lleva
*dentro* la interfaz React ya compilada (`go:embed`). Para usarla basta con
ejecutar el binario: no hay que instalar Python, Node ni dependencias, ni correr
comandos como `poetry run ...` en la raíz del proyecto. Node solo se usa en
desarrollo, para compilar la interfaz.

```
 Ventana (Edge/Chrome en modo app, o ventana nativa con Wails)
   └─ React (Vite + TypeScript)  ──HTTP /api/*──►  binario Go
                                                    ├─ lógica de la app (paquetes Go)
                                                    ├─ estado en archivos JSON
                                                    └─ integración con el sistema operativo
```

## Estructura del proyecto

```
miapp/
├── main.go            # punto de entrada: subcomandos (servir, abrir, ...) con un switch
├── config.go          # Config con valores por defecto + carga/guardado JSON
├── servidor.go        # http.ServeMux: archivos embebidos + rutas /api/*
├── <dominio>.go       # un archivo por área (p. ej. alarmas.go, serie.go)
├── <dominio>_test.go  # pruebas con httptest y t.TempDir()
├── go.mod
├── web/               # interfaz React
│   ├── package.json   # vite, react, typescript (versiones exactas)
│   ├── vite.config.ts # en desarrollo, proxy de /api al servidor Go
│   ├── index.html     # <meta name="generator" content="miapp"> (sirve para detectar la instancia)
│   ├── src/
│   │   ├── main.tsx
│   │   ├── api.ts     # tipos TypeScript de la API + funciones fetch
│   │   ├── App.tsx    # pantalla principal; las vistas cambian con useState
│   │   ├── <Vista>.tsx
│   │   └── estilo.css # variables de color (claro/oscuro), sin framework CSS
│   └── dist/          # compilado; SE GUARDA EN GIT para que `go build` funcione sin Node
└── docs/
```

## Backend en Go: reglas

1. **Solo biblioteca estándar** mientras sea posible (`net/http`, `encoding/json`,
   `embed`, `os/exec`). Ruteo con los patrones de Go 1.22+:
   `mux.HandleFunc("GET /api/estado", ...)`, `"POST /api/cosas/{id}/borrar"`,
   `r.PathValue("id")`.
2. **Interfaz embebida:** `//go:embed all:web/dist` + `fs.Sub` +
   `http.FileServerFS`.
3. **Escuchar solo en `127.0.0.1:<puerto fijo>`.** El puerto fijo además evita
   dos instancias: si está ocupado, se comprueba con un GET que es nuestra app
   (buscando la etiqueta `generator`) y se reutiliza.
4. **Subcomandos en `main.go`** con un `switch` simple:
   - `miapp` o `miapp abrir`: asegura que el servidor esté corriendo y abre la ventana;
   - `miapp servir`: solo el servidor (para el servicio o la tarea al inicio);
   - comandos de línea para administrar sin la interfaz (`miapp lista`, ...).
5. **Configuración:** un `struct Config` con etiquetas JSON en español, una
   `defaultConfig()`, y el archivo en `os.UserConfigDir()/miapp/config.json`
   (en Windows es `%AppData%`). Si al archivo le faltan secciones nuevas, se
   vuelve a guardar con los valores por defecto (así se ven y se pueden editar).
6. **Estado en archivos JSON**, uno por tema (por ejemplo `alarmas.json`):
   - se escribe atómico (archivo `.tmp` y luego `os.Rename`);
   - un `sync.Mutex` por archivo;
   - se vuelve a leer en cada petición, para que la CLI y el servidor no se pisen.
7. **API:**
   - `GET /api/estado` devuelve todo lo que necesita la pantalla principal en
     una sola respuesta;
   - las acciones son `POST`, con un middleware `soloPost` que exige método POST
     y un `Origin` local;
   - los errores van como texto en español, porque se muestran tal cual al usuario.
8. **Tareas periódicas:** goroutines con `time.Sleep`/`Ticker` dentro de
   `servir`. Lo que debe ocurrir aunque la app esté cerrada (alarmas, apagados)
   se delega al sistema operativo: en Linux timers de systemd de usuario, en
   Windows el **Programador de tareas** (`schtasks`). La app escribe y borra esas
   tareas al guardar cambios.
9. **Integración con el sistema** mediante `os/exec`, con timeouts
   (`exec.CommandContext`). Las herramientas externas (ffmpeg, etc.) son
   opcionales: si no están, se degrada con un mensaje claro.
10. **Pruebas:** `go test ./...` con `httptest.NewRecorder()` para la API y
    `t.Setenv("HOME", t.TempDir())` (en Windows también `APPDATA`) para aislar
    los archivos. Hay que probar las validaciones y los casos límite, no solo el
    camino feliz.
11. **Validar todo lo que llega** (horas, ids, tamaños con `io.LimitReader`,
    cabeceras de archivo) y nunca construir rutas de archivo con texto del
    usuario sin comprobar que el id existe.

## Frontend en React: reglas

1. **Vite + React + TypeScript**, sin router ni librería de estado: las vistas
   se cambian con `useState<'inicio' | 'ajustes' | ...>`. Se añaden dependencias
   solo si hacen falta de verdad.
2. **`api.ts`:** interfaces TypeScript que reflejan las structs Go (mismos
   nombres JSON), más `leerEstado()` y `accion(ruta, cuerpo?)`.
3. **Refresco:** consultar `/api/estado` cada 20 s, y también al volver a la
   pestaña (`visibilitychange`). Lo urgente (por ejemplo una alarma sonando) se
   consulta cada 2-3 s con un endpoint liviano aparte.
4. **Estilo propio con variables CSS** (`--fondo`, `--tarjeta`, `--texto`,
   `--acento`...), redefinidas en `@media (prefers-color-scheme: dark)`. Aspecto
   inspirado en el sistema (en "hogar" fue libadwaita de GNOME; en Windows puede
   ser Fluent): tarjetas con bordes redondeados, listas tipo "Configuración",
   interruptores.
5. **Accesible y sencillo:** letra grande (`clamp()`), mucho contraste, pocos
   botones por pantalla, textos en español, y diálogo de confirmación para lo
   que no se puede deshacer.
6. Los componentes complejos (grabadora, editor de audio con canvas, etc.) van
   en archivos propios, y su lógica pesada en un `.ts` separado (por ejemplo
   `grabadora.ts`).

## Flujo de trabajo

| Momento | Comando |
|---|---|
| Desarrollo (2 terminales) | `go run . servir` y, en `web/`, `npm run dev` (Vite recarga al guardar; el proxy envía /api a Go) |
| Compilar la interfaz | `cd web && npm run build` (genera `web/dist`) |
| Compilar la app | `go build -o miapp .` |
| Probar | `go test ./...` y `npm run build` (incluye la revisión de tipos `tsc`) |

Agrega un `Makefile` o un `build.ps1` con estos pasos.

## Si la app es para Windows

- Compilar: `GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o miapp.exe .`
  (`-H windowsgui` evita que se abra una consola negra). Se puede compilar desde Linux.
- **Ventana:** dos opciones.
  - **A)** Abrir Microsoft Edge en modo app: `msedge --app=http://127.0.0.1:PUERTO/`.
    Viene en todo Windows y es lo más simple.
  - **B)** Usar **Wails v2** (`wails init -t react-ts`): la misma división Go + React,
    pero con una ventana nativa (WebView2) y un único `.exe`. Conviene si quieres
    que parezca una app "de verdad" (ícono, ventana propia, sin barra del navegador).
- Arranque con Windows: un acceso directo en `shell:startup`, o la clave
  `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`.
- Tareas programadas: `schtasks /Create ...` (es el equivalente de los timers de systemd).
- Rutas: siempre `filepath.Join` y `os.UserConfigDir()`, nunca rutas con `/` fijas.

## Si migramos un proyecto que ya existe en Python (Flet, etc.)

1. Primero lee el proyecto y hazme un mapa: pantallas, lógica, datos y
   dependencias externas.
2. Migra la **lógica** a Go por áreas, con pruebas que comprueben que hace lo
   mismo que la versión en Python.
3. Rehaz la **interfaz** en React, pantalla por pantalla, contra la API nueva.
4. Mantén el programa en Python funcionando hasta que la versión en Go lo
   reemplace por completo.

## Cómo quiero trabajar

- Pasos pequeños: algo que funcione pronto, y luego ampliar.
- Después de cada cambio: `go vet`, `go test` y compilar la interfaz. Dime qué
  probaste y qué no pudiste probar.
- Textos de la interfaz y mensajes de error en **español**.
- Antes de algo irreversible o que toque el sistema (instalar servicios, borrar
  datos, descargar programas), pregúntame.

## Mi proyecto

> _(Completa esto en cada proyecto nuevo.)_
>
> - **Qué hace la app:**
> - **Para quién es** (yo, un familiar, un cliente…):
> - **Sistema operativo:** Windows / Linux / ambos
> - **Ventana:** navegador en modo app o Wails
> - **Proyecto existente que migrar (si hay):** ruta y tecnología (p. ej. Python + Flet + Poetry)
> - **Retos especiales:** (hardware, archivos grandes, sin internet, impresoras, etc.)
