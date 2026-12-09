package me.alex4386.inaba.yoke

import android.app.Application
import android.content.Context
import android.net.Uri
import android.util.Base64
import androidx.browser.customtabs.CustomTabsIntent
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import androidx.webkit.WebViewCompat
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.ResponseMessage
import com.connectrpc.getOrThrow
import inaba.v1.Server
import java.security.MessageDigest
import java.security.SecureRandom
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch

/**
 * An app's sign-in, as RFC 8252 has a native app sign in: the server's own sign-in page in a Custom Tab, where the
 * person signs in any way the server offers; it sends the browser back to me.alex4386.inaba://auth-callback with a
 * code, which with the verifier kept here makes an API token (ExchangeAppCode). A code caught on its way is worth nothing.
 */
object SignIn {
    private fun b64(b: ByteArray) = Base64.encodeToString(b, Base64.URL_SAFE or Base64.NO_PADDING or Base64.NO_WRAP)

    fun begin(context: Context, app: YokeApp, server: String) {
        val verifier = b64(ByteArray(32).also { SecureRandom().nextBytes(it) })
        app.store.verifier = verifier
        app.store.pendingServer = server
        val challenge = b64(MessageDigest.getInstance("SHA-256").digest(verifier.toByteArray()))
        CustomTabsIntent.Builder().build().launchUrl(context, Uri.parse("$server/ui/?app=$challenge"))
    }

    /**
     * Why the app cannot sign in to the server yet, before its sign-in page opens; null when it can (Session.whyNot).
     * Neither GetConfig nor its version says whether the server signs apps in, so it is asked: one from before
     * ExchangeAppCode answers unimplemented, a newer one turns the empty code down (Inaba.signsInApps).
     */
    suspend fun whyNot(app: YokeApp, server: String): String? {
        val auth = Inaba(server, null).auth
        val config = try {
            auth.getConfig(Server.GetConfigRequest.getDefaultInstance()).getOrThrow()
        } catch (e: ConnectException) {
            // Plain http is the one failure with a way out of its own; the rest is a server not there to answer.
            return app.getString(if (Problem.kind(e, online = true) == Problem.Kind.NEEDS_HTTPS) R.string.problem_needs_https else R.string.sign_in_cant_reach)
        }
        val asked = auth.exchangeAppCode(Server.ExchangeAppCodeRequest.getDefaultInstance())
        if ((asked as? ResponseMessage.Failure)?.cause?.code == Code.UNIMPLEMENTED) return app.getString(R.string.sign_in_server_too_old)
        if (config.needsOnboarding) return app.getString(R.string.sign_in_no_account)
        return null
    }

    /** The browser's last address, signed in; throws what went wrong. */
    suspend fun finish(app: YokeApp, callback: Uri) {
        val server = app.store.pendingServer
        val verifier = app.store.verifier
        val code = callback.getQueryParameter("code")
        check(server != null && verifier != null && code != null) { app.getString(R.string.sign_in_no_code) }
        app.store.verifier = null
        val made = Inaba(server, null).auth.exchangeAppCode(
            Server.ExchangeAppCodeRequest.newBuilder().setCode(code).setVerifier(verifier).setName(Inaba.device(app)).build(),
        ).getOrThrow()
        app.signedIn(server, made.secret, made.token.id)
    }
}

/**
 * True when the system WebView is older than Chrome 111, which the web UI (Tailwind v4) needs, or there is none:
 * the server's sign-in page won't run, so the app signs in on another device.
 */
fun webViewTooOld(context: Context): Boolean =
    (WebViewCompat.getCurrentWebViewPackage(context)?.versionName?.substringBefore('.')?.toIntOrNull() ?: 0) < 111

/**
 * A sign-in on another device, as RFC 8628 has one and hosts' `inaba login` does: the server gives a code, the person
 * approves it at the server's address on another device, and the polling here picks up an API token. Kept in a
 * ViewModel so it lives through rotation; it stops when cancelled or the activity finishes.
 */
class DeviceSignIn(application: Application) : AndroidViewModel(application) {
    sealed interface State {
        data object Starting : State
        data class Waiting(val code: Server.StartHostLoginResponse) : State
        data object Denied : State
        data object Expired : State
        data class Failed(val message: String) : State
    }

    /** The server being signed in to, or null when no sign-in runs. */
    val server = MutableStateFlow<String?>(null)
    val state = MutableStateFlow<State>(State.Starting)
    private var job: Job? = null
    private val store get() = getApplication<YokeApp>().store

    init {
        // One under way when Android ended the app: the person may have approved it meanwhile.
        store.deviceLogin?.let { (server, bytes) ->
            runCatching { Server.StartHostLoginResponse.parseFrom(bytes) }.getOrNull()?.let { poll(server, it) }
        }
    }

    fun start(server: String) {
        job?.cancel()
        this.server.value = server
        state.value = State.Starting
        job = viewModelScope.launch {
            val code = try {
                Inaba(server, null).auth.startAppLogin(Server.StartAppLoginRequest.newBuilder().setName(Inaba.device(getApplication())).build()).getOrThrow()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                state.value = State.Failed(Problem.describe(e))
                return@launch
            }
            store.deviceLogin = server to code.toByteArray()
            poll(server, code)
        }
    }

    /**
     * Asks until the server hands over the token, or says the code was denied or is gone. The server alone says when it
     * expired: this phone's clock may be far off, as old phones' often are.
     */
    private fun poll(server: String, code: Server.StartHostLoginResponse) {
        job?.cancel()
        this.server.value = server
        state.value = State.Waiting(code)
        job = viewModelScope.launch {
            val auth = Inaba(server, null).auth
            var wait = code.intervalSeconds.coerceAtLeast(1) * 1000L
            while (true) {
                delay(wait)
                try {
                    val got = auth.pollAppLogin(Server.PollHostLoginRequest.newBuilder().setDeviceCode(code.deviceCode).build()).getOrThrow()
                    if (got.secret.isNotEmpty()) {
                        store.deviceLogin = null
                        getApplication<YokeApp>().signedIn(server, got.secret, got.token.id)
                        this@DeviceSignIn.server.value = null
                        return@launch
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: IllegalStateException) {
                    // The token came and could not be kept: said, not asked for again with a code now spent.
                    state.value = State.Failed(e.message ?: e.toString())
                    return@launch
                } catch (e: Exception) {
                    when ((e as? ConnectException)?.code) {
                        Code.PERMISSION_DENIED -> { store.deviceLogin = null; state.value = State.Denied; return@launch }
                        Code.NOT_FOUND -> { store.deviceLogin = null; state.value = State.Expired; return@launch }
                        Code.RESOURCE_EXHAUSTED -> wait += 5000
                        else -> {} // the network, most likely: asked again, until the server says the code is gone
                    }
                }
            }
        }
    }

    fun cancel() {
        job?.cancel()
        store.deviceLogin = null
        server.value = null
    }
}
