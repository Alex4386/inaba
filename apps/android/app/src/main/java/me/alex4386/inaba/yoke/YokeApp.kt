package me.alex4386.inaba.yoke

import android.app.Application
import inaba.v1.Server
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import me.alex4386.inaba.yoke.notify.LiveUpdates
import me.alex4386.inaba.yoke.notify.Notifier
import me.alex4386.inaba.yoke.notify.Push

class YokeApp : Application() {
    lateinit var store: Store
        private set

    /** The signed-in server, or null. */
    val inaba = MutableStateFlow<Inaba?>(null)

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
        if (server != null && token != null) inaba.value = Inaba(server, token)
        Push.apply(this)
    }

    fun signedIn(server: String, token: String, tokenId: String) {
        store.server = server
        store.token = token
        store.tokenId = tokenId
        inaba.value = Inaba(server, token)
        Push.apply(this)
    }

    suspend fun signOut() {
        Push.leave(this)
        LiveUpdates.cancelAll(this)
        inaba.value?.auth?.logout(Server.LogoutRequest.getDefaultInstance())
        store.signOut()
        inaba.value = null
    }
}
