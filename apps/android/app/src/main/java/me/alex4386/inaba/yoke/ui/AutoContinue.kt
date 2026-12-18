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

/** The waits offered, in minutes; the host's 0 is its default of 10. */
private val WAITS = listOf(5, 10, 15, 30, 60)

/**
 * Whether a turn that ends offering suggestions sends the first one by itself, and after how long, at one level: the host's
 * (both ids empty), a project's or a thread's, as AutoResumeRow. A project or thread may follow the level below, which the
 * host resolves; its wait shows once it has a setting of its own, where 0 follows the level below too. Nothing is shown
 * until it is read, nor for an older host without it.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AutoContinueRow(inaba: Inaba, hostId: String, projectId: String = "", threadId: String = "", enabled: Boolean = true) {
    val scope = rememberCoroutineScope()
    var all by remember { mutableStateOf<Host.AutoContinues?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val threads = inaba.threads(hostId)
    LaunchedEffect(inaba, hostId) { attempt({}) { all = threads.getAutoContinue(Host.GetAutoContinueRequest.getDefaultInstance()).getOrThrow() } }
    val read = all ?: return
    val inherits = projectId.isNotEmpty() || threadId.isNotEmpty()
    val own = when {
        threadId.isNotEmpty() -> read.threadsMap[threadId]
        projectId.isNotEmpty() -> read.projectsMap[projectId]
        else -> read.host
    }
    val set = { setting: Host.AutoContinue? ->
        scope.launch {
            attempt({ problem = it }) {
                val req = Host.SetAutoContinueRequest.newBuilder().setProjectId(projectId).setThreadId(threadId)
                if (setting != null) req.setSetting(setting)
                all = threads.setAutoContinue(req.build()).getOrThrow()
            }
        }
    }
    val follow = stringResource(if (threadId.isNotEmpty()) R.string.reach_inherit else R.string.auto_resume_follow_host)
    val picks = buildList {
        if (inherits) add(Pick("inherit", follow))
        add(Pick("on", stringResource(R.string.on)))
        add(Pick("off", stringResource(R.string.off)))
    }
    val value = when {
        own == null -> if (inherits) "inherit" else "off"
        own.on -> "on"
        else -> "off"
    }
    val waits = buildList {
        if (inherits) add(Pick("0", follow))
        for (m in WAITS) add(Pick(m.toString(), stringResource(R.string.auto_continue_minutes, m)))
    }
    val wait = own?.waitMinutes?.takeIf { it > 0 || inherits } ?: 10
    Column {
        PickerRow(stringResource(R.string.auto_continue_title), value, picks, ListItemDefaults.segmentedShapes(0, if (own != null) 2 else 1), enabled = enabled) { picked ->
            set(if (picked == "inherit") null else (own ?: Host.AutoContinue.getDefaultInstance()).toBuilder().setOn(picked == "on").build())
        }
        if (own != null) {
            PickerRow(stringResource(R.string.auto_continue_wait), wait.toString(), waits, ListItemDefaults.segmentedShapes(1, 2), enabled = enabled) { picked ->
                set(own.toBuilder().setWaitMinutes(picked.toInt()).build())
            }
        }
        Footer(stringResource(R.string.auto_continue_detail))
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
