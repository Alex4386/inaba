package me.alex4386.inaba.yoke.notify

import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import me.alex4386.inaba.yoke.MainActivity
import me.alex4386.inaba.yoke.R

/** Shows the server's notifications, however they came, as the system's. */
object Notifier {
    /** Questions, approvals and failures: what waits on the person. */
    const val ATTENTION = "attention"

    /** Finished turns and what agents say. */
    const val UPDATES = "updates"

    /** The connection's own, which a foreground service must show. */
    const val CONNECTION = "connection"

    fun channels(context: Context) {
        val nm = context.getSystemService(NotificationManager::class.java)
        nm.createNotificationChannels(
            listOf(
                NotificationChannel(ATTENTION, context.getString(R.string.channel_attention), NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel(UPDATES, context.getString(R.string.channel_updates), NotificationManager.IMPORTANCE_DEFAULT),
                NotificationChannel(CONNECTION, context.getString(R.string.channel_connection), NotificationManager.IMPORTANCE_MIN).apply {
                    description = context.getString(R.string.channel_connection_description)
                    setShowBadge(false)
                },
            ),
        )
    }

    /** The address yoke opens a thread by, as the Apple app's. */
    fun threadUri(hostId: String, threadId: String): Uri = Uri.parse("me.alex4386.inaba://hosts/${Uri.encode(hostId)}/threads/${Uri.encode(threadId)}")

    /** The host and thread of a web UI page, such as /ui/hosts/{host}/threads/{thread}. */
    fun threadOf(url: String?): Pair<String, String>? =
        url?.let { Regex("hosts/([^/?#]+)/threads/([^/?#]+)").find(it) }?.let { Uri.decode(it.groupValues[1]) to Uri.decode(it.groupValues[2]) }

    /** tag folds repeats: one with the same tag takes the place of the last. */
    fun show(context: Context, title: String, body: String, tag: String, high: Boolean, thread: Pair<String, String>?) {
        val nm = NotificationManagerCompat.from(context)
        if (!nm.areNotificationsEnabled()) return
        val open = Intent(context, MainActivity::class.java).apply {
            data = thread?.let { threadUri(it.first, it.second) }
            flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val n = NotificationCompat.Builder(context, if (high) ATTENTION else UPDATES)
            .setSmallIcon(R.drawable.ic_notification)
            .setContentTitle(title)
            .setContentText(body)
            .setStyle(NotificationCompat.BigTextStyle().bigText(body))
            .setCategory(NotificationCompat.CATEGORY_MESSAGE)
            .setAutoCancel(true)
            .setContentIntent(PendingIntent.getActivity(context, tag.hashCode(), open, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT))
            .build()
        try {
            nm.notify(tag, 0, n)
        } catch (_: SecurityException) {
            // Permission taken away since the check.
        }
    }
}
