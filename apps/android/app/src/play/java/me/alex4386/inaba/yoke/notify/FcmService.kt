package me.alex4386.inaba.yoke.notify

import android.os.Build
import android.util.Base64
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.YokeApp
import org.json.JSONObject

/** What FCM brings: a data message with the sealed notification in "s" (internal/pushrelay/fcm.go). */
class FcmService : FirebaseMessagingService() {
    override fun onMessageReceived(message: RemoteMessage) {
        val sealed = message.data["s"] ?: return
        if (Build.VERSION.SDK_INT < 31) return
        // internal/push.Message, sealed: title, body, url, tag, high.
        val m = runCatching { JSONObject(String(PushKey.open(Base64.decode(sealed, Base64.URL_SAFE or Base64.NO_PADDING)))) }.getOrNull() ?: return
        val url = m.optString("url")
        Notifier.show(this, m.optString("title"), m.optString("body"), m.optString("tag", url), m.optBoolean("high"), Notifier.threadOf(url))
    }

    override fun onNewToken(token: String) {
        val app = application as YokeApp
        if (app.store.pushMode == PushMode.RELAY) app.scope.launch { Push.problem.value = Relay.register(app) }
    }
}
