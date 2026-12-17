package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Column
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.ListItemDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.res.stringResource
import com.connectrpc.getOrThrow
import inaba.v1.Host
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R

// The web UI's auto-resume.tsx.

/**
 * Whether a turn the agent's usage limit stopped goes on by itself once the limit resets, at one level: the host's
 * (both ids empty), a project's or a thread's. A project or thread may follow the level below, which the host resolves.
 * Nothing is shown until it is read, nor for an older host without it.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AutoResumeRow(inaba: Inaba, hostId: String, projectId: String = "", threadId: String = "", enabled: Boolean = true) {
    val scope = rememberCoroutineScope()
    var all by remember { mutableStateOf<Host.AutoResumes?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val threads = inaba.threads(hostId)
    LaunchedEffect(inaba, hostId) { attempt({}) { all = threads.getAutoResume(Host.GetAutoResumeRequest.getDefaultInstance()).getOrThrow() } }
    val read = all ?: return
    val inherits = projectId.isNotEmpty() || threadId.isNotEmpty()
    val own = when {
        threadId.isNotEmpty() -> read.threadsMap[threadId]
        projectId.isNotEmpty() -> read.projectsMap[projectId]
        else -> read.host
    }
    val value = when (own) {
        null -> if (inherits) "inherit" else "off"
        true -> "on"
        false -> "off"
    }
    val picks = buildList {
        if (inherits) add(Pick("inherit", stringResource(if (threadId.isNotEmpty()) R.string.reach_inherit else R.string.auto_resume_follow_host)))
        add(Pick("on", stringResource(R.string.on)))
        add(Pick("off", stringResource(R.string.off)))
    }
    Column {
        PickerRow(stringResource(R.string.auto_resume_title), value, picks, ListItemDefaults.segmentedShapes(0, 1), enabled = enabled) { picked ->
            scope.launch {
                attempt({ problem = it }) {
                    val req = Host.SetAutoResumeRequest.newBuilder().setProjectId(projectId).setThreadId(threadId)
                    if (picked != "inherit") req.setOn(picked == "on")
                    all = threads.setAutoResume(req.build()).getOrThrow()
                }
            }
        }
        Footer(stringResource(R.string.auto_resume_detail))
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
