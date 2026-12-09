package me.alex4386.inaba.yoke.ui

import android.annotation.SuppressLint
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.util.Base64
import android.view.inputmethod.InputMethodManager
import android.webkit.JavascriptInterface
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.outlined.Cancel
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.net.toUri
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.TerminalIO
import me.alex4386.inaba.yoke.thread.TerminalQueue
import me.alex4386.inaba.yoke.thread.TerminalTheme
import me.alex4386.inaba.yoke.thread.withCtrl
import org.json.JSONObject

/**
 * A terminal on the host: output streams in, and what is typed, and the screen's size, go back to it. A thread's
 * terminal (THREAD_MODE_TERMINAL), a shell beside a thread or one of the host's own terminals; TerminalPane.swift.
 * Drawn by xterm.js, as the web's is, in a WebView (assets/terminal/index.html): iOS has SwiftTerm, and Android has
 * no terminal view of a licence this app can take. Ends above the keyboard, with a row of the keys a phone's keyboard lacks.
 * Give it an io that stays the same across recompositions, as a new one attaches again; inside a Scaffold, consume its padding first.
 */
// shortcut: text cannot be selected by touch, as xterm.js has no touch selection (OSC 52 copies and Paste work); give
// the page a selection of its own, or a Copy Screen, when someone needs it. A WebView too old for xterm.js shows only the spinner.
@OptIn(ExperimentalMaterial3ExpressiveApi::class, ExperimentalLayoutApi::class)
@Composable
internal fun TerminalPane(io: TerminalIO, store: Store, watching: Boolean, modifier: Modifier = Modifier, onExit: () -> Unit) {
    val scope = rememberCoroutineScope()
    val exit by rememberUpdatedState(onExit)
    val (exitedText, notSentText) = stringResource(R.string.process_exited) to stringResource(R.string.input_not_sent)
    val session = remember(io) { TerminalSession(io, scope, watching, exitedText, notSentText) { exit() } }
    // The app follows the system, so Follow Global and System are alike here today, as on iOS.
    val system = isSystemInDarkTheme()
    val dark = store.terminalTheme.dark(app = system, system = system)
    LaunchedEffect(session, watching) { session.watching = watching }
    LaunchedEffect(session, dark) { session.dark = dark }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // The stream stops in the background; back in front it attaches again, which replays the recent output.
    LaunchedEffect(session) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { session.run() } }
    Column(modifier.background(Color(TerminalSession.background(dark))).imePadding()) {
        Box(Modifier.weight(1f).fillMaxWidth()) {
            AndroidView(factory = session::view, onRelease = session::release, modifier = Modifier.fillMaxSize())
            // Until output flows, and after a break while it attaches again.
            if (!session.attached) LoadingIndicator(Modifier.align(Alignment.Center), color = if (dark) Color.White else Color.Black)
        }
        // With the keyboard, as the bar SwiftTerm puts over the iPhone's.
        if (!watching && WindowInsets.isImeVisible) TerminalKeys(session)
    }
}

/**
 * One attachment to a terminal and its screen: attaches, follows the output, attaches again after a break, and sends
 * keys and sizes in the order made (TerminalSession in TerminalPane.swift). All of it on the main thread.
 */
internal class TerminalSession(
    private val io: TerminalIO,
    private val scope: CoroutineScope,
    watching: Boolean,
    private val exitedText: String,
    private val notSentText: String,
    private val onExit: () -> Unit,
) {
    var attached by mutableStateOf(false)
        private set

    /** The Ctrl of the row of keys is down: the next key typed goes with it. */
    var ctrl by mutableStateOf(false)
    private var web: WebView? = null

    /** This screen's own size as last laid out, null until its page is up and measured; and the size the process was last given. */
    private val size = MutableStateFlow<Pair<Int, Int>?>(null)
    private var sent: Pair<Int, Int>? = null
    private val queue = TerminalQueue()
    private var sending = false

    /** When input last failed, so a burst of lost keys leaves one marker rather than one each. */
    private var failed = 0L

    /** The process is gone: what is typed after has nowhere to go. */
    private var exited = false

    var dark = true
        set(v) {
            field = v
            paint()
        }

    /** Someone else drives: nothing goes to the process, and the keyboard stays down. Taking over gives the process this screen's size. */
    var watching = watching
        set(v) {
            if (field == v) return
            field = v
            if (v) queue.clear()
            // Taking over, the page fits itself again and says its size, which onSize gives the process.
            js("setWatching($v)")
            if (!v) focus()
        }

    @SuppressLint("SetJavaScriptEnabled")
    fun view(context: Context): WebView = WebView(context).also { v ->
        // Only the app's own page runs here: it never leaves it, and what the host sends is drawn as text.
        v.settings.javaScriptEnabled = true
        v.webViewClient = object : WebViewClient() {
            override fun shouldOverrideUrlLoading(view: WebView, request: WebResourceRequest) = true
        }
        v.setBackgroundColor(background(dark))
        v.addJavascriptInterface(Bridge(v), "Yoke")
        v.loadUrl("file:///android_asset/terminal/index.html")
        web = v
    }

    fun release(view: WebView) {
        if (web === view) web = null
        view.destroy()
    }

    /** What the page says, on WebView's own thread: each goes on to the main one. */
    private inner class Bridge(private val view: WebView) {
        @JavascriptInterface
        fun size(cols: Int, rows: Int) = view.post { onSize(cols, rows) }.let {}

        @JavascriptInterface
        fun data(text: String) = view.post { typed(text) }.let {}

        /** Bytes as characters, as a mouse report is. */
        @JavascriptInterface
        fun binary(text: String) = view.post { send(text.toByteArray(Charsets.ISO_8859_1)) }.let {}

        @JavascriptInterface
        fun link(url: String) = view.post {
            val uri = url.toUri()
            if (uri.scheme == "http" || uri.scheme == "https") runCatching { view.context.startActivity(Intent(Intent.ACTION_VIEW, uri)) }
        }.let {}

        /** What the program copies (OSC 52), as a terminal app on a computer would. */
        @JavascriptInterface
        fun copy(base64: String) = view.post {
            runCatching { String(Base64.decode(base64, Base64.DEFAULT)) }.getOrNull()?.let {
                view.context.getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText(null, it))
            }
        }.let {}
    }

    private fun js(code: String) {
        // Before its first size the page is not up, and takes what it missed then.
        if (size.value != null) web?.evaluateJavascript(code, null)
    }

    private fun paint() {
        web?.setBackgroundColor(background(dark))
        js("paint(${TerminalTheme.json(TerminalTheme.palette(dark))})")
    }

    private fun write(bytes: ByteArray) {
        if (bytes.isNotEmpty()) js("write('${Base64.encodeToString(bytes, Base64.NO_WRAP)}')")
    }

    private fun note(text: String) = write("\r\n\u001b[2m[$text]\u001b[0m\r\n".toByteArray())

    /** The page takes the keys; the keyboard comes up only when the system is asked, as a page may not raise it by itself. */
    private fun focus() {
        val v = web ?: return
        js("term.focus()")
        v.requestFocus()
        v.post { v.context.getSystemService(InputMethodManager::class.java).showSoftInput(v, 0) }
    }

    fun hideKeyboard() {
        val v = web ?: return
        v.context.getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(v.windowToken, 0)
    }

    /** A key of the row over the keyboard; cursor keys go as the program asked for them. */
    fun key(sequence: String, cursor: Boolean = false) = js("key(${JSONObject.quote(sequence)},$cursor)")

    /** The clipboard's text, typed in as a paste: bracketed where the program asked for that. */
    fun paste() {
        val v = web ?: return
        val text = v.context.getSystemService(ClipboardManager::class.java).primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(v.context)
        if (!text.isNullOrEmpty()) js("term.paste(${JSONObject.quote(text.toString())})")
    }

    private fun onSize(cols: Int, rows: Int) {
        if (cols <= 0 || rows <= 0) return
        val first = size.value == null
        size.value = cols to rows
        if (first) {
            // The page is up: its colors, and who drives.
            paint()
            js("setWatching($watching)")
            return
        }
        // While attaching the size goes once output flows; after the exit, nowhere.
        if (!attached || exited || watching) return
        sent = cols to rows
        enqueue(TerminalQueue.Size(cols, rows))
    }

    private fun typed(text: String) {
        val now = if (ctrl) withCtrl(text) else text
        ctrl = false
        send(now.toByteArray())
    }

    private fun send(bytes: ByteArray) {
        if (!exited) enqueue(TerminalQueue.Data(bytes))
    }

    private fun enqueue(call: TerminalQueue.Call) {
        if (watching) return
        queue.add(call)
        if (sending) return
        sending = true
        scope.launch {
            try {
                while (true) {
                    // Only keys that were lost are said: a size refused is no input.
                    val ok = when (val next = queue.next() ?: break) {
                        is TerminalQueue.Data -> io.write(next.bytes) == TerminalIO.Sent.OK
                        is TerminalQueue.Size -> {
                            io.resize(next.cols, next.rows)
                            true
                        }
                    }
                    val now = System.currentTimeMillis()
                    if (!ok && now - failed > 2000) {
                        failed = now
                        note(notSentText)
                    }
                }
            } finally {
                sending = false
            }
        }
    }

    /** Follows the terminal until the process exits or the screen goes, attaching again after each break. */
    suspend fun run() {
        // Back in front after the exit: attaching again would start a shell over unasked.
        if (exited) return
        var wait = 1000L
        // A page not laid out has no size to give: the program starts at the width it is seen at.
        size.filterNotNull().first()
        if (!watching) focus()
        while (true) {
            // Each attach replays the recent output, so it starts from a clean screen.
            js("term.reset()")
            attached = false
            val now = size.value!!
            // A watcher gives no size (0 by 0), so the process keeps the driver's; one that takes over before output flows still gives its own.
            sent = if (watching) null else now
            var ended = io.attach(if (watching) 0 else now.first, if (watching) 0 else now.second) { out ->
                // A watcher draws at the driver's size, as each chunk says it, as the web's does.
                if (watching && out.cols > 0 && out.rows > 0) js("term.resize(${out.cols},${out.rows})")
                write(out.data.toByteArray())
                // Laid out again while attaching: the process takes the size as it is now.
                val here = size.value
                if (!attached && !watching && here != null && here != sent) {
                    sent = here
                    enqueue(TerminalQueue.Size(here.first, here.second))
                }
                attached = true
                wait = 1000
            }
            // A stream can also end cleanly when only the connection went; the process is gone only if the host says
            // so of it. Asking sizes the terminal, which a watcher does not do: to it, as to the web's, a clean end is the exit.
            if (ended && !watching) ended = size.value!!.let { io.resize(it.first, it.second) } == TerminalIO.Sent.GONE
            if (ended) {
                attached = true
                exited = true
                note(exitedText)
                onExit()
                return
            }
            delay(wait)
            wait = minOf(wait * 2, 30_000)
        }
    }

    companion object {
        /** The web's terminal backgrounds, so the two look alike. */
        fun background(dark: Boolean): Int = if (dark) 0xff0b0b0d.toInt() else 0xffffffff.toInt()
    }
}

/**
 * The keys a phone's keyboard lacks, in a row over it: Esc, Tab, Ctrl for the next key, the signs a shell wants, the
 * arrows, Paste and the way to put the keyboard down. SwiftTerm's own accessory bar gives the iPhone these.
 */
@Composable
private fun TerminalKeys(session: TerminalSession) {
    Surface(color = MaterialTheme.colorScheme.surfaceContainer) {
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Key(stringResource(R.string.key_esc)) { session.key("\u001b") }
            Key(stringResource(R.string.key_tab)) { session.key("\t") }
            Key(stringResource(R.string.key_ctrl), on = session.ctrl) { session.ctrl = !session.ctrl }
            for (sign in listOf("~", "|", "/", "-")) Key(sign) { session.key(sign) }
            Key("←", said = stringResource(R.string.key_left)) { session.key("D", cursor = true) }
            Key("↓", said = stringResource(R.string.key_down)) { session.key("B", cursor = true) }
            Key("↑", said = stringResource(R.string.key_up)) { session.key("A", cursor = true) }
            Key("→", said = stringResource(R.string.key_right)) { session.key("C", cursor = true) }
            IconButton(onClick = session::paste) { Icon(Icons.Outlined.ContentPaste, stringResource(R.string.paste)) }
            IconButton(onClick = session::hideKeyboard) { Icon(Icons.Outlined.KeyboardHide, stringResource(R.string.hide_keyboard)) }
        }
    }
}

/** One key of the row; on, it is held for the next key, and says so. */
@Composable
private fun Key(label: String, on: Boolean? = null, said: String? = null, onClick: () -> Unit) {
    TextButton(
        onClick = onClick,
        colors = if (on == true) ButtonDefaults.filledTonalButtonColors() else ButtonDefaults.textButtonColors(),
        contentPadding = PaddingValues(horizontal = 10.dp),
        modifier = Modifier.defaultMinSize(minWidth = 44.dp).semantics {
            if (said != null) contentDescription = said
            if (on != null) selected = on
        },
    ) { Text(label, fontFamily = FontFamily.Monospace) }
}

/**
 * The shell beside a thread's conversation, over it: going back leaves the shell running on the host, to come back to
 * with its recent output; More › End Terminal ends it there. One that exited starts again on Restart (ShellSheet).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ShellScreen(store: Store, vm: Conversation, shell: String, onClose: () -> Unit) {
    var ending by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    // Counts starts, so Restart attaches anew, which starts the shell again.
    var run by remember(shell) { mutableIntStateOf(0) }
    var exited by remember(shell) { mutableStateOf(false) }
    val watching = vm.watching
    val io = remember(shell) { vm.shellIO(shell) }
    BackHandler(onBack = onClose)
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.terminal)) },
                navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    if (exited) {
                        IconButton(enabled = !watching, onClick = {
                            exited = false
                            run++
                        }) { Icon(Icons.Outlined.Refresh, stringResource(R.string.restart)) }
                    }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                        DropdownMenu(menu, { menu = false }) {
                            Item(stringResource(R.string.end_terminal), Icons.Outlined.Cancel, enabled = !watching, danger = true) {
                                menu = false
                                ending = true
                            }
                        }
                    }
                },
            )
        },
    ) { padding ->
        key(run) { TerminalPane(io, store, watching, Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize()) { exited = true } }
    }
    if (ending) {
        AlertDialog(
            onDismissRequest = { ending = false },
            title = { Text(stringResource(R.string.end_terminal_title)) },
            text = { Text(stringResource(R.string.terminal_ends_shell)) },
            confirmButton = {
                TextButton(onClick = {
                    ending = false
                    vm.endShell(shell)
                    onClose()
                }) { Text(stringResource(R.string.end_terminal), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { ending = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}
