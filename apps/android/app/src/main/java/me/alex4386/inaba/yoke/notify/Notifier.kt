package me.alex4386.inaba.yoke.notify

import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Bundle
import androidx.core.app.NotificationChannelCompat
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.MainActivity
import me.alex4386.inaba.yoke.R
import org.json.JSONArray
import org.json.JSONObject

/** Shows the server's notifications, however they came, as the system's. */
object Notifier {
    /** Questions, approvals and failures: what waits on the person. */
    const val ATTENTION = "attention"

    /** Finished turns and what agents say. */
    const val UPDATES = "updates"

    /** The connection's own, which a foreground service must show. */
    const val CONNECTION = "connection"

    fun channels(context: Context) {
        // Before Android 8 there are no channels: each notification's priority stands in.
        NotificationManagerCompat.from(context).createNotificationChannelsCompat(
            listOf(
                NotificationChannelCompat.Builder(ATTENTION, NotificationManagerCompat.IMPORTANCE_HIGH)
                    .setName(context.getString(R.string.channel_attention)).build(),
                NotificationChannelCompat.Builder(UPDATES, NotificationManagerCompat.IMPORTANCE_DEFAULT)
                    .setName(context.getString(R.string.channel_updates)).build(),
                NotificationChannelCompat.Builder(CONNECTION, NotificationManagerCompat.IMPORTANCE_MIN)
                    .setName(context.getString(R.string.channel_connection))
                    .setDescription(context.getString(R.string.channel_connection_description))
                    .setShowBadge(false).build(),
                LiveUpdates.channel(context),
            ),
        )
    }

    /** The address yoke opens a thread by, as the Apple app's. */
    fun threadUri(hostId: String, threadId: String): Uri = Uri.parse("me.alex4386.inaba://hosts/${Uri.encode(hostId)}/threads/${Uri.encode(threadId)}")

    /** The host and thread of a web UI page, such as /ui/hosts/{host}/threads/{thread}. */
    fun threadOf(url: String?): Pair<String, String>? =
        url?.let { Regex("hosts/([^/?#]+)/threads/([^/?#]+)").find(it) }?.let { Uri.decode(it.groupValues[1]) to Uri.decode(it.groupValues[2]) }

    /** Opens the app at the thread, or at its start with none; code tells notifications' apart. */
    fun open(context: Context, thread: Pair<String, String>?, code: Int = thread.hashCode()): PendingIntent {
        val open = Intent(context, MainActivity::class.java).apply {
            data = thread?.let { threadUri(it.first, it.second) }
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        return PendingIntent.getActivity(context, code, open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** The picture of a server event, or null for one without. */
    fun picture(event: String): Int? = when (event) {
        "turn.ended" -> R.drawable.event_turn_ended
        "turn.failed" -> R.drawable.event_turn_failed
        "input.needed" -> R.drawable.event_input_needed
        "agent.notified" -> R.drawable.event_agent_notified
        else -> null
    }

    /** The extra a notification keeps when the server sent it (its Unix milliseconds), for a withdrawal to compare with. */
    private const val AT = "inaba.at"

    /**
     * tag folds repeats: one with the same tag takes the place of the last. at is when the server sent it, its Unix
     * milliseconds, 0 when it did not say.
     */
    fun show(context: Context, title: String, body: String, tag: String, high: Boolean, thread: Pair<String, String>?, at: Long = 0) {
        val nm = NotificationManagerCompat.from(context)
        if (!nm.areNotificationsEnabled()) return
        val b = NotificationCompat.Builder(context, if (high) ATTENTION else UPDATES)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setPriority(if (high) NotificationCompat.PRIORITY_HIGH else NotificationCompat.PRIORITY_DEFAULT)
            .setAutoCancel(true)
            .setContentIntent(open(context, thread, tag.hashCode()))
            .addExtras(Bundle().apply { putLong(AT, at) })
        // What happened, as the tag's end names it (thread/turn.failed), as a picture of the app's own (scripts/notification-icons).
        picture(tag.substringAfter('/', ""))?.let { b.setLargeIcon(BitmapFactory.decodeResource(context.resources, it)) }
        // A thread's notification is answered by writing into it, as Messages' are (Pusher.threadCategory).
        if (thread != null) b.addAction(Reply.action(context, thread.first, thread.second, tag))
        try {
            nm.notify(tag, 0, b.build())
        } catch (_: SecurityException) {
            // Permission taken away since the check.
        }
    }

    /**
     * Removes the notifications shown that the server took back, (tag, before in its Unix milliseconds): their question
     * was answered, or their thread read, elsewhere. libinaba says which.
     */
    fun withdraw(context: Context, withdrawals: List<Pair<String, Long>>) {
        if (withdrawals.isEmpty()) return
        val nm = context.getSystemService(NotificationManager::class.java)
        // As show posts them: by tag, with id 0.
        val shown = nm.activeNotifications.filter { it.id == 0 && it.tag != null }
        val request = JSONObject()
            .put("shown", JSONArray(shown.map { JSONObject().put("tag", it.tag).put("at", it.notification.extras.getLong(AT)) }))
            .put("withdraw", JSONArray(withdrawals.map { JSONObject().put("tag", it.first).put("before", it.second) }))
        val gone = JSONArray(Libinaba.pushWithdrawn(request.toString()))
        for (i in 0 until gone.length()) nm.cancel(shown[gone.getInt(i)].tag, 0)
    }
}
