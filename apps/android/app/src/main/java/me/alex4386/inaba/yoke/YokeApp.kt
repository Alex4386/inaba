package me.alex4386.inaba.yoke

import android.app.Application
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.notify.LiveUpdates
import me.alex4386.inaba.yoke.notify.Notifier
import me.alex4386.inaba.yoke.notify.Push
import me.alex4386.inaba.yoke.thread.serverName
import java.io.File

class YokeApp : Application() {
    lateinit var store: Store
        private set

    /** The signed-in server, or null. */
    val inaba = MutableStateFlow<Inaba?>(null)

    /** Who is signed in, once the server has said (Session.user). */
    val user = MutableStateFlow<Server.User?>(null)

    /** Why the app signed out by itself, for the sign-in to say; null when the person signed out. */
    val signedOutReason = MutableStateFlow<String?>(null)

    /** Work that outlives a screen, such as registering for notifications. */
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)

    /** The last closed thread screen's seat release, which the next one's first heartbeat waits for. */
    var released: Job? = null

    override fun onCreate() {
        super.onCreate()
        store = Store(this)
        Problem.app = this
        Notifier.channels(this)
        val server = store.server
        val token = store.token
        // Shown signed in at once; who it is comes when the server answers.
        if (server != null && token != null) {
            inaba.value = watched(server, token)
            scope.launch { refreshUser() }
        }
        Push.apply(this)
        Inaba.trustAsTheDevice(this)
        Inaba.watchNetwork(this)
        // What was lent to other apps (a file opened or shared, a photo taken) is done with by the next day; the system
        // clears a cache only when it runs short.
        scope.launch(Dispatchers.IO) {
            val old = System.currentTimeMillis() - 24 * 60 * 60 * 1000
            File(cacheDir, "shared").listFiles()?.forEach { if (it.lastModified() < old) it.deleteRecursively() }
        }
    }

    /** Keeps the sign-in, or undoes it: one the Keystore would not seal would be gone at the next launch (Session.keep). */
    suspend fun signedIn(server: String, token: String, tokenId: String) {
        try {
            store.token = token
        } catch (e: Exception) {
            runCatching { Inaba(server, token).auth.revokeToken(Server.RevokeTokenRequest.newBuilder().setId(tokenId).build()) }
            throw IllegalStateException(getString(R.string.sign_in_not_kept), e)
        }
        store.server = server
        store.pendingServer = server
        store.tokenId = tokenId
        user.value = null
        signedOutReason.value = null
        inaba.value = watched(server, token)
        Push.apply(this)
        scope.launch { refreshUser() }
    }

    /** Signs out here at once, and revokes the token the sign-in made on the server, as far as it is reached (Session.signOut). */
    fun signOut() = forget(revoking = true)

    /** Signs out here, however it happens: notifications stop with the sign-in. */
    private fun forget(revoking: Boolean = false) {
        val was = inaba.value ?: return
        val tokenId = store.tokenId
        // Off the server in the background, through the sign-in that ended. Started before the store forgets, as it
        // reads there which device to take off.
        scope.launch(start = CoroutineStart.UNDISPATCHED) {
            runCatching { Push.leave(this@YokeApp, was) }
            if (revoking && tokenId != null) runCatching { was.auth.revokeToken(Server.RevokeTokenRequest.newBuilder().setId(tokenId).build()) }
        }
        LiveUpdates.cancelAll(this)
        // Offered again at the sign-in.
        store.pendingServer = was.server
        store.signOut()
        user.value = null
        inaba.value = null
    }

    /** The sign-in, with any call the server refuses asking it who the token is: one stray refusal does not sign out a token that still works (Session.watched). */
    private fun watched(server: String, token: String) = Inaba(server, token) { scope.launch { refreshUser() } }

    /** Asking who the token is, so a burst of refusals asks once. */
    private var checking = false

    /** Who the token is; one the server no longer knows (revoked, or expired) signs out (Session.refreshUser). */
    suspend fun refreshUser() {
        val asked = inaba.value ?: return
        if (checking) return
        checking = true
        try {
            val who = asked.auth.whoAmI(Server.WhoAmIRequest.getDefaultInstance()).getOrThrow()
            // Signed in again, or out, in the meantime: this answer is about a token no longer used.
            if (inaba.value === asked) user.value = who
        } catch (e: ConnectException) {
            if (e.code == Code.UNAUTHENTICATED && inaba.value === asked) {
                signedOutReason.value = getString(R.string.sign_in_ended, serverName(asked.server))
                forget()
            }
        } finally {
            checking = false
        }
    }
}
