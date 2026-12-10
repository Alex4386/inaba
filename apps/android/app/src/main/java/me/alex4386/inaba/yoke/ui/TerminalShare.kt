package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.BackHand
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.SmartToy
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import inaba.v1.Host
import inaba.v1.Terminal
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.ShareActions
import me.alex4386.inaba.yoke.thread.ShareMode
import me.alex4386.inaba.yoke.thread.mode
import me.alex4386.inaba.yoke.thread.shown

// A terminal shared with a thread's agent: the banner over it, the thread picker, and a thread's card for the host
// terminals shared with it. The web's terminal-share.tsx; Inaba Yoke's TerminalShare.swift.

/** Over a terminal shared with an agent: who has it, what the agent last did, and, for one who may, taking it back. */
@Composable
internal fun ShareBanner(share: Host.TerminalShare?, actions: ShareActions?) {
    val mode = share.mode ?: return
    val thread = share!!.threadTitle.ifEmpty { stringResource(R.string.this_thread) }
    val said = stringResource(
        when (mode) {
            ShareMode.PERSON -> R.string.you_have_it_back
            ShareMode.AGENT -> R.string.agent_has_terminal
            ShareMode.IDLE -> R.string.shared_with_thread_agent
        },
        thread,
    )
    val text = if (mode != ShareMode.PERSON && share.agentAction.isNotEmpty()) "$said · ${share.agentAction}" else said
    Banner(if (mode == ShareMode.PERSON) Icons.Outlined.BackHand else Icons.Outlined.SmartToy, text) {
        if (actions != null) {
            if (mode == ShareMode.PERSON) TextButton(onClick = actions.giveBack) { Text(stringResource(R.string.give_back)) }
            else TextButton(onClick = actions.hold) { Text(stringResource(R.string.take_back)) }
            TextButton(onClick = actions.stop) { Text(stringResource(R.string.stop_sharing)) }
        }
    }
}

/**
 * Picks a thread on the host to share a terminal with: one whose agent holds a conversation. One someone else drives
 * is refused by the host, which says so.
 */
@Composable
internal fun ShareThreadDialog(threads: List<Host.Thread>, onPick: (String) -> Unit, onDismiss: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.share_pick_title)) },
        text = {
            Column {
                Text(stringResource(if (threads.isEmpty()) R.string.share_no_threads else R.string.share_pick_help))
                LazyColumn(Modifier.heightIn(max = 360.dp).padding(top = 8.dp)) {
                    items(threads, key = { it.id }) { t ->
                        ListItem(
                            onClick = {
                                onDismiss()
                                onPick(t.id)
                            },
                            leadingContent = { Icon(Icons.Outlined.SmartToy, null) },
                        ) { Text(t.title.ifEmpty { t.provider }, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                    }
                }
            }
        },
        confirmButton = {},
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

/**
 * The host terminals shared with the thread's agent. They are their owners' own windows, outside the thread, so the
 * thread says they are there: their owner opens or stops one, anyone else watches it, full screen at its owner's size.
 */
@Composable
internal fun SharedTerminals(store: Store, vm: Conversation, onOpen: (String) -> Unit) {
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(vm) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                vm.loadSharedTerminals()
                delay(10_000)
            }
        }
    }
    var watching by remember { mutableStateOf<Terminal.HostTerminal?>(null) }
    for (term in vm.sharedTerminals) {
        val mine = vm.me?.id?.let { it == term.share.ownerId } == true
        val owner = vm.people.find { it.userId == term.share.ownerId }?.name
        val text = when {
            mine -> stringResource(R.string.your_terminal_shared, term.shown)
            owner != null -> stringResource(R.string.their_terminal_shared, owner, term.shown)
            else -> stringResource(R.string.someones_terminal_shared, term.shown)
        }
        Banner(Icons.Outlined.Terminal, text) {
            if (mine) {
                TextButton(onClick = { onOpen(term.id) }) { Text(stringResource(R.string.open)) }
                TextButton(onClick = { vm.stopSharing(term) }) { Text(stringResource(R.string.stop_sharing)) }
            } else TextButton(onClick = { watching = term }) { Text(stringResource(R.string.watch)) }
        }
    }
    watching?.let { WatchTerminalDialog(store, vm, it) { watching = null } }
}

/** Someone's host terminal shared with the thread, watched full screen: drawn at its owner's size and fitted, never typed into. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WatchTerminalDialog(store: Store, vm: Conversation, term: Terminal.HostTerminal, onDismiss: () -> Unit) {
    val key = "watch:${term.id}"
    var ended by remember { mutableStateOf(false) }
    Dialog(onDismissRequest = {
        vm.terminals.close(key)
        onDismiss()
    }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        val colors = terminalBarColors(store)
        Scaffold(
            containerColor = colors.containerColor,
            topBar = {
                TopAppBar(
                    colors = colors,
                    title = { Text(term.shown, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                    navigationIcon = {
                        IconButton(onClick = {
                            vm.terminals.close(key)
                            onDismiss()
                        }) { Icon(Icons.Outlined.Close, stringResource(R.string.close)) }
                    },
                )
            },
        ) { padding ->
            if (ended) {
                Text(stringResource(R.string.no_longer_shared), Modifier.padding(padding).padding(24.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else {
                TerminalPane(vm.terminals, key, { vm.watchIO(term.id) }, store, watching = true, Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize()) { ended = true }
            }
        }
    }
}
