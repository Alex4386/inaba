package me.alex4386.inaba.yoke.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.content.res.Configuration
import android.graphics.Typeface
import android.text.TextPaint
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.ScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.isSystemInDarkTheme
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.outlined.BackHand
import androidx.compose.material.icons.outlined.Cancel
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.SmartToy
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
import androidx.compose.material3.TopAppBarColors
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.Key as KeyCode
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.max
import androidx.compose.ui.unit.sp
import androidx.core.net.toUri
import androidx.core.view.WindowCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import kotlin.math.abs
import kotlin.math.ceil
import kotlinx.coroutines.awaitCancellation
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import inaba.v1.Host
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.ShareActions
import me.alex4386.inaba.yoke.thread.TerminalIO
import me.alex4386.inaba.yoke.thread.TerminalSession
import me.alex4386.inaba.yoke.thread.TerminalSessions
import me.alex4386.inaba.yoke.thread.TerminalTheme
import org.connectbot.terminal.SelectionController
import org.connectbot.terminal.Terminal
import org.connectbot.terminal.VTermKey

/** The terminals' colors as Settings has them. The app follows the system, so Follow Global and System are alike here today, as on iOS. */
@Composable
private fun terminalPalette(store: Store): TerminalTheme.Palette {
    val system = isSystemInDarkTheme()
    val dark = store.terminalTheme.dark(app = system, system = system)
    return remember(dark) { TerminalTheme.palette(dark) }
}

/**
 * The colors of a top bar over a terminal: the terminal's own, so the two read as one, as the iPhone's bar floats over
 * its terminal. The status bar's icons follow while it is up, as a dark terminal may sit in a light app.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun terminalBarColors(store: Store): TopAppBarColors {
    val palette = terminalPalette(store)
    val (background, text) = Color(palette.background) to Color(palette.foreground)
    val light = palette.foreground == TerminalTheme.palette(false).foreground
    val (window, view) = LocalActivity.current?.window to LocalView.current
    DisposableEffect(window, light) {
        val bars = window?.let { WindowCompat.getInsetsController(it, view) }
        val was = bars?.isAppearanceLightStatusBars
        bars?.isAppearanceLightStatusBars = light
        onDispose { if (was != null) bars.isAppearanceLightStatusBars = was }
    }
    return TopAppBarDefaults.topAppBarColors(
        containerColor = background, scrolledContainerColor = background,
        navigationIconContentColor = text, titleContentColor = text, subtitleContentColor = text, actionIconContentColor = text,
    )
}

/**
 * A terminal on the host: output streams in, and what is typed, and the screen's size, go back to it. A thread's
 * terminal (THREAD_MODE_TERMINAL), a shell beside a thread or one of the host's own; TerminalPane.swift.
 * Drawn by ConnectBot's terminal for Compose (termlib, over libvterm), as SwiftTerm draws the iPhone's: held down, text
 * is selected, to copy or share; a link opens on a tap; two fingers magnify it for as long as they are down.
 * Watched, it is drawn at the driver's size, which may be more than fits: then a drag moves it about (pan).
 * The terminal is kept in sessions under key, so what it drew outlives this screen: closing it there makes the next one.
 * Ends above the keyboard, with a row of the keys a phone's keyboard lacks. Inside a Scaffold, consume its padding first.
 * Shared with a thread's agent, a banner over it says who has it, with what shareActions gives one who may take it back;
 * onShare hears the share as the stream says it.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class, ExperimentalLayoutApi::class)
@Composable
internal fun TerminalPane(
    sessions: TerminalSessions<TerminalSession>, key: String, io: () -> TerminalIO,
    store: Store, watching: Boolean, modifier: Modifier = Modifier,
    shareActions: (Host.TerminalShare) -> ShareActions? = { null }, onShare: (Host.TerminalShare?) -> Unit = {},
    onExit: () -> Unit,
) {
    val context = LocalContext.current.applicationContext
    val clipboard = remember(context) { context.getSystemService(ClipboardManager::class.java) }
    val exit by rememberUpdatedState(onExit)
    val (exitedText, notSentText) = stringResource(R.string.process_exited) to stringResource(R.string.input_not_sent)
    val palette = terminalPalette(store)
    val session = remember(sessions, key, sessions.runs) {
        sessions.session(key) {
            TerminalSession(io(), sessions.scope, exitedText, notSentText) { clipboard.setPrimaryClip(ClipData.newPlainText(null, it)) }.also {
                it.watching = watching
                it.paint(palette)
            }
        }
    }
    DisposableEffect(session) { onDispose(session.drawn()) }
    LaunchedEffect(session, watching) { session.watching = watching }
    LaunchedEffect(session, palette) { session.paint(palette) }
    // Again for one kept through a rotation, whose screen is new and has not heard.
    LaunchedEffect(session, session.exited) { if (session.exited) exit() }
    val share = session.share
    val heard by rememberUpdatedState(onShare)
    LaunchedEffect(session, share) { heard(share) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // The stream stops in the background and when the screen goes; back in front it attaches again, which replays the recent output.
    LaunchedEffect(session) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            session.shown()
            try {
                awaitCancellation()
            } finally {
                session.hidden()
            }
        }
    }
    // Put down by the row's key, the keyboard stays down until the terminal is tapped.
    var keyboard by remember { mutableStateOf(true) }
    val paste = {
        clipboard.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.let { session.paste(it.toString()) }
        Unit
    }
    var selection by remember { mutableStateOf<SelectionController?>(null) }
    // A keyboard's Ctrl+Shift+C and Ctrl+Shift+V copy and paste, as a desktop Linux terminal's; the rest of its keys,
    // Ctrl and Alt with them, the terminal (libvterm) turns into what a shell expects.
    val shortcut = { e: androidx.compose.ui.input.key.KeyEvent ->
        val copy = e.key == KeyCode.C
        if (!e.isCtrlPressed || !e.isShiftPressed || (!copy && e.key != KeyCode.V)) false else {
            if (e.type == KeyEventType.KeyDown) {
                if (!copy) paste()
                else selection?.takeIf { it.isSelectionActive }?.let { s ->
                    clipboard.setPrimaryClip(ClipData.newPlainText(null, s.copySelection()))
                    s.clearSelection()
                }
            }
            true
        }
    }
    val (background, text) = Color(palette.background) to Color(palette.foreground)
    Column(modifier.background(background).imePadding()) {
        ShareBanner(share, share?.let(shareActions))
        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().padding(horizontal = 4.dp)) {
            // Someone else drives: nothing is typed, and the screen is drawn at the driver's size (rows, then columns).
            val driver = session.driver.takeIf { watching }
            val density = LocalDensity.current
            // The terminal fits a driver's screen by a text size it reckons without the system's font scale, yet draws
            // with it: under a scale of its own the screen would not fit. So the scale goes into the sizes it is given.
            val unscaled = remember(density) { Density(density.density) }
            val (across, down) = rememberScrollState() to rememberScrollState()
            // Where the cursor is, mostly.
            LaunchedEffect(down.maxValue) { down.scrollTo(down.maxValue) }
            // The driver's screen shrinks to fit only as far as it can be read; wider or taller than that, it is moved about.
            val room = if (driver == null) Modifier.fillMaxSize() else {
                val cell = remember(density) { cell(WATCHED_SIZE * density.fontScale * density.density) }
                val (width, height) = with(density) { (cell.width * driver.second).toDp() to (cell.height * driver.first).toDp() }
                Modifier.pan(across, down).horizontalScroll(across, enabled = false).verticalScroll(down, enabled = false)
                    .size(max(maxWidth, width), max(maxHeight, height))
            }
            Box(room) {
                CompositionLocalProvider(LocalDensity provides if (driver == null) density else unscaled) {
                    val size = if (driver == null) TEXT_SIZE.sp else (TEXT_SIZE * density.fontScale).sp
                    Terminal(
                        terminalEmulator = session.emulator,
                        initialFontSize = size,
                        // A driver's screen smaller than this one is not blown up to fill it.
                        maxFontSize = if (driver == null) 30.sp else size,
                        backgroundColor = background,
                        foregroundColor = text,
                        keyboardEnabled = !watching,
                        showSoftKeyboard = keyboard,
                        onTerminalTap = { keyboard = true },
                        forcedSize = driver,
                        modifierManager = session.modifiers,
                        onHyperlinkClick = { url ->
                            val uri = url.toUri()
                            if (uri.scheme == "http" || uri.scheme == "https") runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, uri).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
                        },
                        onPasteRequest = paste,
                        onSelectionControllerAvailable = { selection = it },
                        onInterceptKey = shortcut,
                    )
                }
            }
            // Until output flows, and after a break while it attaches again.
            if (!session.attached) LoadingIndicator(Modifier.align(Alignment.Center), color = text)
        }
        // With the keyboard, as the bar SwiftTerm puts over the iPhone's.
        if (!watching && WindowInsets.isImeVisible && !hardwareKeyboard()) TerminalKeys(session, paste) { keyboard = false }
    }
}

/** A keyboard is attached (a Bluetooth one, a tablet's or a Chromebook's), whose own keys make a row of them needless. */
@Composable
internal fun hardwareKeyboard(): Boolean = LocalConfiguration.current.hardKeyboardHidden == Configuration.HARDKEYBOARDHIDDEN_NO

/** The terminals' text, in sp; and the least a driver's screen is shrunk to before it is moved about instead. */
private const val TEXT_SIZE = 13f
private const val WATCHED_SIZE = 9f

/** A cell of the terminal's text at a size in pixels, as the terminal measures one (calculateDimensions in termlib's Terminal.kt). */
private fun cell(textSize: Float): Size {
    val paint = TextPaint().apply {
        typeface = Typeface.MONOSPACE
        this.textSize = textSize
    }
    return Size(paint.measureText("M"), ceil(paint.fontMetrics.descent - paint.fontMetrics.ascent))
}

/**
 * A drag moves what is larger than its place, across or down as it began. The terminal under it takes every drag for
 * its scrollback, so this one is taken first, on the way down to it; one that has nowhere to go is left to it, as is
 * a finger held still, which selects, and two, which magnify.
 * shortcut: no fling, the drag stops with the finger; give it one should a watched screen feel stiff.
 */
private fun Modifier.pan(across: ScrollState, down: ScrollState) = pointerInput(across, down) {
    awaitEachGesture {
        val first = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
        var moved = Offset.Zero
        var take: ((Offset) -> Float)? = null
        while (true) {
            val event = awaitPointerEvent(PointerEventPass.Initial)
            val change = event.changes.firstOrNull { it.id == first.id } ?: break
            if (!change.pressed || event.changes.count { it.pressed } > 1) break
            val taking = take
            if (taking != null) {
                taking(change.positionChange())
                change.consume()
                continue
            }
            if (change.uptimeMillis - first.uptimeMillis >= viewConfiguration.longPressTimeoutMillis) break
            moved += change.positionChange()
            if (moved.getDistance() < viewConfiguration.touchSlop) continue
            val begun: (Offset) -> Float = if (abs(moved.x) > abs(moved.y)) ({ across.dispatchRawDelta(-it.x) }) else ({ down.dispatchRawDelta(-it.y) })
            if (begun(moved) == 0f) break
            take = begun
            change.consume()
        }
    }
}

/**
 * The keys a phone's keyboard lacks, in a row over it: Esc, Tab, Ctrl for the next key, the signs a shell wants, the
 * arrows, Paste and the way to put the keyboard down. SwiftTerm's own accessory bar gives the iPhone these.
 */
@Composable
private fun TerminalKeys(session: TerminalSession, onPaste: () -> Unit, onHide: () -> Unit) {
    val modifiers = session.modifiers
    Surface(color = MaterialTheme.colorScheme.surfaceContainer) {
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Key(stringResource(R.string.key_esc)) { session.key(VTermKey.ESCAPE) }
            Key(stringResource(R.string.key_tab)) { session.key(VTermKey.TAB) }
            Key(stringResource(R.string.key_ctrl), on = modifiers.ctrl) { modifiers.ctrl = !modifiers.ctrl }
            for (sign in "~|/-") Key(sign.toString()) { session.type(sign) }
            Key("←", said = stringResource(R.string.key_left)) { session.key(VTermKey.LEFT) }
            Key("↓", said = stringResource(R.string.key_down)) { session.key(VTermKey.DOWN) }
            Key("↑", said = stringResource(R.string.key_up)) { session.key(VTermKey.UP) }
            Key("→", said = stringResource(R.string.key_right)) { session.key(VTermKey.RIGHT) }
            IconButton(onClick = onPaste) { Icon(Icons.Outlined.ContentPaste, stringResource(R.string.paste)) }
            IconButton(onClick = onHide) { Icon(Icons.Outlined.KeyboardHide, stringResource(R.string.hide_keyboard)) }
        }
    }
}

/** One key of the row; on, it is held for the next key, and says so. */
@Composable
internal fun Key(label: String, on: Boolean? = null, said: String? = null, onClick: () -> Unit) {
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
    var exited by remember(shell) { mutableStateOf(false) }
    // Whether it is handed to an agent, as its stream says; null for a host from before sharing.
    var share by remember(shell) { mutableStateOf<Host.TerminalShare?>(null) }
    var picking by remember { mutableStateOf(false) }
    val watching = vm.watching
    val key = Conversation.shellKey(shell)
    val colors = terminalBarColors(store)
    BackHandler(onBack = onClose)
    Scaffold(
        containerColor = colors.containerColor,
        topBar = {
            TopAppBar(
                colors = colors,
                title = { Text(stringResource(R.string.terminal)) },
                navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    if (exited) {
                        // Attaching anew starts the shell again.
                        IconButton(enabled = !watching, onClick = {
                            exited = false
                            vm.terminals.restart(key)
                        }) { Icon(Icons.Outlined.Refresh, stringResource(R.string.restart)) }
                    }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                        DropdownMenu(menu, { menu = false }) {
                            // Only the driver hands it over or takes it back, as the host holds it to.
                            share?.takeIf { !watching && !exited }?.let { now ->
                                val actions = vm.shellShareActions(shell, now)
                                val then = { action: () -> Unit -> { menu = false; action() } }
                                if (now.threadId.isEmpty()) {
                                    Item(stringResource(R.string.hand_to_this_agent), Icons.Outlined.SmartToy, onClick = then { vm.shareShell(shell, vm.threadId) })
                                    Item(stringResource(R.string.hand_to_other_agent), Icons.Outlined.SmartToy, onClick = then { picking = true })
                                } else {
                                    if (now.holder == Host.TerminalHolder.TERMINAL_HOLDER_PERSON) Item(stringResource(R.string.give_back), Icons.Outlined.SmartToy, onClick = then(actions.giveBack))
                                    else Item(stringResource(R.string.take_back), Icons.Outlined.BackHand, onClick = then(actions.hold))
                                    Item(stringResource(R.string.stop_sharing), Icons.Outlined.Close, onClick = then(actions.stop))
                                }
                            }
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
        TerminalPane(
            vm.terminals, key, { vm.shellIO(shell) }, store, watching, Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize(),
            shareActions = { if (watching) null else vm.shellShareActions(shell, it) }, onShare = { share = it },
        ) { exited = true }
    }
    if (picking) ShareThreadDialog(vm.shareable, onPick = { vm.shareShell(shell, it) }) { picking = false }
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
