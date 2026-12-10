package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Box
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

/**
 * The two ways into the threads, at the foot of the first screen, as the Phone app has Recents beside Contacts: Projects
 * (the hosts, then a host's projects) and Recent, as the iPhone's tab bar names them (RootView.swift).
 */
@Composable
internal fun HomeBar(recent: Boolean, onRecent: (Boolean) -> Unit) {
    ShortNavigationBar {
        ShortNavigationBarItem(
            selected = !recent, onClick = { onRecent(false) },
            icon = { Icon(if (recent) Icons.Outlined.Folder else Icons.Filled.Folder, null) }, label = { Text(stringResource(R.string.projects)) },
        )
        ShortNavigationBarItem(
            selected = recent, onClick = { onRecent(true) },
            icon = { Icon(if (recent) Icons.Filled.History else Icons.Outlined.History, null) }, label = { Text(stringResource(R.string.recent)) },
        )
    }
}

/**
 * Every online host's threads in one list, as the watch's Recent: those asking for an answer, then those working, then
 * the latest of the rest, each saying its project and, with more than one host, its host; the offline hosts under them.
 * Read again every few seconds while it is on screen (RecentList.swift). A row opens its thread as a notification does.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun RecentScreen(
    app: YokeApp, inaba: Inaba, clientId: String, bar: @Composable () -> Unit,
    onThread: (host: String, thread: String) -> Unit, onSettings: () -> Unit, onAdd: () -> Unit,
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
    val scope = rememberCoroutineScope()
    Screen(
        stringResource(R.string.recent),
        actions = { IconButton(onClick = onSettings) { Icon(Icons.Outlined.AccountCircle, stringResource(R.string.settings)) } },
        bottomBar = bar,
    ) { padding ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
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
                    all.isEmpty() && failing.isEmpty() && list.all { it.online } -> item { Unavailable(Icons.Outlined.Forum, stringResource(R.string.no_threads_title)) }
                }
                if (list == null) return@LazyColumn
                val row = @Composable { t: HostThread ->
                    val w = workspaces.getValue(t.host.id)
                    val project = w.project(t.thread.projectId)?.name ?: stringResource(R.string.no_project)
                    // The host is said only where there is more than one to tell apart.
                    ThreadRow(
                        inaba, w, t.thread, onThread = { onThread(t.host.id, it.id) },
                        project = if (list.size > 1) "$project · ${t.host.name}" else project, people = false,
                    )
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
    for (w in workspaces.values) WorkspaceDialogs(w)
}

private fun LazyListScope.section(key: String, title: Int?, threads: List<HostThread>, row: @Composable (HostThread) -> Unit) {
    if (threads.isEmpty()) return
    if (title != null) item(key = key) { Header(stringResource(title)) }
    items(threads, key = { "thread:${it.id}" }) { row(it) }
}
