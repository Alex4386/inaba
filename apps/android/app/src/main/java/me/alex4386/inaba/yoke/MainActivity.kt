package me.alex4386.inaba.yoke

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.thread.link
import me.alex4386.inaba.yoke.ui.YokeTheme
import me.alex4386.inaba.yoke.ui.YokeUI

class MainActivity : ComponentActivity() {
    /** What went wrong finishing a sign-in, for the sign-in screen to say. */
    val signInProblem = MutableStateFlow<String?>(null)

    /**
     * An address opened in the app that leads somewhere in it, a notification's thread among them: YokeUI takes it
     * once signed in, so one that comes while signed out waits here for the sign-in, over the activity being made again.
     */
    val opened = MutableStateFlow<String?>(null)

    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        setContent { YokeTheme { YokeUI(application as YokeApp, this) } }
        if (savedInstanceState == null) handle(intent) else opened.value = savedInstanceState.getString("opened")
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("opened", opened.value)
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
            // A web UI address in yoke's scheme: me.alex4386.inaba://hosts/{host}/threads/{thread} from a notification,
            // …://ui/device?code=… and …://ui/invite/{token} as well.
            else -> uri.toString().takeIf { link(it) != null }?.let { opened.value = it }
        }
    }
}
