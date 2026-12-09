package me.alex4386.inaba.yoke

import android.os.Build
import com.connectrpc.ProtocolClientConfig
import com.connectrpc.extensions.GoogleJavaLiteProtobufStrategy
import com.connectrpc.impl.ProtocolClient
import com.connectrpc.okhttp.ConnectOkHttpClient
import inaba.v1.AuthServiceClient
import inaba.v1.HostServiceClient
import inaba.v1.NotificationServiceClient
import inaba.v1.ThreadServiceClient
import java.net.URI
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient

/**
 * The server's API, as the web UI and yoke reach it: the server's services at its address, a host's at
 * /hosts/{id}. Signed in by an API token sent as a Bearer token.
 */
class Inaba(val server: String, token: String?) {
    private val http = OkHttpClient.Builder()
        .apply { if (token != null) addInterceptor { it.proceed(it.request().newBuilder().header("Authorization", "Bearer $token").build()) } }
        .build()

    // A stream waits on the server for as long as it is open; WatchService tells a dead one by its beats.
    private val streams = http.newBuilder().readTimeout(0, TimeUnit.SECONDS).pingInterval(30, TimeUnit.SECONDS).build()

    private fun client(base: String) = ProtocolClient(
        ConnectOkHttpClient(http, streams),
        ProtocolClientConfig(host = base, serializationStrategy = GoogleJavaLiteProtobufStrategy()),
    )

    private val root by lazy { client(server) }
    val auth by lazy { AuthServiceClient(root) }
    val hosts by lazy { HostServiceClient(root) }
    val notifications by lazy { NotificationServiceClient(root) }

    fun threads(hostId: String) = ThreadServiceClient(client("$server/hosts/$hostId"))

    /** The web UI's page for a thread. */
    fun threadPage(hostId: String, threadId: String) = "$server/ui/hosts/$hostId/threads/$threadId"

    companion object {
        /** What the server lists this device as. */
        val device: String get() = "Yoke on ${Build.MODEL}".take(64)

        /**
         * The server's address from what was typed: https unless said, without the web UI's /ui/ or a query.
         * shortcut: rules.ServerURL's twin in Kotlin; take it from libinaba once the Android app links it.
         */
        fun serverURL(typed: String): String? {
            var s = typed.trim()
            if (!s.contains("://")) s = "https://$s"
            val u = runCatching { URI(s) }.getOrNull() ?: return null
            val scheme = u.scheme?.lowercase()
            if ((scheme != "http" && scheme != "https") || u.host.isNullOrEmpty()) return null
            val path = (u.rawPath ?: "").substringBefore("/ui/").removeSuffix("/ui").trimEnd('/')
            return "$scheme://${u.rawAuthority}$path"
        }
    }
}
