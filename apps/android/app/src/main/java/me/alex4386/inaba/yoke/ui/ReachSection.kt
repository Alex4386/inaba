package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R

// Where agents at one level of a host may reach through inaba's agent tools: the web UI's ReachEditor.tsx, and
// ReachSection in Inaba Yoke's AgentReachView.swift. The host's, a project's and a thread's are the same rows.

private const val INHERIT = "inherit"
private const val NOTHING = "nothing"
private const val REACH = "reach"

/** The access list as its own page: the host's (from the agent tools' module row) or a project's. */
@Composable
internal fun ReachPage(inaba: Inaba, hostId: String, projectId: String, onBack: () -> Unit) {
    Screen(stringResource(R.string.reach_title), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        Column(Modifier.padding(padding).fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, bottom = 24.dp)) {
            ReachSection(inaba, hostId, projectId = projectId)
        }
    }
}

/**
 * The rows of one level's access list: follow the level below (for a project or a thread), nothing, or chosen hosts
 * and projects, with auto mode; saved with its own button, as whoever saves it is who the agents act as.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ReachSection(inaba: Inaba, hostId: String, projectId: String = "", threadId: String = "", enabled: Boolean = true) {
    val scope = rememberCoroutineScope()
    val inherits = projectId.isNotEmpty() || threadId.isNotEmpty()
    var own by remember { mutableStateOf<Server.AgentReach?>(null) }
    var read by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var hosts by remember { mutableStateOf(emptyList<Server.Host>()) }
    var projects by remember { mutableStateOf(mapOf<String, List<Host.Project>>()) }
    var mode by remember { mutableStateOf(NOTHING) }
    var draft by remember { mutableStateOf(Server.AgentReach.getDefaultInstance()) }
    var saving by remember { mutableStateOf(false) }
    fun take(all: Server.AgentReaches) {
        val level = when {
            threadId.isNotEmpty() -> all.threadsMap[threadId]
            projectId.isNotEmpty() -> all.projectsMap[projectId]
            all.hasHost() -> all.host
            else -> null
        }
        own = level
        mode = when {
            level == null -> if (inherits) INHERIT else NOTHING
            level.anyHost || level.targetsCount > 0 -> REACH
            else -> NOTHING
        }
        draft = level ?: Server.AgentReach.getDefaultInstance()
        read = true
    }
    LaunchedEffect(inaba, hostId, projectId, threadId) {
        attempt({ error = it }) { take(inaba.agentReach.getAgentReach(Server.GetAgentReachRequest.newBuilder().setHostId(hostId).build()).getOrThrow()) }
        attempt({}) { hosts = inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList }
    }
    val picked = draft.targetsList.map { it.hostId }
    LaunchedEffect(picked) {
        for (id in picked) {
            if (id in projects) continue
            val list = runCatching { inaba.projects(id).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList.filter { !it.archived } }.getOrDefault(emptyList())
            projects = projects + (id to list)
        }
    }
    if (!read) {
        if (error != null) Footer(error!!, MaterialTheme.colorScheme.error) else CircularProgressIndicator(Modifier.padding(16.dp).size(24.dp), strokeWidth = 2.dp)
        return
    }
    val setTargets = { targets: List<Server.ReachTarget> -> draft = draft.toBuilder().clearTargets().addAllTargets(targets).build() }
    val target = { id: String -> draft.targetsList.find { it.hostId == id } }
    Column(verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap)) {
        Footer(stringResource(R.string.reach_help))
        val picks = buildList {
            if (inherits) add(Pick(INHERIT, stringResource(R.string.reach_inherit)))
            add(Pick(NOTHING, stringResource(R.string.reach_nothing)))
            add(Pick(REACH, stringResource(R.string.reach_some)))
        }
        PickerRow(stringResource(R.string.reach_title), mode, picks, ListItemDefaults.segmentedShapes(0, 1), enabled = enabled) { mode = it }
        Footer(stringResource(if (inherits) R.string.reach_level_detail else R.string.reach_host_detail))
        if (mode == REACH) {
            SwitchRow(stringResource(R.string.reach_any_host), draft.anyHost, ListItemDefaults.segmentedShapes(0, 1), enabled = enabled) { draft = draft.toBuilder().setAnyHost(it).build() }
            Footer(stringResource(R.string.reach_any_host_detail))
            if (!draft.anyHost && hosts.isNotEmpty()) {
                Header(stringResource(R.string.reach_hosts))
                Group(buildList<SheetRow> {
                    for (h in hosts) {
                        val on = target(h.id)
                        add { shapes ->
                            SwitchRow(if (h.id == hostId) stringResource(R.string.reach_this_host, h.name) else h.name, on != null, shapes, enabled = enabled) { checked ->
                                setTargets(if (checked) draft.targetsList + Server.ReachTarget.newBuilder().setHostId(h.id).build() else draft.targetsList.filter { it.hostId != h.id })
                            }
                        }
                        if (on == null) continue
                        add { shapes ->
                            SwitchRow(stringResource(R.string.reach_all_projects), on.projectIdsCount == 0, shapes, enabled = enabled) { all ->
                                if (all) setTargets(draft.targetsList.map { if (it.hostId == h.id) Server.ReachTarget.newBuilder().setHostId(h.id).build() else it })
                            }
                        }
                        for (p in projects[h.id].orEmpty()) {
                            add { shapes ->
                                SwitchRow("  " + p.name, p.id in on.projectIdsList, shapes, enabled = enabled) { checked ->
                                    setTargets(draft.targetsList.map {
                                        if (it.hostId != h.id) it
                                        else Server.ReachTarget.newBuilder().setHostId(h.id).addAllProjectIds(if (checked) it.projectIdsList + p.id else it.projectIdsList - p.id).build()
                                    })
                                }
                            }
                        }
                    }
                })
            }
            Spacer(Modifier.height(8.dp))
            SwitchRow(stringResource(R.string.reach_auto), draft.auto, ListItemDefaults.segmentedShapes(0, 1), enabled = enabled) { draft = draft.toBuilder().setAuto(it).build() }
            Footer(stringResource(R.string.reach_auto_detail))
        }
        own?.let { o ->
            if (o.setBy.isNotEmpty()) Footer(stringResource(R.string.reach_set_by, o.setByName.ifEmpty { o.setBy }))
            if (o.lostHostsCount > 0) Footer(stringResource(R.string.reach_lost, o.lostHostsList.joinToString { id -> hosts.find { it.id == id }?.name ?: id }), MaterialTheme.colorScheme.error)
        }
        if (mode == REACH) Footer(stringResource(R.string.reach_acts_as_you))
        Button(
            onClick = {
                saving = true
                scope.launch {
                    val req = Server.SetAgentReachRequest.newBuilder().setHostId(hostId).setProjectId(projectId).setThreadId(threadId)
                    when (mode) {
                        NOTHING -> req.setReach(Server.AgentReach.getDefaultInstance())
                        REACH -> req.setReach(draft)
                    }
                    attempt({ problem = it }) { take(inaba.agentReach.setAgentReach(req.build()).getOrThrow()) }
                    saving = false
                }
            },
            enabled = enabled && !saving,
        ) { Text(stringResource(R.string.save)) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
