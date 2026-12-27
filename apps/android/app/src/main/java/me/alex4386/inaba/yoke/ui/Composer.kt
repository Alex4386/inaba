package me.alex4386.inaba.yoke.ui

import android.content.res.Configuration
import android.text.format.DateUtils
import android.icu.text.CompactDecimalFormat
import android.view.KeyCharacterMap
import android.view.KeyEvent
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.content.consume
import androidx.compose.foundation.content.contentReceiver
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material.icons.outlined.AlternateEmail
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.PhotoLibrary
import androidx.compose.material.icons.outlined.Schedule
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.runtime.mutableIntStateOf
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.thread.ComposerInput
import me.alex4386.inaba.yoke.thread.ComposerInput.Trigger
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.Send
import androidx.compose.material.icons.filled.ArrowDownward
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Dangerous
import androidx.compose.material.icons.filled.MoreHoriz
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Bolt
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material3.AssistChip
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SuggestionChip
import androidx.compose.material3.SmallFloatingActionButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.zIndex
import kotlin.math.roundToInt
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.material3.LocalContentColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isMetaPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.google.protobuf.Timestamp
import inaba.v1.Host
import java.text.DateFormat
import java.text.NumberFormat
import java.util.Currency
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.OptionGroups
import me.alex4386.inaba.yoke.thread.Reading
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.fullest
import me.alex4386.inaba.yoke.thread.offered
import me.alex4386.inaba.yoke.thread.percent
import me.alex4386.inaba.yoke.thread.share
import me.alex4386.inaba.yoke.thread.backgroundTasks
import me.alex4386.inaba.yoke.thread.shownName

// The message box of an open thread: Inaba Yoke's Threads/Conversation/Composer.swift (Composer, UsageMeter),
// Options.swift (OptionsButton, OptionsSheet) and Queue.swift (QueueSection, QueueEditSheet).

/**
 * When the host sends "continue" by itself, the agent's usage limit having reset: today's time, or a day's, with Cancel
 * for the driver, as the host holds it to the seat (the web's status pill).
 */
@Composable
private fun ResumePlan(vm: Conversation, at: Timestamp) {
    val context = LocalContext.current
    val ms = ThreadLog.ms(at)
    val day = if (DateUtils.isToday(ms)) 0 else DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_ABBREV_MONTH
    val time = DateUtils.formatDateTime(context, ms, DateUtils.FORMAT_SHOW_TIME or day)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Icon(Icons.Outlined.Schedule, null, Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(stringResource(R.string.continues_at, time), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (!vm.watching) TextButton(onClick = { vm.cancelResume() }) { Text(stringResource(R.string.cancel)) }
    }
}

/**
 * How long until the host sends the agent's first suggestion by itself (auto-continue), counting down, with Send Now and
 * Cancel for the driver, as the host holds them to the seat.
 */
@Composable
private fun ContinuePlan(vm: Conversation, at: Timestamp) {
    val until = ThreadLog.ms(at)
    var now by remember { mutableStateOf(System.currentTimeMillis()) }
    LaunchedEffect(until) {
        while (now < until) {
            delay(1_000)
            now = System.currentTimeMillis()
        }
    }
    val left = DateUtils.formatElapsedTime(maxOf(0, (until - now + 999) / 1000))
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Icon(Icons.Outlined.Schedule, null, Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(stringResource(R.string.continue_sends_in, left), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (!vm.watching) {
            TextButton(onClick = { vm.sendContinueNow() }) { Text(stringResource(R.string.continue_send_now)) }
            TextButton(onClick = { vm.cancelContinue() }) { Text(stringResource(R.string.cancel)) }
        }
    }
}

/**
 * The queue, what the agent suggests saying next, the model and usage, then the box to write in with Stop and Send
 * beside it.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun Composer(vm: Conversation, steady: Host.Thread, store: Store, onOpen: (String) -> Unit, onRunning: (() -> Unit)?) {
    // Files left out of the last ones added, and why: said by the attachments, not in a dialog.
    val refused = vm.refused
    val attach = rememberAttach(vm.reading, held = { vm.attachments }, add = { vm.attachments += it }, refused = { vm.refused += it }, started = { vm.refused = emptyList() })
    Column(
        Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(start = 12.dp, end = 12.dp, top = 4.dp, bottom = 8.dp)
            // Files dropped on the box from another app, or put in by the keyboard, are attached; text goes on to the field.
            .contentReceiver { content ->
                val clip = content.clipEntry.clipData
                val uris = (0 until clip.itemCount).mapNotNull { clip.getItemAt(it).uri }
                if (uris.isEmpty() || vm.watching) return@contentReceiver content
                attach.take(uris)
                content.consume { it.uri != null }
            },
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (steady.queueCount > 0) Queue(vm, steady)
        // None in a side chat, whose panels open the parent thread's, which lists the parent's tasks.
        val running = backgroundTasks(steady, vm.log)
        if (hasStatusLine(vm, steady, side = onRunning == null)) {
            // As high as the button from the start, so the conversation does not move as it comes and goes.
            Row(Modifier.heightIn(min = 40.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    if (steady.hasResumeAt()) ResumePlan(vm, steady.resumeAt)
                    if (steady.hasContinueAt()) ContinuePlan(vm, steady.continueAt)
                    if (compacting(vm)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp)
                            Text(stringResource(R.string.compacting), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    if (running.isNotEmpty() && onRunning != null) RunningChip(running, onRunning)
                }
                if (!vm.following) JumpToLatest(vm)
            }
        }
        val busy = vm.busy
        // Ctrl-. pressed in the box, for Stop to act on, as the iPhone's Command-. (YokeCommands' Stop).
        var stops by remember { mutableIntStateOf(0) }
        val text = vm.draft
        val length = text.trim().length
        val over = length > MAX_CHARS
        val attachments = vm.attachments
        val offered = offered(vm.log.suggestions, busy, text)?.takeIf { !vm.watching && attachments.isEmpty() }
        var tooLong by remember { mutableStateOf(false) }
        // Said to TalkBack as the text passes the limit, as the count turning red is not heard.
        val view = androidx.compose.ui.platform.LocalView.current
        val tooLongSaid = stringResource(R.string.too_long, MAX_CHARS)
        androidx.compose.runtime.LaunchedEffect(over) { if (over) view.announceForAccessibility(tooLongSaid) }
        val focus = remember { FocusRequester() }
        // The token closed with Escape, until what is typed changes.
        var dismissed by remember(text) { mutableStateOf(false) }
        val trigger = ComposerInput.trigger(text)?.takeIf { !dismissed && !vm.watching && (it !is Trigger.File || vm.filesModule) }
        val fileQuery = (trigger as? Trigger.File)?.query
        var files by remember { mutableStateOf(emptyList<String>()) }
        // Waits for a pause in typing before asking the host; a reply to an older query is dropped with its effect.
        LaunchedEffect(fileQuery) {
            if (fileQuery == null) {
                files = emptyList()
            } else {
                delay(120)
                vm.searchFiles(fileQuery)?.let { files = it }
            }
        }
        val suggestions = when (trigger) {
            is Trigger.Command -> ComposerInput.commands(trigger.query, steady.commandsList).let { (ours, theirs) ->
                ours.map { Suggestion("/$it", stringResource(if (it == "side") R.string.command_side else if (it == "clear") R.string.command_clear else if (it == "model") R.string.command_model else R.string.command_compact), "/$it ", builtin = it) } +
                    theirs.map { Suggestion("/${it.name}", if (it.hint.isEmpty()) it.description else "${it.description} · ${it.hint}", "/${it.name} ") }
            }
            is Trigger.File -> files.map { Suggestion(it, "", "@$it ", file = true) }
            null -> emptyList()
        }
        // The one the keys of a keyboard would pick.
        var active by remember(trigger is Trigger.Command) { mutableIntStateOf(0) }
        val run: (String, String) -> Unit = { command, arg ->
            if (command == "model") {
                vm.showingOptions = true
            } else {
                vm.command(command, arg, onOpen)
            }
        }
        val pick: (Suggestion) -> Unit = { s ->
            active = 0
            // Commands with nothing to type after them run when picked.
            if (s.builtin != null && s.builtin in ComposerInput.runsAtOnce) {
                vm.draft = ""
                run(s.builtin, "")
            } else {
                if (trigger != null) vm.draft = trigger.insert(text, s.insert)
                focus.requestFocus()
            }
        }
        // A keyboard with keys, where → and Return are there to press.
        val keys = LocalConfiguration.current.keyboard == Configuration.KEYBOARD_QWERTY
        val send = send@{ interrupt: Boolean, takePrediction: Boolean ->
            if (attach.reading > 0) return@send
            ComposerInput.builtin(text)?.let { (command, arg) ->
                vm.draft = ""
                return@send run(command, arg)
            }
            val message = text.trim().ifEmpty { if (takePrediction) offered?.firstOrNull().orEmpty() else "" }
            when {
                message.isEmpty() && attachments.isEmpty() -> {}
                message.length > MAX_CHARS -> tooLong = true
                else -> {
                    vm.draft = ""
                    // Files named with @ go as attachments the agent reads by path.
                    vm.send(message, attachments + ComposerInput.mentions(message), interrupt)
                    vm.attachments = emptyList()
                    vm.refused = emptyList()
                }
            }
        }
        // Asked once a message is sent, as that is when being told the agent needs one means something.
        val askNotifications = rememberNotificationAsk(store)
        LaunchedEffect(vm.sent) { if (vm.sent > 0) askNotifications() }
        if (offered != null && offered.size > 1) {
            val label = stringResource(R.string.suggested_next)
            LazyRow(Modifier.semantics { contentDescription = label }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                items(offered.drop(1)) { p ->
                    SuggestionChip(
                        onClick = {
                            vm.draft = p
                            focus.requestFocus()
                        },
                        label = { Text(p, maxLines = 1, overflow = TextOverflow.Ellipsis) },
                        modifier = Modifier.widthIn(max = 280.dp),
                    )
                }
            }
        }
        if (suggestions.isNotEmpty()) SuggestionList(suggestions, active, pick)
        val options = !vm.watching && (steady.optionsCount > 0 || vm.providers.size > 1)
        // Its own read of the thread: usage moves with each event of a running turn, which must not draw the whole box again.
        val metered by remember(vm) { derivedStateOf { vm.thread?.takeIf { it.hasUsage() }?.usage?.let { it.size > 0 || it.fullest != null } == true } }
        if (offered != null || options || metered || length > WARN_CHARS) {
            Row(Modifier.padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                // Puts the suggestion in the box to edit, where Send sends it as it is. → does too, said where there is one.
                Box(Modifier.weight(1f)) {
                    offered?.firstOrNull()?.let { first ->
                        FilledTonalButton(onClick = {
                            vm.draft = first
                            focus.requestFocus()
                        }) { Text(stringResource(if (keys) R.string.fill_in_hint else R.string.fill_in), maxLines = 1, overflow = TextOverflow.Ellipsis) }
                    }
                }
                if (options) OptionsButton(vm, steady)
                if (metered) UsageMeter(vm)
                if (length > WARN_CHARS) {
                    Text(
                        stringResource(R.string.char_count, length, MAX_CHARS), style = MaterialTheme.typography.labelMedium,
                        color = if (over) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
        }
        if (attachments.isNotEmpty() || attach.reading > 0) {
            AttachmentRow(attachments, attach.reading > 0, enabled = !vm.watching) { i -> vm.attachments = attachments.filterIndexed { k, _ -> k != i } }
        }
        if (refused.isNotEmpty()) {
            Row(Modifier.padding(horizontal = 4.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Icon(Icons.Outlined.ErrorOutline, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                Text(refused.joinToString("\n"), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        Row(verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            AttachMenu(attach, enabled = !vm.watching)
            // The field's own value, for where its cursor is; what is put in from outside (a suggestion, a message that
            // could not be sent) takes its place with the cursor after it.
            var field by remember { mutableStateOf(TextFieldValue(text, TextRange(text.length))) }
            TextField(
                value = if (field.text == text) field else TextFieldValue(text, TextRange(text.length)),
                onValueChange = {
                    field = it
                    if (it.text != text) vm.draft = it.text
                },
                enabled = !vm.watching,
                placeholder = {
                    Text(offered?.firstOrNull() ?: stringResource(if (busy) R.string.placeholder_busy else R.string.placeholder), maxLines = 2, overflow = TextOverflow.Ellipsis)
                },
                minLines = 1,
                maxLines = 6,
                shape = RoundedCornerShape(28.dp),
                colors = TextFieldDefaults.colors(
                    focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent, disabledIndicatorColor = Color.Transparent,
                    focusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh, unfocusedContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                    disabledContainerColor = MaterialTheme.colorScheme.surfaceContainerHigh,
                ),
                // The on-screen Return makes a new line, as on iOS: only the Send button sends from it.
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                modifier = Modifier.weight(1f).focusRequester(focus).onPreviewKeyEvent { e ->
                    // Keys of a keyboard with keys alone. One an input method is composing with (Japanese, Chinese) never
                    // gets here: Android hands a key to the input method first, and it keeps the ones it uses.
                    val native = e.nativeKeyEvent
                    if (e.type != KeyEventType.KeyDown || native.flags and KeyEvent.FLAG_SOFT_KEYBOARD != 0 || native.deviceId == KeyCharacterMap.VIRTUAL_KEYBOARD) return@onPreviewKeyEvent false
                    val first = offered?.firstOrNull()
                    val picked = suggestions.getOrNull(minOf(active, suggestions.size - 1))
                    when {
                        // The list of commands or files has the arrows, Tab, Return and Escape while it is up.
                        picked != null && e.key == Key.DirectionUp -> {
                            active = (active - 1 + suggestions.size) % suggestions.size
                            true
                        }
                        picked != null && e.key == Key.DirectionDown -> {
                            active = (active + 1) % suggestions.size
                            true
                        }
                        picked != null && (e.key == Key.Tab || ((e.key == Key.Enter || e.key == Key.NumPadEnter) && !e.isShiftPressed)) -> {
                            pick(picked)
                            true
                        }
                        picked != null && e.key == Key.Escape -> {
                            dismissed = true
                            true
                        }
                        // → on an empty box takes the prediction the placeholder shows, rather than sending it on a stray Return.
                        e.key == Key.DirectionRight && first != null && !e.isShiftPressed && !e.isCtrlPressed && !e.isAltPressed && !e.isMetaPressed -> {
                            vm.draft = first
                            true
                        }
                        busy && e.isShortcut(Key.Period) -> {
                            stops++
                            true
                        }
                        // Shift-Return is the field's own new line.
                        (e.key == Key.Enter || e.key == Key.NumPadEnter) && !e.isShiftPressed -> {
                            // Ctrl-Return stops the running turn and sends now instead of queueing.
                            send(e.isCtrlPressed && busy, false)
                            true
                        }
                        else -> false
                    }
                },
            )
            val tasks = steady.backgroundTasksList
            if (busy || tasks.isNotEmpty()) StopButton(vm, busy, tasks, stops)
            SendButton(
                enabled = !vm.watching && !over && attach.reading == 0 && (length > 0 || attachments.isNotEmpty() || offered != null),
                over = over,
                busy = busy,
                onSend = { send(false, true) },
                onSendNow = { send(true, false) },
            )
        }
        if (tooLong) {
            AlertDialog(
                onDismissRequest = { tooLong = false },
                title = { Text(stringResource(R.string.too_long_title)) },
                text = { Text(stringResource(R.string.too_long, MAX_CHARS)) },
                confirmButton = { TextButton(onClick = { tooLong = false }) { Text(stringResource(R.string.ok)) } },
            )
        }
    }
}

/** A compaction under way, said above the box beside the background work, not in the conversation (threadlog.Blocks). */
private fun compacting(vm: Conversation) = vm.log.items.any { it.hasCompaction() && it.compaction.status == "in_progress" }

/** Whether a line above the box says what goes on; Jump to Latest is at its end then, and over the conversation without one. */
internal fun hasStatusLine(vm: Conversation, steady: Host.Thread, side: Boolean) =
    steady.hasResumeAt() || steady.hasContinueAt() || compacting(vm) || (!side && backgroundTasks(steady, vm.log).isNotEmpty())

/** Back to the newest message, for a reader up from it. */
@Composable
internal fun JumpToLatest(vm: Conversation) {
    SmallFloatingActionButton(onClick = { vm.jumps++ }) { Icon(Icons.Filled.ArrowDownward, stringResource(R.string.jump_to_latest)) }
}

/** What runs in the background, counted by kind as the host lists it, opening the running agents in the thread's info. */
@Composable
private fun RunningChip(tasks: List<Host.BackgroundTask>, onClick: () -> Unit) {
    // A host that says no kind lists commands (the panel shows them so too).
    val kinds = tasks.map { if (it.kind == Host.BackgroundTask.Kind.KIND_UNSPECIFIED) Host.BackgroundTask.Kind.KIND_COMMAND else it.kind }.distinct()
    val label = when (kinds.singleOrNull()) {
        Host.BackgroundTask.Kind.KIND_COMMAND -> R.plurals.bg_running_commands
        Host.BackgroundTask.Kind.KIND_SUBAGENT -> R.plurals.bg_running_subagents
        Host.BackgroundTask.Kind.KIND_WORKFLOW_AGENT -> R.plurals.bg_running_workflow_agents
        else -> R.plurals.bg_running_tasks
    }
    AssistChip(onClick = onClick, label = { Text(pluralStringResource(label, tasks.size, tasks.size)) })
}

/** A command or a file the list under way offers: what it shows, and what picking it writes. */
private data class Suggestion(val label: String, val detail: String, val insert: String, val builtin: String? = null, val file: Boolean = false)

/**
 * What "/" or "@" being typed offers, over the box: inaba's own commands, then the agent's with what each does, or the
 * folder's files (Composer.suggestionList). active is the one a keyboard's Return picks.
 */
@Composable
private fun SuggestionList(suggestions: List<Suggestion>, active: Int, pick: (Suggestion) -> Unit) {
    val state = rememberLazyListState()
    val (ours, theirs) = suggestions.partition { it.builtin != null }
    // Headers are rows of the list too, so the one picked by the keys is found after them.
    LaunchedEffect(active) { state.animateScrollToItem(if (active == 0) 0 else active + (if (ours.isNotEmpty()) 1 else 0) + (if (active >= ours.size) 1 else 0)) }
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh, shape = RoundedCornerShape(16.dp), modifier = Modifier.fillMaxWidth().heightIn(max = 220.dp)) {
        LazyColumn(state = state) {
            val section = { title: Int, rows: List<Suggestion> ->
                if (rows.isNotEmpty()) {
                    item {
                        Text(
                            stringResource(title), Modifier.padding(start = 16.dp, end = 16.dp, top = 10.dp, bottom = 4.dp),
                            style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    items(rows) { s ->
                        Row(
                            Modifier.fillMaxWidth().background(if (suggestions.indexOf(s) == active) MaterialTheme.colorScheme.primary.copy(alpha = 0.15f) else Color.Transparent)
                                .clickable(role = Role.Button) { pick(s) }.padding(horizontal = 16.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
                        ) {
                            Icon(
                                if (s.builtin != null) Icons.Outlined.AutoAwesome else if (s.file) Icons.Outlined.AlternateEmail else Icons.Outlined.Terminal, null,
                                Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            // A path's end says the most.
                            Text(s.label, maxLines = 1, overflow = if (s.file) TextOverflow.StartEllipsis else TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                            if (s.detail.isNotEmpty()) {
                                Text(
                                    s.detail, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        }
                    }
                }
            }
            section(R.string.inaba_commands, ours)
            section(if (theirs.firstOrNull()?.file == true) R.string.files else R.string.commands, theirs)
        }
    }
}

// The model and options

/**
 * The model and the agent's settings, by the usage meter: the model and its effort to pick at once from a menu, and the
 * sheet with the rest one item down (OptionsButton). Android's menus do not nest, so an option's choices take the menu's place.
 */
@Composable
private fun OptionsButton(vm: Conversation, steady: Host.Thread) {
    val options = vm.options
    val pending = vm.pendingOptions
    val groups = remember(options) { OptionGroups(options) }
    var open by remember { mutableStateOf(false) }
    // The option whose choices the menu lists; it opens at its first page each time.
    var page by remember(open) { mutableStateOf<String?>(null) }
    val label = groups.label(vm.providerName(steady.provider))
    val name = stringResource(R.string.model_and_options)
    Box {
        FilledTonalButton(
            onClick = { open = true },
            contentPadding = PaddingValues(horizontal = 12.dp),
            modifier = Modifier.height(36.dp).widthIn(max = 220.dp).semantics { contentDescription = "$name, $label" },
        ) {
            if (pending.isNotEmpty() || vm.switchingProvider != null) {
                CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
            } else {
                Text(label, Modifier.clearAndSetSemantics {}, style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        DropdownMenu(open, { open = false }) {
            val direct = listOfNotNull(groups.model, groups.effort)
            val picking = direct.find { it.id == page }
            if (picking != null) {
                Back(picking.name) { page = null }
                for (c in picking.choicesList) {
                    DropdownMenuItem(
                        text = { Text(c.name) },
                        onClick = {
                            open = false
                            if (c.value != picking.value) vm.pick(picking.id, c.value)
                        },
                        trailingIcon = { if (c.value == picking.value) Icon(Icons.Filled.Check, stringResource(R.string.selected)) },
                    )
                }
            } else {
                for (o in direct) {
                    DropdownMenuItem(
                        text = {
                            Column {
                                Text(o.name)
                                Text(
                                    o.choicesList.find { it.value == o.value }?.name ?: o.value, maxLines = 1, overflow = TextOverflow.Ellipsis,
                                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                        },
                        onClick = { page = o.id },
                        enabled = o.id !in pending,
                        trailingIcon = { Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null) },
                    )
                }
                if (direct.isNotEmpty()) HorizontalDivider()
                Item(stringResource(R.string.all_options), Icons.Outlined.Tune) {
                    open = false
                    vm.showingOptions = true
                }
            }
        }
    }
}

/**
 * The model (on a page of its own: searched, with favorites), its effort, its switches, the mode, the rest of the
 * agent's options, and the provider to hand the conversation to between turns (OptionsSheet). Each pick goes to the
 * running session at once.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun OptionsSheet(vm: Conversation, steady: Host.Thread, store: Store, onDismiss: () -> Unit) {
    val options = vm.options
    val pending = vm.pendingOptions
    val groups = remember(options) { OptionGroups(options) }
    // The option whose models are listed on their page, over the sheet.
    var modelPage by remember { mutableStateOf<String?>(null) }
    val row: (Host.SessionOption) -> SheetRow = { o ->
        { shapes ->
            if (o.boolean) {
                SwitchRow(o.name, o.value == "true", shapes, detail = o.description, enabled = o.id !in pending) { vm.pick(o.id, if (it) "true" else "false") }
            } else {
                OptionRow(o, o.value, shapes, enabled = o.id !in pending, onModel = { modelPage = o.id }) { if (it != o.value) vm.pick(o.id, it) }
            }
        }
    }
    val gap = @Composable { Spacer(Modifier.height(16.dp)) }
    RowsSheet(stringResource(R.string.model_and_options), onDismiss) {
        val first = listOfNotNull(groups.model, groups.effort)
        if (first.isNotEmpty()) {
            gap()
            Group(first.map(row))
            groups.effort?.description?.takeIf { it.isNotEmpty() }?.let { Footer(it) }
        }
        val second = groups.switches + listOfNotNull(groups.mode)
        if (second.isNotEmpty()) {
            gap()
            Group(second.map(row))
        }
        for (o in groups.rest) {
            gap()
            Group(listOf(row(o)))
            // A switch says it under its own name.
            if (!o.boolean && o.description.isNotEmpty()) Footer(o.description)
        }
        // Another provider takes over only between turns; mid-turn the thread keeps its own.
        val agents = vm.providers.filter { it.structured }
        if (agents.size > 1) {
            gap()
            PickerRow(
                stringResource(R.string.agent), vm.switchingProvider ?: steady.provider, agents.map { Pick(it.id, it.shownName) },
                ListItemDefaults.segmentedShapes(0, 1), enabled = !vm.busy && vm.switchingProvider == null, onPick = { if (it != steady.provider) vm.switchProvider(it) },
            )
            Footer(stringResource(if (vm.busy) R.string.switch_agent_wait else R.string.switch_agent_detail))
        }
    }
    options.find { it.id == modelPage }?.let { model ->
        // Over the sheet and the whole screen, as the page is a screen of its own where a thread is started.
        Dialog(onDismissRequest = { modelPage = null }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
            ModelList(store, model, model.value, onBack = { modelPage = null }) {
                if (it != model.value) vm.pick(model.id, it)
                modelPage = null
                onDismiss()
            }
        }
    }
}

// Usage

/** How full the agent's context window is, as a ring, and a rate-limit window past 90% in red; tapped, the numbers (UsageMeter). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun UsageMeter(vm: Conversation) {
    val usage = vm.thread?.takeIf { it.hasUsage() }?.usage ?: return
    val share = usage.share
    val fullest = usage.fullest
    var open by remember { mutableStateOf(false) }
    val colors = MaterialTheme.colorScheme
    val ring = if (share > 0.8) colors.error else colors.onSurfaceVariant
    val context = stringResource(R.string.context_full, percent(share))
    val limit = fullest?.let { stringResource(R.string.limit_used, it.name, percent(it.usedFraction)) }
    // What the meter shows, said: the context when its size is known, and the limit drawn in red.
    val said = listOfNotNull(context.takeIf { usage.size > 0 || limit == null }, limit).joinToString(", ")
    Surface(onClick = { open = true }, shape = CircleShape, color = colors.surfaceContainerHigh, modifier = Modifier.semantics(mergeDescendants = true) {
        contentDescription = said
        role = Role.Button
    }) {
        // Cleared here, not on the Surface: there it would take the Surface's own click away with the ring and the figure.
        Row(Modifier.padding(9.dp).clearAndSetSemantics {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            if (usage.size > 0) {
                CircularProgressIndicator(progress = { share.toFloat() }, modifier = Modifier.size(18.dp), color = ring, trackColor = colors.outlineVariant, strokeWidth = 2.5.dp, strokeCap = StrokeCap.Round, gapSize = 0.dp)
            }
            if (fullest != null) {
                Icon(Icons.Filled.Warning, null, Modifier.size(16.dp), tint = colors.error)
                Text("${percent(fullest.usedFraction)}%", style = MaterialTheme.typography.labelMedium, color = colors.error)
            }
        }
    }
    if (!open) return
    ModalBottomSheet(onDismissRequest = { open = false }) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(start = 24.dp, end = 24.dp, bottom = 24.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (usage.size > 0) {
                // The window as a ring: what the thread has taken of it, and what is left.
                Box(Modifier.align(Alignment.CenterHorizontally).padding(bottom = 8.dp).clearAndSetSemantics {}, contentAlignment = Alignment.Center) {
                    CircularProgressIndicator(
                        progress = { share.toFloat() }, modifier = Modifier.size(140.dp), color = if (share > 0.8) colors.error else colors.primary,
                        trackColor = colors.surfaceContainerHighest, strokeWidth = 16.dp, strokeCap = StrokeCap.Butt, gapSize = 2.dp,
                    )
                    Text("${percent(share)}%", style = MaterialTheme.typography.headlineSmall)
                }
                val compact = remember { CompactDecimalFormat.getInstance(Locale.getDefault(), CompactDecimalFormat.CompactStyle.SHORT) }
                Text(stringResource(R.string.context_tokens, percent(share), compact.format(usage.used), compact.format(usage.size)))
            }
            if (usage.cost > 0) {
                val money = remember(usage.currency) {
                    NumberFormat.getCurrencyInstance().apply { currency = runCatching { Currency.getInstance(usage.currency) }.getOrDefault(Currency.getInstance("USD")) }
                }
                Text(money.format(usage.cost))
            }
            for (l in usage.limitsList) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.limit_used, l.name, percent(l.usedFraction)), color = if (l.usedFraction >= 0.9) colors.error else Color.Unspecified)
                    if (l.hasResetsAt()) {
                        val at = DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(ThreadLog.ms(l.resetsAt)))
                        Text(stringResource(R.string.resets, at), color = colors.onSurfaceVariant)
                    }
                }
            }
        }
    }
}

// The queue

/**
 * The messages waiting for the running turn, in the order they will go, each one movable, editable, sendable at once
 * or removable from its menu (QueueSection). The host sends the thread again whenever its queue changes, from here or elsewhere.
 */
@Composable
private fun Queue(vm: Conversation, steady: Host.Thread) {
    val scope = rememberCoroutineScope()
    // The message a move, send or removal is on its way for; one at a time.
    var busy by remember { mutableStateOf<String?>(null) }
    var editing by remember { mutableStateOf<Host.QueuedMessage?>(null) }
    val act: (String, suspend () -> Unit) -> Unit = { id, call ->
        if (busy == null) {
            busy = id
            scope.launch {
                try {
                    call()
                } finally {
                    busy = null
                }
            }
        }
    }
    val label = stringResource(R.string.queued_messages)
    // The message held and dragged, how far it has gone, and a row's height, which tells where it lands.
    var dragging by remember { mutableStateOf<String?>(null) }
    var dragY by remember { mutableFloatStateOf(0f) }
    var rowHeight by remember { mutableIntStateOf(0) }
    val haptics = LocalHapticFeedback.current
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHigh, shape = RoundedCornerShape(22.dp), modifier = Modifier.fillMaxWidth().semantics { contentDescription = label }) {
        Column(Modifier.padding(start = 16.dp, end = 4.dp, top = 4.dp, bottom = 4.dp)) {
            val queue = steady.queueList
            queue.forEachIndexed { i, q ->
                if (i > 0) HorizontalDivider(Modifier.padding(end = 12.dp))
                val held = dragging == q.id
                val movable = busy == null && !vm.watching && queue.size > 1
                Row(
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier
                        .onSizeChanged { rowHeight = it.height }
                        .zIndex(if (held) 1f else 0f)
                        .graphicsLayer { translationY = if (held) dragY else 0f }
                        .background(if (held) MaterialTheme.colorScheme.surfaceContainerHighest else Color.Transparent, RoundedCornerShape(12.dp))
                        // Held and dragged onto another row, it takes that row's place, as on the web and the iPhone; the
                        // menu's Move Up and Move Down stay, for TalkBack and a keyboard.
                        .pointerInput(q.id, i, movable) {
                            if (!movable) return@pointerInput
                            detectDragGesturesAfterLongPress(
                                onDragStart = {
                                    haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                    dragging = q.id
                                    dragY = 0f
                                },
                                onDrag = { change, amount ->
                                    change.consume()
                                    dragY += amount.y
                                },
                                onDragEnd = {
                                    val to = if (rowHeight > 0) (i + (dragY / rowHeight).roundToInt()).coerceIn(0, queue.size - 1) else i
                                    dragging = null
                                    dragY = 0f
                                    if (to != i) act(q.id) { vm.moveQueued(q.id, to) }
                                },
                                onDragCancel = {
                                    dragging = null
                                    dragY = 0f
                                },
                            )
                        },
                ) {
                    Text(
                        if (q.resume) stringResource(R.string.restarted) else q.text.replace('\n', ' '), maxLines = 1, overflow = TextOverflow.Ellipsis,
                        style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f),
                        color = MaterialTheme.colorScheme.onSurface.copy(alpha = if (busy == q.id) 0.6f else 1f),
                    )
                    if (q.attachmentsCount > 0) Icon(Icons.Outlined.AttachFile, stringResource(R.string.has_attachments), Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                    if (busy == q.id) CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                    var menu by remember(q.id) { mutableStateOf(false) }
                    val then = { run: () -> Unit ->
                        {
                            menu = false
                            run()
                        }
                    }
                    Box {
                        IconButton(onClick = { menu = true }, enabled = busy == null && !vm.watching) { Icon(Icons.Filled.MoreHoriz, stringResource(R.string.queued_actions)) }
                        DropdownMenu(menu, { menu = false }) {
                            Item(stringResource(R.string.move_up), Icons.Filled.ArrowUpward, enabled = i > 0, onClick = then { act(q.id) { vm.moveQueued(q.id, i - 1) } })
                            Item(stringResource(R.string.move_down), Icons.Filled.ArrowDownward, enabled = i < queue.size - 1, onClick = then { act(q.id) { vm.moveQueued(q.id, i + 1) } })
                            Item(stringResource(R.string.edit), Icons.Outlined.Edit, onClick = then { editing = q })
                            Item(stringResource(R.string.send_now), Icons.AutoMirrored.Outlined.Send, onClick = then { act(q.id) { vm.sendQueuedNow(q.id) } })
                            HorizontalDivider()
                            Item(stringResource(R.string.remove_from_queue), Icons.Filled.Close, danger = true, onClick = then { act(q.id) { vm.cancelQueued(q.id) } })
                        }
                    }
                }
            }
            if (steady.queuePaused) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(stringResource(R.string.queue_paused), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                    if (busy == "resume") CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                    TextButton(onClick = { act("resume") { vm.resumeQueue().join() } }, enabled = busy == null && !vm.watching) { Text(stringResource(R.string.resume)) }
                }
            }
        }
    }
    editing?.let { QueueEditSheet(vm, it) { editing = null } }
}

/**
 * A queued message open for editing: its text, which of its attachments it keeps, and files added (QueueEditSheet).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun QueueEditSheet(vm: Conversation, queued: Host.QueuedMessage, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var text by remember { mutableStateOf(queued.text) }
    var kept by remember { mutableStateOf(queued.attachmentsList.indices.toList()) }
    var added by remember { mutableStateOf(emptyList<Host.Attachment>()) }
    var saving by remember { mutableStateOf(false) }
    val progress = remember { mutableStateMapOf<Int, Float>() }
    val tooLong = stringResource(R.string.too_long, MAX_CHARS)
    // Checked against the same caps as the composer, counting what the message keeps.
    // The sheet's own, as what is added in it is: both go when it closes.
    val attach = rememberAttach(remember { Reading(scope) }, held = { kept.map { queued.getAttachments(it) } + added }, add = { added += it }, refused = { vm.problem = it })
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.fillMaxWidth().navigationBarsPadding().imePadding().padding(start = 24.dp, end = 24.dp, bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(R.string.edit_queued_message), style = MaterialTheme.typography.titleLarge)
            OutlinedTextField(
                text, { text = it }, Modifier.fillMaxWidth(), enabled = !saving, label = { Text(stringResource(R.string.queued_message)) }, minLines = 3, maxLines = 12,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
            )
            Text(stringResource(R.string.attachments), style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
            val row = @Composable { a: Host.Attachment, uploaded: Float?, remove: () -> Unit ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Uploading(uploaded) { FileChip(a) }
                    Spacer(Modifier.weight(1f))
                    IconButton(onClick = remove, enabled = !saving) { Icon(Icons.Filled.Close, stringResource(R.string.remove_named, a.name)) }
                }
            }
            for (k in kept) row(queued.getAttachments(k), null) { kept = kept - k }
            added.forEachIndexed { i, a -> row(a, progress[i]) { added = added.filterIndexed { k, _ -> k != i } } }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                TextButton(onClick = attach.photos, enabled = !saving) {
                    Icon(Icons.Outlined.PhotoLibrary, null, Modifier.size(18.dp))
                    Spacer(Modifier.size(8.dp))
                    Text(stringResource(R.string.add_photos))
                }
                TextButton(onClick = attach.files, enabled = !saving) {
                    Icon(Icons.Outlined.Folder, null, Modifier.size(18.dp))
                    Spacer(Modifier.size(8.dp))
                    Text(stringResource(R.string.add_files))
                }
                if (attach.reading > 0) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            }
            Row(Modifier.align(Alignment.End), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) }
                Button(
                    enabled = !saving && attach.reading == 0 && (text.isNotBlank() || kept.isNotEmpty() || added.isNotEmpty()),
                    onClick = {
                        if (text.trim().length > MAX_CHARS) {
                            vm.problem = tooLong
                        } else {
                            saving = true
                            scope.launch {
                                // A failure keeps the editor open.
                                if (vm.editQueued(queued, text, kept, added, progress)) onDismiss()
                                saving = false
                                progress.clear()
                            }
                        }
                    },
                ) {
                    if (saving) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text(stringResource(R.string.save))
                }
            }
        }
    }
}

// Stop and Send

/**
 * Stop asks the agent to stop; once the host has taken that and the turn still runs, it becomes Force Stop, which asks
 * first. With background work running, Stop first asks whether that goes too, and with only that running it is there to
 * stop it all. Held while a request is on its way.
 */
@Composable
private fun StopButton(vm: Conversation, busy: Boolean, tasks: List<Host.BackgroundTask>, keyed: Int) {
    val scope = rememberCoroutineScope()
    // Whether Stop was pressed for the turn still running.
    var stopping by remember(busy) { mutableStateOf(false) }
    var requesting by remember { mutableStateOf(false) }
    var forcing by remember { mutableStateOf(false) }
    var asking by remember { mutableStateOf(false) }
    val stop = { force: Boolean, background: Boolean ->
        requesting = true
        scope.launch {
            // Stopping the background work ends the agent's process: there is nothing left to force.
            if (vm.interrupt(force, background) && !background) stopping = true
            requesting = false
        }
        Unit
    }
    val press = {
        when {
            stopping -> forcing = true
            tasks.isNotEmpty() -> asking = true
            else -> stop(false, false)
        }
    }
    // Only presses made while it shows: one from an earlier turn is not taken for this one. A shortcut asks nothing:
    // it stops the turn only, as Stop does where no question fits (docs/ai/decisions.md).
    var handled by remember { mutableIntStateOf(keyed) }
    LaunchedEffect(keyed) {
        if (keyed != handled) {
            handled = keyed
            if (!vm.watching && !requesting) if (stopping) forcing = true else stop(false, false)
        }
    }
    Box {
        FilledTonalIconButton(
            onClick = press,
            enabled = !vm.watching && !requesting,
            modifier = Modifier.size(56.dp),
        ) {
            when {
                stopping -> Icon(Icons.Filled.Dangerous, stringResource(R.string.force_stop), tint = MaterialTheme.colorScheme.error)
                busy -> Icon(Icons.Filled.Stop, stringResource(R.string.stop))
                else -> Icon(Icons.Outlined.StopCircle, stringResource(R.string.stop_background))
            }
        }
        DropdownMenu(asking, { asking = false }) {
            if (busy) {
                StopChoice(stringResource(R.string.stop_turn_only), stopTurnHelp(tasks), Icons.Filled.Stop, danger = false) {
                    asking = false
                    stop(false, false)
                }
            }
            StopChoice(stringResource(if (busy) R.string.stop_all else R.string.stop_all_background), stringResource(R.string.stop_all_help), Icons.Filled.Dangerous, danger = true) {
                asking = false
                stop(false, true)
            }
        }
    }
    if (forcing) {
        AlertDialog(
            onDismissRequest = { forcing = false },
            title = { Text(stringResource(R.string.not_stopped_title)) },
            text = { Text(stringResource(R.string.not_stopped)) },
            confirmButton = {
                TextButton(onClick = {
                    forcing = false
                    stop(true, false)
                }) { Text(stringResource(R.string.force_stop), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { forcing = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

/** What stopping only the turn leaves of the background work: what keeps running, and that workflows end with it. */
@Composable
private fun stopTurnHelp(tasks: List<Host.BackgroundTask>): String {
    val keep = tasks.count { !it.endsWithTurn }
    return listOfNotNull(
        if (keep > 0) pluralStringResource(R.plurals.stop_keeps_running, keep, keep) else null,
        if (keep < tasks.size) stringResource(R.string.stop_workflows_end) else null,
    ).joinToString(" · ")
}

/** A choice of how far Stop goes, with what it means under it. */
@Composable
private fun StopChoice(label: String, help: String, icon: ImageVector, danger: Boolean, onClick: () -> Unit) {
    val color = if (danger) MaterialTheme.colorScheme.error else Color.Unspecified
    DropdownMenuItem(
        text = {
            Column {
                Text(label, color = color)
                Text(help, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        onClick = onClick,
        leadingIcon = { Icon(icon, null, tint = if (danger) MaterialTheme.colorScheme.error else LocalContentColor.current) },
    )
}

/**
 * Send, as Messages' round button; while a turn runs it adds to the queue, and a long press offers to send now, stopping
 * the turn. A Surface with combinedClickable, as IconButton takes no long press.
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SendButton(enabled: Boolean, over: Boolean, busy: Boolean, onSend: () -> Unit, onSendNow: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val label = stringResource(if (over) R.string.too_long_title else if (busy) R.string.add_to_queue else R.string.send)
    val more = stringResource(R.string.more)
    Box {
        Surface(
            shape = CircleShape,
            color = if (enabled) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.12f),
            contentColor = if (enabled) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.38f),
            modifier = Modifier.size(56.dp).minimumInteractiveComponentSize().clip(CircleShape)
                .semantics {
                    contentDescription = label
                    role = Role.Button
                }
                .combinedClickable(enabled = enabled, onClick = onSend, onLongClickLabel = more.takeIf { busy }, onLongClick = { if (busy) menu = true }),
        ) {
            Box(contentAlignment = Alignment.Center) { Icon(Icons.Filled.ArrowUpward, null) }
        }
        DropdownMenu(menu, { menu = false }) {
            Item(stringResource(R.string.send_now), Icons.Outlined.Bolt) {
                menu = false
                onSendNow()
            }
        }
    }
}
