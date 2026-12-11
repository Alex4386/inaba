package me.alex4386.inaba.yoke.notify

import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.LifecycleService
import androidx.lifecycle.lifecycleScope
import com.connectrpc.Code
import com.connectrpc.ConnectException
import inaba.v1.Server
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeout
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.MainActivity
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import kotlin.time.Duration.Companion.seconds

/**
 * Notifications without a push service: keeps WatchNotifications open to the server, and shows what comes.
 * A foreground service, as Android ends a background app's connections; its own notification, in a channel
 * of the least importance, says so.
 */
class WatchService : LifecycleService() {
    private var job: Job? = null

    /** A network came back: try again now, not after the backoff. */
    private val poke = Channel<Unit>(Channel.CONFLATED)
    private val network = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            poke.trySend(Unit)
        }
    }

    override fun onCreate() {
        super.onCreate()
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val n = NotificationCompat.Builder(this, Notifier.CONNECTION)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(getString(R.string.connection_title))
            .setContentIntent(open)
            .setOngoing(true)
            .setSilent(true)
            .setPriority(NotificationCompat.PRIORITY_MIN)
            .build()
        // remoteMessaging is Android 14's; before it the manifest's type, or none, stands.
        if (Build.VERSION.SDK_INT >= 34) {
            ServiceCompat.startForeground(this, ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING)
        } else {
            startForeground(ID, n)
        }
        getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(network)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        super.onStartCommand(intent, flags, startId)
        if (job == null) job = lifecycleScope.launch { run() }
        return START_STICKY
    }

    override fun onDestroy() {
        getSystemService(ConnectivityManager::class.java).unregisterNetworkCallback(network)
        super.onDestroy()
    }

    private suspend fun run() {
        val app = application as YokeApp
        var backoff = 1.seconds
        while (true) {
            val inaba = app.inaba.value
            if (inaba == null || app.store.pushMode != me.alex4386.inaba.yoke.PushMode.DIRECT) break
            try {
                // The server forgets what it follows when it restarts: each new connection asks again.
                var opened = false
                watch(inaba) {
                    if (!opened) LiveUpdates.resume(app)
                    opened = true
                    backoff = 1.seconds
                }
            } catch (e: ConnectException) {
                // A sign-in that has ended will not start again by trying.
                if (e.code == Code.UNAUTHENTICATED) break
            } catch (e: kotlinx.coroutines.TimeoutCancellationException) {
                // Quiet past its beats: the connection is gone without saying so.
            }
            withTimeoutOrNull(backoff) { poke.receive() }
            backoff = minOf(backoff * 2, 60.seconds)
        }
        stopSelf()
    }

    /** Until the stream ends: each notification shown, and connected() at the first, which says it is open. */
    private suspend fun watch(inaba: Inaba, connected: () -> Unit) {
        val stream = inaba.notifications.watchNotifications(emptyMap())
        try {
            stream.sendAndClose(Server.WatchNotificationsRequest.getDefaultInstance())
            val messages = stream.responseChannel()
            while (true) {
                // The server sends an empty one every 30 seconds.
                // The server closing it, as on a restart, ends it: connected again after the backoff, not a crash of the app.
                val r = withTimeout(BEAT_MISSED) { messages.receiveCatching() }
                if (r.isClosed) {
                    r.exceptionOrNull()?.let { throw it }
                    return
                }
                val m = r.getOrThrow()
                connected()
                if (m.hasLive()) {
                    LiveUpdates.update(this, m.hostId, m.threadId, TurnState.of(m.live))
                    continue
                }
                if (m.withdrawCount > 0) {
                    Notifier.withdraw(this, m.withdrawList.map { it.tag to Push.millis(it.before) })
                    continue
                }
                if (m.title.isEmpty() && m.body.isEmpty()) continue
                Notifier.show(this, m.title, m.body, m.tag, m.high, if (m.threadId.isEmpty()) null else m.hostId to m.threadId, Push.millis(m.at))
            }
        } finally {
            stream.receiveClose()
        }
    }

    companion object {
        private const val ID = 1
        private val BEAT_MISSED = 75.seconds

        fun start(context: Context) {
            try {
                ContextCompat.startForegroundService(context, Intent(context, WatchService::class.java))
            } catch (_: IllegalStateException) {
                // Started in the background where Android allows no foreground service (ForegroundServiceStartNotAllowedException):
                // the next time the app opens, or the phone starts, does it.
            }
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, WatchService::class.java))
        }
    }
}
