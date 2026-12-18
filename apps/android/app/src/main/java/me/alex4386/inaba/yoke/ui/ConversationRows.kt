package me.alex4386.inaba.yoke.ui

import android.icu.text.MeasureFormat
import android.icu.util.Measure
import android.icu.util.MeasureUnit
import androidx.core.net.toUri
import android.text.format.DateUtils
import android.text.format.Formatter
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.background
import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.CallSplit
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.automirrored.outlined.Undo
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.outlined.Checklist
import androidx.compose.material.icons.outlined.ChevronRight
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Difference
import androidx.compose.material.icons.outlined.FormatQuote
import androidx.compose.material.icons.outlined.RestartAlt
import androidx.compose.material.icons.outlined.SelectAll
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.StopCircle
import androidx.compose.material.icons.filled.Dangerous
import androidx.compose.material.icons.outlined.MyLocation
import androidx.compose.material.icons.automirrored.outlined.Article
import androidx.compose.material.icons.outlined.SmartToy
import androidx.compose.material.icons.outlined.AccountTree
import android.widget.Toast
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Circle
import androidx.compose.material.icons.outlined.Compress
import androidx.compose.material.icons.outlined.Description
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.ExpandLess
import androidx.compose.material.icons.outlined.ExpandMore
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.PanTool
import androidx.compose.material.icons.outlined.Pending
import androidx.compose.material.icons.outlined.Psychology
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ElevatedCard
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedCard
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.CardDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.LocalContentColor
import android.content.Intent
import android.view.ActionMode
import android.view.Menu
import android.view.MenuItem
import android.widget.TextView
import com.connectrpc.Code
import com.connectrpc.ConnectException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.thread.ThreadText
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import inaba.v1.Files
import inaba.v1.Host
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.ComposerInput
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.Upload
import me.alex4386.inaba.yoke.thread.backgroundTasks
import me.alex4386.inaba.yoke.thread.FormSchema
import me.alex4386.inaba.yoke.thread.numeric
import me.alex4386.inaba.yoke.thread.ThreadLog
import java.util.Locale

/** One item of the conversation as it stands on its own (Inaba Yoke's Rows.swift). */
@Composable
fun ItemRow(item: Host.ThreadLogItem, vm: Conversation, key: String, inWorkLog: Boolean = false) {
    when (item.kindCase) {
        Host.ThreadLogItem.KindCase.USER -> UserBubble(item.user, vm)
        Host.ThreadLogItem.KindCase.ASSISTANT -> if (inWorkLog) Markdown(item.assistant.text) else Answer(item.assistant, vm)
        Host.ThreadLogItem.KindCase.THOUGHT -> ThoughtRow(item.thought.text, key)
        Host.ThreadLogItem.KindCase.ERROR -> StepRow(Icons.Outlined.ErrorOutline, MaterialTheme.colorScheme.error) {
            Text(
                buildAnnotatedString {
                    withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(stringResource(R.string.turn_failed)) }
                    append(" ")
                    append(item.error.text)
                },
                color = MaterialTheme.colorScheme.error,
            )
        }
        Host.ThreadLogItem.KindCase.NOTE -> Centered(noteText(item.note, vm))
        Host.ThreadLogItem.KindCase.RESTARTED -> Row(Modifier.fillMaxWidth().padding(horizontal = 24.dp), horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally), verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Outlined.RestartAlt, null, Modifier.size(16.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(stringResource(R.string.restarted), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center, modifier = Modifier.weight(1f, fill = false))
        }
        Host.ThreadLogItem.KindCase.NOTICE -> {
            val notice = item.notice
            val tint = when (notice.severity) {
                "error" -> MaterialTheme.colorScheme.error
                "warning" -> Orange
                else -> MaterialTheme.colorScheme.onSurfaceVariant
            }
            StepRow(if (notice.severity == "error") Icons.Outlined.ErrorOutline else if (notice.severity == "warning") Icons.Outlined.WarningAmber else Icons.Outlined.Info, tint) {
                Text(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(plain(sentByAgent(notice.sentTo) ?: notice.title)) }
                        if (notice.description.isNotEmpty()) append(plain(" " + notice.description))
                    },
                )
            }
        }
        Host.ThreadLogItem.KindCase.COMPACTION -> CompactionRow(item.compaction, key)
        Host.ThreadLogItem.KindCase.TOOL -> ToolRow(item.tool, vm, key)
        Host.ThreadLogItem.KindCase.PERMISSION -> PermissionCard(item.permission, vm)
        Host.ThreadLogItem.KindCase.FORM -> FormCard(item.form, vm)
        // What a turn changed in the folder; opens that turn's diff (ChangesRow), where there is a screen to open it on.
        Host.ThreadLogItem.KindCase.CHANGES -> {
            val c = item.changes
            val open = LocalOpenChanges.current
            val hint = stringResource(R.string.shows_turn_changes)
            Box(if (open != null) Modifier.fillMaxWidth().clickable(onClickLabel = hint) { open(c.before, c.after) } else Modifier) {
                StepRow(Icons.Outlined.Difference) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(stringResource(R.string.changed_files, c.files))
                        GitLineCounts(c.additions, c.deletions, androidx.compose.material3.LocalTextStyle.current)
                        if (open != null) {
                            Spacer(Modifier.weight(1f))
                            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, Modifier.size(18.dp))
                        }
                    }
                }
            }
        }
        Host.ThreadLogItem.KindCase.PLAN -> PlanCard(item.plan)
        Host.ThreadLogItem.KindCase.RAW -> Expandable(key, item.raw.json.isNotEmpty(), header = { Text(item.raw.method, fontFamily = FontFamily.Monospace) }) {
            CodeBox { Selectable { Text(item.raw.json) } }
        }
        Host.ThreadLogItem.KindCase.TURN, Host.ThreadLogItem.KindCase.KIND_NOT_SET, null -> {}
    }
}

// The colours the iPhone app gives what is done, under way, and worth a look (Rows.swift's .green, .blue, .orange).
internal val Green = Color(0xFF2E9E4F)
private val Blue = Color(0xFF2F7DE1)
internal val Orange = Color(0xFFE67E00)

/** Opens another thread from inside the conversation: a fork made from an answer. */
internal val LocalOpenThread = compositionLocalOf<(String) -> Unit> { {} }

/** Opens a file of the host in the Files panel, at a line when given: one an answer links to. */
internal val LocalOpenFile = compositionLocalOf<((Files.FindFileLinksResponse.Link) -> Unit)?> { null }

/**
 * Whether text here is selected by a long press. Not inside an answer, whose long press is its menu: Select Text there
 * gives the whole answer to select from.
 */
private val LocalSelectable = compositionLocalOf { true }

@Composable
private fun Selectable(content: @Composable () -> Unit) {
    if (LocalSelectable.current) SelectionContainer(content = content) else content()
}

@Composable
private fun noteText(note: Host.ThreadLogItem.Note, vm: Conversation): String = when (note.kind) {
    Host.ThreadLogItem.Note.Kind.KIND_REWOUND_ELSEWHERE -> stringResource(R.string.note_rewound_elsewhere)
    Host.ThreadLogItem.Note.Kind.KIND_PROVIDER_CHANGED -> stringResource(R.string.note_provider_changed, vm.providerName(note.from), vm.providerName(note.to))
    Host.ThreadLogItem.Note.Kind.KIND_TURN_ENDED -> stringResource(R.string.note_turn_ended, note.reason)
    Host.ThreadLogItem.Note.Kind.KIND_TO_TERMINAL -> stringResource(R.string.note_to_terminal)
    Host.ThreadLogItem.Note.Kind.KIND_FROM_TERMINAL -> stringResource(R.string.note_from_terminal)
    Host.ThreadLogItem.Note.Kind.KIND_STOP_ASKED -> stringResource(R.string.note_stop_asked, note.to)
    else -> stringResource(R.string.note_rewound)
}

@Composable
private fun Centered(text: String) {
    Text(
        text, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
        textAlign = TextAlign.Center, modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp),
    )
}

/** A small icon and what happened, in the work log's quiet style. */
@Composable
private fun StepRow(icon: ImageVector, tint: Color = MaterialTheme.colorScheme.onSurfaceVariant, content: @Composable () -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        Icon(icon, null, Modifier.size(18.dp).padding(top = 1.dp), tint = tint)
        Box(Modifier.weight(1f)) {
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.material3.LocalContentColor provides tint,
                androidx.compose.material3.LocalTextStyle provides MaterialTheme.typography.bodyMedium,
            ) { content() }
        }
    }
}

/** A row that opens to more, keeping whether it is open with its key; its header is told, to show more of itself. */
@Composable
private fun Expandable(key: String, more: Boolean, header: @Composable (open: Boolean) -> Unit, content: @Composable () -> Unit) {
    var open by rememberSaveable(key) { mutableStateOf(false) }
    Column(Modifier.animateContentSize(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(
            Modifier.fillMaxWidth().then(if (more) Modifier.clickable(onClickLabel = stringResource(if (open) R.string.shows_less else R.string.shows_all)) { open = !open } else Modifier),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.weight(1f)) {
                CompositionLocalProvider(
                    LocalContentColor provides MaterialTheme.colorScheme.onSurfaceVariant,
                    androidx.compose.material3.LocalTextStyle provides MaterialTheme.typography.bodyMedium,
                ) { header(open) }
            }
            if (more) Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (open) content()
    }
}

/** Monospaced text in a box that scrolls both ways, as a tool's input and output. */
@Composable
private fun CodeBox(content: @Composable () -> Unit) {
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(8.dp), modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.heightIn(max = 320.dp).verticalScroll(rememberScrollState()).horizontalScroll(rememberScrollState()).padding(10.dp)) {
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.material3.LocalTextStyle provides MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
            ) { content() }
        }
    }
}

@Composable
private fun timeText(at: Long): String = DateUtils.formatDateTime(LocalContext.current, at, DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_TIME)

/** A long-press menu's first line: when it was said. */
@Composable
private fun SaidAt(at: Long) = DropdownMenuItem(text = { Text(timeText(at)) }, onClick = {}, enabled = false)

@Composable
private fun MenuAction(label: Int, icon: ImageVector, destructive: Boolean = false, onClick: () -> Unit) {
    val tint = if (destructive) MaterialTheme.colorScheme.error else Color.Unspecified
    DropdownMenuItem(
        text = { Text(stringResource(label), color = tint) },
        leadingIcon = { Icon(icon, null, tint = if (destructive) tint else LocalContentColor.current) },
        onClick = onClick,
    )
}

/**
 * A person's message: right-aligned, with what it attached above it. Long-pressed anywhere, attachments too: when it
 * was said, Copy, and between turns Rewind to Here, which asks first (UserBubble).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun UserBubble(user: Host.ThreadLogItem.User, vm: Conversation) {
    val copy = rememberCopy()
    var menu by remember { mutableStateOf(false) }
    var rewinding by remember { mutableStateOf(false) }
    val said = stringResource(R.string.you_said, user.text)
    val time = DateUtils.formatDateTime(LocalContext.current, ThreadLog.ms(user.at), DateUtils.FORMAT_SHOW_TIME)
    Box(Modifier.fillMaxWidth().padding(start = 40.dp), contentAlignment = Alignment.CenterEnd) {
        Box {
            Column(
                Modifier.clip(RoundedCornerShape(18.dp)).combinedClickable(onClick = {}, onLongClick = { menu = true }),
                horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                if (user.attachmentsCount > 0) AttachmentStrip(user.attachmentsList, user.seq, onLongClick = { menu = true }) { vm.attachment(user.seq, it) }
                if (user.text.isNotEmpty()) {
                    Bubble(plain(user.text), Modifier.semantics {
                        contentDescription = said
                        stateDescription = time
                    })
                }
                // Another thread's agent sent it, through inaba, on someone's behalf.
                if (user.hasFrom()) {
                    val f = user.from
                    Text(
                        stringResource(R.string.reach_from, f.threadTitle.ifEmpty { stringResource(R.string.new_thread) }, f.hostName.ifEmpty { f.hostId }, f.userName.ifEmpty { f.userId }),
                        style = MaterialTheme.typography.labelSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                SaidAt(ThreadLog.ms(user.at))
                MenuAction(R.string.copy, Icons.Outlined.ContentCopy) {
                    copy(user.text)
                    menu = false
                }
                // Only between turns: a running turn cannot be taken back.
                if (!vm.busy && !vm.watching) {
                    MenuAction(R.string.rewind_to_here, Icons.AutoMirrored.Outlined.Undo, destructive = true) {
                        rewinding = true
                        menu = false
                    }
                }
            }
        }
    }
    if (rewinding) {
        val worktree = vm.steady?.worktree == true
        val rewind = { files: Boolean ->
            rewinding = false
            vm.rewind(user.seq, files)
        }
        AlertDialog(
            onDismissRequest = { rewinding = false },
            title = { Text(stringResource(R.string.rewind_title)) },
            text = { Text(stringResource(if (worktree) R.string.rewind_message_worktree else R.string.rewind_message)) },
            confirmButton = {
                TextButton(onClick = { rewind(false) }) { Text(stringResource(R.string.rewind_conversation), color = MaterialTheme.colorScheme.error) }
                if (worktree) TextButton(onClick = { rewind(true) }) { Text(stringResource(R.string.rewind_restore), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { rewinding = false }) { Text(stringResource(R.string.cancel)) } },
        )
    }
}

@Composable
private fun Bubble(text: androidx.compose.ui.text.AnnotatedString, modifier: Modifier = Modifier) {
    Surface(color = MaterialTheme.colorScheme.tertiaryContainer, shape = RoundedCornerShape(18.dp), modifier = modifier) {
        Text(text, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(horizontal = 14.dp, vertical = 9.dp))
    }
}

/**
 * The agent's answer to a turn, with what can be done with it, long-pressed: Copy, Select Text, Quote, Share and Fork
 * from Here (AnswerView; Share is Android's own, where the iPhone has it in the text's selection).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun Answer(a: Host.ThreadLogItem.Text, vm: Conversation) {
    val copy = rememberCopy()
    val context = LocalContext.current
    val open = LocalOpenThread.current
    var menu by remember { mutableStateOf(false) }
    var selecting by remember { mutableStateOf(false) }
    val forkTitle = stringResource(R.string.fork_title, vm.steady?.let { it.title.ifEmpty { it.provider } }.orEmpty())
    // When it was said, to TalkBack, as on the person's own message (AnswerView's accessibilityValue).
    val time = DateUtils.formatDateTime(context, ThreadLog.ms(a.at), DateUtils.FORMAT_SHOW_TIME)
    Box(Modifier.fillMaxWidth().combinedClickable(onClick = {}, onLongClick = { menu = true }).semantics { stateDescription = time }) {
        // The paths that name files, found by the host, once the text has stopped changing a moment.
        val shown by produceState(vm.linkedFiles(a.text), a.text, vm.filesModule) {
            value = vm.linkedFiles(a.text)
            if (value == null) delay(500)
            vm.linkFiles(a.text)?.let { value = it }
        }
        val openFile = LocalOpenFile.current
        // The host's links name the files it found, by their place in its list, and open in Files.
        val onLink: (String) -> Boolean = { link ->
            val found = link.removePrefix(Conversation.FILE_LINK).takeIf { it != link }?.toIntOrNull()?.let { shown?.linksList?.getOrNull(it) }
            found?.takeIf { openFile != null }?.let { openFile?.invoke(it); true } ?: false
        }
        val markdown = shown?.markdown?.takeIf { it.isNotEmpty() } ?: a.text
        CompositionLocalProvider(LocalSelectable provides false) { Markdown(markdown, onLink = onLink) }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            SaidAt(ThreadLog.ms(a.at))
            MenuAction(R.string.copy, Icons.Outlined.ContentCopy) {
                copy(a.text)
                menu = false
            }
            MenuAction(R.string.select_text, Icons.Outlined.SelectAll) {
                selecting = true
                menu = false
            }
            MenuAction(R.string.quote, Icons.Outlined.FormatQuote) {
                vm.quote(a.text)
                menu = false
            }
            MenuAction(R.string.share, Icons.Outlined.Share) {
                menu = false
                runCatching { context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, a.text), null)) }
            }
            MenuAction(R.string.fork_from_here, Icons.AutoMirrored.Outlined.CallSplit) {
                menu = false
                vm.fork(a.seq, forkTitle, open)
            }
        }
    }
    if (selecting) {
        SelectTextSheet(a.text, onQuote = {
            vm.quote(it)
            selecting = false
        }) { selecting = false }
    }
}

/**
 * An answer's text to select from, whose selection menu offers Quote, which puts the selection in the composer
 * (SelectTextSheet). The platform's own text view, as Compose's selection does not say what is selected.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SelectTextSheet(text: String, onQuote: (String) -> Unit, onDismiss: () -> Unit) {
    val quote = stringResource(R.string.quote)
    val color = MaterialTheme.colorScheme.onSurface.toArgb()
    val size = MaterialTheme.typography.bodyLarge.fontSize.value
    val quoting by androidx.compose.runtime.rememberUpdatedState(onQuote)
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Text(stringResource(R.string.select_text), style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(horizontal = 24.dp))
        AndroidView(
            modifier = Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding().padding(horizontal = 24.dp, vertical = 16.dp),
            factory = { context ->
                TextView(context).apply {
                    setTextIsSelectable(true)
                    textSize = size
                    setTextColor(color)
                    customSelectionActionModeCallback = object : ActionMode.Callback {
                        override fun onCreateActionMode(mode: ActionMode, menu: Menu): Boolean {
                            menu.add(Menu.NONE, QUOTE, 0, quote).setShowAsAction(MenuItem.SHOW_AS_ACTION_ALWAYS)
                            return true
                        }

                        override fun onPrepareActionMode(mode: ActionMode, menu: Menu) = false

                        override fun onActionItemClicked(mode: ActionMode, item: MenuItem): Boolean {
                            if (item.itemId != QUOTE) return false
                            val (from, to) = minOf(selectionStart, selectionEnd) to maxOf(selectionStart, selectionEnd)
                            if (from in 0 until to) quoting(this@apply.text.substring(from, to))
                            mode.finish()
                            return true
                        }

                        override fun onDestroyActionMode(mode: ActionMode) {}
                    }
                }
            },
            update = { if (it.text.toString() != text) it.text = text },
        )
    }
}

private const val QUOTE = 1

/** The agent's reasoning, four lines until tapped; opened when what is being found is in it. */
@Composable
private fun ThoughtRow(text: String, key: String) {
    var open by rememberSaveable(key) { mutableStateOf(false) }
    val find = LocalFind.current
    // So a match past the fourth line is not counted unseen.
    LaunchedEffect(find, text) { if (ThreadText.matches(find.trim(), text).isNotEmpty()) open = true }
    Box(Modifier.clickable(onClickLabel = stringResource(if (open) R.string.shows_less else R.string.shows_all)) { open = !open }) {
        StepRow(Icons.Outlined.Psychology) {
            Text(plain(text), maxLines = if (open) Int.MAX_VALUE else 4, overflow = TextOverflow.Ellipsis)
        }
    }
}

/** The agent compacting its context: under way, or how it went, with the summary it left to unfold. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun CompactionRow(c: Host.Compaction, key: String) {
    val label = when {
        c.status == "in_progress" -> stringResource(R.string.compacting)
        c.status == "completed" -> stringResource(R.string.compacted)
        c.status == "failed" && c.error.isEmpty() -> stringResource(R.string.compact_failed)
        c.status == "failed" -> stringResource(R.string.compact_failed_because, c.error)
        else -> stringResource(R.string.compact_stopped)
    }
    if (c.status == "in_progress") {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            LoadingIndicator(Modifier.size(20.dp))
            Text(label, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        return
    }
    val tint = if (c.status == "failed") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant
    Expandable(key, c.summary.isNotEmpty(), header = { StepRow(Icons.Outlined.Compress, tint) { Text(label) } }) { Markdown(c.summary) }
}

private fun toolIcon(kind: String): ImageVector = when (kind) {
    "execute" -> Icons.Outlined.Terminal
    "read" -> Icons.Outlined.Description
    "edit", "delete", "move" -> Icons.Outlined.Edit
    "search" -> Icons.Outlined.Search
    "fetch" -> Icons.Outlined.Language
    "think" -> Icons.Outlined.Psychology
    else -> Icons.Outlined.Build
}

/** A tool call: one line, opened to all of its title, what it was given and what it gave back, to read and select. */
@Composable
internal fun ToolRow(t: Host.ThreadLogItem.Tool, vm: Conversation, key: String) {
    val failed = t.status == "failed"
    val more = t.output.isNotEmpty() || t.imagesCount > 0 || (t.input.isNotEmpty() && t.input != t.title)
    // Marked for a moment when Go to brought it into view.
    val flash by animateColorAsState(if (vm.flashCall == t.id) MaterialTheme.colorScheme.primary.copy(alpha = 0.16f) else Color.Transparent, label = "flash")
    Column(Modifier.background(flash, RoundedCornerShape(8.dp)), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Expandable(
            key, more,
            header = { open ->
                StepRow(toolIcon(t.kind), if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            plain(t.title.ifEmpty { t.kind.ifEmpty { "tool" } }), maxLines = if (open) Int.MAX_VALUE else 1, overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false), fontFamily = if (t.kind == "execute") FontFamily.Monospace else null,
                        )
                        // Only a failure is worth a word; the rest is the normal course of things.
                        if (failed) Text(stringResource(R.string.failed_lower), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.error)
                    }
                }
            },
        ) {
            val shown = t.input.isNotEmpty() && t.input != t.title
            // Images alone, as a picture the agent read, open to the images without an empty box above them.
            if (shown || t.output.isNotEmpty() || t.imagesCount == 0) {
                // Left to right whatever the language: it is code and output.
                CompositionLocalProvider(androidx.compose.ui.platform.LocalLayoutDirection provides androidx.compose.ui.unit.LayoutDirection.Ltr) {
                    CodeBox {
                        Selectable {
                            Column {
                                if (shown) {
                                    Text(plain(if (t.kind == "execute") "$ ${t.input}" else t.input))
                                    HorizontalDivider(Modifier.padding(vertical = 8.dp).width(240.dp))
                                }
                                if (t.output.isNotEmpty()) Text(plain(t.output))
                                else if (t.imagesCount == 0) Text(stringResource(R.string.no_output), color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
            }
            if (t.imagesCount > 0) {
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    t.imagesList.forEachIndexed { i, a -> SentImage(a, t.imagesSeq to i) { vm.attachment(t.imagesSeq, i) } }
                }
            }
            // When the call began and how long it took, as the web and the iPhone show it under what it gave back; an older host does not say.
            if (t.hasAt()) {
                val at = ThreadLog.ms(t.at)
                val whole = timeText(at)
                val time = DateUtils.formatDateTime(LocalContext.current, at, DateUtils.FORMAT_SHOW_TIME)
                Text(
                    if (t.hasEndedAt()) stringResource(R.string.tool_started_took, time, duration(ThreadLog.ms(t.endedAt) - at)) else stringResource(R.string.tool_started, time),
                    style = MaterialTheme.typography.labelMedium,
                    color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.semantics { contentDescription = whole },
                )
            }
        }
        // The host's group for this row when it has one (a subagent's too, whose steps show only there), else the log's.
        val agents = vm.agentGroups[t.id]?.agentsList ?: t.agentsList
        if (agents.isNotEmpty()) WorkflowAgentsRow(t.id, agents, vm, key)
    }
}

private val Host.WorkflowAgent.running get() = !done && !stopped

/** How long an agent ran, or has run so far; null when the host did not say when it started. */
private fun Host.WorkflowAgent.ran(now: Long): String? {
    if (!hasStartedAt()) return null
    val end = if (hasEndedAt()) ThreadLog.ms(endedAt) else if (running) now else return null
    return duration(end - ThreadLog.ms(startedAt))
}

/** The time now, told again each second while something is timed by it. */
@Composable
private fun rememberNow(ticking: Boolean): Long {
    val now by produceState(System.currentTimeMillis(), ticking) {
        while (ticking) {
            delay(1000)
            value = System.currentTimeMillis()
        }
    }
    return now
}

/** How an agent stands: running, done, or stopped before it finished (red when it says why). */
@Composable
private fun AgentState(done: Boolean, stopped: Boolean, failed: Boolean = false) {
    when {
        done -> Icon(Icons.Outlined.Check, stringResource(R.string.agent_done), Modifier.size(14.dp), tint = Green)
        stopped -> Icon(Icons.Outlined.StopCircle, stringResource(R.string.agent_stopped), Modifier.size(14.dp), tint = if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        else -> {
            val running = stringResource(R.string.agent_running)
            CircularProgressIndicator(Modifier.size(12.dp).semantics { contentDescription = running }, strokeWidth = 1.5.dp)
        }
    }
}

/**
 * The agents a background workflow spawned: one folded line saying how many and how far along, opened to a line per
 * agent; each agent's own conversation opens in a sheet (WorkflowAgentsRow).
 */
@Composable
private fun WorkflowAgentsRow(toolCallId: String, agents: List<Host.WorkflowAgent>, vm: Conversation, key: String) {
    val done = agents.count { it.done }
    val running = agents.count { it.running }
    val stopped = agents.size - done - running
    val what = if (agents.all { it.command }) pluralStringResource(R.plurals.background_commands, agents.size, agents.size)
    else pluralStringResource(R.plurals.agents, agents.size, agents.size)
    val how = when {
        running > 0 -> stringResource(R.string.agents_running, running, done)
        stopped > 0 -> stringResource(R.string.agents_stopped, done, stopped)
        else -> stringResource(R.string.agents_all_done)
    }
    var open by rememberSaveable("$key/agents") { mutableStateOf(false) }
    var shown by remember { mutableStateOf<String?>(null) }
    val now = rememberNow(open && running > 0)
    OutlinedCard(shape = RoundedCornerShape(8.dp)) {
        Column(Modifier.animateContentSize()) {
            Row(
                Modifier.fillMaxWidth().clickable(onClickLabel = stringResource(if (open) R.string.shows_less else R.string.shows_all)) { open = !open }.padding(10.dp),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                AgentState(done = running == 0 && stopped == 0, stopped = running == 0)
                Text(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(what) }
                        append("  ")
                        append(how)
                    },
                    style = MaterialTheme.typography.labelMedium, modifier = Modifier.weight(1f),
                )
                Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            if (open) {
                agents.forEach { a ->
                    // A command has no conversation of its own to open.
                    AgentLine(a, now, Modifier.clickable(enabled = !a.command) { shown = a.id }.padding(horizontal = 10.dp, vertical = 6.dp))
                }
                Spacer(Modifier.size(4.dp))
            }
        }
    }
    shown?.let { id -> agents.find { it.id == id } }?.let { AgentTranscript(toolCallId, it, vm) { shown = null } }
}

/** One agent: its state, label, phase, what it does now or why it stopped, and how long it has run (AgentLine). */
@Composable
internal fun AgentLine(agent: Host.WorkflowAgent, now: Long, modifier: Modifier = Modifier) {
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    val error = MaterialTheme.colorScheme.error
    val stoppedWord = stringResource(R.string.agent_stopped)
    Row(modifier.fillMaxWidth().semantics(mergeDescendants = true) {}, verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        AgentState(agent.done, agent.stopped, failed = agent.error.isNotEmpty())
        Text(
            buildAnnotatedString {
                append(agent.label.ifEmpty { agent.id })
                if (agent.phase.isNotEmpty()) withStyle(SpanStyle(color = quiet)) { append("  " + agent.phase) }
                if (agent.running && agent.activity.isNotEmpty()) withStyle(SpanStyle(color = quiet, fontFamily = FontFamily.Monospace)) { append("  " + agent.activity) }
                if (agent.stopped) withStyle(SpanStyle(color = if (agent.error.isEmpty()) quiet else error)) { append("  " + agent.error.ifEmpty { stoppedWord }) }
            },
            style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
        )
        agent.ran(now)?.let { Text(it, style = MaterialTheme.typography.labelMedium, color = quiet) }
        if (!agent.command) Icon(Icons.Outlined.ChevronRight, null, Modifier.size(16.dp), tint = quiet)
    }
}

/** One background agent's own conversation, a workflow's or a subagent's, read only, kept current while it runs (AgentTranscript). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AgentTranscript(toolCallId: String, agent: Host.WorkflowAgent, vm: Conversation, onDismiss: () -> Unit) {
    var steps by remember { mutableStateOf<List<Host.WorkflowStep>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    // The host sends the conversation again whenever it grows, and ends the stream once the agent is done. A broken
    // stream is opened again, as the log's is: said from the second break in a row, so it does not just freeze.
    LaunchedEffect(agent.id) {
        var wait = 1000L
        while (true) {
            try {
                vm.watchAgent(toolCallId, agent.id) {
                    steps = it
                    error = null
                    wait = 1000
                }
                return@LaunchedEffect
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // A host before WatchWorkflowAgent will not have it on a second try.
                val older = (e as? ConnectException)?.code == Code.UNIMPLEMENTED
                if (wait > 1000 || older) error = Conversation.describe(e)
                if (older) return@LaunchedEffect
            }
            delay(wait)
            wait = minOf(wait * 2, 30_000)
        }
    }
    val now = rememberNow(agent.running)
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(Modifier.padding(horizontal = 24.dp)) {
            Text(agent.label.ifEmpty { agent.id }, style = MaterialTheme.typography.titleLarge)
            Text(
                listOfNotNull(
                    agent.phase.ifEmpty { null },
                    stringResource(if (agent.done) R.string.agent_done else if (agent.stopped) R.string.agent_stopped else R.string.agent_running),
                    agent.ran(now),
                ).joinToString(" · "),
                style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding().padding(horizontal = 24.dp, vertical = 16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            // Why the agent stopped, as the web shows under its name.
            if (agent.stopped && agent.error.isNotEmpty()) Text(agent.error, color = MaterialTheme.colorScheme.error)
            error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            if (steps == null && error == null) LoadingIndicator(Modifier.align(Alignment.CenterHorizontally))
            steps.orEmpty().forEachIndexed { i, s ->
                when (s.kind) {
                    "prompt" -> Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(8.dp), modifier = Modifier.fillMaxWidth()) {
                        Text(s.text, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(10.dp))
                    }
                    "tool" -> ToolRow(
                        Host.ThreadLogItem.Tool.newBuilder().setId(i.toString()).setTitle(if (s.input.isEmpty()) s.tool else "${s.tool}: ${s.input}").setKind(s.toolKind)
                            .setStatus(if (s.failed) "failed" else "").setOutput(s.output).build(),
                        vm, "agent/${agent.id}/$i",
                    )
                    else -> Markdown(s.text)
                }
            }
        }
    }
}

/**
 * The background work running now in the thread, as the host lists it (RunningAgentsSection): a row each, whose menu
 * stops it or finds it in the conversation; an agent, a workflow's or a subagent, opens on its own conversation too.
 */
@Composable
internal fun RunningAgents(vm: Conversation, thread: Host.Thread, onGoTo: () -> Unit, header: @Composable (String) -> Unit) {
    val tasks = backgroundTasks(thread, vm.log)
    var shown by remember { mutableStateOf<Host.BackgroundTask?>(null) }
    var confirming by remember { mutableStateOf<Host.BackgroundTask?>(null) }
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val asked = stringResource(R.string.bg_asked)
    val stop = { b: Host.BackgroundTask ->
        scope.launch { if (vm.stopBackground(b) && b.stop != Host.BackgroundTask.Stop.STOP_ALL_ONLY) Toast.makeText(context, asked, Toast.LENGTH_SHORT).show() }
        Unit
    }
    // The one open stays open as it finishes, read from the log as it now stands, or as the host listed it when its
    // call is above what is read in.
    shown?.let { b ->
        val agent = vm.agentGroups[b.toolCallId]?.agentsList?.find { it.id == b.agentId }
            ?: vm.log.items.firstNotNullOfOrNull { i -> if (i.hasTool() && i.tool.id == b.toolCallId) i.tool.agentsList.find { it.id == b.agentId } else null }
            ?: Host.WorkflowAgent.newBuilder().setId(b.agentId).setLabel(b.what).setActivity(b.activity).setStartedAt(b.startedAt).build()
        AgentTranscript(b.toolCallId, agent, vm) { shown = null }
    }
    confirming?.let { b ->
        AlertDialog(
            onDismissRequest = { confirming = null },
            title = { Text(stringResource(R.string.stop_all_background)) },
            text = { Text(stringResource(R.string.stop_all_help)) },
            confirmButton = {
                TextButton(onClick = {
                    confirming = null
                    stop(b)
                }) { Text(stringResource(R.string.stop_all_background), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirming = null }) { Text(stringResource(R.string.bg_keep_running)) } },
        )
    }
    if (tasks.isEmpty()) return
    val now = rememberNow(true)
    header(pluralStringResource(R.plurals.still_running, tasks.size, tasks.size))
    Surface(color = MaterialTheme.colorScheme.surfaceBright, shape = RoundedCornerShape(16.dp)) {
        Column {
            tasks.forEach { b ->
                TaskLine(vm, b, tasks, now, vm.watching, onOpen = { shown = b }, onStop = { if (b.stop == Host.BackgroundTask.Stop.STOP_ALL_ONLY) confirming = b else stop(b) }) {
                    vm.goTo(b.toolCallId, b.callSeq)
                    onGoTo()
                }
            }
        }
    }
}

/** One piece of background work: what it is, what it does now, since when, and its menu. */
@Composable
private fun TaskLine(vm: Conversation, b: Host.BackgroundTask, tasks: List<Host.BackgroundTask>, now: Long, watching: Boolean, onOpen: () -> Unit, onStop: () -> Unit, onGoTo: () -> Unit) {
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    // Any agent has a conversation of its own to open, a subagent too where the host names it (agent_id).
    val agent = b.kind != Host.BackgroundTask.Kind.KIND_COMMAND && b.agentId.isNotEmpty()
    val kind = stringResource(
        when (b.kind) {
            Host.BackgroundTask.Kind.KIND_SUBAGENT -> R.string.bg_kind_subagent
            Host.BackgroundTask.Kind.KIND_WORKFLOW_AGENT -> R.string.bg_kind_workflow_agent
            else -> R.string.bg_kind_command
        },
    )
    var menu by remember { mutableStateOf(false) }
    Row(
        Modifier.fillMaxWidth().clickable(enabled = agent, onClick = onOpen).padding(start = 16.dp, end = 4.dp, top = 4.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Icon(
            when (b.kind) {
                Host.BackgroundTask.Kind.KIND_SUBAGENT -> Icons.Outlined.SmartToy
                Host.BackgroundTask.Kind.KIND_WORKFLOW_AGENT -> Icons.Outlined.AccountTree
                else -> Icons.Outlined.Terminal
            },
            kind, Modifier.size(18.dp), tint = quiet,
        )
        Column(Modifier.weight(1f)) {
            Text(b.what.ifEmpty { b.agentId.ifEmpty { kind } }, style = MaterialTheme.typography.labelLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            // Conversation.steady leaves it out, so its every step does not draw the screen again; one listed from the log has its own.
            val activity = b.activity.ifEmpty { vm.thread?.backgroundTasksList?.find { it.toolCallId == b.toolCallId && it.agentId == b.agentId }?.activity.orEmpty() }
            if (activity.isNotEmpty()) Text(activity, style = MaterialTheme.typography.labelMedium, color = quiet, fontFamily = FontFamily.Monospace, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        if (b.hasStartedAt()) Text(duration(now - ThreadLog.ms(b.startedAt)), style = MaterialTheme.typography.labelMedium, color = quiet)
        Box {
            IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.bg_more)) }
            DropdownMenu(menu, { menu = false }) {
                // A host older than StopBackground says nothing of how its tasks stop, and stops none alone.
                if (!watching && b.stopAsked) {
                    Item(stringResource(R.string.bg_stop_asked), Icons.Outlined.StopCircle, enabled = false) {}
                } else if (!watching && b.stop != Host.BackgroundTask.Stop.STOP_UNSPECIFIED) {
                    val all = b.stop == Host.BackgroundTask.Stop.STOP_ALL_ONLY
                    val label = when (b.stop) {
                        Host.BackgroundTask.Stop.STOP_WORKFLOW -> tasks.count { it.toolCallId == b.toolCallId }.let { pluralStringResource(R.plurals.bg_stop_workflow, it, it) }
                        Host.BackgroundTask.Stop.STOP_ALONE -> stringResource(R.string.bg_stop_task)
                        else -> stringResource(R.string.stop_all_background) + "…"
                    }
                    Item(label, if (all) Icons.Filled.Dangerous else Icons.Outlined.StopCircle, danger = all) {
                        menu = false
                        onStop()
                    }
                }
                Item(stringResource(R.string.bg_go_to), Icons.Outlined.MyLocation) {
                    menu = false
                    onGoTo()
                }
                if (agent) {
                    Item(stringResource(R.string.bg_open_transcript), Icons.AutoMirrored.Outlined.Article) {
                        menu = false
                        onOpen()
                    }
                }
            }
        }
    }
}

/** The agent asks leave to do something: one button per choice, allowing ones filled. */
@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
private fun PermissionCard(p: Host.ThreadLogItem.Permission, vm: Conversation) {
    val scope = rememberCoroutineScope()
    var chosen by remember { mutableStateOf<String?>(null) }
    var choosing by remember { mutableStateOf(false) }
    val answer = { id: String ->
        // Once: a second press does not answer twice.
        if (chosen == null) {
            chosen = id
            scope.launch {
                vm.respond(p.requestId, id).join()
                chosen = null
            }
        }
    }
    val open = !p.hasAnswer()
    ElevatedCard(
        colors = CardDefaults.elevatedCardColors(containerColor = if (open) MaterialTheme.colorScheme.tertiary.copy(alpha = 0.12f) else MaterialTheme.colorScheme.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Outlined.PanTool, null, Modifier.size(18.dp))
                Text(if (p.hasReach()) reachTitle(p.reach) else stringResource(R.string.agent_asks_to, p.title), style = MaterialTheme.typography.bodyMedium)
            }
            if (p.hasReach() && p.reach.textPreview.isNotEmpty()) {
                // Whole: the person allows what they read.
                Text(p.reach.textPreview, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            when {
                !open -> Text(
                    p.optionsList.find { it.id == p.answer }?.let { optionName(it, p) } ?: stringResource(R.string.cancelled_lower),
                    style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                p.optionsCount <= 2 -> FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    p.optionsList.forEach { o ->
                        val enabled = chosen == null && !vm.watching
                        val label: @Composable () -> Unit = {
                            if (chosen == o.id) {
                                CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                                Spacer(Modifier.width(8.dp))
                            }
                            Text(optionName(o, p))
                        }
                        if (o.kind.startsWith("allow")) Button({ answer(o.id) }, enabled = enabled) { label() }
                        else OutlinedButton({ answer(o.id) }, enabled = enabled) { label() }
                    }
                }
                else -> Button({ choosing = true }, enabled = chosen == null && !vm.watching) { Text(stringResource(R.string.answer)) }
            }
        }
    }
    if (choosing) {
        ModalBottomSheet(onDismissRequest = { choosing = false }) {
            Text(if (p.hasReach()) reachTitle(p.reach) else stringResource(R.string.agent_asks_to, p.title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            p.optionsList.forEach { o ->
                ListItem(onClick = {
                    choosing = false
                    answer(o.id)
                }) { Text(optionName(o, p), color = if (o.kind.startsWith("reject")) MaterialTheme.colorScheme.error else Color.Unspecified) }
            }
            Spacer(Modifier.navigationBarsPadding().padding(bottom = 16.dp))
        }
    }
}

/** inaba's own question whether its agent tools may reach another thread, in the reader's words (reachTitle in Thread.tsx). */
@Composable
private fun reachTitle(r: Host.ReachAsk): String {
    val host = r.hostName.ifEmpty { r.hostId }
    val thread = r.threadTitle.ifEmpty { stringResource(R.string.new_thread) }
    return when (r.act) {
        "create" -> stringResource(R.string.reach_ask_create, r.projectName, host)
        "hand_over" -> if (r.threadId.isNotEmpty()) stringResource(R.string.reach_ask_hand_over, thread, host) else stringResource(R.string.reach_ask_hand_over_new, r.projectName, host)
        else -> stringResource(R.string.reach_ask_send, thread, host)
    }
}

/** A permission option's name: for inaba's own questions, in the reader's words by its kind. */
@Composable
private fun optionName(o: Host.PermissionRequest.Option, p: Host.ThreadLogItem.Permission): String = if (!p.hasReach()) o.name else when (o.kind) {
    "allow_once" -> stringResource(R.string.reach_allow_once)
    "allow_always" -> stringResource(R.string.reach_allow_always)
    "reject_once" -> stringResource(R.string.reach_deny)
    else -> o.name
}

/** Where the thread's agent sent something, in the reader's words; null for one a person sent, which says it in its title. */
@Composable
private fun sentByAgent(to: Host.SentTo): String? {
    if (!to.byAgent) return null
    val thread = to.threadTitle.ifEmpty { stringResource(R.string.new_thread) }
    return when {
        to.messageOnly && to.hostName.isNotEmpty() -> stringResource(R.string.reach_messaged_on, thread, to.hostName)
        to.messageOnly -> stringResource(R.string.reach_messaged, thread)
        to.hostName.isNotEmpty() -> stringResource(R.string.reach_handed_on, thread, to.hostName)
        else -> stringResource(R.string.reach_handed, thread)
    }
}

/** A form the agent asks the person to fill in; once answered, what was answered. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FormCard(f: Host.ThreadLogItem.Form, vm: Conversation) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var sending by remember { mutableStateOf<String?>(null) }
    var filling by rememberSaveable { mutableStateOf(false) }
    val send = { option: String, content: com.google.protobuf.Struct? ->
        if (sending == null) {
            sending = option
            scope.launch {
                vm.respond(f.requestId, option, content).join()
                sending = null
            }
        }
    }
    val open = !f.hasAnswer()
    ElevatedCard(
        colors = CardDefaults.elevatedCardColors(containerColor = if (open) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else MaterialTheme.colorScheme.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (!(f.answer == "accept" && !f.hasUrl())) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Icon(Icons.AutoMirrored.Outlined.HelpOutline, null, Modifier.size(18.dp))
                    Text(f.message, style = MaterialTheme.typography.bodyMedium)
                }
            }
            val enabled = sending == null && !vm.watching
            when {
                f.hasAnswer() -> FormAnswered(f)
                f.hasUrl() -> FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    // The host leaves the URL empty when it is not a web page to open.
                    f.url.takeIf { it.isNotEmpty() }?.toUri()?.let { web ->
                        Button({
                            runCatching { CustomTabsIntent.Builder().build().launchUrl(context, web) }
                            send("accept", null)
                        }, enabled = enabled) {
                            Icon(Icons.AutoMirrored.Outlined.OpenInNew, null, Modifier.size(18.dp))
                            Spacer(Modifier.width(8.dp))
                            Text(stringResource(R.string.open_host, web.host.orEmpty()))
                        }
                    }
                    OutlinedButton({ send("decline", null) }, enabled = enabled) { Text(stringResource(R.string.skip)) }
                }
                else -> FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                    Button({
                        vm.formAnswers.clear()
                        filling = true
                    }, enabled = enabled) { Text(stringResource(R.string.answer)) }
                    OutlinedButton({ send("decline", null) }, enabled = enabled) { Text(stringResource(R.string.skip)) }
                    if (sending != null) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                }
            }
        }
    }
    if (filling) FormSheet(f, vm.formAnswers, onDismiss = { filling = false }) { send("accept", it) }
}

@Composable
private fun FormAnswered(f: Host.ThreadLogItem.Form) {
    val small: @Composable (Int) -> Unit = { Text(stringResource(it), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
    when {
        f.hasUrl() -> small(if (f.answer == "accept") R.string.opened else if (f.answer == "decline") R.string.skipped else R.string.cancelled_lower)
        f.answer == "accept" -> {
            val pairs = f.pairsList
            if (pairs.isEmpty()) {
                Text(f.message, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else {
                // Each question, then its answer, set apart from the next.
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    pairs.forEachIndexed { i, p ->
                        if (i > 0) HorizontalDivider()
                        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                            Text(p.question, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            Text(p.answer, style = MaterialTheme.typography.bodyLarge)
                        }
                    }
                }
            }
        }
        else -> small(if (f.answer == "decline") R.string.skipped else R.string.cancelled_lower)
    }
}

/** A question's own answer, typed where the question is: the field the agent names key_custom. */
private const val CUSTOM = "_custom"

/**
 * The form itself, built from the agent's schema: picks, several picks, switches, text and numbers. Each question heads
 * its own choices, its short name small above it, with its own answer typed under them as Other (FormSheet).
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FormSheet(f: Host.ThreadLogItem.Form, answers: MutableMap<String, FormSchema.Answer>, onDismiss: () -> Unit, submit: (com.google.protobuf.Struct) -> Unit) {
    val fields = f.fieldsList
    val keys = fields.map { it.key }.toSet()
    // A question's own answer is typed in that question's section, not asked as one more.
    val asked = fields.filter { !(it.key.endsWith(CUSTOM) && it.key.dropLast(CUSTOM.length) in keys) }
    val text = { key: String -> (answers[key] as? FormSchema.Answer.Text)?.text.orEmpty() }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            TextButton(onDismiss) { Text(stringResource(R.string.cancel)) }
            Text(stringResource(R.string.questions), style = MaterialTheme.typography.titleMedium, textAlign = TextAlign.Center, modifier = Modifier.weight(1f))
            Button({
                submit(FormSchema.content(fields, answers.toMap(), Locale.getDefault()))
                onDismiss()
            }) { Text(stringResource(R.string.submit)) }
        }
        Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 24.dp, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
            if (f.message.isNotEmpty()) Text(f.message, style = MaterialTheme.typography.bodyLarge)
            asked.forEachIndexed { i, field ->
                if (i > 0 || f.message.isNotEmpty()) HorizontalDivider()
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    val choices = field.choicesList.takeIf { field.hasChoices }
                    val label = if (field.hasTitle()) field.title else field.key
                    val description = if (field.hasDescription()) field.description else null
                    // The question above its choices, as it is read first: its short name small, the question itself as the heading.
                    if (field.type != "boolean" || description != null) {
                        if (description != null) Text(label, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        Text(description ?: label, style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(bottom = 4.dp).semantics { heading() })
                    }
                    when {
                        choices != null && field.multiple -> {
                            val picked = (answers[field.key] as? FormSchema.Answer.Picks)?.values.orEmpty()
                            choices.forEach { c ->
                                val on = c.value in picked
                                ChoiceRow(c, on, Role.Checkbox, { answers[field.key] = FormSchema.Answer.Picks(if (on) picked - c.value else picked + c.value) }) { Checkbox(on, null) }
                            }
                        }
                        choices != null -> {
                            val picked = text(field.key)
                            choices.forEach { c -> ChoiceRow(c, picked == c.value, Role.RadioButton, { answers[field.key] = FormSchema.Answer.Text(c.value) }) { RadioButton(picked == c.value, null) } }
                        }
                        field.type == "boolean" -> {
                            val on = (answers[field.key] as? FormSchema.Answer.Flag)?.on == true
                            Row(Modifier.fillMaxWidth().heightIn(min = 56.dp).toggleable(on, role = Role.Switch) { answers[field.key] = FormSchema.Answer.Flag(it) }, verticalAlignment = Alignment.CenterVertically) {
                                Text(label, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
                                Switch(on, null)
                            }
                        }
                        else -> OutlinedTextField(
                            value = text(field.key),
                            onValueChange = { answers[field.key] = FormSchema.Answer.Text(it) },
                            placeholder = { Text(label) },
                            keyboardOptions = KeyboardOptions(keyboardType = if (field.numeric) KeyboardType.Decimal else KeyboardType.Text),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    // The app's own word, in the person's language: the agent's prompt for it is English whatever they speak.
                    if (choices != null) {
                        fields.find { it.key == field.key + CUSTOM }?.let { custom ->
                            OutlinedTextField(
                                value = text(custom.key), onValueChange = { answers[custom.key] = FormSchema.Answer.Text(it) },
                                placeholder = { Text(stringResource(R.string.other)) }, modifier = Modifier.fillMaxWidth(),
                            )
                        }
                    }
                }
            }
            Spacer(Modifier.navigationBarsPadding())
        }
    }
}

@Composable
private fun ChoiceRow(c: Host.FormChoice, picked: Boolean, role: Role, onClick: () -> Unit, control: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).selectable(picked, role = role, onClick = onClick).heightIn(min = 56.dp).padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        control()
        Column(Modifier.padding(start = 8.dp)) {
            Text(c.title, style = MaterialTheme.typography.bodyLarge)
            // Not when it only says the title again.
            if (c.hasDescription() && c.description != c.title) Text(c.description, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** The agent's plan: its steps, each done (green), under way (blue) or waiting; or the plan the person approved. */
@Composable
private fun PlanCard(p: Host.ThreadLogItem.PlanItem) {
    val copy = rememberCopy()
    var menu by remember { mutableStateOf(false) }
    OutlinedCard(shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(start = 16.dp, bottom = 12.dp, end = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                val quiet = MaterialTheme.colorScheme.onSurfaceVariant
                Icon(Icons.Outlined.Checklist, null, Modifier.size(18.dp), tint = quiet)
                Text(stringResource(if (p.hasMarkdown()) R.string.approved_plan else R.string.plan), style = MaterialTheme.typography.labelLarge, color = quiet, modifier = Modifier.weight(1f))
                if (!p.hasMarkdown()) Text("${p.entriesList.count { it.status == "completed" }}/${p.entriesCount}", style = MaterialTheme.typography.labelLarge, color = quiet)
                Box {
                    IconButton({ menu = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                    DropdownMenu(menu, { menu = false }) {
                        MenuAction(R.string.copy_plan, Icons.Outlined.ContentCopy) {
                            copy(if (p.hasMarkdown()) p.markdown else ThreadText.planMarkdown(p.entriesList))
                            menu = false
                        }
                    }
                }
            }
            Column(Modifier.padding(end = 12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (p.hasMarkdown()) {
                    Markdown(p.markdown)
                } else {
                    p.entriesList.forEach { e ->
                        val done = e.status == "completed"
                        val active = e.status == "in_progress"
                        val state = stringResource(if (done) R.string.state_done else if (active) R.string.in_progress else R.string.state_not_started)
                        Row(Modifier.semantics(mergeDescendants = true) { stateDescription = state }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(
                                if (done) Icons.Filled.CheckCircle else if (active) Icons.Outlined.Pending else Icons.Outlined.Circle, null,
                                Modifier.size(18.dp).padding(top = 1.dp),
                                tint = if (done) Green else if (active) Blue else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Text(
                                plain(e.content), style = MaterialTheme.typography.bodyMedium,
                                textDecoration = if (done) TextDecoration.LineThrough else null,
                                color = if (done) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.onSurface,
                            )
                        }
                    }
                }
            }
        }
    }
}

/** "1m 5s": hours, minutes and seconds, at most two of them, at least a second. */
private fun duration(ms: Long): String {
    val s = maxOf(1, Math.round(ms / 1000.0))
    val units = listOf(s / 3600 to MeasureUnit.HOUR, s % 3600 / 60 to MeasureUnit.MINUTE, s % 60 to MeasureUnit.SECOND)
        .dropWhile { it.first == 0L }.take(2).filter { it.first > 0 }
    return MeasureFormat.getInstance(Locale.getDefault(), MeasureFormat.FormatWidth.NARROW).formatMeasures(*units.map { Measure(it.first, it.second) }.toTypedArray())
}

/** A turn's steps folded into one line: open while the agent works, folded once it has answered. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun WorkLog(key: String, turn: Host.ThreadLogItem.Turn, work: List<Host.ThreadLogItem>, vm: Conversation) {
    val running = !turn.hasEndedAt()
    // Open while running unless toggled; the toggle resets when running changes.
    var toggled by rememberSaveable(key, running) { mutableStateOf<Boolean?>(null) }
    val open = toggled ?: running
    val background = if (running) 0 else work.sumOf { it.tool.agentsList.count { a -> !a.done && !a.stopped } }
    val context = LocalContext.current
    // Opened when what is being found is in it.
    val target = vm.findTarget ?: vm.goTarget
    LaunchedEffect(target) { if (target == key) toggled = true }
    Column(Modifier.animateContentSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { toggled = !open }.padding(vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            val parts = buildList {
                if (running) add(stringResource(R.string.working))
                else add(stringResource(R.string.worked_for, duration(ThreadLog.ms(turn.endedAt) - ThreadLog.ms(turn.startedAt))))
                if (work.isNotEmpty()) add(pluralStringResource(R.plurals.steps, work.size, work.size))
                if (background > 0) add(pluralStringResource(R.plurals.still_running, background, background))
            }
            if (running) LoadingIndicator(Modifier.size(20.dp)) else if (background > 0) CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
            Text(
                parts.joinToString(" · "), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
            )
            Text(DateUtils.formatDateTime(context, ThreadLog.ms(turn.startedAt), DateUtils.FORMAT_SHOW_TIME), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (open) {
            work.forEachIndexed { i, item -> ItemRow(item, vm, "$key/$i", inWorkLog = true) }
        }
    }
}

/** A message still on its way to the host, dimmed, with how much it carries and how far each file going up ahead of it is (SendingBubble). */
@Composable
fun SendingBubble(s: Conversation.Sending) {
    val size = ComposerInput.bytes(s.attachments)
    Column(Modifier.fillMaxWidth().padding(start = 40.dp), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Column(Modifier.alpha(0.6f), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (s.attachments.any { !it.data.isEmpty || Upload.local(it) }) AttachmentStrip(s.attachments, s, progress = s.progress) { s.attachments[it] }
            if (s.text.isNotEmpty()) Bubble(androidx.compose.ui.text.AnnotatedString(s.text))
        }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
            Text(
                if (size > 0) stringResource(R.string.sending_size, Formatter.formatShortFileSize(LocalContext.current, size)) else stringResource(R.string.sending),
                style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

/**
 * What a message attached: images as thumbnails that open at full size, other files as chips (AttachmentStrip). of names
 * the message, and load fetches the image at a place when the event stream left its bytes out.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AttachmentStrip(attachments: List<Host.Attachment>, of: Any, onLongClick: (() -> Unit)? = null, progress: Map<Int, Float> = emptyMap(), load: suspend (Int) -> Host.Attachment) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        attachments.forEachIndexed { i, a ->
            Uploading(progress[i]) { if (a.mimeType.startsWith("image/") && a.path.isEmpty()) SentImage(a, of to i, onLongClick) { load(i) } else FileChip(a) }
        }
    }
}

/** An image sent with a message or given back by a tool, fetched when the stream left its bytes out; tapped, it opens at full size (SentImage). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class, ExperimentalFoundationApi::class)
@Composable
private fun SentImage(a: Host.Attachment, key: Any, onLongClick: (() -> Unit)? = null, load: suspend () -> Host.Attachment) {
    // Grows with the system's text size, as iOS's @ScaledMetric side.
    val side = 140.dp * LocalDensity.current.fontScale
    val px = with(LocalDensity.current) { side.roundToPx() }
    val name = a.name.ifEmpty { stringResource(R.string.image) }
    var viewing by remember { mutableStateOf(false) }
    val image by produceState<Result<Pair<Host.Attachment, ImageBitmap>>?>(null, key) {
        value = runCatching {
            val full = if (a.data.isEmpty) load() else a
            // Decoded down to the thumbnail, off the main thread: a screenshot at full size is tens of MB.
            full to withContext(Dispatchers.Default) { decodeImage(full.data.toByteArray(), px)!!.asImageBitmap() }
        }
    }
    val got = image
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(12.dp), modifier = Modifier.size(side)) {
        Box(contentAlignment = Alignment.Center) {
            when {
                got == null -> LoadingIndicator()
                got.isSuccess -> Image(
                    got.getOrThrow().second, null, contentScale = ContentScale.Crop,
                    // A long press is the message's, whose menu covers what it attached.
                    modifier = Modifier.size(side).combinedClickable(onClickLabel = stringResource(R.string.open_host, name), role = Role.Image, onLongClick = onLongClick) { viewing = true },
                )
                // As iOS: the name, marked, the reason left to the retry the next showing makes.
                else -> Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(8.dp)) {
                    Icon(Icons.Outlined.ErrorOutline, null, tint = MaterialTheme.colorScheme.error)
                    Text(name, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center)
                }
            }
        }
    }
    if (viewing && got?.isSuccess == true) ImageViewer(got.getOrThrow().first) { viewing = false }
}
