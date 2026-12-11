package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.SearchOff
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import inaba.v1.Host
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import me.alex4386.inaba.yoke.thread.foundProjects
import me.alex4386.inaba.yoke.thread.foundThreads
import me.alex4386.inaba.yoke.thread.lastActive
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Bedtime
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.filled.History
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ShortNavigationBar
import androidx.compose.material3.ShortNavigationBarItem
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.viewmodel.compose.LocalViewModelStoreOwner
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.HostThread
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.RecentThreads
import me.alex4386.inaba.yoke.thread.steadyHosts

/** How many of the quiet threads Recent lists at first, and how many more each Show More adds (RecentList.swift's page). */
private const val RECENT_PAGE = 30

/** The first screen's tabs, in the iPhone's order (RootView.swift's PhoneTab). */
internal enum class HomeTab { RECENT, PROJECTS, SEARCH }

/**
 * The ways into the threads, at the foot of the first screen, as the Phone app has Recents beside Contacts: Recent, Projects
 * (the hosts, then a host's projects) and Search, as the iPhone's tab bar names them (RootView.swift). Material has no
 * place apart for Search, so it is the last item.
 */
@Composable
internal fun HomeBar(tab: HomeTab, onTab: (HomeTab) -> Unit) {
    ShortNavigationBar {
        ShortNavigationBarItem(
            selected = tab == HomeTab.RECENT, onClick = { onTab(HomeTab.RECENT) },
            icon = { Icon(if (tab == HomeTab.RECENT) Icons.Filled.History else Icons.Outlined.History, null) }, label = { Text(stringResource(R.string.recent)) },
        )
        ShortNavigationBarItem(
            selected = tab == HomeTab.PROJECTS, onClick = { onTab(HomeTab.PROJECTS) },
            icon = { Icon(if (tab == HomeTab.PROJECTS) Icons.Filled.Folder else Icons.Outlined.Folder, null) }, label = { Text(stringResource(R.string.projects)) },
        )
        ShortNavigationBarItem(
            selected = tab == HomeTab.SEARCH, onClick = { onTab(HomeTab.SEARCH) },
            icon = { Icon(if (tab == HomeTab.SEARCH) Icons.Filled.Search else Icons.Outlined.Search, null) }, label = { Text(stringResource(R.string.search)) },
        )
    }
}

/**
 * Every online host's threads in one list, as the watch's Recent: those asking for an answer, then those working, then
 * the latest of the rest, each saying its project and, with more than one host, its host; the offline hosts under them.
 * Read again every few seconds while it is on screen (RecentList.swift). A row opens its thread as a notification does.
 *
 * Searching, it is the Search tab: what was typed finds threads by title, project, host or agent, the messages in them
 * and projects, of every host, or of [searchHost] alone while it is picked under the field (RecentList's query and scope).
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun RecentScreen(
    app: YokeApp, inaba: Inaba, clientId: String, bar: @Composable () -> Unit,
    onThread: (host: String, thread: String) -> Unit, onSettings: () -> Unit, onAdd: () -> Unit,
    searching: Boolean = false, searchHost: String? = null, onProject: (host: String, project: String) -> Unit = { _, _ -> },
) {
    var hosts by remember { mutableStateOf<List<Server.Host>?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var wasOnline by remember { mutableStateOf(emptySet<String>()) }
    var limit by remember { mutableIntStateOf(RECENT_PAGE) }
    var refreshing by remember { mutableStateOf(false) }
    var tries by remember { mutableIntStateOf(0) }
    // Each host's workspace, kept by the screen's own entry so they go with it; a row's actions and dialogs are its host's.
    val owner = LocalViewModelStoreOwner.current!!
    val workspaces = remember { mutableStateMapOf<String, HostWorkspace>() }
    val workspace = { id: String ->
        workspaces.getOrPut(id) {
            ViewModelProvider(owner, viewModelFactory { initializer { HostWorkspace(app, inaba, id, clientId) } })["recent:$id", HostWorkspace::class.java]
        }
    }
    val load: suspend () -> Unit = {
        try {
            val read = inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList
            val steady = steadyHosts(read, wasOnline)
            wasOnline = read.filter { it.online }.map { it.id }.toSet()
            // A host whose threads could not be read keeps those it had, as on the watch.
            coroutineScope { for (h in steady.filter { it.online }) launch { workspace(h.id).refresh() } }
            hosts = steady
            problem = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = Problem.describe(e)
        }
    }
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(tries) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            // The marks each time it comes back, as a host's list reads them (a thread opened from here is read now),
            // and for each host that comes online meanwhile, or is first read after a failed one (RecentList.swift).
            var accounted = emptySet<String>()
            while (true) {
                load()
                val online = hosts.orEmpty().filter { it.online }.map { it.id }.toSet()
                (online - accounted).forEach { id -> launch { workspace(id).refreshAccount() } }
                accounted = online
                refreshing = false
                delay(HOSTS_EVERY)
            }
        }
    }
    var query by rememberSaveable { mutableStateOf("") }
    // The one host searched, as picked from its own screen; "" for every host.
    var searchScope by rememberSaveable(searchHost) { mutableStateOf(searchHost.orEmpty()) }
    val q = if (searching) query.trim() else ""
    val focus = remember { FocusRequester() }
    // Picking Search puts the typing in its field, as the iPhone's tab does.
    LaunchedEffect(searching) { if (searching) runCatching { focus.requestFocus() } }
    // Messages that say what was typed, by host, asked of each searched once typing pauses.
    var hits by remember { mutableStateOf<Map<String, List<Host.SearchHit>>>(emptyMap()) }
    val searchedIds = hosts.orEmpty().filter { it.online && (searchScope.isEmpty() || it.id == searchScope) }.map { it.id }
    LaunchedEffect(q, searchedIds) {
        if (q.length < 2) {
            hits = emptyMap()
            return@LaunchedEffect
        }
        delay(200)
        hits = coroutineScope { searchedIds.map { id -> async { id to workspace(id).search(q).orEmpty() } }.awaitAll().toMap() }
    }
    val scope = rememberCoroutineScope()
    Screen(
        stringResource(if (searching) R.string.search else R.string.recent),
        actions = { IconButton(onClick = onSettings) { Icon(Icons.Outlined.AccountCircle, stringResource(R.string.settings)) } },
        bottomBar = bar,
    ) { padding ->
        Column(Modifier.padding(padding)) {
        if (searching) {
            // Its name once the hosts are read; till then the field says what it does in general, not the host's id.
            val named = searchHost?.let { id -> hosts?.find { it.id == id }?.name }
            HostSearchBar(query, focus, named?.let { stringResource(R.string.search_named, it) } ?: stringResource(R.string.search_host)) { query = it }
            // The host Search was opened from, or every host, picked under the field as the iPhone's scopes are.
            if (named != null) {
                SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 16.dp).padding(bottom = 8.dp)) {
                    val scopes = listOf(searchHost to named, "" to stringResource(R.string.all_hosts))
                    scopes.forEachIndexed { i, (id, label) ->
                        SegmentedButton(searchScope == id, { searchScope = id }, SegmentedButtonDefaults.itemShape(i, scopes.size)) {
                            Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
            }
        }
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.fillMaxSize()) {
            val list = hosts
            val online = list.orEmpty().filter { it.online }
            // Online, but its threads could not be read: said under the list, with why, as an offline host is.
            val failing = online.filter { workspaces[it.id]?.error != null }
            val all = online.flatMap { h -> workspaces[h.id]?.threads.orEmpty().map { HostThread(h, it) } }
            val recent = RecentThreads.of(all, limit)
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
                    all.isEmpty() && online.any { workspaces[it.id].let { w -> w == null || w.threads == null && w.error == null } } -> item {
                        Box(Modifier.fillParentMaxSize(), contentAlignment = Alignment.Center) { LoadingIndicator() }
                    }
                    q.isEmpty() && all.isEmpty() && failing.isEmpty() && list.all { it.online } -> item { Unavailable(Icons.Outlined.Forum, stringResource(R.string.no_threads_title)) }
                }
                if (list == null) return@LazyColumn
                val row = @Composable { t: HostThread ->
                    val w = workspaces.getValue(t.host.id)
                    val p = w.project(t.thread.projectId)
                    val project = p?.name ?: stringResource(R.string.no_project)
                    // The host is said only where there is more than one to tell apart.
                    ThreadRow(
                        inaba, w, t.thread, onThread = { onThread(t.host.id, it.id) },
                        project = if (list.size > 1) "$project · ${t.host.name}" else project, projectIcon = p, people = false,
                    )
                }
                if (q.isNotEmpty()) {
                    val searched = online.filter { it.id in searchedIds }
                    val found = searched.flatMap { h ->
                        val w = workspaces[h.id] ?: return@flatMap emptyList()
                        foundThreads(w.threads.orEmpty(), q, w::agentName, host = h.name) { w.project(it)?.name }.map { HostThread(h, it) }
                    }.sortedByDescending { it.thread.lastActive }
                    val messages = searched.flatMap { h -> hits[h.id].orEmpty().map { h to it } }
                    val projects = searched.flatMap { h -> foundProjects(workspaces[h.id]?.projects.orEmpty(), q).map { h to it } }
                    if (found.isEmpty() && messages.isEmpty() && projects.isEmpty()) {
                        item { Unavailable(Icons.Outlined.SearchOff, stringResource(R.string.no_results, q)) }
                    }
                    section("found", R.string.threads, found, row)
                    if (messages.isNotEmpty()) {
                        item(key = "messages") { Header(stringResource(R.string.messages)) }
                        items(messages) { (h, hit) ->
                            SearchHitRow(hit, workspaces[h.id]?.threads?.find { it.id == hit.threadId }) { onThread(h.id, hit.threadId) }
                        }
                    }
                    if (projects.isNotEmpty()) {
                        item(key = "projects") { Header(stringResource(R.string.projects)) }
                        // Each opens its threads in its host's list (RecentList's onOpenProject).
                        items(projects, key = { (h, p) -> "project:${h.id}/${p.id}" }) { (h, p) ->
                            ListItem(onClick = { onProject(h.id, p.id) }, leadingContent = { ProjectIcon(p, 40.dp) }) {
                                Text(if (list.size > 1) "${p.name} · ${h.name}" else p.name)
                            }
                        }
                    }
                    return@LazyColumn
                }
                section("asks", R.string.needs_you, recent.asks, row)
                section("working", R.string.recent_working, recent.working, row)
                section("earlier", if (recent.asks.isEmpty() && recent.working.isEmpty()) null else R.string.recent_earlier, recent.earlier, row)
                if (recent.more > 0) {
                    item(key = "more") {
                        ListItem(
                            onClick = { limit += RECENT_PAGE }, leadingContent = { Icon(Icons.Outlined.ExpandMore, null) },
                        ) { Text(stringResource(R.string.show_more), color = MaterialTheme.colorScheme.primary) }
                    }
                }
                // Said rather than left out: their threads are not in the list above.
                items(failing, key = { "failing:${it.id}" }) { h ->
                    ListItem(
                        leadingContent = { Icon(Icons.Outlined.WarningAmber, null, tint = MaterialTheme.colorScheme.error) },
                        supportingContent = { Text(workspaces[h.id]?.error.orEmpty()) },
                    ) { Text(stringResource(R.string.cant_reach, h.name)) }
                }
                val offline = list.filterNot { it.online }
                if (offline.isNotEmpty()) {
                    item(key = "offline") { Header(stringResource(R.string.offline)) }
                    items(offline, key = { "offline:${it.id}" }) { h ->
                        ListItem(
                            leadingContent = { Icon(Icons.Outlined.Bedtime, null, tint = MaterialTheme.colorScheme.onSurfaceVariant) },
                            supportingContent = { Text(stringResource(R.string.host_offline_detail)) },
                        ) { Text(h.name, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                    }
                }
            }
            if (list != null) problem?.let { ProblemBanner(it, Modifier.align(Alignment.BottomCenter)) }
        }
        }
    }
    for (w in workspaces.values) WorkspaceDialogs(w)
}

private fun LazyListScope.section(key: String, title: Int?, threads: List<HostThread>, row: @Composable (HostThread) -> Unit) {
    if (threads.isEmpty()) return
    if (title != null) item(key = key) { Header(stringResource(title)) }
    items(threads, key = { "thread:${it.id}" }) { row(it) }
}
