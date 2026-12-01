package com.hogar.control_kotlin

import android.app.Activity
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.Button
import android.widget.FrameLayout
import android.widget.LinearLayout
import android.widget.TextView
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.HttpURLConnection
import java.net.InetAddress
import java.net.URL
import kotlin.concurrent.thread

// ---- Datos del PC de la casa (ver `hogar remoto` y `hogar wol estado`) ----
private const val DIRECCION = "http://192.169.100.187:8771/"
private const val MAC_PC = "e8:6a:64:f5:16:13"
private const val BROADCAST_CASA = "192.169.100.255"

// Mi TV es la pantalla de inicio; el botón "Mis aplicaciones" abre el inicio
// de antes (BaldPhone) para llamadas y demás apps.
private const val INICIO_ANTERIOR = "com.bald.uriah.baldphone"

private const val REVISAR_CADA_MS = 10_000L      // con el PC encendido
private const val REVISAR_ENCENDIENDO_MS = 3_000L // mientras arranca
private const val ESPERA_MAXIMA_MS = 3 * 60_000L  // lo que puede tardar en arrancar

class MainActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var apagado: LinearLayout
    private lateinit var titulo: TextView
    private lateinit var mensaje: TextView
    private lateinit var boton: Button

    private val hilo = Handler(Looper.getMainLooper())
    private var encendido: Boolean? = null // null = todavía no sabemos
    private var encendiendoDesde = 0L

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // Sin FLAG_KEEP_SCREEN_ON: como pantalla de inicio está siempre al
        // frente y la tablet nunca se apagaría. La pantalla se apaga sola
        // según Ajustes (5 minutos).

        web = WebView(this).apply {
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true // el PIN se guarda en localStorage
            webViewClient = WebViewClient()   // los enlaces se abren dentro de la app
        }
        apagado = pantallaApagado()

        val contenido = FrameLayout(this).apply {
            addView(web)
            addView(apagado)
        }
        setContentView(LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            addView(contenido, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, 0, 1f))
            addView(barraInferior())
        })
        mostrarApagado(false)
    }

    override fun onResume() {
        super.onResume()
        revisar()
    }

    override fun onPause() {
        super.onPause()
        hilo.removeCallbacksAndMessages(null)
    }

    // ---- ¿El PC responde? ----

    private fun revisar() {
        hilo.removeCallbacksAndMessages(null)
        thread {
            val responde = pcResponde()
            hilo.post { alSaber(responde) }
        }
    }

    private fun alSaber(responde: Boolean) {
        val antes = encendido
        encendido = responde
        if (responde) {
            encendiendoDesde = 0
            if (antes != true) {
                web.loadUrl(DIRECCION)
                mostrarApagado(false)
            }
        } else {
            if (antes != false && encendiendoDesde == 0L) listo("Toca el botón verde para prenderlo.")
            mostrarApagado(true)
            if (encendiendoDesde > 0 && System.currentTimeMillis() - encendiendoDesde > ESPERA_MAXIMA_MS) {
                listo("El computador no respondió.\n¿Está enchufado? Puedes intentarlo otra vez.")
            }
        }
        val espera = if (encendiendoDesde > 0) REVISAR_ENCENDIENDO_MS else REVISAR_CADA_MS
        hilo.postDelayed({ revisar() }, espera)
    }

    private fun pcResponde(): Boolean = try {
        val c = URL(DIRECCION).openConnection() as HttpURLConnection
        c.connectTimeout = 2500
        c.readTimeout = 2500
        c.responseCode // cualquier respuesta significa que el PC está encendido
        c.disconnect()
        true
    } catch (e: Exception) {
        false
    }

    // ---- Wake-on-LAN ----

    private fun encender() {
        boton.isEnabled = false
        boton.text = "Encendiendo…"
        mensaje.text = "Espera un momento.\nEl computador tarda alrededor de un minuto en prender."
        encendiendoDesde = System.currentTimeMillis()
        thread {
            val ok = enviarPaqueteMagico()
            hilo.post {
                if (!ok) listo("No se pudo enviar la orden.\n¿La tablet está conectada al WiFi de la casa?")
                revisar()
            }
        }
    }

    // Paquete mágico: 6 bytes 0xFF y luego la MAC repetida 16 veces, por UDP
    // a la dirección de difusión de la red (puertos 9 y 7).
    private fun enviarPaqueteMagico(): Boolean {
        val mac = MAC_PC.split(":").map { it.toInt(16).toByte() }.toByteArray()
        val datos = ByteArray(6) { 0xFF.toByte() } + ByteArray(16 * 6) { mac[it % 6] }
        var enviado = false
        DatagramSocket().use { s ->
            s.broadcast = true
            for (destino in listOf(BROADCAST_CASA, "255.255.255.255")) {
                for (puerto in listOf(9, 7)) {
                    try {
                        s.send(DatagramPacket(datos, datos.size, InetAddress.getByName(destino), puerto))
                        enviado = true
                    } catch (e: Exception) {
                        // probar con el siguiente destino
                    }
                }
            }
        }
        return enviado
    }

    // ---- Botón "Mis aplicaciones" ----

    private fun barraInferior(): View = Button(this).apply {
        text = "📱  Mis aplicaciones"
        isAllCaps = false
        setTextSize(TypedValue.COMPLEX_UNIT_SP, 20f)
        setTypeface(typeface, Typeface.BOLD)
        setTextColor(Color.parseColor("#241f31"))
        background = GradientDrawable().apply { setColor(Color.parseColor("#deddda")) }
        setPadding(0, dp(14), 0, dp(14))
        setOnClickListener { abrirInicioAnterior() }
        layoutParams = LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT)
    }

    private fun abrirInicioAnterior() {
        val i = packageManager.getLaunchIntentForPackage(INICIO_ANTERIOR)
            ?: Intent(android.provider.Settings.ACTION_HOME_SETTINGS) // sin BaldPhone: elegir otro inicio
        try {
            startActivity(i.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        } catch (e: Exception) {
            // nada que abrir
        }
    }

    // Al tocar ○ (Inicio) estando ya aquí: volver a la primera página del control.
    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        if (intent.hasCategory(Intent.CATEGORY_HOME) && encendido == true && web.url != DIRECCION) web.loadUrl(DIRECCION)
    }

    // ---- Pantalla "el PC está apagado" ----

    private fun mostrarApagado(si: Boolean) {
        apagado.visibility = if (si) View.VISIBLE else View.GONE
    }

    // Botón listo para tocar, con el mensaje indicado.
    private fun listo(texto: String) {
        encendiendoDesde = 0
        mensaje.text = texto
        boton.isEnabled = true
        boton.text = "Encender el PC"
    }

    private fun dp(v: Int) = TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, v.toFloat(), resources.displayMetrics).toInt()

    private fun pantallaApagado(): LinearLayout {
        titulo = TextView(this).apply {
            text = "El computador está apagado"
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 30f)
            setTypeface(typeface, Typeface.BOLD)
            setTextColor(Color.parseColor("#241f31"))
            gravity = Gravity.CENTER
        }
        mensaje = TextView(this).apply {
            text = "Buscando el computador…"
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 22f)
            setTextColor(Color.parseColor("#5e5c64"))
            gravity = Gravity.CENTER
            setPadding(0, dp(16), 0, dp(32))
        }
        boton = Button(this).apply {
            text = "Encender el PC"
            isAllCaps = false
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 28f)
            setTextColor(Color.WHITE)
            setTypeface(typeface, Typeface.BOLD)
            background = GradientDrawable().apply {
                cornerRadius = dp(24).toFloat()
                setColor(Color.parseColor("#2ec27e"))
            }
            setPadding(dp(32), dp(28), dp(32), dp(28))
            setOnClickListener { encender() }
        }
        return LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setBackgroundColor(Color.parseColor("#fafafa"))
            setPadding(dp(32), dp(32), dp(32), dp(32))
            addView(titulo)
            addView(mensaje)
            addView(boton, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
            isClickable = true // que los toques no lleguen a la página de atrás
        }
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        // Pantalla completa: ocultar la barra de navegación.
        if (hasFocus) {
            @Suppress("DEPRECATION")
            window.decorView.systemUiVisibility = (View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY
                or View.SYSTEM_UI_FLAG_HIDE_NAVIGATION or View.SYSTEM_UI_FLAG_FULLSCREEN
                or View.SYSTEM_UI_FLAG_LAYOUT_STABLE or View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
                or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN)
        }
    }

    @Deprecated("API antigua, suficiente para Android 10")
    override fun onBackPressed() {
        // "Atrás" no cierra la app; solo vuelve si la página tiene historial.
        if (web.canGoBack()) web.goBack()
    }
}
