package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.Undo
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.SmartToy
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.style.TextOverflow
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import inaba.v1.Terminal
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.HostTerminals
import me.alex4386.inaba.yoke.thread.shown

// The host's own terminals: their rows at the end of the host's list, a terminal's menu and dialogs, and its screen.
// Inaba Yoke's HostTerminals.swift (HostTerminalMenu, HostTerminalDialogs, HostTerminalScreen) and ThreadsList.swift's Terminals section.

/** Reads the host's terminals every few seconds while the screen is up, as the threads list is read (ThreadsList.swift's live). */
@Composable
internal fun LiveHostTerminals(terminals: HostTerminals) {
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(terminals) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                terminals.load()
                delay(3_000)
            }
        }
    }
}

/** One of the host's terminals in its list: its name, greyed once its shell exited; held down, its menu. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostTerminalRow(terminals: HostTerminals, terminal: Terminal.HostTerminal, onOpen: () -> Unit, onRename: () -> Unit, onClose: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val exited = if (terminal.exited) stringResource(R.string.exited) else ""
    Box {
        ListItem(
            onClick = onOpen,
            onLongClick = { menu = true },
            onLongClickLabel = stringResource(R.string.more),
            modifier = Modifier.semantics { if (terminal.exited) stateDescription = exited },
            leadingContent = { Icon(Icons.Outlined.Terminal, null) },
            // Shared with a thread's agent.
            trailingContent = if (terminal.hasShare()) ({ Icon(Icons.Outlined.SmartToy, stringResource(R.string.shared_with_an_agent)) }) else null,
        ) {
            Text(terminal.shown, maxLines = 1, overflow = TextOverflow.Ellipsis, color = if (terminal.exited) MaterialTheme.colorScheme.onSurfaceVariant else Color.Unspecified)
        }
        DropdownMenu(menu, { menu = false }) { HostTerminalMenu(terminals, terminal, { menu = false }, onRename, onClose) }
    }
}

/** A terminal's menu items: in its row's menu and its screen's. */
@Composable
internal fun HostTerminalMenu(terminals: HostTerminals, terminal: Terminal.HostTerminal, onDismiss: () -> Unit, rename: () -> Unit, close: () -> Unit) {
    val then = { action: () -> Unit -> { onDismiss(); action() } }
    Item(stringResource(R.string.rename_ellipsis), Icons.Outlined.Edit, onClick = then(rename))
    if (terminal.name.isNotEmpty()) {
        Item(stringResource(R.string.use_shell_title), Icons.AutoMirrored.Outlined.Undo, onClick = then { terminals.rename(terminal, "") })
    }
    if (!terminal.exited) Item(stringResource(R.string.share_with_agent), Icons.Outlined.SmartToy, onClick = then { terminals.sharing = terminal })
    if (terminal.hasShare()) Item(stringResource(R.string.stop_sharing), Icons.Outlined.Close, onClick = then { terminals.share(terminal.id, "") })
    Item(stringResource(R.string.close_terminal), Icons.Outlined.Close, danger = true, onClick = then(close))
}

/** Asks for a terminal's new name, and before ending one whose shell still runs; an exited one closes at once. And says what went wrong. */
@Composable
internal fun HostTerminalDialogs(
    terminals: HostTerminals,
    renaming: Terminal.HostTerminal?, onRenaming: (Terminal.HostTerminal?) -> Unit,
    closing: Terminal.HostTerminal?, onClosing: (Terminal.HostTerminal?) -> Unit,
    onClosed: () -> Unit = {},
) {
    renaming?.let { t ->
        var name by rememberSaveable(t.id) { mutableStateOf(t.shown) }
        AlertDialog(
            onDismissRequest = { onRenaming(null) },
            title = { Text(stringResource(R.string.rename_terminal)) },
            text = { OutlinedTextField(name, { name = it }, label = { Text(stringResource(R.string.name)) }, singleLine = true, modifier = Modifier.fillMaxWidth()) },
            confirmButton = {
                TextButton(onClick = {
                    onRenaming(null)
                    terminals.rename(t, name.trim())
                }) { Text(stringResource(R.string.rename)) }
            },
            dismissButton = { TextButton(onClick = { onRenaming(null) }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    val close = { t: Terminal.HostTerminal ->
        onClosing(null)
        terminals.close(t)
        onClosed()
    }
    LaunchedEffect(closing) { closing?.takeIf { it.exited }?.let(close) }
    closing?.takeIf { !it.exited }?.let { t ->
        AlertDialog(
            onDismissRequest = { onClosing(null) },
            title = { Text(stringResource(R.string.close_terminal_title)) },
            text = { Text(stringResource(R.string.terminal_ends_shell)) },
            confirmButton = { TextButton(onClick = { close(t) }) { Text(stringResource(R.string.close_terminal), color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { onClosing(null) }) { Text(stringResource(R.string.keep)) } },
        )
    }
    terminals.sharing?.let { t -> ShareThreadDialog(terminals.shareable, onPick = { terminals.share(t.id, it) }) { terminals.sharing = null } }
    terminals.problem?.let {
        AlertDialog(
            onDismissRequest = { terminals.problem = null },
            title = { Text(stringResource(R.string.something_went_wrong)) },
            text = { Text(it) },
            confirmButton = { TextButton(onClick = { terminals.problem = null }) { Text(stringResource(R.string.ok)) } },
        )
    }
}

/**
 * One of the host's terminals, filling the screen. Leaving it leaves the shell running; coming back attaches again and
 * replays the recent output (HostTerminalScreen).
 */
// shortcut: a host terminal's seat is not taken or watched here (a thread's is), as on iOS: a browser driving the same
// terminal and yoke each set its size; take that seat as the thread's is.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun HostTerminalScreen(store: Store, terminals: HostTerminals, id: String, onBack: () -> Unit) {
    LiveHostTerminals(terminals)
    // As the list last read it: its name and whether it exited change while it is open. One that has left the list,
    // closed elsewhere, stays as it was last read; one the list has not had yet is known by its id, enough to rename and close it.
    var known by remember(id) { mutableStateOf(Terminal.HostTerminal.newBuilder().setId(id).build()) }
    val listed = terminals.list.find { it.id == id }
    if (listed != null) SideEffect { known = listed }
    val current = listed ?: known
    var renaming by remember { mutableStateOf<Terminal.HostTerminal?>(null) }
    var closing by remember { mutableStateOf<Terminal.HostTerminal?>(null) }
    var menu by remember { mutableStateOf(false) }
    val colors = terminalBarColors(store)
    Scaffold(
        containerColor = colors.containerColor,
        topBar = {
            TopAppBar(
                colors = colors,
                title = { Text(current.shown.ifEmpty { stringResource(R.string.terminal) }, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                navigationIcon = { IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                        DropdownMenu(menu, { menu = false }) { HostTerminalMenu(terminals, current, { menu = false }, { renaming = current }, { closing = current }) }
                    }
                },
            )
        },
    ) { padding ->
        TerminalPane(
            terminals.sessions, id, { terminals.io(id) }, store, watching = false, Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize(),
            shareActions = { terminals.shareActions(id, it.threadId) },
        ) {}
    }
    HostTerminalDialogs(terminals, renaming, { renaming = it }, closing, { closing = it }, onClosed = onBack)
}
