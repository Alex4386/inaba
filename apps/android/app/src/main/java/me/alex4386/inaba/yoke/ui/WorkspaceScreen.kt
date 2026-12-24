package me.alex4386.inaba.yoke.ui

import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.graphics.SolidColor
import android.graphics.BitmapFactory
import android.icu.text.RelativeDateTimeFormatter
import android.icu.util.ULocale
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.Warning
import me.alex4386.inaba.yoke.thread.shown
import androidx.compose.material3.Button
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.material3.Badge
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Sort
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.Help
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.filled.PushPin
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExtendedFloatingActionButton
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material3.TextButton
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.platform.LocalContext
import me.alex4386.inaba.yoke.YokeApp
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.collapse
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.expand
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material3.FloatingActionButtonDefaults
import androidx.compose.material3.contentColorFor
import androidx.compose.runtime.produceState
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.focusTarget
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import inaba.v1.Terminal
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.ProjectSort
import me.alex4386.inaba.yoke.thread.TerminalSort
import me.alex4386.inaba.yoke.thread.ThreadState
import me.alex4386.inaba.yoke.thread.Workspace
import me.alex4386.inaba.yoke.thread.hasFailed
import me.alex4386.inaba.yoke.thread.isArchived
import me.alex4386.inaba.yoke.thread.isPinned
import me.alex4386.inaba.yoke.thread.isUnread
import me.alex4386.inaba.yoke.thread.isWorking
import me.alex4386.inaba.yoke.thread.lastActive
import me.alex4386.inaba.yoke.thread.may
import me.alex4386.inaba.yoke.thread.platformName
import me.alex4386.inaba.yoke.thread.stableHue
import me.alex4386.inaba.yoke.thread.state
import me.alex4386.inaba.yoke.thread.steadyHosts

/** How often a host's list on screen is read again, as yoke's on iOS and the web UI's sidebar are. */
private const val READ_EVERY = 3_000L

/** How often the list says it is on screen, so others see who is on the host, as yoke's on iOS does. */
private const val BEAT_EVERY = 10_000L

/** How often the hosts are read again while the app is in front, as yoke's on iOS are. */
internal const val HOSTS_EVERY = 5_000L

/**
 * The server's hosts, those online first, read again every few seconds while the app is in front; a row held down or
 * swiped offers what the account may do to its host (HostsList.swift).
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostsScreen(
    inaba: Inaba, onHost: (Server.Host) -> Unit, onSettings: () -> Unit, onAdd: () -> Unit, onHostSettings: (Server.Host) -> Unit,
    bar: @Composable () -> Unit = {},
) {
    var hosts by remember { mutableStateOf<List<Server.Host>?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    // Hosts the last read said were online: one counts as offline only once two reads say so.
    var wasOnline by remember { mutableStateOf(emptySet<String>()) }
    var refreshing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val load: suspend () -> Unit = {
        try {
            val read = inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList
            hosts = steadyHosts(read, wasOnline)
            wasOnline = read.filter { it.online }.map { it.id }.toSet()
            problem = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = Problem.describe(e)
        }
    }
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(lifecycle) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                load()
                delay(HOSTS_EVERY)
            }
        }
    }
    Screen(
        stringResource(R.string.hosts),
        actions = {
            IconButton(onClick = onAdd) { Icon(Icons.Filled.Add, stringResource(R.string.add_host)) }
            IconButton(onClick = onSettings) { Icon(Icons.Outlined.AccountCircle, stringResource(R.string.settings)) }
        },
        bottomBar = bar,
    ) { padding ->
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                refreshing = true
                scope.launch {
                    load()
                    refreshing = false
                }
            },
            modifier = Modifier.padding(padding).fillMaxSize(),
        ) {
            val list = hosts
            // The states too are in a list, so they can be pulled to read again.
            LazyColumn(Modifier.fillMaxSize()) {
                when {
                    list == null && problem == null -> item { Box(Modifier.fillParentMaxSize(), contentAlignment = Alignment.Center) { LoadingIndicator() } }
                    list == null -> item {
                        Unavailable(Icons.Outlined.CloudOff, stringResource(R.string.cant_reach_server), problem) {
                            Button(onClick = { scope.launch { load() } }) { Text(stringResource(R.string.try_again)) }
                        }
                    }
                    list.isEmpty() -> item {
                        Unavailable(Icons.Outlined.Dns, stringResource(R.string.no_hosts), richDetail = { CodeMarked(stringResource(R.string.no_hosts_detail)) }) {
                            Button(onClick = onAdd) { Text(stringResource(R.string.add_host)) }
                        }
                    }
                    else -> items(list, key = { it.id }) { host -> HostRow(host, { onHost(host) }, { onHostSettings(host) }) }
                }
            }
            // A later read that failed: the list stays, with why under it.
            if (list != null) problem?.let { ProblemBanner(it, Modifier.align(Alignment.BottomCenter)) }
        }
    }
}

/** A host's row: where it runs and whose it is, an offline one saying so in words; swiped or held, Host Settings where the account may. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun HostRow(host: Server.Host, onOpen: () -> Unit, onSettings: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    val maySet = host.may(Server.Permission.PERMISSION_HOST_SETTINGS)
    val place = platformName(host.os, host.arch)
    val what = if (host.shared) stringResource(R.string.shared_by, host.ownerName) else place
    val state = stringResource(if (host.online) R.string.online else R.string.offline)
    SwipeActions(emptyList(), if (maySet) listOf(SwipeAction(R.string.host_settings, Icons.Outlined.Settings, colors.secondary, colors.onSecondary, onSettings)) else emptyList()) {
        Box {
            ListItem(
                onClick = onOpen,
                // A row with nothing to offer has no menu to hold it down for.
                onLongClick = if (maySet) ({ menu = true }) else null,
                onLongClickLabel = if (maySet) stringResource(R.string.more) else null,
                modifier = Modifier.semantics { stateDescription = state },
                supportingContent = {
                    Text(if (host.online) what else listOf(stringResource(R.string.offline), what).filter { it.isNotEmpty() }.joinToString(" · "), maxLines = 1)
                },
                leadingContent = { HostIcon(host) },
            ) { Text(host.name) }
            DropdownMenu(menu, { menu = false }) {
                DropdownMenuItem(
                    text = { Text(stringResource(R.string.host_settings)) },
                    leadingIcon = { Icon(Icons.Outlined.Settings, null) },
                    onClick = {
                        menu = false
                        onSettings()
                    },
                )
            }
        }
    }
}

/** A host at a glance: its picture, the icon it was given, or a mark for the system it last connected from (HostIcon.swift). */
@Composable
internal fun HostIcon(host: Server.Host, size: Dp = 40.dp) {
    val colors = MaterialTheme.colorScheme
    Box(Modifier.size(size)) {
        val own = remember(host.image) { picture(host.image) }
        // One set through the API or another client may be an address (RemoteImage).
        val inaba by (LocalContext.current.applicationContext as YokeApp).inaba.collectAsState()
        val read = if (own == null) remotePicture(inaba, host.image) else null
        val picture = own ?: read?.image
        if (picture != null) {
            Image(
                picture, null, Modifier.fillMaxSize().clip(CircleShape), contentScale = if (read != null) ContentScale.Fit else ContentScale.Crop,
                colorFilter = if (read?.mark == true) ColorFilter.tint(colors.onSurface) else null,
            )
            // A picture cannot be tinted, so a dot says whether the host is online; the row says it in words under its name too.
            Box(
                Modifier.align(Alignment.BottomEnd).size(12.dp).background(colors.surface, CircleShape).padding(2.dp)
                    .background(if (host.online) Color(0xFF34A853) else colors.outline, CircleShape),
            )
        } else {
            // The whole badge says it: the app's color while online, grey while not (InabaUI's Badge).
            Box(Modifier.fillMaxSize().background(if (host.online) colors.primary else colors.surfaceContainerHighest, CircleShape), contentAlignment = Alignment.Center) {
                Icon(hostSymbol(host), null, Modifier.size(size * 0.5f), tint = if (host.online) colors.onPrimary else colors.onSurfaceVariant)
            }
        }
    }
}

/** A system's mark from its path in a 24 by 24 box. The paths are Simple Icons' (CC0), the ones the web UI draws (web/src/components/host-icon.tsx): a change to one is a change to the other. */
private fun mark(name: String, path: String): ImageVector =
    ImageVector.Builder(name, 24.dp, 24.dp, 24f, 24f).addPath(addPathNodes(path), fill = SolidColor(Color.Black)).build()

private val AppleMark by lazy {
    mark(
        "Apple",
        "M12.152 6.896c-.948 0-2.415-1.078-3.96-1.04-2.04.027-3.91 1.183-4.961 3.014-2.117 3.675-.546 9.103 1.519 12.09 1.013 1.454 2.208 3.09 3.792 3.039 1.52-.065 2.09-.987 3.935-.987 1.831 0 2.35.987 3.96.948 1.637-.026 2.676-1.48 3.676-2.948 1.156-1.688 1.636-3.325 1.662-3.415-.039-.013-3.182-1.221-3.22-4.857-.026-3.04 2.48-4.494 2.597-4.559-1.429-2.09-3.623-2.324-4.39-2.376-2-.156-3.675 1.09-4.61 1.09zM15.53 3.83c.843-1.012 1.4-2.427 1.245-3.83-1.207.052-2.662.805-3.532 1.818-.78.896-1.454 2.338-1.273 3.714 1.338.104 2.715-.688 3.559-1.701",
    )
}

private val WindowsMark by lazy { mark("Windows", "M0 3.449 9.75 2.1v9.451H0m10.949-9.602L24 0v11.4H10.949M0 12.6h9.75v9.451L0 20.699M10.949 12.6H24V24l-12.9-1.801") }

/** The icons a host can be given, by the name the server keeps, and what each is called (HostIcon.icons). */
internal val HOST_ICONS: List<Triple<String, ImageVector, Int>> = listOf(
    Triple("server", Icons.Outlined.Dns, R.string.server),
    Triple("laptop", Icons.Outlined.Laptop, R.string.icon_laptop),
    Triple("desktop", Icons.Outlined.DesktopWindows, R.string.icon_desktop),
    Triple("cloud", Icons.Outlined.Cloud, R.string.icon_cloud),
    Triple("board", Icons.Outlined.Memory, R.string.icon_board),
    Triple("storage", Icons.Outlined.Storage, R.string.icon_storage),
)

/** The mark for the system a host last connected from (HostIcon.systemSymbol). */
internal fun systemSymbol(os: String): ImageVector = when (os) {
    "darwin" -> AppleMark
    "windows" -> WindowsMark
    // One that has not connected yet.
    "" -> Icons.Outlined.DesktopWindows
    else -> Icons.Outlined.Dns
}

private fun hostSymbol(host: Server.Host): ImageVector = HOST_ICONS.find { it.first == host.icon }?.second ?: systemSymbol(host.os)

/** The picture a base64 data: URL holds (a host's, a project's); null for anything else. */
internal fun picture(url: String): ImageBitmap? {
    if (!url.startsWith("data:")) return null
    val comma = url.indexOf(',')
    if (comma < 0 || !url.substring(0, comma).endsWith(";base64")) return null
    return runCatching {
        val bytes = Base64.decode(url.substring(comma + 1), Base64.DEFAULT)
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
    }.getOrNull()
}

/**
 * A host's projects, each with its threads, then the threads outside any project: read again every few seconds while it
 * is on screen (ThreadsList.swift). A project is open while a thread of its works or asks, unless opened or folded by hand.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun WorkspaceScreen(inaba: Inaba, store: Store, vm: HostWorkspace, to: HostRoutes, bar: @Composable () -> Unit) {
    var sort by remember { mutableStateOf(store.projectSort) }
    var terminalSort by remember { mutableStateOf(store.terminalSort) }
    val toggled = vm.toggled
    val (threads, projects, problem) = Triple(vm.threads, vm.projects, vm.error)
    val mayManage = vm.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)
    // Read once it has been on screen a moment, which the conversation sees to.
    val open = { t: Host.Thread -> to.thread(t) }
    val row = @Composable { t: Host.Thread, project: String? ->
        ThreadRow(inaba, vm, t, open, onNewThread = to::newThread, onProjectSettings = if (mayManage) { p -> to.projectSettings(p.id) } else null, project = project)
    }
    var dismissed by remember { mutableStateOf(store.welcomeDismissed) }
    // The host's own terminals, read with the lists; the one being renamed or closed.
    val terminals = vm.terminals
    LiveHostTerminals(terminals)
    var renamingTerminal by remember { mutableStateOf<Terminal.HostTerminal?>(null) }
    var closingTerminal by remember { mutableStateOf<Terminal.HostTerminal?>(null) }
    // Projects or terminals, the side last picked on this device for every host; projects alone, with no switch, where
    // the host has no terminals to show.
    var terminalsPicked by remember { mutableStateOf(store.hostTerminals) }
    val showTerminals = terminalsPicked && !terminals.off
    val host = vm.host
    val scope = rememberCoroutineScope()
    // Starts a terminal in the host's home folder and opens it.
    val newTerminal: () -> Unit = { scope.launch { terminals.open()?.let { to.terminal(it.id) } } }
    val lifecycle = LocalLifecycleOwner.current
    // Asked each time the screen comes to the front and each time the host comes back, then hourly, as the web does
    // (ThreadsList's update task).
    LaunchedEffect(vm, host?.removable, host?.online) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                vm.checkUpdate()
                delay(60 * 60_000)
            }
        }
    }
    // A keyboard's shortcuts, Ctrl where the iPhone has Command: New Thread, Search (the app's, of this host) and Refresh
    // (YokeCommands). They reach here from whatever on the screen has the keys, and from the screen itself while nothing on it does.
    val keys = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { keys.requestFocus() } }
    Box(
        Modifier.onPreviewKeyEvent { e ->
            when {
                e.isShortcut(Key.N, shift = true) -> if (vm.canStart) to.newThread(null)
                e.isShortcut(Key.K) -> to.search()
                e.isShortcut(Key.R) -> scope.launch { vm.refresh() }
                else -> return@onPreviewKeyEvent false
            }
            true
        }.focusRequester(keys).focusTarget(),
    ) {
    Screen(
        vm.host?.name?.ifEmpty { null } ?: stringResource(R.string.threads),
        onBack = to::back,
        actions = {
            // The shown list's own order, a button of its own before the menu, as Files' sort is.
            Box {
                if (showTerminals) {
                    val sorts = listOf(TerminalSort.OLDEST to R.string.sort_oldest, TerminalSort.NEWEST to R.string.sort_newest, TerminalSort.NAME to R.string.sort_name)
                    SortButton(R.string.sort_terminals, sorts, terminalSort) { terminalSort = it; store.terminalSort = it }
                } else {
                    val sorts = listOf(ProjectSort.RECENT to R.string.sort_recent, ProjectSort.NAME to R.string.sort_name, ProjectSort.CREATED to R.string.sort_created)
                    SortButton(R.string.sort_projects, sorts, sort) { sort = it; store.projectSort = it }
                }
            }
            // Nothing in it under Terminals for one who may not change the host's settings: no button then.
            if (!showTerminals || vm.may(Server.Permission.PERMISSION_HOST_SETTINGS)) Box { HostMenu(vm, showTerminals, to) }
        },
        fab = {
            if (showTerminals) {
                ExtendedFloatingActionButton(
                    text = { Text(stringResource(R.string.new_terminal)) },
                    icon = { Icon(Icons.Outlined.Terminal, null) },
                    onClick = newTerminal,
                )
                return@Screen
            }
            // Dimmed with no project to start one in, so it is seen that one could be; not while the projects are still
            // being read, which New Thread does for itself.
            val can = projects == null || vm.canStart
            val colors = MaterialTheme.colorScheme
            ExtendedFloatingActionButton(
                text = { Text(stringResource(R.string.new_thread)) },
                icon = { Icon(Icons.Outlined.AddComment, null) },
                onClick = { if (can) to.newThread(null) },
                modifier = if (can) Modifier else Modifier.semantics { disabled() },
                containerColor = if (can) FloatingActionButtonDefaults.containerColor else colors.surfaceContainerHighest,
                contentColor = if (can) contentColorFor(FloatingActionButtonDefaults.containerColor) else colors.onSurface.copy(alpha = 0.38f),
                elevation = if (can) FloatingActionButtonDefaults.elevation() else FloatingActionButtonDefaults.elevation(0.dp, 0.dp, 0.dp, 0.dp),
            )
        },
        bottomBar = bar,
    ) { padding ->
        Column(Modifier.padding(padding)) {
        // Projects and Terminals, as each list's first item: it moves with the list, stretched past its top too.
        val kind: LazyListScope.() -> Unit = {
            if (!terminals.off) item(key = "kind") { KindSwitch(showTerminals, terminals.list.count { !it.exited }) { terminalsPicked = it; store.hostTerminals = it } }
        }
        LiveBox(vm) {
            // The room under the last row, so the New Thread button does not sit on it.
            val room = PaddingValues(bottom = 88.dp)
            // The last list stays: a host that dropped says it is coming back, another failed read says why.
            val banner = @Composable {
                if (host?.online == false) {
                    ReconnectingBanner(host.name, Modifier.align(Alignment.TopCenter))
                } else if (problem != null) {
                    ProblemBanner(problem, Modifier.align(Alignment.BottomCenter).padding(bottom = 72.dp))
                }
            }
            if (showTerminals) {
                val shown = terminalSort.sorted(terminals.list)
                LazyColumn(Modifier.fillMaxSize(), contentPadding = room) {
                    kind()
                    if (shown.isEmpty()) {
                        item {
                            Unavailable(Icons.Outlined.Terminal, stringResource(R.string.no_terminals), stringResource(R.string.no_terminals_detail)) {
                                Button(onClick = newTerminal) { Text(stringResource(R.string.new_terminal)) }
                            }
                        }
                    }
                    items(shown, key = { "terminal:${it.id}" }) { t ->
                        HostTerminalRow(terminals, t, onOpen = { to.terminal(t.id) }, onRename = { renamingTerminal = t }, onClose = { closingTerminal = t })
                    }
                }
                banner()
                return@LiveBox
            }
            if (threads == null || projects == null) {
                if (problem == null) {
                    LoadingIndicator(Modifier.align(Alignment.Center))
                } else {
                    // Scrolls, so that it can be pulled to read again.
                    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState())) {
                        val again = @Composable { Button(onClick = { scope.launch { vm.refresh() } }) { Text(stringResource(R.string.try_again)) } }
                        when {
                            // The hosts could not be read either: it is the server that is out of reach.
                            host == null -> Unavailable(Icons.Outlined.CloudOff, stringResource(R.string.cant_reach_server), problem, action = again)
                            host.online -> Unavailable(Icons.Outlined.Warning, stringResource(R.string.cant_reach, host.name), problem, action = again)
                            else -> Unavailable(Icons.Outlined.Bedtime, stringResource(R.string.host_offline, host.name), stringResource(R.string.host_offline_detail), action = again)
                        }
                    }
                }
                return@LiveBox
            }
            val workspace = remember(threads, projects, sort) { Workspace.of(projects, threads, sort) }
            LazyColumn(Modifier.fillMaxSize(), contentPadding = room) {
                kind()
                if (projects.isEmpty() && vm.hostId !in dismissed) {
                    welcome(vm, to) {
                        dismissed = dismissed + vm.hostId
                        store.welcomeDismissed = dismissed
                    }
                } else if (projects.isEmpty() && threads.isEmpty()) {
                    item {
                        // What can be done about it is known once the host, with what the account may do on it, is read.
                        Unavailable(Icons.Outlined.Folder, stringResource(R.string.no_projects), host?.let { stringResource(if (mayManage) R.string.no_projects_add else R.string.no_projects_ask) }) {
                            if (mayManage) Button(onClick = to::addProject) { Text(stringResource(R.string.add_project)) }
                        }
                    }
                } else if (workspace.projects.isEmpty() && workspace.other.isEmpty()) {
                    // Every project is put away: All Projects is where they are found again.
                    item {
                        Unavailable(Icons.Outlined.Forum, stringResource(R.string.no_threads_title)) {
                            Button(onClick = { to.projects() }) { Text(stringResource(R.string.all_projects)) }
                        }
                    }
                }
                for ((project, list) in workspace.projects) {
                    val unfolded = toggled[project.id] ?: list.any { it.isWorking || it.status == Host.ThreadStatus.THREAD_STATUS_WAITING }
                    item(key = "project:${project.id}") {
                        ProjectHeader(inaba, vm, project, working = list.any { it.isWorking }, open = unfolded, to) { toggled[project.id] = !unfolded }
                    }
                    if (!unfolded) continue
                    if (threads.none { it.projectId == project.id }) {
                        item(key = "empty:${project.id}") {
                            Text(
                                stringResource(R.string.no_threads_yet), Modifier.padding(start = 72.dp, end = 16.dp, top = 4.dp, bottom = 12.dp),
                                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    items(list, key = { "thread:${it.id}" }) { row(it, null) }
                    if (threads.any { it.projectId == project.id && it.isArchived }) {
                        item(key = "archived:${project.id}") {
                            // Its label starts where the threads' titles do: the button pads it by 12.
                            TextButton(onClick = { to.projects(project.id) }, Modifier.padding(start = 60.dp)) {
                                Text(stringResource(R.string.see_archived))
                                Icon(Icons.AutoMirrored.Outlined.ArrowForward, null, Modifier.padding(start = 4.dp).size(16.dp))
                            }
                        }
                    }
                }
                if (workspace.other.isNotEmpty()) {
                    item(key = "other") { Header(stringResource(R.string.other_threads)) }
                    items(workspace.other, key = { "thread:${it.id}" }) { row(it, null) }
                }
            }
            banner()
        }
        }
    }
    }
    WorkspaceDialogs(vm)
    UpdateDialogs(vm, to)
    HostTerminalDialogs(terminals, renamingTerminal, { renamingTerminal = it }, closingTerminal, { closingTerminal = it })
}

/**
 * Projects or the host's own terminals, each listed on its own, switched between at the top as the iPhone's segmented
 * control is, with room under it before the list (ThreadsList.swift's tabs); Terminals has a badge of how many run.
 */
@Composable
private fun KindSwitch(terminals: Boolean, running: Int, onPick: (Boolean) -> Unit) {
    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 8.dp)) {
        val sides = listOf(false to stringResource(R.string.projects), true to stringResource(R.string.terminals))
        sides.forEachIndexed { i, (side, label) ->
            SegmentedButton(terminals == side, { onPick(side) }, SegmentedButtonDefaults.itemShape(i, sides.size)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(label, maxLines = 1)
                    if (side && running > 0) Badge { Text("$running") }
                }
            }
        }
    }
}

/** How the shown list is ordered, picked from a button of its own (SortProjectsPicker, SortTerminalsPicker). */
@Composable
private fun <T> SortButton(title: Int, sorts: List<Pair<T, Int>>, sort: T, onSort: (T) -> Unit) {
    var open by remember { mutableStateOf(false) }
    IconButton(onClick = { open = true }) { Icon(Icons.AutoMirrored.Outlined.Sort, stringResource(title)) }
    DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
        for ((by, label) in sorts) {
            DropdownMenuItem(
                text = { Text(stringResource(label)) },
                onClick = { open = false; onSort(by) },
                trailingIcon = { if (by == sort) Icon(Icons.Filled.Check, stringResource(R.string.selected)) },
            )
        }
    }
}

/**
 * Reads a host's lists every few seconds while its screen is up, and at once when pulled; says the screen is up so that
 * others see who is on the host, and reads the account's marks and snoozes each time it comes back (ThreadsList.swift's live).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun LiveBox(vm: HostWorkspace, modifier: Modifier = Modifier, content: @Composable BoxScope.() -> Unit) {
    var refreshing by remember { mutableStateOf(false) }
    var tries by remember { mutableIntStateOf(0) }
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(vm, tries) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            // The account's marks and snoozes each time the list comes back: a thread read meanwhile is read here too.
            launch { vm.refreshAccount() }
            launch {
                while (true) {
                    vm.beat()
                    delay(BEAT_EVERY)
                }
            }
            while (true) {
                vm.refresh()
                refreshing = false
                delay(READ_EVERY)
            }
        }
    }
    PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = modifier.fillMaxSize(), content = content)
}

/**
 * The host's More menu, holding what is about the list shown: under Projects, adding a project for those who may and all
 * its projects; under either, its settings for those who may change them (ThreadsList.swift's toolbar).
 */
@Composable
private fun HostMenu(vm: HostWorkspace, terminals: Boolean, to: HostRoutes) {
    var open by remember { mutableStateOf(false) }
    val then = { action: () -> Unit -> { open = false; action() } }
    IconButton(onClick = { open = true }) { Icon(Icons.Filled.MoreVert, stringResource(R.string.more)) }
    DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
        if (!terminals) {
            if (vm.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)) {
                Item(stringResource(R.string.add_project_ellipsis), Icons.Outlined.CreateNewFolder, onClick = then(to::addProject))
            }
            Item(stringResource(R.string.all_projects), Icons.Outlined.Folder, onClick = then { to.projects() })
        }
        // Here, on the host's own screen, and not only in the hosts list, where few look.
        if (vm.may(Server.Permission.PERMISSION_HOST_SETTINGS)) {
            if (!terminals) HorizontalDivider()
            Item(stringResource(R.string.host_settings), Icons.Outlined.Settings, onClick = then(to::hostSettings))
        }
    }
}

/**
 * A project's heading over its threads: its picture, name and marks, and who is in it on no thread of its; tapped, it
 * folds or opens; its More button, or holding it, gives its menu (ProjectHeader, projectMenu).
 */
@Composable
private fun ProjectHeader(inaba: Inaba, workspace: HostWorkspace, project: Host.Project, working: Boolean, open: Boolean, to: HostRoutes, onToggle: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val muted = workspace.snoozes.project(project.id)
    val workingLabel = stringResource(R.string.working)
    ListItem(
        onClick = onToggle,
        onLongClick = { menu = true },
        onLongClickLabel = stringResource(R.string.more),
        modifier = Modifier.folds(open, onToggle),
        leadingContent = { ProjectIcon(project, 40.dp) },
        trailingContent = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                // Those in the project and on no thread of it: a thread's own row has the others.
                PeopleStack(inaba, workspace.people.filter { it.projectId == project.id && it.threadId.isEmpty() })
                if (working) CircularProgressIndicator(Modifier.size(16.dp).semantics { contentDescription = workingLabel }, strokeWidth = 2.dp)
                Box {
                    IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, stringResource(R.string.more)) }
                    ProjectMenu(
                        workspace, project, menu, { menu = false }, onNewThread = { to.newThread(project.id) },
                        onThreads = { to.projects(project.id) }, onSettings = { to.projectSettings(project.id) },
                    )
                }
                Icon(if (open) Icons.Filled.ExpandLess else Icons.Filled.ExpandMore, null)
            }
        },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(project.name, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.titleMedium)
            if (project.pinned) Pin()
            if (muted != null) MutedMark(muted)
        }
    }
}

/** Says whether a row that folds what is under it is open, and offers to open or fold it, as a screen reader reads a disclosure. */
internal fun Modifier.folds(open: Boolean, onToggle: () -> Unit) = semantics {
    val act = { onToggle(); true }
    if (open) collapse(action = act) else expand(action = act)
}

/** A project's picture, or its initial on its own colour, as the web UI and iOS draw it (ProjectIcon). */
@Composable
internal fun ProjectIcon(project: Host.Project, size: Dp) {
    val shape = RoundedCornerShape(size / 4)
    val picture = remember(project.icon) { picture(project.icon) }
    if (picture != null) {
        Image(picture, null, Modifier.size(size).clip(shape), contentScale = ContentScale.Crop)
    } else {
        Box(Modifier.size(size).background(Color.hsv(stableHue(project.id).toFloat(), 0.55f, 0.65f), shape), contentAlignment = Alignment.Center) {
            // In proportion to the picture: two fifths of a list's 40dp one, the size it had; more of a row's small one,
            // where that would be too small to read.
            val font = with(LocalDensity.current) { (size * if (size < 24.dp) 0.62f else 0.4f).toSp() }
            Text(project.name.firstOrNull()?.uppercase() ?: "?", color = Color.White, fontSize = font, lineHeight = font, fontWeight = FontWeight.SemiBold)
        }
    }
}

@Composable
internal fun Pin() {
    Icon(Icons.Filled.PushPin, stringResource(R.string.pinned), Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
}

/**
 * One thread: whether it is unread, what it is doing at a glance, its title and marks, who else is on it and when it last
 * moved, then what it is doing in words and its agent (ThreadRow). Swiped or held, what can be done to it (ThreadActions).
 */
@Composable
internal fun ThreadRow(
    inaba: Inaba, workspace: HostWorkspace, thread: Host.Thread, onThread: (Host.Thread) -> Unit,
    onNewThread: ((String) -> Unit)? = null, onProjectSettings: ((Host.Project) -> Unit)? = null,
    // The project's name in place of the agent's, where the list mixes projects, with its picture beside it.
    project: String? = null, projectIcon: Host.Project? = null,
    /** Who else is on the thread; not in a project's own list of all its threads, as on iOS. */
    people: Boolean = true,
) {
    val unread = thread.isUnread(workspace.marks)
    val muted = workspace.snoozes.thread(thread.id)
    val agent = project ?: workspace.agentName(thread.provider)
    val unreadLabel = stringResource(R.string.unread)
    // At the largest text sizes who is here and the date go under the title rather than squeeze it (ThreadRow's isAccessibilitySize).
    val large = LocalDensity.current.fontScale >= 1.3f
    val aside = @Composable {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            if (people) PeopleStack(inaba, workspace.people.filter { it.threadId == thread.id })
            Text(relativeTime(thread.lastActive * 1000), style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
    ThreadActions(workspace, thread, onOpen = onThread, onNewThread = onNewThread, onProjectSettings = onProjectSettings) { onMenu ->
        ListItem(
            onClick = { onThread(thread) },
            onLongClick = onMenu,
            onLongClickLabel = stringResource(R.string.more),
            leadingContent = {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    // Mail's unread dot, in the margin before the row's symbol.
                    Box(
                        Modifier.size(8.dp).background(if (unread) MaterialTheme.colorScheme.primary else Color.Transparent, CircleShape)
                            .then(if (unread) Modifier.semantics { contentDescription = unreadLabel } else Modifier),
                    )
                    Box(Modifier.size(32.dp), contentAlignment = Alignment.Center) { ThreadGlyph(thread) }
                }
            },
            supportingContent = {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    val state = thread.state
                    Text(
                        // The list's words for a question, as iOS's: the conversation's own say more.
                        if (state == ThreadState.Asks) stringResource(R.string.needs_you) else stateText(thread),
                        Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis,
                        color = when (state) {
                            ThreadState.Asks -> MaterialTheme.colorScheme.primary
                            ThreadState.Failed -> MaterialTheme.colorScheme.error
                            else -> Color.Unspecified
                        },
                        fontWeight = if (state == ThreadState.Asks) FontWeight.Medium else null,
                    )
                    if (projectIcon != null) {
                        Text("·", maxLines = 1)
                        ProjectIcon(projectIcon, 14.dp)
                        Text(agent, maxLines = 1)
                    } else if (agent.isNotEmpty()) Text("· $agent", maxLines = 1)
                }
            },
            trailingContent = if (large) null else aside,
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        // One line, cut: the open thread's top bar is where a long title scrolls (the list never shows beside it here).
                        thread.title.ifEmpty { stringResource(R.string.untitled_thread) }, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis,
                        fontWeight = if (unread) FontWeight.SemiBold else null,
                    )
                    if (thread.isPinned) Pin()
                    if (thread.isArchived) Icon(Icons.Outlined.Archive, stringResource(R.string.archived), Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (muted != null) MutedMark(muted)
                }
                if (large) aside()
            }
        }
    }
}

/**
 * When something last moved, in words: "now", "2 hours ago", "yesterday", "last week", as the iPhone's rows say it
 * (.relative(presentation: .named)). Said again each minute, as a list that reads nothing new draws nothing new.
 */
@Composable
internal fun relativeTime(at: Long): String {
    val now by produceState(System.currentTimeMillis(), at) {
        while (true) {
            value = System.currentTimeMillis()
            delay(60_000)
        }
    }
    val locale = LocalConfiguration.current.locales[0]
    return remember(at, now / 60_000, locale) {
        val f = RelativeDateTimeFormatter.getInstance(ULocale.forLocale(locale))
        val ago = (now - at).coerceAtLeast(0) / 1000
        // A count of one is said by its name, "yesterday" and not "1 day ago", where the language has one.
        fun said(n: Long, unit: RelativeDateTimeFormatter.RelativeUnit, one: RelativeDateTimeFormatter.AbsoluteUnit?) =
            if (n == 1L && one != null) f.format(RelativeDateTimeFormatter.Direction.LAST, one) else f.format(n.toDouble(), RelativeDateTimeFormatter.Direction.LAST, unit)
        when {
            ago < 60 -> f.format(RelativeDateTimeFormatter.Direction.PLAIN, RelativeDateTimeFormatter.AbsoluteUnit.NOW)
            ago < 3600 -> said(ago / 60, RelativeDateTimeFormatter.RelativeUnit.MINUTES, null)
            ago < 86_400 -> said(ago / 3600, RelativeDateTimeFormatter.RelativeUnit.HOURS, null)
            ago < 7 * 86_400 -> said(ago / 86_400, RelativeDateTimeFormatter.RelativeUnit.DAYS, RelativeDateTimeFormatter.AbsoluteUnit.DAY)
            ago < 30 * 86_400 -> said(ago / (7 * 86_400), RelativeDateTimeFormatter.RelativeUnit.WEEKS, RelativeDateTimeFormatter.AbsoluteUnit.WEEK)
            ago < 365 * 86_400 -> said(ago / (30 * 86_400), RelativeDateTimeFormatter.RelativeUnit.MONTHS, RelativeDateTimeFormatter.AbsoluteUnit.MONTH)
            else -> said(ago / (365 * 86_400), RelativeDateTimeFormatter.RelativeUnit.YEARS, RelativeDateTimeFormatter.AbsoluteUnit.YEAR)
        }
    }
}

/** What a thread is at a glance: working, asking, failed, or its kind (ThreadGlyph). */
@Composable
private fun ThreadGlyph(thread: Host.Thread) {
    when {
        thread.isWorking -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
        thread.status == Host.ThreadStatus.THREAD_STATUS_WAITING -> Icon(Icons.Filled.Help, null, tint = MaterialTheme.colorScheme.primary)
        thread.hasFailed -> Icon(Icons.Filled.Error, null, tint = MaterialTheme.colorScheme.error)
        thread.mode == Host.ThreadMode.THREAD_MODE_TERMINAL -> Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
        else -> Icon(Icons.Outlined.ChatBubbleOutline, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
