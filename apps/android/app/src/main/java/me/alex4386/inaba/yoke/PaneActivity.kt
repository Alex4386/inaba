package me.alex4386.inaba.yoke

import android.content.Context
import android.content.Intent
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.lifecycleScope
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import java.util.UUID
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.ui.BrowserScreen
import me.alex4386.inaba.yoke.ui.ChangesScreen
import me.alex4386.inaba.yoke.ui.FilesScreen
import me.alex4386.inaba.yoke.ui.YokeTheme

/**
 * A thread's browser, files or changes in a window of its own, beside the app on a large screen (Inaba Yoke's
 * PaneWindow.swift). MainActivity is single-task and cannot open twice, so this is an activity of its own, with its own
 * conversation of the thread under a client id of its own, as the side chat has: it watches while the app's window
 * drives.
 */
class PaneActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge()
        super.onCreate(savedInstanceState)
        val app = application as YokeApp
        val host = intent.getStringExtra(HOST)
        val thread = intent.getStringExtra(THREAD)
        val pane = intent.getStringExtra(PANE)
        // Made again after the process ended, signed out since, or with nothing to show: nothing to do here.
        val signedIn = app.inaba.value
        if (host == null || thread == null || pane == null || signedIn == null) return finish()
        // A window of its own task outlives the app's sign-out: it closes with the account it showed, not to be read by the next person.
        lifecycleScope.launch { app.inaba.first { it !== signedIn }; finish() }
        setContent { YokeTheme { Pane(app, signedIn, host, thread, pane) { finish() } } }
    }

    companion object {
        private const val HOST = "host"
        private const val THREAD = "thread"
        private const val PANE = "pane"

        /** Opens a thread's pane ("browser", "files" or "changes") in a window beside this one, where there is room. */
        fun open(context: Context, host: String, thread: String, pane: String) {
            context.startActivity(
                Intent(context, PaneActivity::class.java)
                    .putExtra(HOST, host).putExtra(THREAD, thread).putExtra(PANE, pane)
                    .addFlags(Intent.FLAG_ACTIVITY_LAUNCH_ADJACENT or Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_MULTIPLE_TASK),
            )
        }
    }
}

@Composable
private fun Pane(app: YokeApp, signedIn: Inaba, host: String, thread: String, pane: String, onClose: () -> Unit) {
    val clientId = rememberSaveable { "${UUID.randomUUID()}.window" }
    val workspace = viewModel { HostWorkspace(app, signedIn, host, clientId) }
    val vm = viewModel { Conversation(app, workspace, thread, clientId, watchOnly = true) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // The thread is followed while the window is in sight, as its screen in the app does.
    LaunchedEffect(vm) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { vm.run() } }
    when (pane) {
        "browser" -> BrowserScreen(app, vm, onClose)
        "files" -> FilesScreen(app, vm, onClose = onClose)
        else -> ChangesScreen(app, vm, "", "", onClose)
    }
}
