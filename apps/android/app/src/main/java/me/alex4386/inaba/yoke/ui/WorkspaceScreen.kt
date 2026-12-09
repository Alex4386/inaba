package me.alex4386.inaba.yoke.ui

import android.graphics.BitmapFactory
import android.text.format.DateUtils
import android.util.Base64
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Sort
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.filled.ExpandLess
import androidx.compose.material.icons.filled.ExpandMore
import androidx.compose.material.icons.filled.Help
import androidx.compose.material.icons.filled.PushPin
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Cloud
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.LaptopMac
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.ProjectSort
import me.alex4386.inaba.yoke.thread.ThreadState
import me.alex4386.inaba.yoke.thread.Workspace
import me.alex4386.inaba.yoke.thread.hasFailed
import me.alex4386.inaba.yoke.thread.isPinned
import me.alex4386.inaba.yoke.thread.isWorking
import me.alex4386.inaba.yoke.thread.lastActive
import me.alex4386.inaba.yoke.thread.platformName
import me.alex4386.inaba.yoke.thread.stableHue
import me.alex4386.inaba.yoke.thread.state

/** How often a list on screen is read again, as yoke's on iOS and the web UI's sidebar are. */
private const val READ_EVERY = 5_000L

/** The server's hosts, those online first (HostsList.swift). */
@Composable
internal fun HostsScreen(inaba: Inaba, onHost: (Server.Host) -> Unit, onSettings: () -> Unit) {
    Screen(
        stringResource(R.string.hosts),
        actions = { IconButton(onClick = onSettings) { Icon(Icons.Outlined.Settings, stringResource(R.string.settings)) } },
    ) { padding ->
        Loaded(
            load = { inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList.sortedByDescending { it.online } },
            padding = padding,
            empty = stringResource(R.string.no_hosts),
        ) { host ->
            val place = platformName(host.os, host.arch)
            val what = if (host.shared) stringResource(R.string.shared_by, host.ownerName) else place
            ListItem(
                onClick = { onHost(host) },
                supportingContent = {
                    Text(if (host.online) what else listOf(stringResource(R.string.offline), what).filter { it.isNotEmpty() }.joinToString(" · "), maxLines = 1)
                },
                leadingContent = { HostIcon(host) },
            ) { Text(host.name) }
        }
    }
}

/** A host at a glance: its picture, the icon it was given, or a mark for the system it last connected from (HostIcon.swift). */
@Composable
private fun HostIcon(host: Server.Host) {
    Box(Modifier.size(40.dp)) {
        val picture = remember(host.image) { picture(host.image) }
        if (picture != null) {
            Image(picture, null, Modifier.fillMaxSize().clip(CircleShape), contentScale = ContentScale.Crop)
        } else {
            Box(Modifier.fillMaxSize().background(MaterialTheme.colorScheme.secondaryContainer, CircleShape), contentAlignment = Alignment.Center) {
                Icon(hostSymbol(host), null, Modifier.size(22.dp), tint = MaterialTheme.colorScheme.onSecondaryContainer)
            }
        }
        // Whether it is online, in words in the row under its name too.
        Box(
            Modifier.align(Alignment.BottomEnd).size(12.dp).background(MaterialTheme.colorScheme.surface, CircleShape).padding(2.dp)
                .background(if (host.online) Color(0xFF34A853) else MaterialTheme.colorScheme.outline, CircleShape),
        )
    }
}

/** The icons a host can be given, by the name the server keeps; else one for its system. */
private fun hostSymbol(host: Server.Host): ImageVector = when (host.icon) {
    "server" -> Icons.Outlined.Dns
    "laptop" -> Icons.Outlined.Laptop
    "desktop" -> Icons.Outlined.DesktopWindows
    "cloud" -> Icons.Outlined.Cloud
    "board" -> Icons.Outlined.Memory
    "storage" -> Icons.Outlined.Storage
    else -> when (host.os) {
        "darwin" -> Icons.Outlined.LaptopMac
        "windows", "" -> Icons.Outlined.DesktopWindows
        else -> Icons.Outlined.Dns
    }
}

/** The picture a base64 data: URL holds (a host's, a project's); null for anything else. */
private fun picture(url: String): ImageBitmap? {
    if (!url.startsWith("data:")) return null
    val comma = url.indexOf(',')
    if (comma < 0 || !url.substring(0, comma).endsWith(";base64")) return null
    return runCatching {
        val bytes = Base64.decode(url.substring(comma + 1), Base64.DEFAULT)
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.asImageBitmap()
    }.getOrNull()
}

/** What a host's list is read into. */
private data class Read(val name: String, val projects: List<Host.Project>, val threads: List<Host.Thread>, val providers: List<Host.Provider>)

/**
 * A host's projects, each with its threads, then the threads outside any project: read again every few seconds while it
 * is on screen (ThreadsList.swift). A project is open while a thread of its works or asks, unless opened or folded by hand.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun WorkspaceScreen(inaba: Inaba, store: Store, hostId: String, onBack: () -> Unit, onThread: (Host.Thread) -> Unit) {
    var read by remember { mutableStateOf<Read?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var tries by remember { mutableIntStateOf(0) }
    var sort by remember { mutableStateOf(store.projectSort) }
    val toggled = remember { mutableStateMapOf<String, Boolean>() }
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(hostId, tries) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                try {
                    read = coroutineScope {
                        val threads = inaba.threads(hostId)
                        val name = async { read?.name ?: inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList.find { it.id == hostId }?.name.orEmpty() }
                        val projects = async { inaba.projects(hostId).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList }
                        val list = async { threads.listThreads(Host.ListThreadsRequest.getDefaultInstance()).getOrThrow().threadsList }
                        // The agents' names are for show: a host that lists none still lists its threads.
                        val providers = async { read?.providers?.ifEmpty { null } ?: runCatching { threads.listProviders(Host.ListProvidersRequest.getDefaultInstance()).getOrThrow().providersList }.getOrDefault(emptyList()) }
                        Read(name.await(), projects.await(), list.await(), providers.await())
                    }
                    problem = null
                } catch (e: Exception) {
                    problem = e.message ?: e.toString()
                }
                refreshing = false
                delay(READ_EVERY)
            }
        }
    }
    Screen(
        read?.name?.ifEmpty { null } ?: stringResource(R.string.threads),
        onBack = onBack,
        actions = { SortMenu(sort) { sort = it; store.projectSort = it } },
    ) { padding ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
            val r = read
            if (r == null && problem == null) {
                LoadingIndicator(Modifier.align(Alignment.Center))
                return@PullToRefreshBox
            }
            val workspace = remember(r, sort) { r?.let { Workspace.of(it.projects, it.threads, sort) } }
            val agent = { t: Host.Thread -> r?.providers?.find { it.id == t.provider }?.displayName?.ifEmpty { null } ?: t.provider }
            LazyColumn(Modifier.fillMaxSize()) {
                problem?.let { item { Text(it, Modifier.fillMaxWidth().padding(16.dp), color = MaterialTheme.colorScheme.error) } }
                if (workspace == null) return@LazyColumn
                if (workspace.projects.isEmpty() && workspace.other.isEmpty()) {
                    item { Text(stringResource(R.string.no_threads), Modifier.fillMaxWidth().padding(24.dp), style = MaterialTheme.typography.bodyLarge) }
                }
                for ((project, threads) in workspace.projects) {
                    val open = toggled[project.id] ?: threads.any { it.isWorking || it.status == Host.ThreadStatus.THREAD_STATUS_WAITING }
                    item(key = "project:${project.id}") {
                        ProjectHeader(project, working = threads.any { it.isWorking }, open = open) { toggled[project.id] = !open }
                    }
                    if (!open) continue
                    if (threads.isEmpty()) {
                        item(key = "empty:${project.id}") {
                            Text(
                                stringResource(R.string.no_threads_yet), Modifier.padding(start = 72.dp, end = 16.dp, top = 4.dp, bottom = 12.dp),
                                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                    items(threads, key = { "thread:${it.id}" }) { ThreadRow(it, agent(it), onThread) }
                }
                if (workspace.other.isNotEmpty()) {
                    item(key = "other") { Header(stringResource(R.string.other_threads)) }
                    items(workspace.other, key = { "thread:${it.id}" }) { ThreadRow(it, agent(it), onThread) }
                }
            }
        }
    }
}

/** How the projects are ordered, kept for every host (SortProjectsPicker). */
@Composable
private fun SortMenu(sort: ProjectSort, onSort: (ProjectSort) -> Unit) {
    var open by remember { mutableStateOf(false) }
    IconButton(onClick = { open = true }) { Icon(Icons.AutoMirrored.Outlined.Sort, stringResource(R.string.sort_by)) }
    DropdownMenu(expanded = open, onDismissRequest = { open = false }) {
        for ((by, label) in listOf(ProjectSort.RECENT to R.string.sort_recent, ProjectSort.NAME to R.string.sort_name, ProjectSort.CREATED to R.string.sort_created)) {
            DropdownMenuItem(
                text = { Text(stringResource(label)) },
                onClick = { open = false; onSort(by) },
                trailingIcon = { if (by == sort) Icon(Icons.Filled.Check, null) },
            )
        }
    }
}

/** A project's heading over its threads: its picture, name and marks; tapped, it folds or opens (ProjectHeader). */
@Composable
private fun ProjectHeader(project: Host.Project, working: Boolean, open: Boolean, onToggle: () -> Unit) {
    ListItem(
        onClick = onToggle,
        leadingContent = { ProjectIcon(project, 40.dp) },
        trailingContent = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                if (working && !open) CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                Icon(if (open) Icons.Filled.ExpandLess else Icons.Filled.ExpandMore, null)
            }
        },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(project.name, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.titleMedium)
            if (project.pinned) Pin()
        }
    }
}

/** A project's picture, or its initial on its own colour, as the web UI and iOS draw it (ProjectIcon). */
@Composable
private fun ProjectIcon(project: Host.Project, size: Dp) {
    val shape = RoundedCornerShape(size / 4)
    val picture = remember(project.icon) { picture(project.icon) }
    if (picture != null) {
        Image(picture, null, Modifier.size(size).clip(shape), contentScale = ContentScale.Crop)
    } else {
        Box(Modifier.size(size).background(Color.hsv(stableHue(project.id).toFloat(), 0.55f, 0.65f), shape), contentAlignment = Alignment.Center) {
            Text(project.name.firstOrNull()?.uppercase() ?: "?", color = Color.White, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
        }
    }
}

@Composable
private fun Pin() {
    Icon(Icons.Filled.PushPin, stringResource(R.string.pinned), Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
}

/** One thread: what it is doing at a glance, its title, when it last moved, then what it is doing in words and its agent (ThreadRow). */
@Composable
private fun ThreadRow(thread: Host.Thread, agent: String, onThread: (Host.Thread) -> Unit) {
    ListItem(
        onClick = { onThread(thread) },
        leadingContent = { Box(Modifier.size(40.dp), contentAlignment = Alignment.Center) { ThreadGlyph(thread) } },
        supportingContent = {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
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
                if (agent.isNotEmpty()) Text("· $agent", maxLines = 1)
            }
        },
        trailingContent = {
            Text(
                DateUtils.getRelativeTimeSpanString(thread.lastActive * 1000, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS, DateUtils.FORMAT_ABBREV_RELATIVE).toString(),
                style = MaterialTheme.typography.labelSmall,
            )
        },
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(thread.title.ifEmpty { stringResource(R.string.new_thread) }, Modifier.weight(1f, fill = false), maxLines = 2, overflow = TextOverflow.Ellipsis)
            if (thread.isPinned) Pin()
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
