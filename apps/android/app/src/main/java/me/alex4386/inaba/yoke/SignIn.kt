package me.alex4386.inaba.yoke

import android.content.Context
import android.net.Uri
import android.util.Base64
import androidx.browser.customtabs.CustomTabsIntent
import com.connectrpc.getOrThrow
import inaba.v1.Server
import java.security.MessageDigest
import java.security.SecureRandom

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

    /** The browser's last address, signed in; throws what went wrong. */
    suspend fun finish(app: YokeApp, callback: Uri) {
        val server = app.store.pendingServer
        val verifier = app.store.verifier
        val code = callback.getQueryParameter("code")
        check(server != null && verifier != null && code != null) { app.getString(R.string.sign_in_no_code) }
        app.store.verifier = null
        val made = Inaba(server, null).auth.exchangeAppCode(
            Server.ExchangeAppCodeRequest.newBuilder().setCode(code).setVerifier(verifier).setName(Inaba.device).build(),
        ).getOrThrow()
        app.signedIn(server, made.secret, made.token.id)
    }
}
