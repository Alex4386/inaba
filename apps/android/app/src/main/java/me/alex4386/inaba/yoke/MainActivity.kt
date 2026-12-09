package me.alex4386.inaba.yoke

import android.content.Intent
import android.net.Uri
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.browser.customtabs.CustomTabsIntent
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.ui.YokeTheme
import me.alex4386.inaba.yoke.ui.YokeUI

class MainActivity : ComponentActivity() {
    /** What went wrong finishing a sign-in, for the sign-in screen to say. */
    val signInProblem = MutableStateFlow<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        setContent { YokeTheme { YokeUI(application as YokeApp, this) } }
        if (savedInstanceState == null) handle(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        handle(intent)
    }

    private fun handle(intent: Intent) {
        val uri = intent.data ?: return
        val app = application as YokeApp
        when (uri.host) {
            "auth-callback" -> lifecycleScope.launch {
                signInProblem.value = null
                try {
                    SignIn.finish(app, uri)
                } catch (e: Exception) {
                    signInProblem.value = e.message ?: e.toString()
                }
            }
            // me.alex4386.inaba://hosts/{host}/threads/{thread}, from a notification.
            "hosts" -> uri.pathSegments.takeIf { it.size == 3 && it[1] == "threads" }?.let { openThread(it[0], it[2]) }
        }
    }

    /**
     * A thread, in the web UI for now.
     * shortcut: the conversation is the web UI's in a Custom Tab; draw it here once the Android app has its own.
     */
    fun openThread(hostId: String, threadId: String) {
        val inaba = (application as YokeApp).inaba.value ?: return
        CustomTabsIntent.Builder().build().launchUrl(this, Uri.parse(inaba.threadPage(hostId, threadId)))
    }
}
