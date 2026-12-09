package me.alex4386.inaba.yoke.notify

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.PowerManager
import android.provider.Settings
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.YokeApp

/** Puts the chosen way of notifications in place: the connection's service, or the relay's registration. */
object Push {
    /** What went wrong registering with the relay, for Settings to say. */
    val problem = kotlinx.coroutines.flow.MutableStateFlow<String?>(null)

    fun apply(app: YokeApp) {
        val signedIn = app.inaba.value != null
        val mode = app.store.pushMode
        if (signedIn && mode == PushMode.DIRECT) WatchService.start(app) else WatchService.stop(app)
        // With nothing to tell them their turn's state, they could not move again.
        if (!signedIn || mode == PushMode.OFF) LiveUpdates.cancelAll(app)
        if (signedIn && mode == PushMode.RELAY && Relay.available) {
            app.scope.launch {
                problem.value = Relay.register(app)
                // The server forgets what it follows when it restarts: each registration asks again.
                if (problem.value == null) LiveUpdates.resume(app)
            }
        }
    }

    suspend fun choose(app: YokeApp, mode: PushMode) {
        if (mode != PushMode.RELAY) Relay.leave(app)
        problem.value = null
        app.store.pushMode = mode
        apply(app)
    }

    /** Signing out: the connection closed, and off the server through the sign-in that ended, as far as it still works. */
    suspend fun leave(app: YokeApp, inaba: Inaba?) {
        WatchService.stop(app)
        Relay.leave(app, inaba)
    }

    /** Whether the system may close the app's connection in the background to save battery. */
    fun batteryRestricted(context: Context): Boolean =
        !context.getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(context.packageName)

    /** The system's own prompt to let the app run in the background. */
    fun batteryRequest(context: Context) = Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:${context.packageName}"))
}
