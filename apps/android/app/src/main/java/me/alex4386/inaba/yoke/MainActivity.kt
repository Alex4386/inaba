package me.alex4386.inaba.yoke

import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.notify.Push
import me.alex4386.inaba.yoke.thread.Link
import me.alex4386.inaba.yoke.thread.link
import me.alex4386.inaba.yoke.ui.YokeTheme
import me.alex4386.inaba.yoke.ui.YokeUI

class MainActivity : ComponentActivity() {
    /** What went wrong finishing a sign-in, for the sign-in screen to say. */
    val signInProblem = MutableStateFlow<String?>(null)

    /**
     * An address opened in the app that leads somewhere in it, a notification's thread among them: YokeUI takes it
     * once signed in, so a code or an invite that comes while signed out waits here for the sign-in, over the activity
     * being made again.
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

    override fun onStart() {
        super.onStart()
        val app = application as YokeApp
        // Registered again each time the app comes back to the front: the server may have turned notifications on since,
        // the relay's handles expire, and this device taken off in Devices gets them back, as it was told (YokeApp.swift).
        if (away) {
            Push.apply(app)
            // Android may have ended the direct connections while away, without their saying so yet.
            Inaba.resetDirect()
        }
        Push.catchUp(app)
        away = false
    }

    override fun onStop() {
        super.onStop()
        // Turned, the activity is only made again: the app was not left.
        if (!isChangingConfigurations) away = true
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
                    signInProblem.value = Problem.describe(e)
                }
            }
            // A web UI address in yoke's scheme: me.alex4386.inaba://hosts/{host}/threads/{thread} from a notification,
            // …://ui/device?code=… and …://ui/invite/{token} as well.
            else -> uri.toString().takeIf {
                when (link(it)) {
                    null -> false
                    // A place in a host names no server: signed out, as a notification left from the last sign-in is
                    // tapped, it is not kept for whichever server is signed in to next.
                    is Link.Place -> app.inaba.value != null
                    else -> true
                }
            }?.let { opened.value = it }
        }
    }

    private companion object {
        /** Whether the app was left since it was last in front; outlives the activity, which the system may make again meanwhile. */
        var away = false
    }
}
