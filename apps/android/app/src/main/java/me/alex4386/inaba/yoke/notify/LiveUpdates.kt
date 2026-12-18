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
import com.google.protobuf.Timestamp
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.ThreadState
import me.alex4386.inaba.yoke.thread.state
import org.json.JSONObject

/**
 * A followed turn's state, as the server sends it (Notification.live, or sealed over FCM) or the app reads it from the
 * thread: InabaActivity's TurnState. at is when the phase began, in milliseconds, as the host says it (Thread.phase_since);
 * 0 when it does not, and no time shows: never the device's own clock. title is the thread's as it is now, empty
 * from an older server (the shown one stays then); sent the server's stamp for the state, 0 for one the app made itself.
 * planned is what the host will do by itself once the turn is over, RESUME or CONTINUE (activity then being what it sends),
 * and until when, in milliseconds: a countdown in place of the end; empty when nothing is.
 */
data class TurnState(
    val phase: String, val at: Long, val running: Int = 0, val total: Int = 0, val activity: String = "", val title: String = "", val sent: Long = 0,
    val planned: String = "", val until: Long = 0,
) {
    val ended get() = (phase == DONE || phase == FAILED) && planned.isEmpty()

    /**
     * Whether this state, pushed, takes the place of the one shown (its phase and stamp): not one older than it, held up on
     * the way (FCM's normal priority waits out Doze, a high one does not), and nothing brings back a turn that ended but
     * the app's own read of the thread (sync), which asks the server again. Nor an end from before the app followed the turn
     * shown (followed, in milliseconds): the turn before's, retried by the server after the app posted a new turn of its own,
     * whose stamp is 0. at is in whole seconds, so followed is too.
     */
    fun replaces(shownEnded: Boolean, shownSent: Long, followed: Long) =
        !shownEnded && (sent == 0L || sent > shownSent) && !(ended && at < Math.floorDiv(followed, 1000L) * 1000)

    /** How far its background agents are, while some run: finished of all. */
    val agents: Pair<Int, Int>? get() = if (running in 1..total) (total - running) to total else null

    companion object {
        const val WORKING = "working"
        const val WAITING = "waiting"
        const val NEEDS_YOU = "needsYou"
        const val DONE = "done"
        const val FAILED = "failed"
        const val RESUME = "resume"
        const val CONTINUE = "continue"

        /**
         * Its turn's state from the thread as read: its phase and when that began as the host decides them, and what the
         * agent is doing or waits on from its row; null from an older host, which says no phase (yoke's turnState on iOS).
         */
        fun of(thread: Host.Thread): TurnState? = if (thread.phase !in PHASES) null else TurnState(
            thread.phase,
            if (thread.hasPhaseSince()) ms(thread.phaseSince) else 0, thread.backgroundAgents, thread.backgroundAgentsTotal,
            if (thread.hasContinueAt() && !thread.hasResumeAt()) thread.continueText else when (val s = thread.state) {
                is ThreadState.Working -> s.what
                is ThreadState.Waiting -> s.what
                else -> ""
            }.let(::oneLine),
            oneLine(thread.title),
            // As the host's thread.state tells them: a resume first, as a planned send waits on none.
            planned = when {
                thread.hasResumeAt() -> RESUME
                thread.hasContinueAt() -> CONTINUE
                else -> ""
            },
            until = when {
                thread.hasResumeAt() -> ms(thread.resumeAt)
                thread.hasContinueAt() -> ms(thread.continueAt)
                else -> 0
            },
        )

        /** What the agent is doing on one line and short, as the server pushes it: a command can be pages long. */
        fun oneLine(s: String): String {
            val line = s.split(Regex("\\s+")).filter { it.isNotEmpty() }.joinToString(" ")
            return if (line.length > MAX_ACTIVITY) line.take(MAX_ACTIVITY - 1) + "…" else line
        }

        private const val MAX_ACTIVITY = 100

        val PHASES = listOf(WORKING, WAITING, NEEDS_YOU, DONE, FAILED)

        private fun ms(t: Timestamp) = t.seconds * 1000 + t.nanos / 1_000_000

        fun of(live: Server.LiveState) =
            TurnState(live.phase, if (live.hasAt()) live.at.seconds * 1000 else 0, live.agentsRunning, live.agentsTotal, live.activity, live.title)

        /** internal/server's sealed state: at in seconds, sent in milliseconds. */
        fun of(json: JSONObject) = TurnState(
            json.optString("phase"), json.optLong("at") * 1000, json.optInt("agentsRunning"), json.optInt("agentsTotal"), json.optString("activity"),
            json.optString("title"), json.optLong("sent"),
            json.optString("planned").takeIf { it == RESUME || it == CONTINUE }.orEmpty(), json.optLong("until") * 1000,
        )
    }
}

/** What a turn's Live Update shows for its state (TurnActivity.swift's Turn). */
data class LiveLook(
    /** Its words, a string with the agents' finished and total as arguments when it has them. */
    val words: Int,
    val agents: Pair<Int, Int>?,
    /** The status bar chip's text, short: the agents' counts, else the timer. */
    val chip: String?,
    /** The timer from when the phase began, while working or waiting and the host says when; else the chip says -:--. */
    val timer: Boolean,
    /** Stop, while the agent works; waiting, the turn has ended and there is nothing to stop. */
    val stop: Boolean,
    /** A progress bar while it goes on: indeterminate, or the agents' finished of all; none once it needs the person or ends. */
    val progress: Boolean,
    /** What the agent is doing or waits on, shown in place of words while it goes on and no agents' counts are; what is sent, counting down to a send. */
    val text: String? = null,
    /** A countdown to what the host will do by itself (TurnState.planned), in place of the end. */
    val countdown: Boolean = false,
) {
    companion object {
        /** In place of the timer while the host has not said when the phase began. */
        const val NO_TIME = "-:--"

        fun of(s: TurnState): LiveLook {
            if (s.planned.isNotEmpty()) {
                val resume = s.planned == TurnState.RESUME
                return LiveLook(
                    if (resume) R.string.quota_exceeded else R.string.live_continues, null, null, timer = false, stop = false, progress = false,
                    text = s.activity.takeIf { !resume && it.isNotEmpty() }, countdown = true,
                )
            }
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
            val chip = agents?.let { "${it.first}/${it.second}" } ?: NO_TIME.takeIf { going && s.at == 0L }
            return LiveLook(words, agents, chip, going && s.at != 0L, s.phase == TurnState.WORKING, going, text)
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
    private const val SENT = "inaba.sent"
    private const val FOLLOWED = "inaba.followed"
    private const val PLANNED = "inaba.planned"
    private const val UNTIL = "inaba.until"
    private const val TAG = "live:"

    fun channel(context: Context) = NotificationChannelCompat.Builder(CHANNEL, NotificationManagerCompat.IMPORTANCE_DEFAULT)
        .setName(context.getString(R.string.channel_live))
        // Each change of the turn is shown, not heard.
        .setSound(null, null)
        .setVibrationEnabled(false)
        .build()

    /** Whether a shown one is a turn's end, with nothing planned after it to count down to. */
    private fun ended(e: android.os.Bundle) = e.getString(PHASE).let { it == TurnState.DONE || it == TurnState.FAILED } && e.getString(PLANNED).isNullOrEmpty()

    private fun tag(hostId: String, threadId: String) = TAG + Uri.encode(hostId) + "/" + Uri.encode(threadId)

    /** The live notifications shown, as their host and thread with the notification. */
    private fun shown(context: Context) = NotificationManagerCompat.from(context).activeNotifications.mapNotNull { sbn ->
        sbn.tag?.removePrefix(TAG)?.takeIf { sbn.tag.startsWith(TAG) }?.split('/')?.takeIf { it.size == 2 }
            ?.let { Triple(Uri.decode(it[0]), Uri.decode(it[1]), sbn.notification) }
    }

    private fun find(context: Context, hostId: String, threadId: String) = shown(context).find { it.first == hostId && it.second == threadId }?.third

    /** A turn sent from the app: its Live Update, in place of one the thread had. seq is the thread's activitySeq before it. */
    fun start(app: YokeApp, hostId: String, threadId: String, title: String, seq: Long) {
        // When the turn began is the host's to say, which the server tells once it starts: until then no time shows.
        val followed = System.currentTimeMillis()
        if (post(app, hostId, threadId, title, TurnState(TurnState.WORKING, 0), seq, followed)) follow(app, hostId, threadId, followed)
    }

    /**
     * The app leaves the screen with a thread open whose agent is still at it: it goes on as a Live Update, timed from when
     * the host says its phase began. One it has already is left as it is.
     */
    fun carry(app: YokeApp, thread: Host.Thread, hostId: String, title: String) {
        val state = TurnState.of(thread) ?: return
        if (state.ended || find(app, hostId, thread.id) != null) return
        val followed = System.currentTimeMillis()
        if (post(app, hostId, thread.id, title, state, 0, followed)) follow(app, hostId, thread.id, followed)
    }

    /** The server's state for a thread followed; nothing once it is unpinned or gone, or for one older than it shows. */
    fun update(context: Context, hostId: String, threadId: String, state: TurnState) {
        val shown = find(context, hostId, threadId) ?: return
        if (state.phase !in TurnState.PHASES) return
        val e = shown.extras
        if (!state.replaces(ended(e), e.getLong(SENT), e.getLong(FOLLOWED))) return
        post(context, hostId, threadId, state.title.ifEmpty { title(shown) }, state, e.getLong(SEQ), e.getLong(FOLLOWED))
    }

    /**
     * The thread as the app just read it: its Live Update moved to its state, timed as the host says. A read that says it
     * ended before the turn sent from the app began is older than that turn, and left alone; so is a thread from an older
     * host, which says no phase: the server's pushes alone move it.
     */
    fun sync(context: Context, hostId: String, thread: Host.Thread) {
        val shown = find(context, hostId, thread.id) ?: return
        val e = shown.extras
        // The server's stamp stays, so what it pushed before this read is not taken after it.
        val state = TurnState.of(thread)?.copy(sent = e.getLong(SENT)) ?: return
        if (state.ended && thread.activitySeq <= e.getLong(SEQ)) return
        val name = state.title.ifEmpty { title(shown) }
        if (state.phase == e.getString(PHASE) && state.at == e.getLong(AT) && state.running == e.getInt(RUNNING) && state.total == e.getInt(TOTAL) &&
            state.activity == e.getString(ACTIVITY).orEmpty() && name == title(shown) && state.planned == e.getString(PLANNED).orEmpty() &&
            state.until == e.getLong(UNTIL)
        ) return
        // Brought back from its end by a turn after it: the server forgot it as it pushed the end, so it is asked again.
        val back = !state.ended && ended(e)
        val followed = if (back) System.currentTimeMillis() else e.getLong(FOLLOWED)
        if (post(context, hostId, thread.id, name, state, e.getLong(SEQ), followed) && back) follow(context.applicationContext as YokeApp, hostId, thread.id, followed)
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
        for ((h, t, n) in shown(app)) if (!ended(n.extras)) follow(app, h, t, n.extras.getLong(FOLLOWED))
    }

    /**
     * The server restarted, forgetting the turns it followed (its wake over FCM, internal/server WakeApps): each one shown is
     * asked again, and the threads of their hosts read as HostWorkspace reads them, so a turn that ended meanwhile ends here at once.
     */
    fun restarted(app: YokeApp) {
        val inaba = app.inaba.value ?: return
        val hosts = shown(app).filter { !ended(it.third.extras) }.map { it.first }.toSet()
        if (hosts.isEmpty()) return
        resume(app)
        for (h in hosts) app.scope.launch {
            val threads = runCatching { inaba.threads(h).listThreads(Host.ListThreadsRequest.getDefaultInstance()).getOrThrow().threadsList }.getOrNull()
            if (threads != null) sync(app, h, threads)
        }
    }

    /**
     * Has the server tell this device the turn's state: over FCM in relay mode, else over the app's own connection. since is
     * when the app followed the turn shown (milliseconds), so the server tells its end from the one before's.
     */
    private fun follow(app: YokeApp, hostId: String, threadId: String, since: Long) {
        val inaba = app.inaba.value ?: return
        val device = when (app.store.pushMode) {
            PushMode.OFF -> return
            PushMode.DIRECT -> ""
            PushMode.RELAY -> app.store.relayDevice ?: return
        }
        val req = Server.StartLiveActivityRequest.newBuilder().setDeviceId(device).setHostId(hostId).setThreadId(threadId)
            .setSince(Timestamp.newBuilder().setSeconds(Math.floorDiv(since, 1000L)).setNanos((Math.floorMod(since, 1000L) * 1_000_000).toInt()))
            .build()
        app.scope.launch {
            // Tried once more a little later: failing leaves it to what the app reads itself, until it next comes to the front.
            repeat(2) { attempt ->
                if (attempt > 0) delay(5_000)
                if (runCatching { inaba.notifications.startLiveActivity(req).getOrThrow() }.isSuccess) return@launch
            }
        }
    }

    /** Shows the state, followed since followed (milliseconds); false when notifications are off, so there is nothing to follow it in. */
    private fun post(context: Context, hostId: String, threadId: String, title: String, s: TurnState, seq: Long, followed: Long): Boolean {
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
            .addExtras(bundleOf(PHASE to s.phase, AT to s.at, SEQ to seq, RUNNING to s.running, TOTAL to s.total, ACTIVITY to s.activity, SENT to s.sent, FOLLOWED to followed, PLANNED to s.planned, UNTIL to s.until))
        if (s.ended) {
            // Shown a moment, as the Live Activity's end is, then gone: the finished turn's own notification says the rest.
            b.setTimeoutAfter(END_SHOWN).setAutoCancel(true).setStyle(NotificationCompat.BigTextStyle().bigText(words))
        } else if (look.countdown) {
            // Counting down to the resume or the send; the host's next state, at work or called off, takes its place. Kept a
            // while past it, should that state be lost.
            b.setOngoing(true).setRequestPromotedOngoing(true).setStyle(NotificationCompat.BigTextStyle().bigText(words))
                .setUsesChronometer(true).setChronometerCountDown(true).setShowWhen(true).setWhen(s.until)
                .setTimeoutAfter(maxOf(s.until - System.currentTimeMillis(), 0) + 3_600_000L)
            if (s.planned == TurnState.CONTINUE) b.addAction(0, context.getString(R.string.continue_send_now), action(context, SEND_NOW, hostId, threadId))
            b.addAction(0, context.getString(R.string.cancel), action(context, if (s.planned == TurnState.RESUME) CANCEL_RESUME else CANCEL_CONTINUE, hostId, threadId))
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
            // In the timer's place while the host has not said when the phase began.
            if (look.progress && !look.timer) b.setSubText(LiveLook.NO_TIME)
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
    private const val SEND_NOW = "me.alex4386.inaba.yoke.live.SEND_NOW"
    private const val CANCEL_CONTINUE = "me.alex4386.inaba.yoke.live.CANCEL_CONTINUE"
    private const val CANCEL_RESUME = "me.alex4386.inaba.yoke.live.CANCEL_RESUME"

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

    /**
     * Stop, Unpin, and a countdown's Send Now and Cancel, from the notification: through the app's client, the app started for
     * it alone if need be.
     */
    class LiveUpdateReceiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val hostId = intent.getStringExtra("host") ?: return
            val threadId = intent.getStringExtra("thread") ?: return
            val app = context.applicationContext as YokeApp
            if (intent.action == UNPIN) {
                NotificationManagerCompat.from(context).cancel(tag(hostId, threadId), 0)
                return
            }
            val inaba = app.inaba.value ?: return
            val threads = inaba.threads(hostId)
            val pending = goAsync()
            app.scope.launch {
                // Someone else's seat refuses these, and the thread goes on, shown as it is; the host's next state moves the notification.
                runCatching {
                    when (intent.action) {
                        // The host lets one's own devices stop a turn whichever drives.
                        // The turn only, as no question fits a notification: background work goes on, stopped from the thread.
                        STOP -> threads.interrupt(Host.InterruptRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
                        SEND_NOW -> threads.sendContinueNow(Host.SendContinueNowRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
                        CANCEL_CONTINUE -> threads.cancelContinue(Host.CancelContinueRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
                        CANCEL_RESUME -> threads.cancelResume(Host.CancelResumeRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
                    }
                }
                pending.finish()
            }
        }
    }
}
