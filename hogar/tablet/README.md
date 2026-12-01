# Mi TV (control remoto en Kotlin)

App Android mínima para la tablet de mamá (Alcatel 9013A, Android 10 Go):
abre el control remoto de `hogar` a pantalla completa, con el botón
**Encender el PC** (Wake-on-LAN) y es la pantalla de inicio de la tablet (se abre al encender).

Datos del PC (IP, MAC, red) al inicio de `MainActivity.kt`.

## Compilar e instalar

```bash
./gradlew assembleRelease
adb install -r app/build/outputs/apk/release/app-release.apk
```

## Pantalla de inicio (se abre al encender)

Android 10 **Go** no deja que una app se abra sola al encender: bloquea las
pantallas desde segundo plano y quita el permiso "Mostrar sobre otras apps" en
equipos de poca memoria. Lo único que siempre se abre es la **pantalla de
inicio**, así que Mi TV es el inicio de la tablet. El botón **Mis aplicaciones**
abre BaldPhone (llamadas, fotos, etc.); el botón ○ vuelve a Mi TV.

Elegirla como inicio (una vez, tras instalar):

```bash
adb shell cmd package set-home-activity com.hogar.control_kotlin/.MainActivity
```

Volver a BaldPhone como inicio:

```bash
adb shell cmd package set-home-activity com.bald.uriah.baldphone/.activities.HomeScreenActivity
```
