package me.alex4386.inaba.yoke

import android.content.Context
import android.net.ConnectivityManager
import android.net.Network
import android.os.Build
import java.security.KeyStore
import java.security.cert.X509Certificate
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.Interceptor
import com.connectrpc.MethodSpec
import com.connectrpc.ProtocolClientConfig
import com.connectrpc.StreamFunction
import com.connectrpc.StreamResult
import com.connectrpc.StreamType
import com.connectrpc.UnaryFunction
import com.connectrpc.getOrThrow
import com.connectrpc.extensions.GoogleJavaLiteProtobufStrategy
import com.connectrpc.impl.ProtocolClient
import com.connectrpc.okhttp.ConnectOkHttpClient
import inaba.v1.AdminServiceClient
import inaba.v1.AgentReachServiceClient
import inaba.v1.AuthServiceClient
import inaba.v1.AutomationServiceClient
import inaba.v1.BrowserServiceClient
import inaba.v1.DesktopServiceClient
import inaba.v1.DevicesServiceClient
import inaba.v1.FileServiceClient
import inaba.v1.Host
import inaba.v1.GitServiceClient
import inaba.v1.HostServiceClient
import inaba.v1.HostTerminalServiceClient
import inaba.v1.HousekeepingServiceClient
import inaba.v1.InstructionServiceClient
import inaba.v1.McpServiceClient
import inaba.v1.ModuleServiceClient
import inaba.v1.NotificationServiceClient
import inaba.v1.PresenceServiceClient
import inaba.v1.ProjectServiceClient
import inaba.v1.ProviderConfigServiceClient
import inaba.v1.ShellServiceClient
import inaba.v1.SystemServiceClient
import inaba.v1.TerminalServiceClient
import inaba.v1.ThreadServiceClient
import inaba.v1.UsageServiceClient
import java.io.File
import java.net.UnknownServiceException
import java.text.DateFormat
import java.util.Date
import java.util.concurrent.TimeUnit
import kotlin.time.Duration.Companion.seconds
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.thread.onLocalNetwork
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request

/**
 * The server's API, as the web UI and yoke reach it: the server's services at its address, a host's at
 * /hosts/{id}. Signed in by an API token sent as a Bearer token.
 */
class Inaba(
    val server: String, token: String?,
    /** Told each time the server refuses the token, from any call, unary or streamed: the token may be gone (Inaba.onUnauthenticated in Inaba.swift). */
    onUnauthenticated: (() -> Unit)? = null,
) {
    private val http = OkHttpClient.Builder()
        .addInterceptor(localOnly).addNetworkInterceptor(localOnly).addInterceptor(named)
        .apply { if (token != null) addInterceptor { it.proceed(it.request().newBuilder().header("Authorization", "Bearer $token").build()) } }
        .build()

    // A stream waits on the server for as long as it is open; WatchService tells a dead one by its beats.
    private val streams = http.newBuilder().readTimeout(0, TimeUnit.SECONDS).pingInterval(30, TimeUnit.SECONDS).build()

    private fun client(base: String) = ProtocolClient(
        ConnectOkHttpClient(http, streams),
        ProtocolClientConfig(
            host = base, serializationStrategy = GoogleJavaLiteProtobufStrategy(), interceptors = refused,
            // connect-kotlin gives every call 10 seconds by default, which cut each stream there, quiet or not.
            timeoutOracle = { if (it.streamType == StreamType.UNARY) 10.seconds else null },
        ),
    )

    private val refused: List<(ProtocolClientConfig) -> Interceptor> = listOfNotNull(
        onUnauthenticated?.let { tell ->
            {
                object : Interceptor {
                    override fun unaryFunction() = UnaryFunction(responseFunction = { r ->
                        // 401 is how Connect carries it over HTTP, should the answer reach here before it is read into an error.
                        if (r.cause?.code == Code.UNAUTHENTICATED || r.status == 401) tell()
                        r
                    })

                    override fun streamFunction() = StreamFunction(streamResultFunction = { r ->
                        if ((r as? StreamResult.Complete)?.cause?.code == Code.UNAUTHENTICATED) tell()
                        r
                    })
                }
            }
        },
    )

    /** For addresses that are not the server's: it carries no token. */
    private val strangers by lazy { OkHttpClient.Builder().addInterceptor(localOnly).addNetworkInterceptor(localOnly).build() }

    private val root by lazy { client(server) }
    val auth by lazy { AuthServiceClient(root) }
    val hosts by lazy { HostServiceClient(root) }

    /** The whole server's accounts and upkeep, for an administrator; the server refuses anyone else. */
    val admin by lazy { AdminServiceClient(root) }
    val notifications by lazy { NotificationServiceClient(root) }
    val presence by lazy { PresenceServiceClient(root) }

    /** Where a host's agents may reach through inaba's agent tools; kept on the server. */
    val agentReach by lazy { AgentReachServiceClient(root) }

    /** What the server serves at a path under its own address, such as a person's picture (/v1/avatars/{id}?v=…); null when it could not be had. */
    suspend fun bytes(path: String): ByteArray? = withContext(Dispatchers.IO) {
        runCatching { http.newCall(Request.Builder().url(server + path).build()).execute().use { if (it.isSuccessful) it.body.bytes() else null } }.getOrNull()
    }

    /**
     * A file of a thread's folder as it is, written to a file here: the files module's raw route, which sends the whole
     * of it where ReadFile stops at 1 MiB. The host's own words when it refuses. Cancelled, it stops between two
     * buffers and leaves no half of a file behind.
     */
    suspend fun download(hostId: String, threadId: String, path: String, to: File) = withContext(Dispatchers.IO) {
        val url = "${direct() ?: server}/v1/hosts/$hostId/threads/$threadId/raw".toHttpUrl().newBuilder().addQueryParameter("path", path).build()
        http.newCall(Request.Builder().url(url).build()).execute().use { r ->
            check(r.isSuccessful) { r.body.string().trim().ifEmpty { "HTTP ${r.code}" } }
            to.parentFile?.mkdirs()
            try {
                to.outputStream().use { out ->
                    val input = r.body.byteStream()
                    val buffer = ByteArray(DEFAULT_BUFFER_SIZE)
                    while (true) {
                        ensureActive()
                        val n = input.read(buffer)
                        if (n < 0) break
                        out.write(buffer, 0, n)
                    }
                }
            } catch (e: Throwable) {
                to.delete()
                throw e
            }
        }
    }

    /**
     * A picture kept somewhere that is not the server, such as the ACP registry's icon for an agent, at most max bytes
     * of it; null when it could not be had. Asked without the token, which is for the server alone.
     */
    suspend fun outside(url: String, max: Long = 1L shl 20): ByteArray? = withContext(Dispatchers.IO) {
        runCatching {
            strangers.newCall(Request.Builder().url(url).build()).execute().use { r ->
                val source = r.body.source()
                if (!r.isSuccessful || source.request(max + 1)) null else source.readByteArray()
            }
        }.getOrNull()
    }

    /**
     * Where libinaba's proxy for the server serves (internal/peerlink), which every call to a host goes to: it takes
     * the call straight to the host when a direct connection is up and through the server's relay otherwise, the call
     * the same either way. null where libinaba cannot, as in unit tests or a build without webrtc (Inaba.directURL).
     */
    private fun direct(): String? = runCatching { Libinaba.peerBase(server) }.getOrNull()

    private fun hostClient(hostId: String) = client(hostURL(direct(), server, hostId))

    /** Whether calls to the host go straight to it now, rather than through the server. */
    fun isDirect(hostId: String): Boolean = runCatching { Libinaba.peerDirect(hostId) }.getOrDefault(false)

    fun threads(hostId: String) = ThreadServiceClient(hostClient(hostId))
    fun projects(hostId: String) = ProjectServiceClient(hostClient(hostId))
    fun git(hostId: String) = GitServiceClient(hostClient(hostId))
    fun system(hostId: String) = SystemServiceClient(hostClient(hostId))
    fun providers(hostId: String) = ProviderConfigServiceClient(hostClient(hostId))
    fun usage(hostId: String) = UsageServiceClient(hostClient(hostId))
    fun housekeeping(hostId: String) = HousekeepingServiceClient(hostClient(hostId))
    fun modules(hostId: String) = ModuleServiceClient(hostClient(hostId))
    fun mcp(hostId: String) = McpServiceClient(hostClient(hostId))
    fun automations(hostId: String) = AutomationServiceClient(hostClient(hostId))
    fun instructions(hostId: String) = InstructionServiceClient(hostClient(hostId))
    fun files(hostId: String) = FileServiceClient(hostClient(hostId))
    fun browser(hostId: String) = BrowserServiceClient(hostClient(hostId))
    fun desktop(hostId: String) = DesktopServiceClient(hostClient(hostId))
    fun devices(hostId: String) = DevicesServiceClient(hostClient(hostId))
    /**
     * One of the host's own paths (/v1/...), as the server's relay serves it at /v1/hosts/{id}/...: the device hub's
     * video and input (the web's HostLink.fetch and socket).
     * shortcut: always through the relay, as libinaba's direct connection carries no WebSocket; go direct once it does.
     */
    private fun relayed(hostId: String, path: String) = "$server/v1/hosts/$hostId/${path.removePrefix("/v1/")}"

    fun hostCall(hostId: String, path: String): okhttp3.Call = streams.newCall(Request.Builder().url(relayed(hostId, path)).build())
    fun hostSocket(hostId: String, path: String, listener: okhttp3.WebSocketListener): okhttp3.WebSocket =
        streams.newWebSocket(Request.Builder().url(relayed(hostId, path)).build(), listener)

    fun terminals(hostId: String) = TerminalServiceClient(hostClient(hostId))
    fun shells(hostId: String) = ShellServiceClient(hostClient(hostId))
    fun hostTerminals(hostId: String) = HostTerminalServiceClient(hostClient(hostId))

    /**
     * Whether the host is older than SubscribeLog, asked once its stream failed before any message: through the server
     * an older host's refusal of the stream comes out as UNKNOWN, as a host away does, while it refuses the same name
     * called unary as unimplemented. One that has it refuses that call otherwise. As Inaba.lacksSubscribeLog in InabaKit.
     */
    suspend fun lacksSubscribeLog(hostId: String): Boolean {
        val spec = MethodSpec("inaba.v1.ThreadService/SubscribeLog", Host.SubscribeLogRequest::class, Host.SubscribeLogResponse::class, StreamType.UNARY)
        val failed = runCatching { hostClient(hostId).unary(Host.SubscribeLogRequest.getDefaultInstance(), emptyMap(), spec).getOrThrow() }.exceptionOrNull()
        // connect-kotlin takes the code from the error's body where there is one, as the Swift reads it there.
        return (failed as? ConnectException)?.code == Code.UNIMPLEMENTED
    }

    companion object {
        /**
         * Drops the direct connections, so calls go through the server at once while they are made again, and has the
         * proxy listen again: for coming back to the front, or a change of network, when a connection may be gone
         * without having said so (Inaba.resetDirect).
         */
        fun resetDirect() {
            runCatching { Libinaba.peerReset() }
        }

        /**
         * Resets the direct connections when the default network changes, as from Wi-Fi to cellular: they are bound to
         * the old one's addresses, and would otherwise hang until WebRTC gives up on them (Inaba.networkWatch).
         */
        /**
         * Has the proxy trust for the server what the app does (network_security_config): the device's roots less those
         * the person turned off, those the person installed, and Let's Encrypt's that the app brings for Android 7. Go
         * reads none but Android's own. At launch, before the proxy first serves; again after a CA is installed, at the
         * next launch.
         */
        fun trustAsTheDevice(context: Context) {
            val pem = StringBuilder()
            runCatching {
                val store = KeyStore.getInstance("AndroidCAStore").apply { load(null) }
                for (alias in store.aliases()) (store.getCertificate(alias) as? X509Certificate)?.let { pem.append(pemOf(it)) }
            }
            for (id in listOf(R.raw.isrg_root_x1, R.raw.isrg_root_x2)) {
                runCatching { context.resources.openRawResource(id).bufferedReader().use { pem.append(it.readText().trim()).append('\n') } }
            }
            if (pem.isNotEmpty()) runCatching { Libinaba.peerRoots(pem.toString()) }
        }

        fun watchNetwork(context: Context) {
            context.getSystemService(ConnectivityManager::class.java).registerDefaultNetworkCallback(object : ConnectivityManager.NetworkCallback() {
                // The first is the network as it was when watching began.
                private var last: Network? = null

                override fun onAvailable(network: Network) {
                    if (last != null && last != network) resetDirect()
                    last = network
                }
            })
        }

        /**
         * What the server lists this device as, under Signed-In Apps and Devices: Android gives apps the model, not the name
         * the person gave the phone, so the day it was made tells two of them apart (Session.device).
         */
        fun device(context: Context): String =
            context.getString(R.string.device_name, Build.MODEL, DateFormat.getDateInstance(DateFormat.MEDIUM).format(Date())).take(64)

        /**
         * Plain http goes to the local network alone, as iOS lets it (NSAllowsLocalNetworking); anywhere else it is
         * refused before connecting, with the exception the system's own policy would throw, which Problem says as
         * "This server needs HTTPS". A redirect is followed past application interceptors, so it is also a network
         * interceptor, which sees each hop: one redirected to plain http elsewhere is refused before anything is sent.
         */
        private val localOnly = okhttp3.Interceptor { chain ->
            val url = chain.request().url
            if (!url.isHttps && !onLocalNetwork(url.host)) throw UnknownServiceException("plain http to ${url.host} is not allowed")
            chain.proceed(chain.request())
        }
    }
}

/**
 * The User-Agent the app sends the server on every call, sign-in's too, for its list of signed-in apps to say what
 * device each is on: "InabaYoke/1.4 (Google; Pixel 9; Android 15; API 35)", which internal/server/device.go reads.
 * What would break the parentheses or the "; " between its parts is left out of each, and anything but printable
 * ASCII, which OkHttp refuses in a header (a model named in Han characters would fail every call).
 */
fun userAgent(version: String, manufacturer: String, model: String, release: String, sdk: Int): String {
    val part = { s: String -> s.replace(Regex("[;()]|[^\\x20-\\x7E]"), " ").trim() }
    return "InabaYoke/${part(version).replace(' ', '-')} (${part(manufacturer)}; ${part(model)}; Android ${part(release)}; API $sdk)"
}

/** The app's User-Agent, and the languages the person reads, for the places the server names in its own lists. */
private val named = okhttp3.Interceptor { chain ->
    chain.proceed(
        chain.request().newBuilder()
            .header("User-Agent", userAgent(BuildConfig.VERSION_NAME, Build.MANUFACTURER, Build.MODEL, Build.VERSION.RELEASE, Build.VERSION.SDK_INT))
            .header("Accept-Language", java.util.Locale.getDefault().toLanguageTag())
            .build(),
    )
}

/** Where a host's services are: under libinaba's proxy when there is one, else under the server, which relays them (Inaba.hostURL). */
fun hostURL(proxy: String?, server: String, hostId: String) = "${proxy ?: server}/hosts/$hostId"

/** A certificate as PEM. */
internal fun pemOf(cert: X509Certificate): String =
    "-----BEGIN CERTIFICATE-----\n" + android.util.Base64.encodeToString(cert.encoded, android.util.Base64.NO_WRAP).chunked(64).joinToString("\n") +
        "\n-----END CERTIFICATE-----\n"
