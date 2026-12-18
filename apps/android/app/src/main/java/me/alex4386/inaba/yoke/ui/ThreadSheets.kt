package me.alex4386.inaba.yoke.ui

import android.text.format.DateUtils
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.unit.dp
import inaba.v1.Host
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.AGENT_LANGUAGES
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.isWorking
import me.alex4386.inaba.yoke.thread.shellQuoted

// An open thread's Info and its settings, from its More menu: Inaba Yoke's Threads/Conversation/ThreadInfoView.swift
// and ThreadSettingsView.swift (with its CopyRow). A panel and a sheet there; bottom sheets here.

internal typealias SheetRow = @Composable (ListItemShapes) -> Unit

/** A sheet of grouped rows under its title, on the container settings' rows sit on. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun RowsSheet(title: String, onDismiss: () -> Unit, content: @Composable () -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, containerColor = MaterialTheme.colorScheme.surfaceContainer) {
        Column(Modifier.verticalScroll(rememberScrollState()).navigationBarsPadding().padding(start = 16.dp, end = 16.dp, bottom = 24.dp)) {
            Text(title, Modifier.padding(horizontal = 8.dp), style = MaterialTheme.typography.titleLarge)
            content()
        }
    }
}

/** Rows drawn as one group, as Settings groups them. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun Group(rows: List<SheetRow>) {
    Column(verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap)) {
        rows.forEachIndexed { i, row -> row(ListItemDefaults.segmentedShapes(i, rows.size)) }
    }
}

/** A name and what it is, to read. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ValueRow(label: String, shapes: ListItemShapes, value: @Composable () -> Unit) {
    SegmentedListItem(shapes = shapes, trailingContent = value) { Text(label) }
}

@Composable
internal fun Plain(text: String) = Text(text, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)

/** A value to read, select and copy: an id, a folder, a command (CopyRow). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun CopyRow(title: String, value: String, shapes: ListItemShapes) {
    val copy = rememberCopy()
    SegmentedListItem(
        shapes = shapes,
        supportingContent = {
            SelectionContainer { Text(value, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)) }
        },
        trailingContent = { IconButton(onClick = { copy(value) }) { Icon(Icons.Outlined.ContentCopy, stringResource(R.string.copy)) } },
    ) { Text(title) }
}

/**
 * Where a thread runs, at a glance: the host, the agent, the folder, and in a repository its git branch, switched here
 * by its driver, and how much is changed (ThreadInfoView).
 */
@Composable
internal fun ThreadInfoSheet(vm: Conversation, thread: Host.Thread, onChanges: () -> Unit, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    val git = vm.git
    var branches by remember { mutableStateOf(emptyList<String>()) }
    var switching by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(git?.branch) { branches = vm.branches() }
    // The status may be from when the thread last came to rest: read as the sheet opens too.
    LaunchedEffect(vm) { vm.loadGit() }
    RowsSheet(stringResource(R.string.info), onDismiss) {
        Spacer(Modifier.height(16.dp))
        Group(listOf(
            { shapes ->
                ValueRow(stringResource(R.string.host), shapes) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(vm.host?.name ?: vm.hostId, style = MaterialTheme.typography.bodyLarge)
                        vm.host?.let { Plain(stringResource(if (it.online) R.string.online else R.string.offline)) }
                    }
                }
            },
            { shapes -> ValueRow(stringResource(R.string.agent), shapes) { Plain(vm.providerName(thread.provider)) } },
            { shapes -> CopyRow(stringResource(R.string.folder), thread.cwd, shapes) },
        ))
        // Go to closes the sheet, for the conversation under it to show the call.
        RunningAgents(vm, thread, onGoTo = onDismiss) { Header(it) }
        if (git == null || !git.repository) return@RowsSheet
        Header(stringResource(R.string.git))
        val detached = stringResource(R.string.detached)
        val name = { branch: String -> branch.ifEmpty { detached } }
        Group(listOf(
            { shapes ->
                val going = switching
                when {
                    going != null -> ValueRow(stringResource(R.string.branch), shapes) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                            Plain(name(going))
                        }
                    }
                    // Switched by its driver alone: a watcher sees the branch, as on the web.
                    branches.isEmpty() || vm.watching -> ValueRow(stringResource(R.string.branch), shapes) { Plain(name(git.branch)) }
                    else -> PickerRow(
                        stringResource(R.string.branch), git.branch,
                        (branches + listOfNotNull(git.branch.takeIf { it !in branches })).map { Pick(it, name(it)) }, shapes,
                    ) { branch ->
                        if (branch != git.branch) {
                            switching = branch
                            scope.launch {
                                vm.checkout(branch)
                                switching = null
                            }
                        }
                    }
                }
            },
            // Opens what is not committed, changed or not, as the iPhone's row does.
            { shapes ->
                val label = if (git.filesCount == 0) stringResource(R.string.no_changes) else pluralStringResource(R.plurals.changed_files_count, git.filesCount, git.filesCount)
                SegmentedListItem(
                    onClick = onChanges, shapes = shapes,
                    trailingContent = { if (git.filesCount > 0) GitLineCounts(git.additions, git.deletions, MaterialTheme.typography.bodyLarge) },
                ) { Text(label) }
            },
        ))
    }
}

/**
 * A thread's own settings and what it runs on: the language its agent talks in, whether it goes on after a usage limit,
 * and the agent session it goes on with,
 * with the command that takes it up at a terminal on the host (ThreadSettingsView).
 */
@Composable
internal fun ThreadSettingsSheet(vm: Conversation, thread: Host.Thread, onDismiss: () -> Unit) {
    val context = LocalContext.current
    // Read again as it opens: only GetThread says how to resume the session.
    val read by produceState<Host.Thread?>(null, vm) { value = vm.read() }
    val native = read?.nativeSessionId?.ifEmpty { null } ?: thread.nativeSessionId
    val resume = read?.resumeCommandList.orEmpty()
    RowsSheet(stringResource(R.string.thread_settings), onDismiss) {
        Header(stringResource(R.string.general))
        val picks = buildList {
            add(Pick("", stringResource(R.string.language_own)))
            for ((tag, name) in AGENT_LANGUAGES) add(Pick(tag, name))
            // One set elsewhere, as by an API call, is shown as itself.
            if (thread.language.isNotEmpty() && AGENT_LANGUAGES.none { it.first == thread.language }) add(Pick(thread.language, thread.language))
        }
        // Agents still working in the background end with the session a language change closes.
        PickerRow(
            stringResource(R.string.language), thread.language, picks, ListItemDefaults.segmentedShapes(0, 1), enabled = !thread.isWorking && !vm.watching,
        ) { tag -> if (tag != thread.language) vm.update { setLanguage(tag) } }
        Footer(stringResource(if (thread.isWorking) R.string.language_wait else R.string.language_detail))
        // Held to the seat, as any change to the thread; the server checks it too.
        AutoResumeRow(vm.inaba, vm.hostId, threadId = thread.id, enabled = !vm.watching)
        AutoContinueRow(vm.inaba, vm.hostId, threadId = thread.id, enabled = !vm.watching)
        Header(stringResource(R.string.session))
        Group(buildList<SheetRow> {
            add { shapes ->
                ValueRow(stringResource(R.string.agent), shapes) {
                    Column(horizontalAlignment = Alignment.End) {
                        Text(vm.providerName(thread.provider), style = MaterialTheme.typography.bodyLarge)
                        Text(
                            stringResource(if (thread.mode == Host.ThreadMode.THREAD_MODE_TERMINAL) R.string.runs_in_terminal else R.string.runs_in_chat),
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
            if (native.isEmpty()) {
                add { shapes -> SegmentedListItem(shapes = shapes, supportingContent = { Text(stringResource(R.string.no_session)) }) { Text(stringResource(R.string.agent_session)) } }
            } else {
                add { shapes -> CopyRow(stringResource(R.string.agent_session), native, shapes) }
            }
            if (resume.isNotEmpty()) add { shapes -> CopyRow(stringResource(R.string.resume_at_terminal), resume.joinToString(" ", transform = ::shellQuoted), shapes) }
            add { shapes -> CopyRow(stringResource(if (thread.worktree) R.string.folder_worktree else R.string.folder_projects), thread.cwd, shapes) }
            add { shapes -> CopyRow(stringResource(R.string.thread_id), thread.id, shapes) }
            if (thread.hasCreatedAt()) {
                add { shapes ->
                    ValueRow(stringResource(R.string.started), shapes) {
                        Plain(DateUtils.formatDateTime(context, ThreadLog.ms(thread.createdAt), DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_YEAR or DateUtils.FORMAT_SHOW_TIME))
                    }
                }
            }
        })
        // Held to the seat, as any change to the thread; the server checks it too.
        Header(stringResource(R.string.reach_title))
        ReachSection(vm.inaba, vm.hostId, threadId = thread.id, enabled = !vm.watching)
    }
}
