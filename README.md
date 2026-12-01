# Mi TV (control remoto en Kotlin)

App Android mínima para la tablet de mamá (Alcatel 9013A, Android 10 Go):
abre el control remoto de `hogar` a pantalla completa, con el botón
**Encender el PC** (Wake-on-LAN) y se abre sola al encender la tablet.

Datos del PC (IP, MAC, red) al inicio de `MainActivity.kt`.

## Compilar e instalar

```bash
./gradlew assembleRelease
adb install -r app/build/outputs/apk/release/app-release.apk
```

## Abrirse sola al encender (una vez, tras instalar por primera vez)

Android 10 no deja abrir pantallas desde segundo plano salvo con el permiso
"Mostrar sobre otras apps". En Android Go no aparece en Ajustes, así que se da con adb:

```bash
adb shell appops set com.hogar.control_kotlin SYSTEM_ALERT_WINDOW allow
```

Para que **deje** de abrirse sola: cambiar `allow` por `deny`.
