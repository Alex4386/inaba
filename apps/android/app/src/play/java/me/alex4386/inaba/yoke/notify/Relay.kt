package me.alex4386.inaba.yoke.notify

import android.util.Base64
import com.connectrpc.getOrThrow
import com.google.firebase.FirebaseApp
import com.google.firebase.FirebaseOptions
import com.google.firebase.messaging.FirebaseMessaging
import inaba.v1.Server
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.BuildConfig
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.YokeApp
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject

/**
 * Notifications through FCM: the device's FCM token goes to this build's push relay (internal/pushrelay), which
 * turns it into a handle bound to the server's key, and the server gets the handle and the device's public key.
 * What arrives is sealed to that key (PushKey). Each launch does it again, as handles expire.
 */
object Relay {
    /** Built with a Firebase project (gradle properties yoke.firebase.*): without one there is no FCM. */
    val available = BuildConfig.FIREBASE_APP.isNotEmpty()

    private fun firebase(app: YokeApp) {
        if (FirebaseApp.getApps(app).isNotEmpty()) return
        FirebaseApp.initializeApp(
            app,
            FirebaseOptions.Builder()
                .setProjectId(BuildConfig.FIREBASE_PROJECT)
                .setApplicationId(BuildConfig.FIREBASE_APP)
                .setApiKey(BuildConfig.FIREBASE_API_KEY)
                .setGcmSenderId(BuildConfig.FIREBASE_SENDER)
                .build(),
        )
    }

    /** Registers this device; what went wrong, or null. */
    suspend fun register(app: YokeApp): String? {
        val inaba = app.inaba.value ?: return null
        return try {
            firebase(app)
            val token = suspendCancellableCoroutine { c ->
                FirebaseMessaging.getInstance().token
                    .addOnSuccessListener { c.resume(it) }
                    .addOnFailureListener { c.resumeWithException(it) }
            }
            val config = inaba.notifications.getPushConfig(Server.GetPushConfigRequest.getDefaultInstance()).getOrThrow()
            if (!config.relayEnabled || config.relayKey.isEmpty()) return app.getString(me.alex4386.inaba.yoke.R.string.relay_not_offered)
            val handle = relayHandle(token, config.relayKey)
            val device = inaba.notifications.registerDevice(
                Server.RegisterDeviceRequest.newBuilder()
                    .setPlatform(Server.PushPlatform.PUSH_PLATFORM_FCM)
                    .setEndpoint(handle)
                    .setPublicKey(Base64.encodeToString(PushKey.publicKey(app.store), Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP))
                    .setRelayUrl(BuildConfig.PUSH_RELAY)
                    .setLabel(app.store.relayLabel ?: Inaba.device(app).also { app.store.relayLabel = it })
                    .build(),
            ).getOrThrow()
            app.store.relayDevice = device.id
            null
        } catch (e: Exception) {
            e.message ?: e.toString()
        }
    }

    /** The relay's handle for an FCM token, for the server whose relay key is serverKey. */
    private suspend fun relayHandle(token: String, serverKey: String): String = withContext(Dispatchers.IO) {
        val body = JSONObject().put("platform", "fcm").put("token", token).put("sandbox", false).put("server_key", serverKey)
        val req = Request.Builder().url(BuildConfig.PUSH_RELAY.trimEnd('/') + "/v1/register")
            .post(body.toString().toRequestBody("application/json".toMediaType())).build()
        OkHttpClient().newCall(req).execute().use { res ->
            val text = res.body.string()
            check(res.isSuccessful) { "The push relay refused (${res.code}): ${text.take(200)}" }
            JSONObject(text).getString("handle")
        }
    }

    /** Off the server, so it sends this device nothing more, and FCM's token given up, so nothing is carried to it (Pusher.leaveServer). */
    suspend fun leave(app: YokeApp, inaba: Inaba? = app.inaba.value) {
        app.store.relayDevice?.let { id ->
            inaba?.notifications?.deleteDevice(Server.DeleteDeviceRequest.newBuilder().setId(id).build())
            app.store.relayDevice = null
        }
        // Only where FCM was ever set up: there is no token otherwise. A new one is made at the next registration.
        if (FirebaseApp.getApps(app).isNotEmpty()) runCatching { FirebaseMessaging.getInstance().deleteToken() }
    }
}
