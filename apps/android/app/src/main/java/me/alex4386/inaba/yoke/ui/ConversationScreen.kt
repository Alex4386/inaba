package me.alex4386.inaba.yoke.ui

import androidx.activity.compose.LocalActivity
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.ArrowDownward
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SmallExtendedFloatingActionButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import inaba.v1.Host
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.ThreadState
import me.alex4386.inaba.yoke.thread.hasFailed
import me.alex4386.inaba.yoke.thread.isArchived
import me.alex4386.inaba.yoke.thread.isPinned
import me.alex4386.inaba.yoke.thread.isWorking
import me.alex4386.inaba.yoke.thread.state

/** Past this the length is shown, and past the most an agent takes in one prompt it is not sent (ComposerInput.swift). */
private const val WARN_CHARS = 50_000
private const val MAX_CHARS = 200_000

/**
 * One thread's conversation, as Google Messages lays a chat out: a list read from the bottom, the newest at the foot,
 * and a pill-shaped box to write in under it. Inaba Yoke's ConversationScreen.swift, Transcript.swift and Composer.swift.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun ConversationScreen(app: YokeApp, hostId: String, threadId: String, clientId: String, onBack: () -> Unit) {
    val vm = viewModel { Conversation(app, hostId, threadId, clientId) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // The stream stops in the background and takes up again after the last event on return.
    LaunchedEffect(vm) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { vm.run() } }
    LifecycleResumeEffect(vm) {
        vm.active = true
        onPauseOrDispose { vm.active = false }
    }
    val activity = LocalActivity.current
    // Leaving for Home while the agent works; not a rotation, which stops the activity to start it again, nor going back
    // to the list, which stops this screen while the activity goes on.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) {
        if (activity?.isChangingConfigurations != true && (activity as? LifecycleOwner)?.lifecycle?.currentState?.isAtLeast(Lifecycle.State.STARTED) != true) vm.carry()
    }
    val steady = vm.steady
    val thread = vm.thread
    var renaming by remember { mutableStateOf(false) }
    var ending by remember { mutableStateOf(false) }
    Scaffold(
        topBar = {
            TopAppBar(
                title = {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        if (thread?.isWorking == true) {
                            LoadingIndicator(Modifier.size(20.dp))
                        } else if (thread?.hasFailed == true) {
                            Icon(Icons.Outlined.ErrorOutline, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.error)
                        }
                        Text(steady?.let { it.title.ifEmpty { it.provider } }.orEmpty(), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                },
                subtitle = {
                    if (thread != null) {
                        Text(
                            listOfNotNull(vm.project?.name, stateText(thread)).joinToString(" · "), maxLines = 1, overflow = TextOverflow.Ellipsis,
                            color = if (thread.hasFailed) MaterialTheme.colorScheme.error else Color.Unspecified,
                        )
                    }
                },
                navigationIcon = { IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = { if (steady != null) ThreadMenu(steady, vm, onRename = { renaming = true }, onEnd = { ending = true }) },
            )
        },
        bottomBar = { if (steady != null) Composer(vm, steady) },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            vm.seat?.takeIf { !it.mine }?.let { WatchingBanner(vm, it) }
            vm.loadError?.takeIf { vm.failures > 1 }?.let { error ->
                Banner(Icons.Outlined.WarningAmber, error) { TextButton(onClick = vm::retry) { Text(stringResource(R.string.try_again)) } }
            }
            Transcript(vm, Modifier.weight(1f))
        }
    }
    vm.problem?.let {
        AlertDialog(
            onDismissRequest = { vm.problem = null },
            title = { Text(stringResource(R.string.something_went_wrong)) },
            text = { Text(it) },
            confirmButton = { TextButton(onClick = { vm.problem = null }) { Text(stringResource(R.string.ok)) } },
        )
    }
    if (renaming && steady != null) {
        var title by rememberSaveable { mutableStateOf(steady.title) }
        AlertDialog(
            onDismissRequest = { renaming = false },
            title = { Text(stringResource(R.string.rename_thread)) },
            text = { OutlinedTextField(title, { title = it }, singleLine = true, modifier = Modifier.fillMaxWidth()) },
            confirmButton = {
                TextButton(onClick = {
                    renaming = false
                    vm.update { setTitle(title.trim()) }
                }) { Text(stringResource(R.string.rename)) }
            },
            dismissButton = { TextButton(onClick = { renaming = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    if (ending && steady != null) {
        AlertDialog(
            onDismissRequest = { ending = false },
            title = { Text(stringResource(R.string.end_title, steady.title.ifEmpty { steady.provider })) },
            text = { Text(stringResource(R.string.end_message)) },
            confirmButton = {
                TextButton(onClick = {
                    ending = false
                    vm.end(onBack)
                }) { Text(stringResource(R.string.end_thread), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { ending = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

/** One line on what the thread is doing now, or how it was left. */
@Composable
internal fun stateText(t: Host.Thread): String = when (val s = t.state) {
    ThreadState.Asks -> stringResource(R.string.state_asks)
    is ThreadState.Working -> s.what.ifEmpty { stringResource(R.string.working) }
    is ThreadState.Waiting -> if (s.more > 0) stringResource(R.string.state_waiting_more, s.what, s.more) else stringResource(R.string.state_waiting, s.what)
    is ThreadState.Background -> pluralStringResource(R.plurals.state_background, s.n, s.n)
    ThreadState.Failed -> stringResource(R.string.state_failed)
    ThreadState.InTerminal -> stringResource(R.string.state_in_terminal)
    ThreadState.Done -> stringResource(R.string.state_done)
    ThreadState.NotStarted -> stringResource(R.string.state_not_started)
}

@Composable
private fun ThreadMenu(steady: Host.Thread, vm: Conversation, onRename: () -> Unit, onEnd: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
        DropdownMenu(open, { open = false }) {
            DropdownMenuItem(text = { Text(stringResource(R.string.rename_ellipsis)) }, onClick = {
                open = false
                onRename()
            })
            val pinned = steady.isPinned
            DropdownMenuItem(text = { Text(stringResource(if (pinned) R.string.unpin else R.string.pin)) }, onClick = {
                open = false
                vm.update { setPinned(!pinned) }
            })
            val archived = steady.isArchived
            DropdownMenuItem(text = { Text(stringResource(if (archived) R.string.unarchive else R.string.archive)) }, onClick = {
                open = false
                vm.update { setArchived(!archived) }
            })
            DropdownMenuItem(
                text = { Text(stringResource(R.string.end_thread_ellipsis), color = if (vm.watching) Color.Unspecified else MaterialTheme.colorScheme.error) },
                enabled = !vm.watching,
                onClick = {
                    open = false
                    onEnd()
                },
            )
        }
    }
}

@Composable
private fun Banner(icon: androidx.compose.ui.graphics.vector.ImageVector, text: String, action: @Composable () -> Unit) {
    Surface(color = MaterialTheme.colorScheme.secondaryContainer, modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.padding(start = 16.dp, end = 8.dp, top = 4.dp, bottom = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            Icon(icon, null, Modifier.size(18.dp))
            Text(text, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f).padding(vertical = 8.dp))
            action()
        }
    }
}

/** Who drives the thread instead, and the way in when there is one. */
@Composable
private fun WatchingBanner(vm: Conversation, seat: me.alex4386.inaba.yoke.thread.Seat) {
    val scope = rememberCoroutineScope()
    var taking by remember { mutableStateOf(false) }
    val text = stringResource(if (!seat.taken) R.string.watching_free else if (seat.byAnotherUser) R.string.watching_other_user else R.string.watching_other_tab)
    Banner(Icons.Outlined.Visibility, text) {
        // Or admin: a server older than takes_seats leaves it false, yet still lets administrators.
        if (seat.mayTake(vm.host?.takesSeats == true || vm.me?.admin == true)) {
            TextButton(enabled = !taking, onClick = {
                taking = true
                scope.launch {
                    vm.takeControl().join()
                    taking = false
                }
            }) {
                if (taking) {
                    CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                    Spacer(Modifier.size(8.dp))
                }
                Text(stringResource(if (seat.taken) R.string.take_over else R.string.take_control))
            }
        }
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun Transcript(vm: Conversation, modifier: Modifier) {
    val list = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val keyboard = LocalSoftwareKeyboardController.current
    val nearPx = with(LocalDensity.current) { 80.dp.toPx() }
    val near by remember { derivedStateOf { list.firstVisibleItemIndex == 0 && list.firstVisibleItemScrollOffset < nearPx } }
    // Whether the reader keeps to the newest: set when a scroll ends, so new items do not change it.
    var stick by remember { mutableStateOf(true) }
    var behind by remember { mutableStateOf(false) }
    LaunchedEffect(list) { snapshotFlow { list.isScrollInProgress }.collect { if (!it) stick = near } }
    LaunchedEffect(near) { if (near) behind = false }
    // A reversed list keeps its anchor item when one is put in below it, so a new block would stay off screen.
    LaunchedEffect(vm.log.lastSeq) {
        if (stick) {
            if (!list.isScrollInProgress) list.animateScrollToItem(0)
        } else {
            behind = true
        }
    }
    // Older turns as the top nears; a reversed list keeps its place as they come in above.
    LaunchedEffect(list) {
        snapshotFlow { list.layoutInfo.visibleItemsInfo.lastOrNull()?.index to list.layoutInfo.totalItemsCount }.collect { (last, total) ->
            if (last != null && last >= total - 3 && vm.moreAbove && vm.olderError == null) vm.loadOlder()
        }
    }
    val dismissKeyboard = remember {
        object : NestedScrollConnection {
            override fun onPreScroll(available: Offset, source: NestedScrollSource): Offset {
                if (source == NestedScrollSource.UserInput) keyboard?.hide()
                return Offset.Zero
            }
        }
    }
    val log = vm.log
    val blocks = log.blocks
    Box(modifier.fillMaxWidth()) {
        if (blocks.isEmpty() && vm.sending.isEmpty()) {
            Empty(vm)
        } else {
            LazyColumn(
                state = list,
                reverseLayout = true,
                contentPadding = PaddingValues(16.dp),
                // Short conversations sit at the foot, by the box, as in Messages.
                verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.Bottom),
                horizontalAlignment = Alignment.CenterHorizontally,
                modifier = Modifier.fillMaxSize().nestedScroll(dismissKeyboard),
            ) {
                itemsIndexed(vm.sending.reversed(), key = { i, _ -> "sending-${vm.sending.size - 1 - i}" }) { _, s ->
                    Box(Modifier.widthIn(max = 780.dp)) { SendingBubble(s) }
                }
                items(blocks.asReversed(), key = { it.key }) { block ->
                    Box(Modifier.widthIn(max = 780.dp).fillMaxWidth()) {
                        if (block.hasWork()) {
                            WorkLog(block.key, log.items[block.work.turn].turn, block.work.itemsList.map { log.items[it] }, vm)
                        } else {
                            ItemRow(log.items[block.item], vm, block.key)
                        }
                    }
                }
                if (vm.moreAbove) {
                    item(key = "older") {
                        val error = vm.olderError
                        if (error == null) {
                            LoadingIndicator(Modifier.size(32.dp))
                        } else {
                            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                Text(stringResource(R.string.older_failed), style = MaterialTheme.typography.bodyMedium)
                                Text(error, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
                                TextButton(onClick = vm::retryOlder) { Text(stringResource(R.string.try_again)) }
                            }
                        }
                    }
                }
            }
        }
        AnimatedVisibility(
            behind,
            enter = fadeIn() + slideInVertically { it },
            exit = fadeOut() + slideOutVertically { it },
            modifier = Modifier.align(Alignment.BottomCenter).padding(bottom = 16.dp),
        ) {
            SmallExtendedFloatingActionButton(onClick = {
                stick = true
                behind = false
                scope.launch { list.animateScrollToItem(0) }
            }) {
                Icon(Icons.Filled.ArrowDownward, null)
                Spacer(Modifier.size(8.dp))
                Text(stringResource(R.string.jump_to_latest))
            }
        }
    }
    // Sending scrolls to the message, wherever the reader was.
    LaunchedEffect(vm.sending.size) {
        if (vm.sending.isNotEmpty()) {
            stick = true
            list.scrollToItem(0)
        }
    }
}

/** Nothing to show yet: loading, the host out of reach, or no messages. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun Empty(vm: Conversation) {
    Column(Modifier.fillMaxSize().padding(32.dp), verticalArrangement = Arrangement.spacedBy(12.dp, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally) {
        val error = vm.streamError
        val name = vm.host?.name ?: vm.hostId
        when {
            vm.outdated -> {
                Icon(Icons.Outlined.WarningAmber, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(stringResource(R.string.update_host, name), style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
            }
            !vm.loaded && error != null -> {
                Icon(Icons.Outlined.WarningAmber, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(stringResource(if (vm.host?.online == false) R.string.host_offline else R.string.cant_reach, name), style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
                Text(error, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
                Button(onClick = vm::retry) { Text(stringResource(R.string.try_again)) }
            }
            !vm.loaded || vm.moreAbove -> {
                // The last turns held nothing to show: what is above them is.
                LaunchedEffect(vm.log.firstSeq) { vm.loadOlder() }
                LoadingIndicator()
                Text(stringResource(R.string.loading_conversation), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            else -> {
                Text(stringResource(R.string.no_messages), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.no_messages_detail), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

/** The queue, then the box to write in with Stop and Send beside it. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Composer(vm: Conversation, steady: Host.Thread) {
    Column(Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (steady.mode == Host.ThreadMode.THREAD_MODE_TERMINAL) {
            // shortcut: the terminal itself is not drawn here yet; the conversation stays readable, and chat is one tap away.
            Button(onClick = { vm.backToChat() }, enabled = !vm.watching, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.back_to_chat)) }
            return@Column
        }
        if (steady.queueCount > 0) Queue(vm, steady)
        val busy = vm.busy
        val text = vm.draft
        val suggestion = vm.log.suggestions.firstOrNull()?.takeIf { !busy && text.isEmpty() }
        var tooLong by remember { mutableStateOf(false) }
        val send = { interrupt: Boolean ->
            val message = text.ifEmpty { suggestion.orEmpty() }
            when {
                message.isBlank() -> {}
                message.length > MAX_CHARS -> tooLong = true
                else -> {
                    vm.draft = ""
                    vm.send(message, interrupt)
                }
            }
        }
        if (text.length > WARN_CHARS) {
            Text(
                stringResource(R.string.char_count, text.length, MAX_CHARS), style = MaterialTheme.typography.labelMedium,
                color = if (text.length > MAX_CHARS) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                modifier = Modifier.align(Alignment.End).padding(end = 16.dp),
            )
        }
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextField(
                value = text,
                onValueChange = { vm.draft = it },
                enabled = !vm.watching,
                placeholder = {
                    Text(suggestion ?: stringResource(if (busy) R.string.placeholder_busy else R.string.placeholder), maxLines = 2, overflow = TextOverflow.Ellipsis)
                },
                minLines = 1,
                maxLines = 6,
                shape = RoundedCornerShape(28.dp),
                colors = TextFieldDefaults.colors(
                    focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent, disabledIndicatorColor = Color.Transparent,
                    focusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh, unfocusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                    disabledContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                ),
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                keyboardActions = KeyboardActions(onSend = { send(false) }),
                modifier = Modifier.weight(1f),
            )
            if (busy) StopButton(vm, busy)
            SendButton(
                enabled = !vm.watching && (text.isNotBlank() || suggestion != null),
                busy = busy,
                onSend = { send(false) },
                onSendNow = { send(true) },
            )
        }
        if (tooLong) {
            AlertDialog(
                onDismissRequest = { tooLong = false },
                title = { Text(stringResource(R.string.too_long_title)) },
                text = { Text(stringResource(R.string.too_long, MAX_CHARS)) },
                confirmButton = { TextButton(onClick = { tooLong = false }) { Text(stringResource(R.string.ok)) } },
            )
        }
    }
}

/** Messages that wait for the turn to end, in the order they will go. */
@Composable
private fun Queue(vm: Conversation, steady: Host.Thread) {
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh, shape = RoundedCornerShape(22.dp), modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(horizontal = 16.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            steady.queueList.forEach { q ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        if (q.resume) stringResource(R.string.restarted) else q.text.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f),
                    )
                    if (q.attachmentsCount > 0) Icon(Icons.Outlined.AttachFile, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (steady.queuePaused) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(stringResource(R.string.queue_paused), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                    TextButton(onClick = { vm.resumeQueue() }, enabled = !vm.watching) { Text(stringResource(R.string.resume)) }
                }
            }
        }
    }
}

/** Stop asks the agent to stop; pressed again while it has not, it offers to force it. */
@Composable
private fun StopButton(vm: Conversation, busy: Boolean) {
    var asked by remember(busy) { mutableStateOf(false) }
    var confirming by remember { mutableStateOf(false) }
    val label = stringResource(if (asked) R.string.force_stop else R.string.stop)
    FilledTonalIconButton(
        onClick = {
            if (asked) {
                confirming = true
            } else {
                asked = true
                vm.interrupt(force = false)
            }
        },
        enabled = !vm.watching,
        modifier = Modifier.size(56.dp),
    ) { Icon(Icons.Filled.Stop, label) }
    if (confirming) {
        AlertDialog(
            onDismissRequest = { confirming = false },
            title = { Text(stringResource(R.string.not_stopped_title)) },
            text = { Text(stringResource(R.string.not_stopped)) },
            confirmButton = {
                TextButton(onClick = {
                    confirming = false
                    vm.interrupt(force = true)
                }) { Text(stringResource(R.string.force_stop), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirming = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

/**
 * Send, as Messages' round button; while a turn runs it adds to the queue, and a long press offers to send now, stopping
 * the turn. A Surface with combinedClickable, as IconButton takes no long press.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SendButton(enabled: Boolean, busy: Boolean, onSend: () -> Unit, onSendNow: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val label = stringResource(if (busy) R.string.add_to_queue else R.string.send)
    Box {
        Surface(
            shape = CircleShape,
            color = if (enabled) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.12f),
            contentColor = if (enabled) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.38f),
            modifier = Modifier.size(56.dp).minimumInteractiveComponentSize().clip(CircleShape)
                .semantics {
                    contentDescription = label
                    role = Role.Button
                }
                .combinedClickable(enabled = enabled, onClick = onSend, onLongClick = { if (busy) menu = true }),
        ) {
            Box(contentAlignment = Alignment.Center) { Icon(Icons.Filled.ArrowUpward, null) }
        }
        DropdownMenu(menu, { menu = false }) {
            DropdownMenuItem(text = { Text(stringResource(R.string.send_now)) }, onClick = {
                menu = false
                onSendNow()
            })
        }
    }
}
