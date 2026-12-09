package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.CreateNewFolder
import androidx.compose.material.icons.outlined.Person
import androidx.compose.material.icons.outlined.SearchOff
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DockedSearchBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SearchBarDefaults
import androidx.compose.material3.Snackbar
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import inaba.v1.Host
import inaba.v1.Server
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.matchRange

// What a host's screen shows beside its list: the search and what it found, the first-run guide, the banners of a host
// that dropped or a read that failed, and the update that is there to have (ThreadsList.swift, WelcomeSections.swift).

/** The search of a host's threads, the messages in them, and its projects: what it finds takes the list's place under it. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun HostSearchBar(query: String, onQuery: (String) -> Unit) {
    // Never expanded: the results are the screen's own list, as on iOS, rather than a sheet over it.
    DockedSearchBar(
        inputField = {
            SearchBarDefaults.InputField(
                query = query, onQueryChange = onQuery, onSearch = {}, expanded = false, onExpandedChange = {},
                placeholder = { Text(stringResource(R.string.search_host), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                leadingIcon = { Icon(Icons.Filled.Search, null) },
                trailingIcon = if (query.isEmpty()) null else { { IconButton(onClick = { onQuery("") }) { Icon(Icons.Filled.Close, stringResource(R.string.clear)) } } },
            )
        },
        expanded = false, onExpandedChange = {}, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
    ) {}
}

/** What the search found: threads, messages and projects, or that nothing says what was typed (searchResults). */
internal fun LazyListScope.searchResults(
    query: String, threads: List<Host.Thread>, hits: List<Host.SearchHit>, projects: List<Host.Project>, all: List<Host.Thread>,
    row: @Composable (Host.Thread) -> Unit, onHit: (Host.SearchHit) -> Unit, onNewThread: (String) -> Unit,
) {
    if (threads.isEmpty() && hits.isEmpty() && projects.isEmpty()) {
        item { Unavailable(Icons.Outlined.SearchOff, stringResource(R.string.no_results, query.trim())) }
        return
    }
    if (threads.isNotEmpty()) {
        item { Header(stringResource(R.string.threads)) }
        items(threads, key = { "thread:${it.id}" }) { row(it) }
    }
    if (hits.isNotEmpty()) {
        item { Header(stringResource(R.string.messages)) }
        items(hits) { hit -> SearchHitRow(hit, all.find { it.id == hit.threadId }) { onHit(hit) } }
    }
    if (projects.isNotEmpty()) {
        item { Header(stringResource(R.string.projects)) }
        items(projects, key = { "project:${it.id}" }) { p ->
            ListItem(onClick = { onNewThread(p.id) }, leadingContent = { ProjectIcon(p, 40.dp) }, trailingContent = { Icon(Icons.Outlined.AddComment, null) }) {
                Text(stringResource(R.string.new_thread_in, p.name))
            }
        }
    }
}

/** A message that matched the search: who wrote it, the thread, and the words around the match, the match in bold (SearchHitRow). */
@Composable
private fun SearchHitRow(hit: Host.SearchHit, thread: Host.Thread?, onClick: () -> Unit) {
    val strong = SpanStyle(fontWeight = FontWeight.Bold, color = MaterialTheme.colorScheme.onSurface)
    val snippet = remember(hit, strong) {
        buildAnnotatedString {
            append(hit.snippet)
            matchRange(hit.snippet, hit.matchStart, hit.matchEnd)?.let { addStyle(strong, it.first, it.last + 1) }
        }
    }
    val mine = hit.kind == "user"
    ListItem(
        onClick = onClick,
        leadingContent = { Icon(if (mine) Icons.Outlined.Person else Icons.Outlined.AutoAwesome, stringResource(if (mine) R.string.you else R.string.agent)) },
        supportingContent = { Text(snippet, maxLines = 2, overflow = TextOverflow.Ellipsis) },
    ) {
        Text(thread?.title?.ifEmpty { null } ?: stringResource(R.string.new_thread), maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/**
 * The first-run guide, while a host has no projects: whether its agents can run, adding a project, and starting a
 * thread. Dismissed per host on this device (WelcomeSections).
 */
internal fun LazyListScope.welcome(workspace: HostWorkspace, to: HostRoutes, onDismiss: () -> Unit) {
    item {
        Column(Modifier.padding(horizontal = 16.dp, vertical = 12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(stringResource(R.string.welcome_title), style = MaterialTheme.typography.headlineSmall)
            Text(stringResource(R.string.welcome_detail), color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
    item { Header(stringResource(R.string.welcome_agents)) }
    if (!workspace.providersRead) {
        item { CircularProgressIndicator(Modifier.padding(horizontal = 16.dp, vertical = 8.dp).size(24.dp), strokeWidth = 2.dp) }
    } else if (workspace.providers.isEmpty()) {
        item {
            val settings = workspace.may(Server.Permission.PERMISSION_HOST_SETTINGS)
            AgentRow(stringResource(R.string.welcome_no_agents), stringResource(if (settings) R.string.welcome_no_agents_add else R.string.welcome_no_agents_ask), ready = null)
        }
    }
    items(workspace.providers, key = { "agent:${it.id}" }) { p ->
        AgentRow(workspace.agentName(p.id), stringResource(if (p.structured) R.string.agent_runs_chat else R.string.agent_runs_terminal), ready = p.structured)
    }
    if (workspace.may(Server.Permission.PERMISSION_HOST_SETTINGS)) {
        item { ListItem(onClick = to::hostSettings, leadingContent = { Icon(Icons.Outlined.Settings, null) }) { Text(stringResource(R.string.open_host_settings), color = MaterialTheme.colorScheme.primary) } }
    }
    item { Header(stringResource(R.string.welcome_add_project)) }
    item {
        if (workspace.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)) {
            ListItem(onClick = to::addProject, leadingContent = { Icon(Icons.Outlined.CreateNewFolder, null) }) { Text(stringResource(R.string.add_project_ellipsis), color = MaterialTheme.colorScheme.primary) }
        } else {
            Text(stringResource(R.string.welcome_cannot_add), Modifier.padding(horizontal = 16.dp, vertical = 8.dp), color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
    item { Header(stringResource(R.string.welcome_start)) }
    item {
        ListItem(leadingContent = { Icon(Icons.Outlined.AddComment, null) }) { Text(stringResource(R.string.welcome_start_detail), color = MaterialTheme.colorScheme.onSurfaceVariant) }
    }
    item { TextButton(onClick = onDismiss, modifier = Modifier.padding(horizontal = 8.dp, vertical = 8.dp)) { Text(stringResource(R.string.dismiss_guide)) } }
}

/** An agent and whether it is ready: for chat, as a terminal only, or, with none configured (null), not at all. */
@Composable
private fun AgentRow(name: String, detail: String, ready: Boolean?) {
    val (icon: ImageVector, label: Int, color: Color) = when (ready) {
        true -> Triple(Icons.Filled.CheckCircle, R.string.ready, MaterialTheme.colorScheme.primary)
        false -> Triple(Icons.Outlined.Terminal, R.string.terminal_only, MaterialTheme.colorScheme.tertiary)
        null -> Triple(Icons.Filled.Warning, R.string.not_ready, MaterialTheme.colorScheme.error)
    }
    ListItem(
        supportingContent = { Text(detail) },
        trailingContent = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                Icon(icon, null, Modifier.size(18.dp), tint = color)
                Text(stringResource(label), color = color, style = MaterialTheme.typography.labelLarge)
            }
        },
    ) { Text(name) }
}

/** The host dropped while open: what is on screen stays, and this says it is coming back (ReconnectingBanner). */
@Composable
internal fun ReconnectingBanner(name: String, modifier: Modifier = Modifier) {
    Surface(modifier.padding(top = 4.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, shape = CircleShape, color = MaterialTheme.colorScheme.surfaceContainerHighest, shadowElevation = 2.dp) {
        Row(Modifier.padding(horizontal = 14.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp)
            Text(stringResource(R.string.reconnecting, name), style = MaterialTheme.typography.labelLarge)
        }
    }
}

/** A problem shown over a list that still has what it read before, as a refresh that failed (ProblemBanner). */
@Composable
internal fun ProblemBanner(text: String, modifier: Modifier = Modifier) {
    Snackbar(modifier.padding(horizontal = 16.dp, vertical = 8.dp).semantics { liveRegion = LiveRegionMode.Polite }) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Icon(Icons.Filled.Warning, null, Modifier.size(18.dp))
            Text(text)
        }
    }
}

/**
 * A newer build of inaba for a host the account may update: Ignore, remembered for the account on the host, or Update.
 * Update asks as host settings' Software Update does on iOS, then updates here, as this app has no host settings to open
 * at it yet (ThreadsList.swift's alert, HostUpdateSection's confirmation and notice).
 */
@Composable
internal fun UpdateDialogs(workspace: HostWorkspace) {
    val name = workspace.host?.name.orEmpty()
    val update = workspace.update
    var confirming by remember(update?.latest) { mutableStateOf(false) }
    if (update != null && !confirming) {
        AlertDialog(
            onDismissRequest = { workspace.update = null },
            title = { Text(stringResource(R.string.update_available)) },
            text = { Text(stringResource(R.string.update_to, name, update.latest)) },
            confirmButton = { TextButton(onClick = { confirming = true }) { Text(stringResource(R.string.update)) } },
            dismissButton = { TextButton(onClick = workspace::ignoreUpdate) { Text(stringResource(R.string.ignore)) } },
        )
    }
    if (update != null && confirming) {
        val busy = workspace.upgrading
        AlertDialog(
            // Not while it updates: what it did is said when it ends.
            onDismissRequest = { if (!busy) workspace.update = null },
            title = { Text(stringResource(R.string.update_confirm, name)) },
            text = { Text(stringResource(R.string.update_confirm_detail)) },
            confirmButton = {
                if (busy) {
                    CircularProgressIndicator(Modifier.padding(12.dp).size(24.dp), strokeWidth = 2.dp)
                } else {
                    TextButton(onClick = { workspace.upgrade(update) }) { Text(stringResource(R.string.update), color = MaterialTheme.colorScheme.error) }
                }
            },
            dismissButton = { TextButton(onClick = { workspace.update = null }, enabled = !busy) { Text(stringResource(R.string.cancel)) } },
        )
    }
    workspace.upgraded?.let { r ->
        AlertDialog(
            onDismissRequest = { workspace.upgraded = null },
            text = { Text(if (r.updated) stringResource(R.string.updated_restarting, name, r.to) else stringResource(R.string.runs_newest, name)) },
            confirmButton = { TextButton(onClick = { workspace.upgraded = null }) { Text(stringResource(R.string.ok)) } },
        )
    }
}
