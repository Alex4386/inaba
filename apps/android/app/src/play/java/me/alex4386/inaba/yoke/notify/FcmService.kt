package me.alex4386.inaba.yoke.notify

import android.util.Base64
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.YokeApp
import org.json.JSONObject

/**
 * What FCM brings: a data message with the sealed notification in "s", or in "w" notifications to remove or the server
 * saying it restarted (internal/pushrelay/fcm.go).
 */
class FcmService : FirebaseMessagingService() {
    override fun onMessageReceived(message: RemoteMessage) {
        message.data["w"]?.let { sealed ->
            val m = runCatching { JSONObject(String(PushKey.open((application as YokeApp).store, Base64.decode(sealed, Base64.URL_SAFE or Base64.NO_PADDING)))) }.getOrNull()
            // The server restarted, and forgot the turns it followed.
            if (m?.optBoolean("restarted") == true) return LiveUpdates.restarted(application as YokeApp)
            val ws = m?.optJSONArray("withdraw") ?: return
            Notifier.withdraw(this, (0 until ws.length()).map { ws.getJSONObject(it).let { w -> w.optString("tag") to w.optLong("before") } })
            return
        }
        val sealed = message.data["s"] ?: return
        // One still on its way for an account signed out of is not shown, should the server not have heard of the sign-out.
        if ((application as YokeApp).inaba.value == null) return
        // internal/push.Message, sealed: title, body, url, tag, high; or with "a", a followed turn's state, with its host and thread.
        val m = runCatching { JSONObject(String(PushKey.open((application as YokeApp).store, Base64.decode(sealed, Base64.URL_SAFE or Base64.NO_PADDING)))) }.getOrNull() ?: return
        if (message.data["a"] != null) {
            LiveUpdates.update(this, m.optString("host"), m.optString("thread"), TurnState.of(m))
            return
        }
        val url = m.optString("url")
        Notifier.show(this, m.optString("title"), m.optString("body"), m.optString("tag", url), m.optBoolean("high"), Notifier.threadOf(url), m.optLong("at"))
    }

    override fun onNewToken(token: String) {
        val app = application as YokeApp
        if (app.store.pushMode == PushMode.RELAY) app.scope.launch { Push.problem.value = Relay.register(app) }
    }
}
