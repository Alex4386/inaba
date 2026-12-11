package me.alex4386.inaba.yoke.ui

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.ProvideTextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.text.SpanStyle
import android.net.Uri
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.Construction
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.outlined.SearchOff
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.navigation.NavController
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.allProjects
import me.alex4386.inaba.yoke.thread.projectThreads

/** Where a host's screens lead: every route under a host is written here and in YokeUI's NavHost, nowhere else. */
internal class HostRoutes(private val nav: NavController, private val hostId: String) {
    fun back() {
        nav.popBackStack()
    }

    fun thread(t: Host.Thread) = thread(t.id)
    fun thread(id: String) = nav.navigate("thread/$hostId/$id")

    /**
     * Back to the host's own list, closing what was opened over it as the iPhone closes a sheet; the list is put there
     * when what is closed was reached from the list of hosts.
     */
    private fun toList() {
        val under = runCatching { nav.getBackStackEntry("threads/{host}") }.getOrNull()?.takeIf { it.arguments?.getString("host") == hostId }
        if (under != null) {
            nav.popBackStack("threads/{host}", inclusive = false)
        } else {
            nav.popBackStack("hosts", inclusive = false)
            nav.navigate("threads/${Uri.encode(hostId)}")
        }
    }

    /**
     * A thread opened from host settings (Usage's top threads, an automation's run) or from All Projects: what it was
     * opened from closes, and the thread shows over its host's list (onOpenThread, ProjectsView's onOpen).
     */
    fun threadFromSettings(id: String) {
        toList()
        thread(id)
    }

    /** New Thread and Add Project from All Projects or a project's threads, which close first (ProjectsView's onNewThread). */
    fun newThreadFromProjects(project: String?) {
        toList()
        newThread(project)
    }

    fun addProjectFromProjects() {
        toList()
        addProject()
    }

    /** A thread just started or imported: it takes the place of the screen that made it. */
    fun started(t: Host.Thread) {
        nav.popBackStack()
        thread(t)
    }

    /** A new thread, in the project given or in one to pick. */
    fun newThread(project: String?) = nav.navigate("new/$hostId" + (project?.let { "?project=${Uri.encode(it)}" } ?: ""))

    /** All the host's projects, or all the threads of one. */
    fun projects(id: String? = null) = nav.navigate("projects/$hostId" + (id?.let { "/${Uri.encode(it)}" } ?: ""))
    fun projectSettings(id: String) = nav.navigate("projectsettings/$hostId/${Uri.encode(id)}")
    fun addProject() = nav.navigate("addproject/$hostId")

    /** A project just added: a new thread in it takes the place of the screen that added it. */
    fun added(p: Host.Project) {
        nav.popBackStack()
        newThread(p.id)
    }
    fun hostSettings() = nav.navigate("hostsettings/$hostId")

    /** The app's Search, looking through this host first (RootView's searchHost). */
    fun search() = nav.navigate("search?host=${Uri.encode(hostId)}")

    /** Host settings at Software Update, as the update alert opens them. */
    fun softwareUpdate() = nav.navigate("hostsettings/$hostId?page=update")

    /** A part of host settings on a screen of its own, by its route under hostsettings/{host}. */
    fun hostSetting(part: String) = nav.navigate("hostsettings/$hostId/$part")

    /** The host is gone: back to the list of them. */
    fun hosts() {
        nav.popBackStack("hosts", inclusive = false)
    }

    /** One of the host's own terminals, full screen. */
    fun terminal(id: String) = nav.navigate("hostterminal/$hostId/${Uri.encode(id)}")
}

/**
 * Every project of a host, archived ones too: where what was put away is found again. Tapped, a project lists its
 * threads; swiped or held, what can be done to it (ProjectsView.swift).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ProjectsScreen(vm: HostWorkspace, to: HostRoutes) {
    var filter by rememberSaveable { mutableStateOf("") }
    val scope = rememberCoroutineScope()
    val mayManage = vm.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)
    Screen(
        stringResource(R.string.projects),
        onBack = to::back,
        actions = { if (mayManage) IconButton(onClick = to::addProjectFromProjects) { Icon(Icons.Filled.Add, stringResource(R.string.add_project)) } },
    ) { padding ->
        LiveBox(vm, Modifier.padding(padding)) {
            val all = vm.projects
            if (all == null && vm.error == null) {
                LoadingIndicator(Modifier.align(Alignment.Center))
                return@LiveBox
            }
            val threads = vm.threads.orEmpty()
            val projects = remember(all, filter) { allProjects(all.orEmpty(), filter) }
            LazyColumn(Modifier.fillMaxSize()) {
                if (all == null) {
                    item {
                        Unavailable(Icons.Outlined.Warning, stringResource(R.string.cant_reach, vm.host?.name.orEmpty()), vm.error) {
                            TextButton(onClick = { scope.launch { vm.refresh() } }) { Text(stringResource(R.string.try_again)) }
                        }
                    }
                    return@LazyColumn
                }
                filtered(filter, { filter = it }, R.string.filter_projects, projects.isEmpty(), Icons.Outlined.Folder, R.string.no_projects)
                items(projects, key = { it.id }) { p -> ProjectRow(vm, p, threads.count { it.projectId == p.id }, mayManage, to) }
            }
        }
    }
    WorkspaceDialogs(vm)
}

/** A project in the list of all: its name and marks, its folder, and how many threads it has, archived ones too (ProjectRow). */
@Composable
private fun ProjectRow(workspace: HostWorkspace, project: Host.Project, threads: Int, mayManage: Boolean, to: HostRoutes) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    val muted = workspace.snoozes.project(project.id)
    val leading = if (!mayManage) emptyList() else listOf(
        SwipeAction(if (project.pinned) R.string.unpin else R.string.pin, Icons.Outlined.PushPin, colors.tertiary, colors.onTertiary) { workspace.setPinned(project, !project.pinned) },
    )
    val trailing = if (!mayManage) emptyList() else listOf(
        SwipeAction(if (project.archived) R.string.unarchive else R.string.archive, if (project.archived) Icons.Outlined.Unarchive else Icons.Outlined.Archive, colors.secondary, colors.onSecondary) {
            workspace.setArchived(project, !project.archived)
        },
        SwipeAction(R.string.remove, Icons.Outlined.Delete, colors.error, colors.onError) { workspace.removing = project },
    )
    val count = pluralStringResource(R.plurals.threads_count, threads, threads)
    SwipeActions(leading, trailing) {
        Box {
            ListItem(
                onClick = { to.projects(project.id) },
                onLongClick = { menu = true },
                onLongClickLabel = stringResource(R.string.more),
                leadingContent = { ProjectIcon(project, 40.dp) },
                supportingContent = {
                    // A path reads left to right in every language, and its end says the most.
                    Text(
                        project.cwd, maxLines = 1, overflow = TextOverflow.StartEllipsis,
                        style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr),
                    )
                },
                trailingContent = { Text("%,d".format(threads), Modifier.semantics { contentDescription = count }, style = MaterialTheme.typography.labelLarge) },
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        project.name, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis,
                        color = if (project.archived) colors.onSurfaceVariant else colors.onSurface,
                    )
                    if (project.pinned) Pin()
                    if (project.archived) Icon(Icons.Outlined.Archive, stringResource(R.string.archived), Modifier.size(14.dp), tint = colors.onSurfaceVariant)
                    if (muted != null) MutedMark(muted)
                }
            }
            ProjectMenu(
                workspace, project, menu, { menu = false }, onNewThread = { to.newThreadFromProjects(project.id) },
                onThreads = { to.projects(project.id) }, onSettings = { to.projectSettings(project.id) },
            )
        }
    }
}

/**
 * One project's threads, archived ones too, pinned first then the latest, each with what the host's list shows and
 * does for it; a new thread in the project, and the project's own menu, in the bar (ProjectThreadsView).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ProjectThreadsScreen(inaba: Inaba, vm: HostWorkspace, projectId: String, to: HostRoutes) {
    var filter by rememberSaveable { mutableStateOf("") }
    var menu by remember { mutableStateOf(false) }
    val project = vm.project(projectId)
    val mayManage = vm.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)
    // Removed, here or elsewhere: there is nothing left to list.
    val gone = vm.projects != null && project == null
    LaunchedEffect(gone) { if (gone) to.back() }
    // This list and All Projects under it close, as the iPhone's sheet does: back from the thread is the host's list.
    val open = { t: Host.Thread -> to.threadFromSettings(t.id) }
    Screen(
        project?.name.orEmpty(),
        onBack = to::back,
        actions = {
            IconButton(onClick = { to.newThreadFromProjects(projectId) }) { Icon(Icons.Outlined.AddComment, stringResource(R.string.new_thread)) }
            if (project != null) {
                Box {
                    IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, stringResource(R.string.more)) }
                    ProjectMenu(vm, project, menu, { menu = false }, onNewThread = { to.newThreadFromProjects(projectId) }, onSettings = { to.projectSettings(projectId) })
                }
            }
        },
    ) { padding ->
        LiveBox(vm, Modifier.padding(padding)) {
            val all = vm.threads
            if (all == null) {
                if (vm.error == null) LoadingIndicator(Modifier.align(Alignment.Center)) else Unavailable(Icons.Outlined.Warning, stringResource(R.string.cant_reach, vm.host?.name.orEmpty()), vm.error)
                return@LiveBox
            }
            val threads = remember(all, projectId, filter) { projectThreads(all, projectId, filter) }
            LazyColumn(Modifier.fillMaxSize()) {
                filtered(filter, { filter = it }, R.string.filter_threads, threads.isEmpty(), Icons.Outlined.Forum, R.string.no_threads_title)
                items(threads, key = { it.id }) { t ->
                    ThreadRow(inaba, vm, t, open, onNewThread = to::newThreadFromProjects, onProjectSettings = if (mayManage) { p -> to.projectSettings(p.id) } else null, people = false)
                }
            }
        }
    }
    WorkspaceDialogs(vm)
}

/**
 * The top of a list that can be narrowed: the field to type in, and, with nothing to list, that there is nothing or
 * that nothing says what was typed (SwiftUI's searchable with ContentUnavailableView.search).
 */
internal fun LazyListScope.filtered(filter: String, onFilter: (String) -> Unit, prompt: Int, empty: Boolean, icon: ImageVector, nothing: Int, detail: Int? = null) {
    item(key = "filter") {
        OutlinedTextField(
            filter, onFilter, Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), singleLine = true, shape = CircleShape,
            placeholder = { Text(stringResource(prompt)) },
            leadingIcon = { Icon(Icons.Filled.Search, null) },
            trailingIcon = if (filter.isEmpty()) null else { { IconButton(onClick = { onFilter("") }) { Icon(Icons.Filled.Close, stringResource(R.string.clear)) } } },
        )
    }
    if (!empty) return
    item(key = "empty") {
        if (filter.isBlank()) Unavailable(icon, stringResource(nothing), detail?.let { stringResource(it) }) else Unavailable(Icons.Outlined.SearchOff, stringResource(R.string.no_results, filter.trim()))
    }
}

/** What a screen says in place of what it has none of: a symbol, what is the matter, and what to do about it (ContentUnavailableView). */
@Composable
internal fun Unavailable(
    icon: ImageVector, title: String, detail: String? = null, tint: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.onSurfaceVariant,
    /** The detail where it is more than plain words, in place of detail. */
    richDetail: (@Composable () -> Unit)? = null,
    action: (@Composable () -> Unit)? = null,
) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 48.dp), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
        Icon(icon, null, Modifier.size(48.dp), tint = tint)
        Text(title, style = MaterialTheme.typography.titleLarge, textAlign = TextAlign.Center)
        val said = richDetail ?: detail?.let { { Text(it) } }
        if (said != null) {
            CompositionLocalProvider(LocalContentColor provides MaterialTheme.colorScheme.onSurfaceVariant) {
                ProvideTextStyle(MaterialTheme.typography.bodyMedium.copy(textAlign = TextAlign.Center)) { said() }
            }
        }
        action?.invoke()
    }
}

/** A sentence with what is between backticks in it set as code, as the iPhone's Markdown strings have a command to type. */
@Composable
internal fun CodeMarked(text: String) {
    Text(
        buildAnnotatedString {
            text.split('`').forEachIndexed { i, part ->
                if (i % 2 == 1) withStyle(SpanStyle(fontFamily = FontFamily.Monospace)) { append(part) } else append(part)
            }
        },
    )
}

/**
 * TODO(android-parity): a screen the iPhone app has and this app does not yet, so that what leads to it can be built
 * and seen. Each use is one line of docs/ai/android-parity.md; put the real screen at its route and take this away
 * with the last.
 */
@Composable
internal fun NotBuiltScreen(title: String, onBack: () -> Unit) {
    Screen(title, onBack = onBack) { padding: PaddingValues ->
        Box(Modifier.padding(padding).fillMaxSize()) { Unavailable(Icons.Outlined.Construction, title, stringResource(R.string.not_built_yet)) }
    }
}
