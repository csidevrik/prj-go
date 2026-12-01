# Tablet como control remoto de "hogar"

Guía para seguir en **el PC de mamá** (el que corre `hogar`). Ve en orden y no
pases a la siguiente parte hasta que la anterior funcione.

```
 [Tablet Alcatel 9013A]  ──WiFi──►  [PC de mamá: hogar]
  Chrome o app Android               panel     127.0.0.1:8770  (solo el PC)
  http://IP-DEL-PC:8771              control   :8771           (red de la casa + PIN)
                                     reproduce MasterChef en la TV/monitor
```

- La **tablet solo muestra botones**; el video se reproduce en el PC.
- El control remoto viene **apagado**. Instalar el binario nuevo no cambia nada
  hasta ejecutar `hogar remoto activar`.

---

## Parte 1 – Respaldo (antes de tocar nada)

`hogar` está instalado en `~/.local/bin/hogar`. Guarda una copia:

```bash
cp ~/.local/bin/hogar ~/.local/bin/hogar.antes-del-control
```

### Si algo sale mal: volver atrás

```bash
cp ~/.local/bin/hogar.antes-del-control ~/.local/bin/hogar
systemctl --user restart hogar-panel
```

Con eso el PC queda exactamente como estaba.

---

## Parte 2 – Instalar la versión con control remoto

```bash
cd ~/dev/github/prj-go          # o donde esté el repo en ese PC
git fetch
git switch tv-launcher
git pull
cd hogar
go test ./...                   # todo debe decir "ok"
go build -o hogar .
./hogar instalar                # copia el binario a ~/.local/bin y reinicia los servicios
```

> La interfaz React ya va compilada en `panel/dist`, así que **no hace falta Node**.

### Comprobar que lo de siempre sigue igual

- [ ] El panel abre normal (ícono de hogar o `hogar panel`).
- [ ] MasterChef se reproduce y sigue en el capítulo donde iba.
- [ ] Las alarmas y la música funcionan.

Si algo de esto falla → **volver atrás** (Parte 1) y avisar.

---

## Parte 3 – Encender el control remoto

```bash
hogar remoto activar
```

Muestra algo así:

```
Control remoto: activo
PIN: 123456
Ábrelo en la tablet:
  http://192.168.1.20:8771/
```

Anota el **PIN** y la **dirección**.

### Abrir el puerto en el firewall (Fedora)

```bash
sudo firewall-cmd --permanent --add-port=8771/tcp && sudo firewall-cmd --reload
```

### Probar desde el mismo PC

```bash
curl -s -o /dev/null -w "%{http_code}\n" http://127.0.0.1:8771/    # debe decir 200
```

Otros comandos útiles:

| Comando | Para qué |
|---|---|
| `hogar remoto` | Ver si está activo, la dirección y el PIN |
| `hogar remoto pin` | Cambiar el PIN (la tablet lo volverá a pedir) |
| `hogar remoto desactivar` | Apagar el control remoto |
| `journalctl --user -u hogar-panel -f` | Ver en vivo lo que llega (líneas `📱 Orden remota`) |

---

## Parte 4 – Probar con la tablet por WiFi (sin cable)

1. Conecta la tablet **al mismo WiFi** que el PC.
2. En la tablet abre **Chrome** y entra a `http://IP-DEL-PC:8771/`.
3. Escribe el PIN.

Lista de pruebas:

- [ ] Sale "Hola, …" y el capítulo donde va.
- [ ] **📺 Ver MasterChef** abre la serie en el PC.
- [ ] ⏯ pausa y continúa.
- [ ] ⏪ retrocede 15 s y ⏩ adelanta 30 s.
- [ ] **Anterior / Siguiente** cambian de capítulo.
- [ ] 🔉 🔊 bajan y suben el volumen del parlante.
- [ ] Tocar un número de capítulo cambia a ese capítulo.
- [ ] Crear una alarma de prueba en el panel (`Probar`): el aviso sale también en la tablet y **✓ Sí, ya lo hice** la apaga.

Si la tablet dice "Sin conexión con el PC": revisa que estén en el mismo WiFi,
la IP (`hogar remoto`) y el firewall (Parte 3).

**Truco:** en Chrome de la tablet, menú ⋮ → *Agregar a la pantalla principal*.
Queda un ícono que abre el control directo. Con esto ya se puede usar todos los
días, **aunque todavía no exista la app Android**.

---

## Parte 5 – Preparar ese PC para hacer la app Android

### 5.1 Android Studio

```bash
flatpak install flathub com.google.AndroidStudio
```

Al abrirlo por primera vez, deja que instale el SDK (queda en `~/Android/Sdk`).

### 5.2 `adb` en el PATH

```bash
echo 'export PATH="$HOME/Android/Sdk/platform-tools:$PATH"' >> ~/.zshrc && source ~/.zshrc
```

(Si ese PC usa bash en vez de zsh, cambia `~/.zshrc` por `~/.bashrc`.)

### 5.3 Permiso USB para la tablet

Es lo mismo que hubo que hacer en mi PC. Sin esto sale *"insufficient permissions"*:

```bash
echo 'SUBSYSTEM=="usb", ATTR{idVendor}=="1bbb", MODE="0660", GROUP="wheel"' | sudo tee /etc/udev/rules.d/51-android.rules
sudo udevadm control --reload-rules && sudo udevadm trigger
```

(`1bbb` = Alcatel/TCL. El usuario debe estar en el grupo `wheel`: compruébalo con `id`.)

### 5.4 Conectar la tablet

1. Conecta el cable USB.
2. `adb kill-server; adb devices`
3. En la tablet acepta **"¿Permitir depuración USB?"**. Es un PC nuevo, así
   que lo vuelve a preguntar; marca "Permitir siempre".
4. Debe salir `0123456789ABCDEF    device`.

### 5.5 (Opcional) Sin cable: adb por WiFi

Android 10 no tiene "depuración inalámbrica" en el menú, pero se activa así,
**con el cable puesto una vez**:

```bash
adb tcpip 5555
adb shell ip -f inet addr show wlan0     # anota la IP de la tablet (inet 192.168.x.x)
adb connect IP-DE-LA-TABLET:5555
```

Ya puedes desconectar el cable. Se pierde si la tablet se reinicia (repetir con cable).

> Esto también permite desarrollar **desde otro cuarto**: la tablet solo
> necesita estar en el mismo WiFi que el PC que corre `hogar`.

---

## Parte 6 – La app Android (siguiente etapa)

Lo que va a hacer la app:

1. Abrir `http://IP-DEL-PC:8771/` a pantalla completa (un **WebView**), sin
   barra de Chrome.
2. Mantener la pantalla encendida mientras se usa.
3. Un botón **"Encender el PC"** que manda el paquete Wake-on-LAN. Esto solo lo
   puede hacer una app: con el PC apagado no hay servidor que responda.
4. (Luego) Abrirse sola al encender la tablet.

### Crear el proyecto en Android Studio

- **New Project → Empty Views Activity**
- Name: `Hogar Control`
- Package name: `com.hogar.control`
- Language: **Kotlin**
- Minimum SDK: **API 29 (Android 10)** ← importante: la tablet es Android 10

Con el proyecto creado y la tablet conectada (`adb devices`), pídele a Claude
Code en ese PC que siga desde aquí. Contexto para pegarle:

> Estoy en el PC de mamá. `hogar` ya tiene el control remoto en :8771 (ver
> `hogar/docs/TABLET.md` y `hogar/control.go`). Quiero la app Android de la
> Parte 6, paso a paso y explicándome cada cosa antes de hacerla. La tablet es
> una Alcatel 9013A, Android 10 Go, 1 GB de RAM, 600×1024.

Para Wake-on-LAN la app necesita la **MAC** del PC:

```bash
hogar wol estado
```

---

## Datos de la tablet

| | |
|---|---|
| Modelo | Alcatel / TCL 9013A |
| Android | 10 Go Edition (API 29) |
| RAM | ~900 MB |
| Procesador | MediaTek MT8765, 32 bits (`armeabi-v7a`) |
| Pantalla | 600×1024 (vertical) |
| Launcher | BaldPhone (para adultos mayores) |

La lista de apps desactivadas y el script para restaurarlas (`restaurar.sh`)
están en `~/tablet-mama/` **del PC de desarrollo** (el del otro cuarto), no en el de mamá.
