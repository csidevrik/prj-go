package com.hogar.control_kotlin

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent

// Abre el control remoto cuando la tablet termina de encender.
// En Android 10 una app solo puede abrir una pantalla desde segundo plano si
// tiene el permiso "Mostrar sobre otras apps" (se da una vez con adb, ver README).
class AlEncender : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action != Intent.ACTION_BOOT_COMPLETED) return
        context.startActivity(
            Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        )
    }
}
