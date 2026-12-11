package me.alex4386.inaba.yoke.notify

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.PowerManager
import android.provider.Settings
import androidx.core.app.NotificationManagerCompat
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.YokeApp

/** Puts the chosen way of notifications in place: the connection's service, or the relay's registration. */
object Push {
    /** What went wrong registering with the relay, for Settings to say. */
    val problem = MutableStateFlow<String?>(null)

    /** Counts each try at registering with the relay as it ends, for Devices to read its list again. */
    val registrations = MutableStateFlow(0)

    /** A server time as its Unix milliseconds, as withdrawals compare them. */
    fun millis(t: com.google.protobuf.Timestamp): Long = t.seconds * 1000 + t.nanos / 1_000_000

    /**
     * Removes the notifications the server took back while no push could say it (a missed one, or the relay's at
     * normal priority held back by Doze): each time the app comes to the front.
     */
    fun catchUp(app: YokeApp) {
        val inaba = app.inaba.value ?: return
        app.scope.launch {
            val list = runCatching { inaba.notifications.listWithdrawals(Server.ListWithdrawalsRequest.getDefaultInstance()).getOrThrow() }.getOrNull() ?: return@launch
            Notifier.withdraw(app, list.withdrawalsList.map { it.tag to millis(it.before) })
        }
    }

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
                registrations.value++
            }
        }
    }

    suspend fun choose(app: YokeApp, mode: PushMode) {
        app.store.pushChosen = true
        if (mode != PushMode.RELAY) Relay.leave(app)
        problem.value = null
        app.store.pushMode = mode
        apply(app)
    }

    /** The way they come when turned on with no way picked: through FCM where this build and the server have it, else over the app's own connection. */
    suspend fun best(inaba: Inaba): PushMode {
        val relay = Relay.available && runCatching { inaba.notifications.getPushConfig(Server.GetPushConfigRequest.getDefaultInstance()).getOrThrow() }
            .getOrNull()?.let { it.relayEnabled && it.relayKey.isNotEmpty() } == true
        return if (relay) PushMode.RELAY else PushMode.DIRECT
    }

    /** Counts each time notifications were turned on with no way picked (allowed, Devices' switch), for the battery prompt of the connection it may have chosen. */
    val turnedOn = MutableStateFlow(0)

    /**
     * Notifications allowed after the app asked for them, as a thread started or a message was sent, are on for this
     * device with nothing more to do (Pusher.ask). Once: a way chosen since, Off among them, stands.
     */
    suspend fun allowed(app: YokeApp) {
        val inaba = app.inaba.value ?: return
        if (!app.store.notificationsAsked || app.store.pushChosen || !NotificationManagerCompat.from(app).areNotificationsEnabled()) return
        // Before the server is asked, so the app coming to the front again meanwhile does not choose twice.
        app.store.pushChosen = true
        choose(app, best(inaba))
        turnedOn.value++
    }

    /** The system's own page for this app's notifications, where one that refused them turns them on. */
    fun notificationSettings(context: Context) {
        val settings = if (Build.VERSION.SDK_INT >= 26) {
            Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName)
        } else {
            Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:${context.packageName}"))
        }
        runCatching { context.startActivity(settings) }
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
