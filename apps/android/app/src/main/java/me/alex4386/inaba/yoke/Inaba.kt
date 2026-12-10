package me.alex4386.inaba.yoke

import android.content.Context
import android.os.Build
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
        .addInterceptor(localOnly).addNetworkInterceptor(localOnly)
        .apply { if (token != null) addInterceptor { it.proceed(it.request().newBuilder().header("Authorization", "Bearer $token").build()) } }
        .build()

    // A stream waits on the server for as long as it is open; WatchService tells a dead one by its beats.
    private val streams = http.newBuilder().readTimeout(0, TimeUnit.SECONDS).pingInterval(30, TimeUnit.SECONDS).build()

    private fun client(base: String) = ProtocolClient(
        ConnectOkHttpClient(http, streams),
        ProtocolClientConfig(host = base, serializationStrategy = GoogleJavaLiteProtobufStrategy(), interceptors = refused),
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
        val url = "$server/v1/hosts/$hostId/threads/$threadId/raw".toHttpUrl().newBuilder().addQueryParameter("path", path).build()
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

    fun threads(hostId: String) = ThreadServiceClient(client("$server/hosts/$hostId"))
    fun projects(hostId: String) = ProjectServiceClient(client("$server/hosts/$hostId"))
    fun git(hostId: String) = GitServiceClient(client("$server/hosts/$hostId"))
    fun system(hostId: String) = SystemServiceClient(client("$server/hosts/$hostId"))
    fun providers(hostId: String) = ProviderConfigServiceClient(client("$server/hosts/$hostId"))
    fun usage(hostId: String) = UsageServiceClient(client("$server/hosts/$hostId"))
    fun housekeeping(hostId: String) = HousekeepingServiceClient(client("$server/hosts/$hostId"))
    fun modules(hostId: String) = ModuleServiceClient(client("$server/hosts/$hostId"))
    fun mcp(hostId: String) = McpServiceClient(client("$server/hosts/$hostId"))
    fun automations(hostId: String) = AutomationServiceClient(client("$server/hosts/$hostId"))
    fun instructions(hostId: String) = InstructionServiceClient(client("$server/hosts/$hostId"))
    fun files(hostId: String) = FileServiceClient(client("$server/hosts/$hostId"))
    fun browser(hostId: String) = BrowserServiceClient(client("$server/hosts/$hostId"))
    fun desktop(hostId: String) = DesktopServiceClient(client("$server/hosts/$hostId"))
    fun devices(hostId: String) = DevicesServiceClient(client("$server/hosts/$hostId"))
    fun terminals(hostId: String) = TerminalServiceClient(client("$server/hosts/$hostId"))
    fun shells(hostId: String) = ShellServiceClient(client("$server/hosts/$hostId"))
    fun hostTerminals(hostId: String) = HostTerminalServiceClient(client("$server/hosts/$hostId"))

    /**
     * Whether the host is older than SubscribeLog, asked once its stream failed before any message: through the server
     * an older host's refusal of the stream comes out as UNKNOWN, as a host away does, while it refuses the same name
     * called unary as unimplemented. One that has it refuses that call otherwise. As Inaba.lacksSubscribeLog in InabaKit.
     */
    suspend fun lacksSubscribeLog(hostId: String): Boolean {
        val spec = MethodSpec("inaba.v1.ThreadService/SubscribeLog", Host.SubscribeLogRequest::class, Host.SubscribeLogResponse::class, StreamType.UNARY)
        val failed = runCatching { client("$server/hosts/$hostId").unary(Host.SubscribeLogRequest.getDefaultInstance(), emptyMap(), spec).getOrThrow() }.exceptionOrNull()
        // connect-kotlin takes the code from the error's body where there is one, as the Swift reads it there.
        return (failed as? ConnectException)?.code == Code.UNIMPLEMENTED
    }

    companion object {
        /**
         * What the server lists this device as, under API Tokens and Devices: Android gives apps the model, not the name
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
