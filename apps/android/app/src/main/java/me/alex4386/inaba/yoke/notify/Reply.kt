package me.alex4386.inaba.yoke.notify

import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Build
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import androidx.core.app.RemoteInput
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import java.util.UUID
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Seat

/** A reply written into a thread's notification (Pusher.reply in Inaba Yoke's Push.swift). */
object Reply {
    private const val TEXT = "text"

    /** The notification's Reply, with its field; tag is the notification it is on. */
    fun action(context: Context, hostId: String, threadId: String, tag: String): NotificationCompat.Action {
        val send = Intent(context, ReplyReceiver::class.java).putExtra("host", hostId).putExtra("thread", threadId).putExtra("tag", tag)
        // Mutable, as the system writes what was typed into it.
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or if (Build.VERSION.SDK_INT >= 31) PendingIntent.FLAG_MUTABLE else 0
        return NotificationCompat.Action.Builder(0, context.getString(R.string.reply), PendingIntent.getBroadcast(context, "reply:$tag".hashCode(), send, flags))
            .addRemoteInput(RemoteInput.Builder(TEXT).setLabel(context.getString(R.string.reply)).build())
            .setSemanticAction(NotificationCompat.Action.SEMANTIC_ACTION_REPLY)
            .setShowsUserInterface(false)
            .setAllowGeneratedReplies(false)
            .build()
    }

    /**
     * Sends the reply; why it was not sent, or null. The seat is taken when no one holds it or this account holds it in
     * another tab or app; another user's is left alone.
     */
    suspend fun send(app: YokeApp, inaba: Inaba, hostId: String, threadId: String, text: String): String? = try {
        val client = app.store.replyClient
        val me = inaba.auth.whoAmI(Server.WhoAmIRequest.getDefaultInstance()).getOrThrow()
        val req = Server.HeartbeatRequest.newBuilder().setClientId(client).setHostId(hostId).setThreadId(threadId)
        var seat = Seat.of(inaba.presence.heartbeat(req.build()).getOrThrow(), client, threadId, me.id)
        if (!seat.byAnotherUser && !seat.mine) {
            seat = Seat.of(inaba.presence.heartbeat(req.setTake(true).setFrom(seat.driver).build()).getOrThrow(), client, threadId, me.id)
        }
        when {
            seat.byAnotherUser -> app.getString(R.string.watching_other_user)
            !seat.mine -> app.getString(R.string.take_failed)
            else -> {
                inaba.threads(hostId).startTurn(Host.StartTurnRequest.newBuilder().setThreadId(threadId).setText(text).build()).getOrThrow()
                null
            }
        }
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        Problem.describe(e)
    }

    /** Takes what was written into the notification, the app started for it alone if need be. */
    class ReplyReceiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val hostId = intent.getStringExtra("host") ?: return
            val threadId = intent.getStringExtra("thread") ?: return
            val tag = intent.getStringExtra("tag") ?: return
            val text = RemoteInput.getResultsFromIntent(intent)?.getCharSequence(TEXT)?.toString()?.trim().orEmpty()
            val app = context.applicationContext as YokeApp
            val nm = NotificationManagerCompat.from(context)
            val inaba = app.inaba.value
            // Signed out since, or nothing written: there is nothing to send, and the notification's wait ends with it.
            if (inaba == null || text.isEmpty()) return nm.cancel(tag, 0)
            val pending = goAsync()
            app.scope.launch {
                // A receiver is given some ten seconds: a server that takes longer is said as one not reached.
                val why = withTimeoutOrNull(8_000) { send(app, inaba, hostId, threadId, text) ?: "" } ?: context.getString(R.string.problem_unreachable)
                // Answered, the notification goes, as the system leaves it waiting on the reply until told.
                nm.cancel(tag, 0)
                // Said in a notification of its own, which opens the thread when tapped (Pusher.notSent).
                if (why.isNotEmpty()) Notifier.show(context, context.getString(R.string.reply_not_sent), why, "reply:${UUID.randomUUID()}", high = true, thread = hostId to threadId)
                pending.finish()
            }
        }
    }
}
