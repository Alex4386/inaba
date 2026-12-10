package me.alex4386.inaba.yoke.notify

import android.app.PendingIntent
import android.content.ActivityNotFoundException
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.app.NotificationChannelCompat
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.os.bundleOf
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.ThreadState
import me.alex4386.inaba.yoke.thread.state
import org.json.JSONObject

/**
 * A followed turn's state, as the server sends it (Notification.live, or sealed over FCM) or the app reads it from the
 * thread: InabaActivity's TurnState. at is when the phase began, in milliseconds.
 */
data class TurnState(val phase: String, val at: Long, val running: Int = 0, val total: Int = 0, val activity: String = "") {
    val ended get() = phase == DONE || phase == FAILED

    /** How far its background agents are, while some run: finished of all. */
    val agents: Pair<Int, Int>? get() = if (running in 1..total) (total - running) to total else null

    companion object {
        const val WORKING = "working"
        const val WAITING = "waiting"
        const val NEEDS_YOU = "needsYou"
        const val DONE = "done"
        const val FAILED = "failed"

        /** Its turn's state from the thread as read, the phase begun at at: as yoke's turnPhase on iOS. */
        fun of(thread: Host.Thread, at: Long) = TurnState(
            when (thread.state) {
                ThreadState.Asks -> NEEDS_YOU
                is ThreadState.Working -> WORKING
                is ThreadState.Waiting, is ThreadState.Background -> WAITING
                ThreadState.Failed -> FAILED
                else -> DONE
            },
            at, thread.backgroundAgents, thread.backgroundAgentsTotal,
            when (val s = thread.state) {
                is ThreadState.Working -> s.what
                is ThreadState.Waiting -> s.what
                else -> ""
            }.let(::oneLine),
        )

        /** What the agent is doing on one line and short, as the server pushes it: a command can be pages long. */
        fun oneLine(s: String): String {
            val line = s.split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" ")
            return if (line.length > MAX_ACTIVITY) line.take(MAX_ACTIVITY - 1) + "…" else line
        }

        private const val MAX_ACTIVITY = 100

        fun of(live: Server.LiveState) = TurnState(live.phase, live.at.seconds * 1000, live.agentsRunning, live.agentsTotal, live.activity)

        /** internal/server's sealed state: at in seconds. */
        fun of(json: JSONObject) = TurnState(json.optString("phase"), json.optLong("at") * 1000, json.optInt("agentsRunning"), json.optInt("agentsTotal"), json.optString("activity"))
    }
}

/** What a turn's Live Update shows for its state (TurnActivity.swift's Turn). */
data class LiveLook(
    /** Its words, a string with the agents' finished and total as arguments when it has them. */
    val words: Int,
    val agents: Pair<Int, Int>?,
    /** The status bar chip's text, short: the agents' counts, else the timer. */
    val chip: String?,
    /** The timer from when the phase began, while working or waiting. */
    val timer: Boolean,
    /** Stop, while the agent works; waiting, the turn has ended and there is nothing to stop. */
    val stop: Boolean,
    /** A progress bar while it goes on: indeterminate, or the agents' finished of all; none once it needs the person or ends. */
    val progress: Boolean,
    /** What the agent is doing or waits on, shown in place of words while it goes on and no agents' counts are. */
    val text: String? = null,
) {
    companion object {
        fun of(s: TurnState): LiveLook {
            val going = s.phase == TurnState.WORKING || s.phase == TurnState.WAITING
            val agents = s.agents?.takeIf { going }
            val words = when {
                agents != null -> R.string.live_agents
                s.phase == TurnState.NEEDS_YOU -> R.string.needs_you
                s.phase == TurnState.WAITING -> R.string.live_waiting
                s.phase == TurnState.DONE -> R.string.state_done
                s.phase == TurnState.FAILED -> R.string.state_failed
                else -> R.string.working
            }
            val text = s.activity.takeIf { going && agents == null && it.isNotEmpty() }
            return LiveLook(words, agents, agents?.let { "${it.first}/${it.second}" }, going, s.phase == TurnState.WORKING, going, text)
        }
    }
}

/**
 * Android 16's Live Updates, as yoke's Live Activities on iOS: one ongoing notification a thread whose turn the person
 * follows, asking to be promoted to the status bar's chip and the lock screen (and One UI's Now Bar). The server tells it
 * the turn's state (StartLiveActivity) over the app's connection or FCM, by Store.pushMode; with notifications off there is
 * nothing to follow by. Unpinned, it is gone here, and what the server still tells of it is let go.
 */
object LiveUpdates {
    const val CHANNEL = "live"

    /** How long a finished turn's Done or Failed stays before it goes. */
    private const val END_SHOWN = 10_000L

    private const val PHASE = "inaba.phase"
    private const val AT = "inaba.at"
    private const val SEQ = "inaba.seq"
    private const val RUNNING = "inaba.running"
    private const val TOTAL = "inaba.total"
    private const val ACTIVITY = "inaba.activity"
    private const val TAG = "live:"

    fun channel(context: Context) = NotificationChannelCompat.Builder(CHANNEL, NotificationManagerCompat.IMPORTANCE_DEFAULT)
        .setName(context.getString(R.string.channel_live))
        // Each change of the turn is shown, not heard.
        .setSound(null, null)
        .setVibrationEnabled(false)
        .build()

    private fun tag(hostId: String, threadId: String) = TAG + Uri.encode(hostId) + "/" + Uri.encode(threadId)

    /** The live notifications shown, as their host and thread with the notification. */
    private fun shown(context: Context) = NotificationManagerCompat.from(context).activeNotifications.mapNotNull { sbn ->
        sbn.tag?.removePrefix(TAG)?.takeIf { sbn.tag.startsWith(TAG) }?.split('/')?.takeIf { it.size == 2 }
            ?.let { Triple(Uri.decode(it[0]), Uri.decode(it[1]), sbn.notification) }
    }

    private fun find(context: Context, hostId: String, threadId: String) = shown(context).find { it.first == hostId && it.second == threadId }?.third

    /** A turn sent from the app: its Live Update, in place of one the thread had. seq is the thread's activitySeq before it. */
    fun start(app: YokeApp, hostId: String, threadId: String, title: String, seq: Long) {
        if (post(app, hostId, threadId, title, TurnState(TurnState.WORKING, System.currentTimeMillis()), seq)) follow(app, hostId, threadId)
    }

    /**
     * The app leaves the screen with a thread open whose agent is still at it: it goes on as a Live Update, timed from when
     * its turn began (since, in milliseconds). One it has already is left as it is.
     */
    fun carry(app: YokeApp, thread: Host.Thread, hostId: String, title: String, since: Long?) {
        val state = TurnState.of(thread, since ?: System.currentTimeMillis())
        if (state.ended || find(app, hostId, thread.id) != null) return
        if (post(app, hostId, thread.id, title, state, 0)) follow(app, hostId, thread.id)
    }

    /** The server's state for a thread followed; nothing once it is unpinned or gone. */
    fun update(context: Context, hostId: String, threadId: String, state: TurnState) {
        val shown = find(context, hostId, threadId) ?: return
        if (state.phase !in listOf(TurnState.WORKING, TurnState.WAITING, TurnState.NEEDS_YOU, TurnState.DONE, TurnState.FAILED)) return
        post(context, hostId, threadId, title(shown), state, shown.extras.getLong(SEQ))
    }

    /**
     * The thread as the app just read it: its Live Update moved to its state, the timer left where it is in the same phase.
     * A read that says it ended before the turn sent from the app began is older than that turn, and left alone.
     */
    fun sync(context: Context, hostId: String, thread: Host.Thread) {
        val shown = find(context, hostId, thread.id) ?: return
        val e = shown.extras
        var state = TurnState.of(thread, System.currentTimeMillis())
        if (state.ended && thread.activitySeq <= e.getLong(SEQ)) return
        if (state.phase == e.getString(PHASE)) {
            state = state.copy(at = e.getLong(AT))
            if (state.running == e.getInt(RUNNING) && state.total == e.getInt(TOTAL) && state.activity == e.getString(ACTIVITY).orEmpty()) return
        }
        // Brought back from its end by a turn after it: the server forgot it as it pushed the end, so it is asked again.
        val back = !state.ended && e.getString(PHASE).let { it == TurnState.DONE || it == TurnState.FAILED }
        if (post(context, hostId, thread.id, title(shown), state, e.getLong(SEQ)) && back) follow(context.applicationContext as YokeApp, hostId, thread.id)
    }

    /** A host's threads as its list just read them: each one that has a Live Update, moved as sync moves it (LiveActivities.update). */
    fun sync(context: Context, hostId: String, threads: List<Host.Thread>) {
        // Asked once for the lot: the list is read every few seconds.
        val live = shown(context).filter { it.first == hostId }.map { it.second }.toSet()
        for (t in threads) if (t.id in live) sync(context, hostId, t)
    }

    private fun title(n: android.app.Notification) = n.extras.getCharSequence(NotificationCompat.EXTRA_TITLE)?.toString().orEmpty()

    /** Every one taken off: signed out, nothing the server sends could be opened. */
    fun cancelAll(context: Context) {
        val nm = NotificationManagerCompat.from(context)
        for ((h, t) in shown(context)) nm.cancel(tag(h, t), 0)
    }

    /** Asks the server again for each one shown, as it keeps them in memory alone: once its connection or registration is made. */
    fun resume(app: YokeApp) {
        for ((h, t, n) in shown(app)) if (n.extras.getString(PHASE).let { it != TurnState.DONE && it != TurnState.FAILED }) follow(app, h, t)
    }

    /** Has the server tell this device the turn's state: over FCM in relay mode, else over the app's own connection. */
    private fun follow(app: YokeApp, hostId: String, threadId: String) {
        val inaba = app.inaba.value ?: return
        val device = when (app.store.pushMode) {
            PushMode.OFF -> return
            PushMode.DIRECT -> ""
            PushMode.RELAY -> app.store.relayDevice ?: return
        }
        app.scope.launch {
            runCatching {
                inaba.notifications.startLiveActivity(
                    Server.StartLiveActivityRequest.newBuilder().setDeviceId(device).setHostId(hostId).setThreadId(threadId).build(),
                ).getOrThrow()
            }
        }
    }

    /** Shows the state; false when notifications are off, so there is nothing to follow it in. */
    private fun post(context: Context, hostId: String, threadId: String, title: String, s: TurnState, seq: Long): Boolean {
        val nm = NotificationManagerCompat.from(context)
        if (!nm.areNotificationsEnabled() || (context.applicationContext as YokeApp).store.pushMode == PushMode.OFF) return false
        val look = LiveLook.of(s)
        val words = look.text ?: look.agents?.let { context.getString(look.words, it.first, it.second) } ?: context.getString(look.words)
        val b = NotificationCompat.Builder(context, CHANNEL)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(title)
            .setContentText(words)
            .setCategory(NotificationCompat.CATEGORY_PROGRESS)
            .setContentIntent(Notifier.open(context, hostId to threadId))
            .setOnlyAlertOnce(true)
            .addExtras(bundleOf(PHASE to s.phase, AT to s.at, SEQ to seq, RUNNING to s.running, TOTAL to s.total, ACTIVITY to s.activity))
        if (s.ended) {
            // Shown a moment, as the Live Activity's end is, then gone: the finished turn's own notification says the rest.
            b.setTimeoutAfter(END_SHOWN).setAutoCancel(true).setStyle(NotificationCompat.BigTextStyle().bigText(words))
        } else {
            // ProgressStyle while it goes on, as the turn has a start and an end; BigTextStyle while it needs the person,
            // where a bar would say it moves. Both may be promoted.
            val agents = look.agents
            val style = when {
                !look.progress -> NotificationCompat.BigTextStyle().bigText(words)
                agents != null -> NotificationCompat.ProgressStyle()
                    .setProgressSegments(listOf(NotificationCompat.ProgressStyle.Segment(agents.second))).setProgress(agents.first)
                else -> NotificationCompat.ProgressStyle().setProgressIndeterminate(true)
            }
            // Gone after 8 hours unheard of, as iOS ends a Live Activity: the server's end can be lost (an older server or
            // relay, no connection when the turn ended, a restart).
            b.setOngoing(true).setRequestPromotedOngoing(true).setShortCriticalText(look.chip).setTimeoutAfter(8 * 3_600_000L)
                .setUsesChronometer(look.timer).setShowWhen(look.timer).setWhen(s.at).setStyle(style)
            if (look.stop) b.addAction(0, context.getString(R.string.stop), action(context, STOP, hostId, threadId))
            b.addAction(0, context.getString(R.string.unpin), action(context, UNPIN, hostId, threadId))
        }
        return try {
            nm.notify(tag(hostId, threadId), 0, b.build())
            true
        } catch (_: SecurityException) {
            // Permission taken away since the check.
            false
        }
    }

    private const val STOP = "me.alex4386.inaba.yoke.live.STOP"
    private const val UNPIN = "me.alex4386.inaba.yoke.live.UNPIN"

    private fun action(context: Context, action: String, hostId: String, threadId: String): PendingIntent {
        val i = Intent(context, LiveUpdateReceiver::class.java).setAction(action).putExtra("host", hostId).putExtra("thread", threadId)
        return PendingIntent.getBroadcast(context, (action + tag(hostId, threadId)).hashCode(), i, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** The system keeps Live Updates off for an app until the person allows them, Android 16 on. */
    fun promotionOff(context: Context) = Build.VERSION.SDK_INT >= 36 && !NotificationManagerCompat.from(context).canPostPromotedNotifications()

    /** The system's own setting for this app's Live Updates, or its notification settings where an OEM has none. */
    fun promotionSettings(context: Context) {
        if (Build.VERSION.SDK_INT < 36) return
        try {
            context.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_PROMOTION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName))
        } catch (_: ActivityNotFoundException) {
            context.startActivity(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, context.packageName))
        }
    }

    /** Stop and Unpin, from the notification: Stop through the app's client, the app started for it alone if need be. */
    class LiveUpdateReceiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val hostId = intent.getStringExtra("host") ?: return
            val threadId = intent.getStringExtra("thread") ?: return
            val app = context.applicationContext as YokeApp
            when (intent.action) {
                UNPIN -> NotificationManagerCompat.from(context).cancel(tag(hostId, threadId), 0)
                STOP -> {
                    val inaba = app.inaba.value ?: return
                    val pending = goAsync()
                    app.scope.launch {
                        // The host lets one's own devices stop a turn whichever drives; someone else's seat refuses it, and
                        // the turn goes on, shown as it is.
                        // The turn only, as no question fits a notification: background work goes on, stopped from the thread.
                        runCatching { inaba.threads(hostId).interrupt(Host.InterruptRequest.newBuilder().setThreadId(threadId).build()).getOrThrow() }
                        pending.finish()
                    }
                }
            }
        }
    }
}
