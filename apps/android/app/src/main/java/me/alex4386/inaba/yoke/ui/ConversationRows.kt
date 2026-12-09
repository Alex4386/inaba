package me.alex4386.inaba.yoke.ui

import android.graphics.BitmapFactory
import android.icu.text.MeasureFormat
import android.icu.util.Measure
import android.icu.util.MeasureUnit
import androidx.core.net.toUri
import android.text.format.DateUtils
import android.text.format.Formatter
import androidx.browser.customtabs.CustomTabsIntent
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
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.outlined.AttachFile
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
import androidx.compose.material3.AssistChip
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
import androidx.compose.runtime.mutableStateMapOf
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
import inaba.v1.Host
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.FormSchema
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.ThreadLog.Item
import java.util.Locale

/** One item of the conversation as it stands on its own (Inaba Yoke's Rows.swift). */
@Composable
fun ItemRow(item: Item, vm: Conversation, key: String, inWorkLog: Boolean = false) {
    when (item) {
        is Item.User -> UserBubble(item, vm)
        is Item.Assistant -> if (inWorkLog) Markdown(item.text) else Answer(item)
        is Item.Thought -> ThoughtRow(item.text, key)
        is Item.Error -> StepRow(Icons.Outlined.ErrorOutline, MaterialTheme.colorScheme.error) {
            Text(
                buildAnnotatedString {
                    withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(stringResource(R.string.turn_failed)) }
                    append(" ")
                    append(item.text)
                },
                color = MaterialTheme.colorScheme.error,
            )
        }
        is Item.Note -> Centered(noteText(item.note, vm))
        is Item.Restarted -> Centered(stringResource(R.string.restarted))
        is Item.Notice -> {
            val tint = when (item.severity) {
                "error" -> MaterialTheme.colorScheme.error
                "warning" -> MaterialTheme.colorScheme.tertiary
                else -> MaterialTheme.colorScheme.onSurfaceVariant
            }
            StepRow(if (item.severity == "error") Icons.Outlined.ErrorOutline else if (item.severity == "warning") Icons.Outlined.WarningAmber else Icons.Outlined.Info, tint) {
                Text(
                    buildAnnotatedString {
                        withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(item.title) }
                        if (item.description.isNotEmpty()) append(" " + item.description)
                    },
                )
            }
        }
        is Item.Compaction -> CompactionRow(item, key)
        is Item.Tool -> ToolRow(item, vm, key)
        is Item.Permission -> PermissionCard(item, vm)
        is Item.Form -> FormCard(item, vm, key)
        is Item.Changes -> StepRow(Icons.Outlined.Edit) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(stringResource(R.string.changed_files, item.files))
                Text("+${item.additions}", color = Color(0xFF2E7D32))
                Text("−${item.deletions}", color = MaterialTheme.colorScheme.error)
            }
        }
        is Item.Plan -> PlanCard(item)
        is Item.Raw -> Expandable(key, item.json.isNotEmpty(), header = { Text(item.method, fontFamily = FontFamily.Monospace) }) {
            CodeText(item.json)
        }
        is Item.Turn -> {}
    }
}

@Composable
private fun noteText(note: ThreadLog.NoteKind, vm: Conversation): String = when (note) {
    ThreadLog.NoteKind.Rewound -> stringResource(R.string.note_rewound)
    ThreadLog.NoteKind.RewoundElsewhere -> stringResource(R.string.note_rewound_elsewhere)
    is ThreadLog.NoteKind.ProviderChanged -> stringResource(R.string.note_provider_changed, vm.providerName(note.from), vm.providerName(note.to))
    is ThreadLog.NoteKind.TurnEnded -> stringResource(R.string.note_turn_ended, note.reason)
    ThreadLog.NoteKind.ToTerminal -> stringResource(R.string.note_to_terminal)
    ThreadLog.NoteKind.FromTerminal -> stringResource(R.string.note_from_terminal)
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

/** A row that opens to more, keeping whether it is open with its key. */
@Composable
private fun Expandable(key: String, more: Boolean, header: @Composable () -> Unit, content: @Composable () -> Unit) {
    var open by rememberSaveable(key) { mutableStateOf(false) }
    Column(Modifier.animateContentSize(), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(
            Modifier.fillMaxWidth().then(if (more) Modifier.clickable { open = !open } else Modifier),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Box(Modifier.weight(1f)) {
                androidx.compose.runtime.CompositionLocalProvider(
                    androidx.compose.material3.LocalContentColor provides MaterialTheme.colorScheme.onSurfaceVariant,
                    androidx.compose.material3.LocalTextStyle provides MaterialTheme.typography.bodyMedium,
                ) { header() }
            }
            if (more) Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (open) content()
    }
}

/** Monospaced text in a box that scrolls both ways, as a tool's input and output. */
@Composable
private fun CodeText(text: String) = CodeBox { Text(text) }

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

/** Long-press: when it was said, and Copy. */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun WithMenu(text: String, at: Long, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val copy = rememberCopy()
    var menu by remember { mutableStateOf(false) }
    Box(modifier.combinedClickable(onClick = {}, onLongClick = { menu = true })) {
        content()
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(text = { Text(timeText(at)) }, onClick = {}, enabled = false)
            DropdownMenuItem(text = { Text(stringResource(R.string.copy)) }, onClick = {
                copy(text)
                menu = false
            })
        }
    }
}

/** A person's message: right-aligned, with what it attached above it. */
@Composable
private fun UserBubble(user: Item.User, vm: Conversation) {
    Column(Modifier.fillMaxWidth().padding(start = 40.dp), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        if (user.attachments.isNotEmpty()) AttachmentStrip(user.attachments, user.seq, vm)
        if (user.text.isNotEmpty()) {
            WithMenu(user.text, user.at) { Bubble(user.text) }
        }
    }
}

@Composable
private fun Bubble(text: String) {
    Surface(color = MaterialTheme.colorScheme.tertiaryContainer, shape = RoundedCornerShape(18.dp)) {
        Text(text, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.padding(horizontal = 14.dp, vertical = 9.dp))
    }
}

/** The agent's answer to a turn. */
@Composable
private fun Answer(a: Item.Assistant) {
    WithMenu(a.text, a.at, Modifier.fillMaxWidth()) { Markdown(a.text) }
}

/** The agent's reasoning, four lines until tapped. */
@Composable
private fun ThoughtRow(text: String, key: String) {
    var open by rememberSaveable(key) { mutableStateOf(false) }
    Box(Modifier.clickable { open = !open }) {
        StepRow(Icons.Outlined.Psychology) {
            Text(text, maxLines = if (open) Int.MAX_VALUE else 4, overflow = TextOverflow.Ellipsis)
        }
    }
}

/** The agent compacting its context: under way, or how it went, with the summary it left to unfold. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun CompactionRow(c: Item.Compaction, key: String) {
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

/** A tool call: one line, opened to what it was given and what it gave back. */
@Composable
private fun ToolRow(t: Item.Tool, vm: Conversation, key: String) {
    val failed = t.status == "failed"
    val more = t.output.isNotEmpty() || t.images.isNotEmpty() || (t.input.isNotEmpty() && t.input != t.title)
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Expandable(
            key, more,
            header = {
                StepRow(toolIcon(t.kind), if (failed) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant) {
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        Text(
                            t.title.ifEmpty { t.kind.ifEmpty { "tool" } }, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false),
                            fontFamily = if (t.kind == "execute") FontFamily.Monospace else null,
                        )
                        // Only a failure is worth a word; the rest is the normal course of things.
                        if (failed) Text(stringResource(R.string.failed_lower), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.error)
                    }
                }
            },
        ) {
            val shown = t.input.isNotEmpty() && t.input != t.title
            if (shown || t.output.isNotEmpty() || t.images.isEmpty()) {
                CodeBox {
                    if (shown) {
                        Text(if (t.kind == "execute") "$ ${t.input}" else t.input)
                        HorizontalDivider(Modifier.padding(vertical = 8.dp).width(240.dp))
                    }
                    if (t.output.isNotEmpty()) Text(t.output)
                    else if (t.images.isEmpty()) Text(stringResource(R.string.no_output), color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            if (t.images.isNotEmpty()) {
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    t.images.forEachIndexed { i, a -> SentImage(a, t.imagesSeq, i, vm) }
                }
            }
        }
        if (t.agents.isNotEmpty()) AgentsSummary(t.agents)
    }
}

/** A background workflow's agents in one line: how many, and how far along. */
@Composable
private fun AgentsSummary(agents: List<Host.WorkflowAgent>) {
    val done = agents.count { it.done }
    val running = agents.count { !it.done && !it.stopped }
    val stopped = agents.size - done - running
    val what = if (agents.all { it.command }) pluralStringResource(R.plurals.background_commands, agents.size, agents.size)
    else pluralStringResource(R.plurals.agents, agents.size, agents.size)
    val how = when {
        running > 0 -> stringResource(R.string.agents_running, running, done)
        stopped > 0 -> stringResource(R.string.agents_stopped, done, stopped)
        else -> stringResource(R.string.agents_all_done)
    }
    OutlinedCard(shape = RoundedCornerShape(8.dp)) {
        Text(
            buildAnnotatedString {
                withStyle(SpanStyle(fontWeight = FontWeight.Bold)) { append(what) }
                append("  ")
                append(how)
            },
            style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(10.dp),
        )
    }
}

/** The agent asks leave to do something: one button per choice, allowing ones filled. */
@OptIn(ExperimentalLayoutApi::class, ExperimentalMaterial3Api::class)
@Composable
private fun PermissionCard(p: Item.Permission, vm: Conversation) {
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
    val open = p.answer == null
    ElevatedCard(
        colors = CardDefaults.elevatedCardColors(containerColor = if (open) MaterialTheme.colorScheme.tertiary.copy(alpha = 0.12f) else MaterialTheme.colorScheme.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Icon(Icons.Outlined.PanTool, null, Modifier.size(18.dp))
                Text(stringResource(R.string.agent_asks_to, p.title), style = MaterialTheme.typography.bodyMedium)
            }
            when {
                !open -> Text(
                    p.options.find { it.id == p.answer }?.name ?: stringResource(R.string.cancelled_lower),
                    style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                p.options.size <= 2 -> FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    p.options.forEach { o ->
                        val enabled = chosen == null && !vm.watching
                        val label: @Composable () -> Unit = {
                            if (chosen == o.id) {
                                CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                                Spacer(Modifier.width(8.dp))
                            }
                            Text(o.name)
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
            Text(stringResource(R.string.agent_asks_to, p.title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            p.options.forEach { o ->
                ListItem(onClick = {
                    choosing = false
                    answer(o.id)
                }) { Text(o.name, color = if (o.kind.startsWith("reject")) MaterialTheme.colorScheme.error else Color.Unspecified) }
            }
            Spacer(Modifier.navigationBarsPadding().padding(bottom = 16.dp))
        }
    }
}

/** A form the agent asks the person to fill in; once answered, what was answered. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun FormCard(f: Item.Form, vm: Conversation, key: String) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var sending by remember { mutableStateOf<String?>(null) }
    var filling by remember { mutableStateOf(false) }
    val send = { option: String, content: com.google.protobuf.Struct? ->
        if (sending == null) {
            sending = option
            scope.launch {
                vm.respond(f.requestId, option, content).join()
                sending = null
            }
        }
    }
    val open = f.answer == null
    ElevatedCard(
        colors = CardDefaults.elevatedCardColors(containerColor = if (open) MaterialTheme.colorScheme.primary.copy(alpha = 0.10f) else MaterialTheme.colorScheme.surfaceContainerLow),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (!(f.answer == "accept" && f.url == null)) {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Icon(Icons.AutoMirrored.Outlined.HelpOutline, null, Modifier.size(18.dp))
                    Text(f.message, style = MaterialTheme.typography.bodyMedium)
                }
            }
            val enabled = sending == null && !vm.watching
            when {
                f.answer != null -> FormAnswered(f, key)
                f.url != null -> FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    FormSchema.webUrl(f.url)?.let { web ->
                        Button({
                            runCatching { CustomTabsIntent.Builder().build().launchUrl(context, web.toString().toUri()) }
                            send("accept", null)
                        }, enabled = enabled) { Text(stringResource(R.string.open_host, web.host)) }
                    }
                    OutlinedButton({ send("decline", null) }, enabled = enabled) { Text(stringResource(R.string.skip)) }
                }
                else -> FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), itemVerticalAlignment = Alignment.CenterVertically) {
                    Button({ filling = true }, enabled = enabled) { Text(stringResource(R.string.answer)) }
                    OutlinedButton({ send("decline", null) }, enabled = enabled) { Text(stringResource(R.string.skip)) }
                    if (sending != null) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                }
            }
        }
    }
    if (filling) FormSheet(f, onDismiss = { filling = false }) { send("accept", it) }
}

@Composable
private fun FormAnswered(f: Item.Form, key: String) {
    val small: @Composable (Int) -> Unit = { Text(stringResource(it), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
    when {
        f.url != null -> small(if (f.answer == "accept") R.string.opened else if (f.answer == "decline") R.string.skipped else R.string.cancelled_lower)
        f.answer == "accept" -> {
            val pairs = FormSchema.pairs(f.message, FormSchema.fields(f.schema), f.content)
            if (pairs.isEmpty()) {
                Text(f.message, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            } else {
                Expandable(
                    key, true,
                    header = {
                        Text(
                            buildAnnotatedString {
                                append(pairs.joinToString(" · ") { it.first })
                                append("  ")
                                withStyle(SpanStyle(color = MaterialTheme.colorScheme.onSurface)) { append(pairs.joinToString(" · ") { it.second }) }
                            },
                            maxLines = 1, overflow = TextOverflow.Ellipsis,
                        )
                    },
                ) {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        pairs.forEach { (q, a) ->
                            Column {
                                Text(q, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                Text(a, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.padding(start = 12.dp))
                            }
                        }
                    }
                }
            }
        }
        else -> small(if (f.answer == "decline") R.string.skipped else R.string.cancelled_lower)
    }
}

/** The form itself, built from the agent's schema: picks, several picks, switches, text and numbers. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FormSheet(f: Item.Form, onDismiss: () -> Unit, submit: (com.google.protobuf.Struct) -> Unit) {
    val fields = remember(f.schema) { FormSchema.fields(f.schema) }
    val answers = remember { mutableStateMapOf<String, FormSchema.Answer>() }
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
            fields.forEach { field ->
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    val choices = field.choices
                    if (field.type != "boolean") Text(field.label, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.primary)
                    when {
                        choices != null && field.multiple -> {
                            val picked = (answers[field.key] as? FormSchema.Answer.Picks)?.values.orEmpty()
                            choices.forEach { c ->
                                val on = c.value in picked
                                ChoiceRow(c, { answers[field.key] = FormSchema.Answer.Picks(if (on) picked - c.value else picked + c.value) }) { Checkbox(on, null) }
                            }
                        }
                        choices != null -> {
                            val picked = (answers[field.key] as? FormSchema.Answer.Text)?.text
                            choices.forEach { c -> ChoiceRow(c, { answers[field.key] = FormSchema.Answer.Text(c.value) }) { RadioButton(picked == c.value, null) } }
                        }
                        field.type == "boolean" -> Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(field.label, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.weight(1f))
                            Switch((answers[field.key] as? FormSchema.Answer.Flag)?.on == true, { answers[field.key] = FormSchema.Answer.Flag(it) })
                        }
                        else -> OutlinedTextField(
                            value = (answers[field.key] as? FormSchema.Answer.Text)?.text.orEmpty(),
                            onValueChange = { answers[field.key] = FormSchema.Answer.Text(it) },
                            placeholder = field.description?.let { { Text(it) } },
                            keyboardOptions = KeyboardOptions(keyboardType = if (field.numeric) KeyboardType.Decimal else KeyboardType.Text),
                            modifier = Modifier.fillMaxWidth(),
                        )
                    }
                    if (choices != null && field.description != null) {
                        Text(field.description, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
            Spacer(Modifier.navigationBarsPadding())
        }
    }
}

@Composable
private fun ChoiceRow(c: FormSchema.Choice, onClick: () -> Unit, control: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).clickable(onClick = onClick).padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        control()
        Column(Modifier.padding(start = 8.dp)) {
            Text(c.title, style = MaterialTheme.typography.bodyLarge)
            c.description?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
    }
}

/** The agent's plan: its steps, each done, under way or waiting; or the plan the person approved. */
@Composable
private fun PlanCard(p: Item.Plan) {
    val copy = rememberCopy()
    var menu by remember { mutableStateOf(false) }
    OutlinedCard(shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth()) {
        Column(Modifier.padding(start = 16.dp, bottom = 12.dp, end = 4.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                val label = if (p.markdown != null) stringResource(R.string.approved_plan)
                else stringResource(R.string.plan) + "  ${p.entries.count { it.status == "completed" }}/${p.entries.size}"
                Text(label, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                Box {
                    IconButton({ menu = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
                    DropdownMenu(menu, { menu = false }) {
                        DropdownMenuItem(text = { Text(stringResource(R.string.copy_plan)) }, onClick = {
                            val md = p.markdown ?: p.entries.joinToString("\n") {
                                "- [${if (it.status == "completed") "x" else " "}] ${it.content}${if (it.status == "in_progress") " (in progress)" else ""}"
                            }
                            copy(md)
                            menu = false
                        })
                    }
                }
            }
            Column(Modifier.padding(end = 12.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (p.markdown != null) {
                    Markdown(p.markdown)
                } else {
                    p.entries.forEach { e ->
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            val done = e.status == "completed"
                            Icon(
                                if (done) Icons.Outlined.CheckCircle else if (e.status == "in_progress") Icons.Outlined.Pending else Icons.Outlined.Circle, null,
                                Modifier.size(18.dp).padding(top = 1.dp),
                                tint = if (done) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                            Text(
                                e.content, style = MaterialTheme.typography.bodyMedium,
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
fun WorkLog(key: String, turn: Item.Turn, work: List<Item>, vm: Conversation) {
    val running = turn.endedAt == null && !vm.replaying
    if (!running && turn.endedAt == null && work.isEmpty()) return
    // Open while running unless toggled; the toggle resets when running changes.
    var toggled by rememberSaveable(key, running) { mutableStateOf<Boolean?>(null) }
    val open = toggled ?: running
    val background = if (running) 0 else work.sumOf { (it as? Item.Tool)?.agents?.count { a -> !a.done && !a.stopped } ?: 0 }
    val context = LocalContext.current
    Column(Modifier.animateContentSize(), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(
            Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp)).clickable { toggled = !open }.padding(vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
        ) {
            val parts = buildList {
                if (running) add(stringResource(R.string.working))
                else turn.endedAt?.let { add(stringResource(R.string.worked_for, duration(it - turn.startedAt))) }
                if (work.isNotEmpty()) add(pluralStringResource(R.plurals.steps, work.size, work.size))
                if (background > 0) add(pluralStringResource(R.plurals.still_running, background, background))
            }
            if (running) LoadingIndicator(Modifier.size(20.dp))
            Text(
                parts.joinToString(" · "), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
            )
            Text(DateUtils.formatDateTime(context, turn.startedAt, DateUtils.FORMAT_SHOW_TIME), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Icon(if (open) Icons.Outlined.ExpandLess else Icons.Outlined.ExpandMore, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (open) {
            work.forEachIndexed { i, item -> ItemRow(item, vm, "$key/$i", inWorkLog = true) }
        }
    }
}

/** A message still on its way to the host, dimmed. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
fun SendingBubble(s: Conversation.Sending) {
    Column(Modifier.fillMaxWidth().padding(start = 40.dp), horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Box(Modifier.alpha(0.6f)) { Bubble(s.text) }
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
            Text(stringResource(R.string.sending), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** What a message attached: images as thumbnails, other files as chips. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun AttachmentStrip(attachments: List<Host.Attachment>, seq: Long, vm: Conversation) {
    val context = LocalContext.current
    FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.End), verticalArrangement = Arrangement.spacedBy(6.dp)) {
        attachments.forEachIndexed { i, a ->
            if (a.mimeType.startsWith("image/") && a.path.isEmpty()) {
                SentImage(a, seq, i, vm)
            } else {
                val size = if (a.hasSize()) " · " + Formatter.formatShortFileSize(context, a.size) else ""
                AssistChip(onClick = {}, label = { Text(a.name.ifEmpty { a.path } + size, maxLines = 1) }, leadingIcon = { Icon(Icons.Outlined.AttachFile, null, Modifier.size(18.dp)) })
            }
        }
    }
}

/** An image the stream left out, fetched when shown. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun SentImage(a: Host.Attachment, seq: Long, index: Int, vm: Conversation) {
    val px = with(LocalDensity.current) { 140.dp.roundToPx() }
    val image by produceState<Result<ImageBitmap>?>(null, seq, index) {
        value = runCatching {
            val bytes = (if (!a.data.isEmpty) a.data else vm.attachment(seq, index).data).toByteArray()
            withContext(Dispatchers.Default) {
                // Decoded down to the thumbnail, off the main thread: a screenshot at full size is tens of MB.
                val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, o)
                var sample = 1
                while (o.outWidth / (sample * 2) >= px && o.outHeight / (sample * 2) >= px) sample *= 2
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })!!.asImageBitmap()
            }
        }
    }
    Surface(color = MaterialTheme.colorScheme.surfaceContainerHighest, shape = RoundedCornerShape(12.dp), modifier = Modifier.size(140.dp)) {
        Box(contentAlignment = Alignment.Center) {
            val got = image
            when {
                got == null -> LoadingIndicator()
                got.isSuccess -> Image(got.getOrThrow(), a.name, contentScale = ContentScale.Crop, modifier = Modifier.size(140.dp))
                // As iOS: the name, marked, the reason left to the retry the next showing makes.
                else -> Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(8.dp)) {
                    Icon(Icons.Outlined.ErrorOutline, null, tint = MaterialTheme.colorScheme.error)
                    Text(a.name, style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center)
                }
            }
        }
    }
}

