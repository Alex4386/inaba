package me.alex4386.inaba.yoke.ui

import androidx.activity.compose.LocalActivity
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.ArrowDownward
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.Download
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.KeyboardArrowDown
import androidx.compose.material.icons.outlined.KeyboardArrowUp
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.lifecycle.ViewModelStoreOwner
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SmallExtendedFloatingActionButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.NestedScrollSource
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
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
import inaba.v1.Server
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.ThreadState
import me.alex4386.inaba.yoke.thread.hasFailed
import me.alex4386.inaba.yoke.thread.isWorking
import me.alex4386.inaba.yoke.thread.state

/** Past this the length is shown, and past the most an agent takes in one prompt it is not sent (ComposerInput.swift). */
internal const val WARN_CHARS = 50_000
internal const val MAX_CHARS = 200_000

/**
 * One thread's conversation, as Google Messages lays a chat out: a list read from the bottom, the newest at the foot,
 * and a pill-shaped box to write in under it. Inaba Yoke's ConversationScreen.swift, Transcript.swift and Composer.swift.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ConversationScreen(app: YokeApp, workspace: HostWorkspace, to: HostRoutes, hostId: String, threadId: String, clientId: String) {
    val vm = viewModel { Conversation(app, hostId, threadId, clientId) }
    val onBack = to::back
    // What the menu reads of the host: its projects, the account's snoozes and what it may do. Read here when the thread
    // was opened with no list under it, as from a notification; the snoozes each time, as they change elsewhere.
    LaunchedEffect(workspace) {
        if (workspace.projects == null) workspace.refresh()
        workspace.refreshAccount()
    }
    // A change made through the workspace that failed is said over the open thread.
    LaunchedEffect(workspace.problem) {
        workspace.problem?.let {
            vm.problem = it
            workspace.problem = null
        }
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // Read in the host's lists once it has been on screen a moment, and again as it moves while it is (RootView's markSeen);
    // the conversation tells the server so itself.
    val shown = vm.thread
    LaunchedEffect(shown?.id, shown?.activitySeq, workspace.marks == null) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            delay(1000)
            shown?.let(workspace::noteSeen)
        }
    }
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
    var info by remember { mutableStateOf(false) }
    var settings by remember { mutableStateOf(false) }
    var finding by rememberSaveable { mutableStateOf(false) }
    // The changes shown over the conversation: a turn's before and after snapshots, or two empty ones for what is not committed.
    var changes by rememberSaveable { mutableStateOf<Pair<String, String>?>(null) }
    // The Git panel, over the conversation as the changes are, and under them when it leads there.
    var git by rememberSaveable { mutableStateOf(false) }
    // The Files panel, over the conversation as they are.
    var files by rememberSaveable { mutableStateOf(false) }
    // The thread's browser, over the conversation as they are.
    var browser by rememberSaveable { mutableStateOf(false) }
    // It opened by itself this visit, as the agent began to use it: once, so one closed on purpose stays closed.
    var browserShown by rememberSaveable { mutableStateOf(false) }
    val inTerminal = steady?.mode == Host.ThreadMode.THREAD_MODE_TERMINAL
    // Until presence says who drives, the terminal watches, so it does not size one someone else drives.
    val drives = vm.seat?.mine == true
    // A watcher takes a clean end as the exit without asking the host, as asking sizes the terminal; taking over, it
    // attaches again, which asks, rather than offer to restart a process that may run.
    LaunchedEffect(drives) { if (drives && vm.terminalExited) vm.attachTerminal() }
    // The agent's browser is seen once it uses it, by the driver, as on the web (Thread.tsx agentEvents).
    LaunchedEffect(vm.agentBrowsed) {
        if (vm.agentBrowsed > 0 && drives && !browserShown && !browser) {
            browserShown = true
            browser = true
        }
    }
    val closeFind = {
        finding = false
        vm.find("")
    }
    BackHandler(finding, closeFind)
    // Said to TalkBack, which otherwise has to keep looking to notice (Conversation.take in Conversation.swift).
    val view = LocalView.current
    val (asks, done) = stringResource(R.string.state_asks) to stringResource(R.string.state_done)
    LaunchedEffect(vm) {
        var last: Host.ThreadStatus? = null
        snapshotFlow { vm.steady?.status }.collect { now ->
            if (last != null && now != null && now != last) {
                if (now == Host.ThreadStatus.THREAD_STATUS_WAITING) view.announceForAccessibility(asks)
                else if (last == Host.ThreadStatus.THREAD_STATUS_RUNNING && now == Host.ThreadStatus.THREAD_STATUS_IDLE) view.announceForAccessibility(done)
            }
            if (now != null) last = now
        }
    }
    Scaffold(
        // Under the changes, the conversation keeps its place and goes on following, unseen by TalkBack too.
        modifier = if (changes != null || git || files || browser || vm.shownShell != null) Modifier.clearAndSetSemantics {} else Modifier,
        topBar = {
            if (finding) FindBar(vm.findQuery, vm::find, stringResource(R.string.find_in_conversation), vm.findIndex, vm.findHits.sumOf { it.second }, vm::findStep, closeFind) else TopAppBar(
                colors = if (inTerminal && !vm.switching) terminalBarColors(app.store) else TopAppBarDefaults.topAppBarColors(),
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
                actions = {
                    if (inTerminal && vm.terminalExited && !vm.switching) {
                        IconButton(enabled = !vm.watching, onClick = { vm.setMode(Host.ThreadMode.THREAD_MODE_TERMINAL) }) { Icon(Icons.Outlined.Refresh, stringResource(R.string.restart)) }
                    }
                    GitStatusBadge(vm.git) { changes = "" to "" }
                    // Nothing to find in a terminal, which is not the transcript.
                    if (steady != null && !inTerminal) {
                        IconButton(onClick = { finding = true }) { Icon(Icons.Outlined.Search, stringResource(R.string.find_in_conversation)) }
                    }
                    if (steady != null) MoreMenu(workspace, steady, vm, to, onRename = { renaming = true }, onEnd = { ending = true }, onInfo = { info = true }, onGit = { git = true }, onFiles = if (vm.filesModule) ({ files = true }) else null,
                        onBrowser = if (vm.browserModule) ({ tab -> vm.browser.want(tab); browser = true }) else null, onSettings = { settings = true },
                    )
                },
            )
        },
        // Not while finding: the keyboard is the search field's, and the matches want the room.
        // Nor in a terminal, which takes the keys itself.
        bottomBar = { if (steady != null && !finding && !inTerminal) Composer(vm, steady, app.store, to::thread) },
    ) { padding ->
        Column(Modifier.padding(padding).fillMaxSize()) {
            vm.seat?.takeIf { !it.mine }?.let { WatchingBanner(vm, it) }
            vm.loadError?.takeIf { vm.failures > 1 }?.let { error ->
                Banner(Icons.Outlined.WarningAmber, error) { TextButton(onClick = vm::retry) { Text(stringResource(R.string.try_again)) } }
            }
            if (inTerminal && vm.switching) {
                // Its end, as the host closes it for the switch, is no exit to report.
                Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) { LoadingIndicator() }
            } else if (inTerminal) {
                TerminalPane(vm.terminals, Conversation.TERMINAL, { vm.terminalIO }, app.store, watching = !drives, Modifier.weight(1f).fillMaxWidth().consumeWindowInsets(padding)) { vm.terminalExited = true }
            } else {
                CompositionLocalProvider(
                    LocalFind provides if (finding) vm.findQuery else "", LocalOpenThread provides to::thread,
                    LocalOpenChanges provides { from, to -> changes = from to to },
                ) {
                    Transcript(vm, Modifier.weight(1f))
                }
            }
        }
    }
    vm.side?.let { fork ->
        SideChat(app, hostId, fork, clientId, vm) {
            vm.side = null
            to.thread(it)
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
    if (renaming && steady != null) RenameThreadDialog(steady, { renaming = false }) { vm.update { setTitle(it) } }
    if (ending && steady != null) EndThreadDialog(steady, { ending = false }) { vm.end(onBack) }
    if (info && steady != null) ThreadInfoSheet(vm, steady, onChanges = { info = false; changes = "" to "" }) { info = false }
    if (git) GitScreen(app, vm, covered = changes != null, onChanges = { changes = "" to "" }) { git = false }
    changes?.let { (from, to) -> ChangesScreen(app, vm, from, to) { changes = null } }
    if (files) FilesScreen(app, vm) { files = false }
    if (browser) BrowserScreen(app, vm) { browser = false }
    vm.shownShell?.let { shell -> key(shell) { ShellScreen(app.store, vm, shell) { vm.shownShell = null } } }
    if (vm.confirmingTerminal) {
        AlertDialog(
            onDismissRequest = { vm.confirmingTerminal = false },
            title = { Text(stringResource(R.string.open_in_terminal_title)) },
            text = { Text(stringResource(R.string.open_in_terminal_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    vm.confirmingTerminal = false
                    vm.setMode(Host.ThreadMode.THREAD_MODE_TERMINAL)
                }) { Text(stringResource(R.string.open_in_terminal)) }
            },
            dismissButton = { TextButton(onClick = { vm.confirmingTerminal = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    if (settings && steady != null) ThreadSettingsSheet(vm, steady) { settings = false }
    if (vm.showingOptions && steady != null) OptionsSheet(vm, steady, app.store) { vm.showingOptions = false }
}

/**
 * Find, in the top bar's place: the text looked for, which match of how many, and the way to the one before and
 * after. Find in Conversation (ConversationScreen.swift's FindField and its toolbar group) and an open file's Find.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun FindBar(query: String, onQuery: (String) -> Unit, placeholder: String, index: Int, total: Int, onStep: (Int) -> Unit, onClose: () -> Unit) {
    val at = if (total == 0) 0 else minOf(index, total - 1) + 1
    TopAppBar(
        title = { BarField(query, onQuery, placeholder) { onStep(1) } },
        subtitle = {},
        navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
        actions = {
            val said = stringResource(R.string.match_of, at, total)
            Text("$at/$total", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.semantics { contentDescription = said })
            IconButton(onClick = { onStep(-1) }, enabled = total > 0) { Icon(Icons.Outlined.KeyboardArrowUp, stringResource(R.string.previous_match)) }
            IconButton(onClick = { onStep(1) }, enabled = total > 0) { Icon(Icons.Outlined.KeyboardArrowDown, stringResource(R.string.next_match)) }
        },
    )
}

/** What is looked for, typed in a top bar's title: the keyboard comes up for it, and its Search key does onSearch. */
@Composable
internal fun BarField(query: String, onQuery: (String) -> Unit, placeholder: String, onSearch: () -> Unit = {}) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    TextField(
        value = query, onValueChange = onQuery, singleLine = true,
        placeholder = { Text(placeholder, maxLines = 1, overflow = TextOverflow.Ellipsis) },
        textStyle = MaterialTheme.typography.bodyLarge,
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        keyboardActions = KeyboardActions(onSearch = { onSearch() }),
        colors = TextFieldDefaults.colors(
            focusedContainerColor = Color.Transparent, unfocusedContainerColor = Color.Transparent,
            focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
        ),
        modifier = Modifier.fillMaxWidth().focusRequester(focus),
    )
}

/**
 * A side chat (/side): a fork followed beside the thread it came from, in a sheet over it, with its own seat held
 * under a client id of its own as the web's side pane does, and Open as Thread to go on with it in full
 * (ConversationScreen.swift's Panel.side).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SideChat(app: YokeApp, hostId: String, fork: Host.Thread, clientId: String, main: Conversation, onOpen: (String) -> Unit) {
    // A store of its own, so the fork's stream stops and its seat is let go when the sheet closes, not when the screen
    // under it does. Kept by the thread's view model, so a rotation keeps the fork's as it keeps the thread's.
    val owner = remember(fork.id) {
        object : ViewModelStoreOwner {
            override val viewModelStore = main.sideStore(fork.id)
        }
    }
    val activity = LocalActivity.current
    DisposableEffect(fork.id) { onDispose { if (activity?.isChangingConfigurations != true) main.closeSideStore(fork.id) } }
    ModalBottomSheet(onDismissRequest = { main.side = null }, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        val vm = viewModel(owner, key = fork.id) { Conversation(app, hostId, fork.id, "$clientId.side") }
        val lifecycle = LocalLifecycleOwner.current.lifecycle
        LaunchedEffect(vm) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { vm.run() } }
        LifecycleResumeEffect(vm) {
            vm.active = true
            onPauseOrDispose { vm.active = false }
        }
        // A /side typed in it opens in its place, as on the web, not as a sheet over the sheet.
        LaunchedEffect(vm.side) {
            vm.side?.let {
                vm.side = null
                main.side = it
            }
        }
        val steady = vm.steady
        Row(Modifier.fillMaxWidth().padding(start = 24.dp, end = 12.dp), verticalAlignment = Alignment.CenterVertically) {
            Text((steady ?: fork).title, style = MaterialTheme.typography.titleMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            TextButton(onClick = { onOpen(fork.id) }) {
                Icon(Icons.AutoMirrored.Outlined.OpenInNew, null, Modifier.size(18.dp))
                Spacer(Modifier.size(8.dp))
                Text(stringResource(R.string.open_as_thread))
            }
        }
        vm.seat?.takeIf { !it.mine }?.let { WatchingBanner(vm, it) }
        CompositionLocalProvider(LocalOpenThread provides onOpen) { Transcript(vm, Modifier.weight(1f)) }
        if (steady != null) Composer(vm, steady, app.store, onOpen)
        if (vm.showingOptions && steady != null) OptionsSheet(vm, steady, app.store) { vm.showingOptions = false }
        vm.problem?.let {
            AlertDialog(
                onDismissRequest = { vm.problem = null },
                title = { Text(stringResource(R.string.something_went_wrong)) },
                text = { Text(it) },
                confirmButton = { TextButton(onClick = { vm.problem = null }) { Text(stringResource(R.string.ok)) } },
            )
        }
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

/**
 * The open thread's More menu: the lists' own menu for a thread, with what the open thread adds (ConversationScreen.swift's
 * moreMenu). Given the thread without what each event moves, so a running turn does not draw it again and close its submenu.
 */
@Composable
private fun MoreMenu(
    workspace: HostWorkspace, steady: Host.Thread, vm: Conversation, to: HostRoutes,
    onRename: () -> Unit, onEnd: () -> Unit, onInfo: () -> Unit, onGit: () -> Unit, onFiles: (() -> Unit)?, onBrowser: ((String) -> Unit)?, onSettings: () -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    // Opens at its first page each time.
    var page by remember(open) { mutableStateOf(MenuPage.Main) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
        DropdownMenu(open, { open = false }) {
            ThreadMenu(
                workspace, steady, unread = false, page = page, onPage = { page = it }, onDismiss = { open = false },
                onOpen = to::thread, onNewThread = { to.newThread(it) },
                onProjectSettings = if (workspace.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)) { p -> to.projectSettings(p.id) } else null,
                rename = onRename, end = onEnd, conversation = vm, onInfo = onInfo, onGit = onGit, onFiles = onFiles, onBrowser = onBrowser, onSettings = onSettings,
            )
        }
    }
}

@Composable
internal fun Banner(icon: androidx.compose.ui.graphics.vector.ImageVector, text: String, action: @Composable () -> Unit) {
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
internal fun WatchingBanner(vm: Conversation, seat: me.alex4386.inaba.yoke.thread.Seat) {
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
        // Asked again as Find closes, which held it back while the reader may have come to the top (Transcript.swift).
        snapshotFlow { Triple(list.layoutInfo.visibleItemsInfo.lastOrNull()?.index, list.layoutInfo.totalItemsCount, vm.findQuery.isEmpty()) }.collect { (last, total) ->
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
    // The block holding the match that is current comes into view; its work log or thought opens itself.
    val target = vm.findTarget
    LaunchedEffect(target) {
        val at = blocks.indexOfFirst { it.key == target }
        if (target != null && at >= 0) {
            stick = false
            list.animateScrollToItem(vm.sending.size + blocks.size - 1 - at)
        }
    }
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
                Icon(Icons.Outlined.Download, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(stringResource(R.string.update_host, name), style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
            }
            !vm.loaded && error != null -> {
                // Asleep when it is offline; a warning only when it should have answered.
                Icon(if (vm.host?.online == false) Icons.Outlined.Bedtime else Icons.Outlined.WarningAmber, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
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
                Icon(Icons.Outlined.Forum, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(stringResource(R.string.no_messages), style = MaterialTheme.typography.titleLarge)
                Text(stringResource(R.string.no_messages_detail), color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}
