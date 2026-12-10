package me.alex4386.inaba.yoke.ui

import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.runtime.retain.retain
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.material3.ToggleButton
import android.text.format.DateFormat
import android.text.format.DateUtils
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.Remove
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.Update
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.SelectableDates
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TimePicker
import androidx.compose.material3.TimePickerDialog
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import inaba.v1.AutomationOuterClass.Automation
import inaba.v1.AutomationOuterClass.AutomationRun
import inaba.v1.AutomationOuterClass.DeleteAutomationRequest
import inaba.v1.AutomationOuterClass.ListAutomationsRequest
import inaba.v1.AutomationOuterClass.RotateWebhookSecretRequest
import inaba.v1.AutomationOuterClass.RunAutomationRequest
import inaba.v1.AutomationOuterClass.Schedule
import inaba.v1.Host
import java.text.DateFormatSymbols
import java.util.Calendar
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.thread.AutomationTrigger
import me.alex4386.inaba.yoke.thread.EVERY_MAX
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.NewThreadEdits
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.agentLanguageTag
import me.alex4386.inaba.yoke.thread.automationReady
import me.alex4386.inaba.yoke.thread.automationTrigger
import me.alex4386.inaba.yoke.thread.dailyTime
import me.alex4386.inaba.yoke.thread.editedAutomation
import me.alex4386.inaba.yoke.thread.onPickerDay
import me.alex4386.inaba.yoke.thread.pickerDay
import me.alex4386.inaba.yoke.thread.shownName
import me.alex4386.inaba.yoke.thread.stepEvery
import me.alex4386.inaba.yoke.thread.webhookURL

// A host's automations, messages sent to a thread on a schedule, from a webhook, or by hand: Inaba Yoke's
// HostSettings/AutomationsView.swift. Its editor is a sheet there; here it and an automation's runs take the screen's
// place, as a project's settings pages do. The webhook's secret is a bottom sheet, as there.

private fun LazyListScope.gap() = item { Spacer(Modifier.height(16.dp)) }

private const val DATE_TIME = DATE or DateUtils.FORMAT_SHOW_TIME

/** The days of the week abbreviated in the app's language, Sunday first, as the host counts them (AutomationSchedule.weekdays). */
@Composable
private fun weekdays(): List<String> = DateFormatSymbols.getInstance(LocalConfiguration.current.locales[0]).shortWeekdays.drop(1)

/** A time of day as the phone writes it, 24-hour or not as it is set. */
@Composable
private fun timeOfDay(hour: Int, minute: Int): String {
    val at = Calendar.getInstance().apply {
        set(Calendar.HOUR_OF_DAY, hour)
        set(Calendar.MINUTE, minute)
    }
    return DateFormat.getTimeFormat(LocalContext.current).format(at.time)
}

/** When an automation runs, said for a person (AutomationSchedule.summary). */
@Composable
private fun scheduleText(a: Automation): String = when (a.schedule.whenCase) {
    Schedule.WhenCase.EVERY_MINUTES -> stringResource(R.string.every_min, a.schedule.everyMinutes)
    Schedule.WhenCase.DAILY -> {
        val d = a.schedule.daily
        val names = weekdays()
        val days = d.weekdaysList.mapNotNull { names.getOrNull(it) }
        if (d.weekdaysList.isEmpty()) stringResource(R.string.daily_at, d.at) else stringResource(R.string.at_on, d.at, days.joinToString(", "))
    }
    Schedule.WhenCase.ONCE_AT -> stringResource(R.string.once_at, DateUtils.formatDateTime(LocalContext.current, ThreadLog.ms(a.schedule.onceAt), DATE_TIME))
    else -> stringResource(R.string.by_hand)
}

/** The host's automations: each turned on and off, run now, edited and deleted, its runs looked at, and more made (AutomationsView). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostAutomationsScreen(store: Store, inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val hostId = vm.hostId
    val api = remember(inaba, hostId) { inaba.automations(hostId) }
    val scope = rememberCoroutineScope()
    val copy = rememberCopy()
    var automations by remember { mutableStateOf<List<Automation>?>(null) }
    var threads by remember { mutableStateOf(emptyList<Host.Thread>()) }
    var error by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    var editing by rememberSaveable(stateSaver = protoSaver { Automation.parseFrom(it) }) { mutableStateOf<Automation?>(null) }
    // By its id, so its runs are those of the last read.
    var viewing by rememberSaveable { mutableStateOf<String?>(null) }
    var deleting by remember { mutableStateOf<Automation?>(null) }
    var ran by remember { mutableStateOf<AutomationRun?>(null) }
    // A webhook's address and its secret, kept over rotation, as it cannot be asked for again; in memory alone, not in
    // saved state, which the system writes down.
    var secret by retain { mutableStateOf<Pair<String, String>?>(null) }
    val blank = remember { Automation.newBuilder().setEnabled(true).build() }
    fun hook(a: Automation) = webhookURL(inaba.server, hostId, a.id)

    suspend fun load() {
        attempt({ error = it }) {
            automations = api.listAutomations(ListAutomationsRequest.getDefaultInstance()).getOrThrow().automationsList
            error = null
        }
        // Without the threads an automation's target is "A thread".
        attempt({}) { threads = inaba.threads(hostId).listThreads(Host.ListThreadsRequest.getDefaultInstance()).getOrThrow().threadsList }
    }
    LaunchedEffect(api) { load() }

    /** Saves an automation, new or changed; throws so the editor stays open on a failure. */
    suspend fun save(a: Automation) {
        if (a.id.isEmpty()) {
            val made = api.createAutomation(a).getOrThrow()
            if (made.webhookSecret.isNotEmpty()) secret = hook(made.automation) to made.webhookSecret
        } else {
            api.updateAutomation(a).getOrThrow()
        }
        load()
    }
    fun run(a: Automation) {
        scope.launch {
            attempt({ problem = it }) { ran = api.runAutomation(RunAutomationRequest.newBuilder().setId(a.id).build()).getOrThrow() }
            load()
        }
    }
    fun rotate(a: Automation) {
        scope.launch {
            attempt({ problem = it }) {
                secret = hook(a) to api.rotateWebhookSecret(RotateWebhookSecretRequest.newBuilder().setId(a.id).build()).getOrThrow().webhookSecret
            }
        }
    }

    @Composable
    fun target(a: Automation): String = when {
        a.threadId.isEmpty() -> stringResource(R.string.new_thread_each_run_of, a.newThread.provider)
        else -> threads.find { it.id == a.threadId }?.let { it.title.ifEmpty { stringResource(R.string.untitled) } } ?: stringResource(R.string.a_thread)
    }

    BackHandler(enabled = editing != null || viewing != null) { if (editing != null) editing = null else viewing = null }
    val edited = editing
    val viewed = viewing?.let { id -> automations?.find { it.id == id } }
    when {
        edited != null -> AutomationEditor(store, inaba, hostId, edited, threads, onBack = { editing = null }) { save(it) }
        viewed != null -> AutomationRunsPage(viewed, onBack = { viewing = null }, onThread = to::threadFromSettings)
        else -> Screen(
            stringResource(R.string.automations), onBack = to::back, background = MaterialTheme.colorScheme.surfaceContainer,
            actions = {
                IconButton(onClick = { editing = blank }, enabled = automations != null) { Icon(Icons.Filled.Add, stringResource(R.string.new_automation)) }
            },
        ) { padding ->
            val list = automations
            if (list == null) {
                Box(Modifier.padding(padding).fillMaxSize()) { Unread(error) { scope.launch { load() } } }
                return@Screen
            }
            PullToRefreshBox(
                isRefreshing = refreshing,
                onRefresh = {
                    refreshing = true
                    scope.launch { load() }.invokeOnCompletion { refreshing = false }
                },
                modifier = Modifier.padding(padding).fillMaxSize(),
            ) {
                SettingsList(PaddingValues()) {
                    if (list.isEmpty()) {
                        item {
                            Unavailable(Icons.Outlined.Update, stringResource(R.string.no_automations), stringResource(R.string.no_automations_detail)) {
                                Button(onClick = { editing = blank }) { Text(stringResource(R.string.create_automation)) }
                            }
                        }
                    }
                    item {
                        Group(list.map<Automation, SheetRow> { a ->
                            { shapes ->
                                AutomationRow(
                                    a, target(a), shapes, onOpen = { viewing = a.id }, onRun = { run(a) }, onEdit = { editing = a },
                                    onCopy = { copy(hook(a)) }, onRotate = { rotate(a) }, onDelete = { deleting = a },
                                    onTurn = { on ->
                                        // Shown at once; the next read has the host's word.
                                        automations = automations?.map { if (it.id == a.id) it.toBuilder().setEnabled(on).build() else it }
                                        scope.launch { if (!attempt({ problem = it }) { save(a.toBuilder().setEnabled(on).build()) }) load() }
                                    },
                                )
                            }
                        })
                    }
                    // A re-read that failed, over what was read before.
                    if (error != null) item { Footer(error.orEmpty(), MaterialTheme.colorScheme.error) }
                }
            }
        }
    }
    secret?.let { (url, value) -> WebhookSecretSheet(url, value) { secret = null } }
    deleting?.let { a ->
        ConfirmDialog(stringResource(R.string.delete_title, a.name), stringResource(R.string.delete_automation_detail), stringResource(R.string.delete), { deleting = null }) {
            scope.launch {
                attempt({ problem = it }) { api.deleteAutomation(DeleteAutomationRequest.newBuilder().setId(a.id).build()).getOrThrow() }
                load()
            }
        }
    }
    ran?.let { r ->
        AlertDialog(
            onDismissRequest = { ran = null },
            title = { Text(stringResource(R.string.run_started)) },
            text = if (r.error.isEmpty()) null else ({ Text(r.error) }),
            confirmButton = { TextButton(onClick = { ran = null }) { Text(stringResource(R.string.ok)) } },
            dismissButton = if (r.threadId.isEmpty()) null else ({
                TextButton(onClick = {
                    ran = null
                    to.threadFromSettings(r.threadId)
                }) { Text(stringResource(R.string.open_thread)) }
            }),
        )
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/**
 * One automation in the list: tapped, its runs; switched on and off; swiped from the start to run it now, from the end
 * to edit or delete it; held, a menu of all it offers (AutomationRow and its swipe actions and context menu).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun AutomationRow(
    a: Automation, target: String, shapes: ListItemShapes, onOpen: () -> Unit, onRun: () -> Unit, onEdit: () -> Unit,
    onCopy: () -> Unit, onRotate: () -> Unit, onDelete: () -> Unit, onTurn: (Boolean) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    val turnedOn = stringResource(R.string.turned_on)
    SwipeActions(
        listOf(SwipeAction(R.string.run_now, Icons.Filled.PlayArrow, Green, Color.White, onRun)),
        listOf(
            SwipeAction(R.string.edit, Icons.Outlined.Edit, colors.secondary, colors.onSecondary, onEdit),
            SwipeAction(R.string.delete, Icons.Outlined.Delete, colors.error, colors.onError, onDelete),
        ),
        shapes.shape,
    ) {
        Box {
            SegmentedListItem(
                onClick = onOpen,
                onLongClick = { menu = true },
                onLongClickLabel = stringResource(R.string.more),
                shapes = shapes,
                supportingContent = {
                    Column {
                        Text("${scheduleText(a)} · $target")
                        if (a.hasNextRun() && a.enabled) Text(stringResource(R.string.next_time, relativeTime(ThreadLog.ms(a.nextRun))))
                    }
                },
                trailingContent = { Switch(a.enabled, onTurn, Modifier.semantics { contentDescription = "$turnedOn, ${a.name}" }) },
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(a.name, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (a.webhook) {
                        Text(
                            stringResource(R.string.webhook), Modifier.background(colors.surfaceContainerHighest, CircleShape).padding(horizontal = 6.dp, vertical = 2.dp),
                            style = MaterialTheme.typography.labelSmall, maxLines = 1,
                        )
                    }
                }
            }
            DropdownMenu(menu, { menu = false }) {
                val item = @Composable { label: Int, icon: androidx.compose.ui.graphics.vector.ImageVector, danger: Boolean, act: () -> Unit ->
                    Item(stringResource(label), icon, danger = danger) {
                        menu = false
                        act()
                    }
                }
                item(R.string.run_now, Icons.Filled.PlayArrow, false, onRun)
                item(R.string.edit, Icons.Outlined.Edit, false, onEdit)
                if (a.webhook) {
                    item(R.string.copy_webhook_url, Icons.Outlined.Link, false, onCopy)
                    item(R.string.new_secret, Icons.Outlined.Key, false, onRotate)
                }
                item(R.string.delete, Icons.Outlined.Delete, true, onDelete)
            }
        }
    }
}

/** An automation's latest runs: when, what started it, and the thread it went to or why it did not (AutomationRunsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun AutomationRunsPage(a: Automation, onBack: () -> Unit, onThread: (String) -> Unit) {
    val context = LocalContext.current
    Screen(a.name, onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        SettingsList(padding) {
            item {
                Group(buildList<SheetRow> {
                    add { shapes -> ValueRow(stringResource(R.string.runs_when), shapes) { Plain(scheduleText(a)) } }
                    if (a.hasNextRun()) {
                        add { shapes -> ValueRow(stringResource(R.string.next_run), shapes) { Plain(DateUtils.formatDateTime(context, ThreadLog.ms(a.nextRun), DATE_TIME)) } }
                    }
                    add { shapes ->
                        SegmentedListItem(shapes = shapes) {
                            SelectionContainer { Text(a.prompt, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant) }
                        }
                    }
                })
            }
            item { Header(stringResource(R.string.runs)) }
            if (a.runsList.isEmpty()) item { Footer(stringResource(R.string.not_run_yet)) }
            item {
                Group(a.runsList.map<AutomationRun, SheetRow> { r ->
                    { shapes ->
                        val trigger = stringResource(
                            when (r.trigger) {
                                "schedule" -> R.string.schedule
                                "webhook" -> R.string.webhook
                                else -> R.string.by_hand
                            },
                        )
                        val time = DateUtils.formatDateTime(context, ThreadLog.ms(r.time), DATE_TIME)
                        val opens = r.error.isEmpty() && r.threadId.isNotEmpty()
                        val detail: (@Composable () -> Unit)? = when {
                            r.error.isNotEmpty() -> ({ Text(r.error, color = MaterialTheme.colorScheme.error) })
                            opens -> ({ Text(stringResource(R.string.open_thread), color = MaterialTheme.colorScheme.primary) })
                            else -> null
                        }
                        val what = @Composable { Text(trigger, style = MaterialTheme.typography.bodySmall) }
                        if (opens) {
                            SegmentedListItem(onClick = { onThread(r.threadId) }, shapes = shapes, supportingContent = detail, trailingContent = what) { Text(time) }
                        } else {
                            SegmentedListItem(shapes = shapes, supportingContent = detail, trailingContent = what) { Text(time) }
                        }
                    }
                })
            }
        }
    }
}

/** A webhook's address and secret, shown once (WebhookSecretView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun WebhookSecretSheet(url: String, secret: String, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val copy = rememberCopy()
    val shown = @Composable { text: String, shapes: ListItemShapes ->
        SegmentedListItem(shapes = shapes) {
            SelectionContainer { Text(text, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)) }
        }
    }
    RowsSheet(stringResource(R.string.webhook), onDismiss) {
        Header(stringResource(R.string.address))
        Group(listOf<SheetRow>(
            { shapes -> shown(url, shapes) },
            { shapes -> ActionRow(stringResource(R.string.copy_address), Icons.Outlined.ContentCopy, shapes) { copy(url) } },
        ))
        Header(stringResource(R.string.secret))
        Group(listOf<SheetRow>(
            { shapes -> shown(secret, shapes) },
            { shapes -> ActionRow(stringResource(R.string.copy_secret), Icons.Outlined.ContentCopy, shapes) { copySecret(context, secret) } },
        ))
        Footer(stringResource(R.string.webhook_secret_detail))
    }
}

/** Making or changing an automation: its message, where it goes, and when it runs (AutomationEditor). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun AutomationEditor(
    store: Store, inaba: Inaba, hostId: String, automation: Automation, threads: List<Host.Thread>, onBack: () -> Unit, save: suspend (Automation) -> Unit,
) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    // Terminal threads take no message.
    val chats = remember(threads) { threads.filter { it.mode != Host.ThreadMode.THREAD_MODE_TERMINAL } }
    val had = automation.newThread
    val daily = remember { dailyTime(automation.schedule.daily.at) ?: (9 to 0) }
    var name by rememberSaveable { mutableStateOf(automation.name) }
    var prompt by rememberSaveable { mutableStateOf(automation.prompt) }
    var existing by rememberSaveable { mutableStateOf(automation.id.isNotEmpty() && automation.threadId.isNotEmpty()) }
    var threadId by rememberSaveable { mutableStateOf(automation.threadId.ifEmpty { chats.firstOrNull()?.id.orEmpty() }) }
    var provider by rememberSaveable { mutableStateOf(had.provider) }
    var projectId by rememberSaveable { mutableStateOf(had.projectId) }
    var worktree by rememberSaveable { mutableStateOf(had.worktree) }
    var chosen by rememberSaveable { mutableStateOf<Map<String, String>>(HashMap(had.optionsMap)) }
    var trigger by rememberSaveable { mutableStateOf(automationTrigger(automation)) }
    var every by rememberSaveable { mutableIntStateOf(if (trigger == AutomationTrigger.Every) automation.schedule.everyMinutes else 60) }
    var hour by rememberSaveable { mutableIntStateOf(daily.first) }
    var minute by rememberSaveable { mutableIntStateOf(daily.second) }
    var days by rememberSaveable { mutableStateOf<Set<Int>>(HashSet(automation.schedule.daily.weekdaysList)) }
    var once by rememberSaveable {
        mutableLongStateOf(if (trigger == AutomationTrigger.Once) ThreadLog.ms(automation.schedule.onceAt) else System.currentTimeMillis() + DateUtils.HOUR_IN_MILLIS)
    }
    var webhook by rememberSaveable { mutableStateOf(automation.webhook) }
    var providers by remember { mutableStateOf(emptyList<Host.Provider>()) }
    var projects by remember { mutableStateOf(emptyList<Host.Project>()) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    // Which picker is up: the daily time, the one run's day, then its time.
    var picking by remember { mutableStateOf("") }
    val language = agentLanguageTag(store.agentLanguage, stringResource(R.string.language_tag))
    LaunchedEffect(inaba, hostId) {
        // Only agents that take a message are offered.
        attempt({}) {
            providers = inaba.threads(hostId).listProviders(Host.ListProvidersRequest.getDefaultInstance()).getOrThrow().providersList.filter { it.structured }
            if (provider.isEmpty()) provider = providers.firstOrNull()?.id.orEmpty()
        }
        attempt({}) {
            projects = inaba.projects(hostId).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList
            if (projectId.isEmpty()) projectId = projects.firstOrNull()?.id.orEmpty()
        }
    }
    val one = ListItemDefaults.segmentedShapes(0, 1)
    Screen(
        stringResource(if (automation.id.isEmpty()) R.string.new_automation else R.string.edit_automation), onBack = onBack,
        background = MaterialTheme.colorScheme.surfaceContainer,
        actions = {
            BarAction(R.string.save, busy, automationReady(name, prompt, existing, threadId, provider)) {
                busy = true
                scope.launch {
                    val next = editedAutomation(
                        automation, name, prompt, webhook, trigger, every, hour, minute, days, once,
                        threadId.takeIf { existing }, NewThreadEdits(provider, projectId, worktree, chosen), language,
                    )
                    if (attempt({ problem = it }) { save(next) }) onBack()
                    busy = false
                }
            }
        },
    ) { padding ->
        SettingsList(padding) {
            item {
                Group(listOf<SheetRow>(
                    { shapes ->
                        SegmentedListItem(shapes = shapes) {
                            OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.name)) }, keyboardOptions = SENTENCES)
                        }
                    },
                    { shapes ->
                        SegmentedListItem(shapes = shapes) {
                            OutlinedTextField(prompt, { prompt = it }, Modifier.fillMaxWidth(), minLines = 3, maxLines = 10, label = { Text(stringResource(R.string.message)) }, keyboardOptions = SENTENCES)
                        }
                    },
                ))
            }
            item { Footer(stringResource(R.string.automation_message_detail)) }

            item { Header(stringResource(R.string.send_to)) }
            item {
                Group(buildList<SheetRow> {
                    for ((choice, label) in listOf(false to R.string.new_thread_each_run, true to R.string.existing_thread)) {
                        add { shapes ->
                            SegmentedListItem(selected = existing == choice, onClick = { existing = choice }, shapes = shapes, leadingContent = { RadioButton(existing == choice, null) }) {
                                Text(stringResource(label))
                            }
                        }
                    }
                    if (existing) {
                        val untitled = stringResource(R.string.untitled)
                        add { shapes -> PickerRow(stringResource(R.string.thread), threadId, chats.map { Pick(it.id, it.title.ifEmpty { untitled }) }, shapes) { threadId = it } }
                    } else {
                        add { shapes ->
                            PickerRow(stringResource(R.string.provider), provider, providers.map { Pick(it.id, it.shownName) }, shapes) {
                                // Another agent's options are not this one's.
                                if (it != provider) chosen = emptyMap()
                                provider = it
                            }
                        }
                        add { shapes -> PickerRow(stringResource(R.string.project), projectId, projects.map { Pick(it.id, it.name) }, shapes) { projectId = it } }
                        for (o in providers.find { it.id == provider }?.optionsList.orEmpty()) {
                            val value = chosen[o.id] ?: o.value
                            val choose = { v: String -> chosen = chosen + (o.id to v) }
                            when {
                                o.boolean -> add { shapes -> SwitchRow(o.name, value == "true", shapes) { choose(if (it) "true" else "false") } }
                                o.choicesList.isNotEmpty() -> add { shapes ->
                                    PickerRow(o.name, value, o.choicesList.map { Pick(it.value, it.name.ifEmpty { it.value }) }, shapes, onPick = choose)
                                }
                            }
                        }
                        add { shapes -> SwitchRow(stringResource(R.string.own_worktree_each_run), worktree, shapes) { worktree = it } }
                    }
                })
            }

            gap()
            item {
                Group(buildList<SheetRow> {
                    add { shapes ->
                        val picks = listOf(
                            AutomationTrigger.Hand to R.string.by_hand_title, AutomationTrigger.Every to R.string.every_few_minutes,
                            AutomationTrigger.Daily to R.string.daily, AutomationTrigger.Once to R.string.once,
                        ).map { Pick(it.first.name, stringResource(it.second)) }
                        PickerRow(stringResource(R.string.runs_when), trigger.name, picks, shapes) { trigger = AutomationTrigger.valueOf(it) }
                    }
                    when (trigger) {
                        AutomationTrigger.Every -> add { shapes ->
                            SegmentedListItem(
                                shapes = shapes,
                                trailingContent = {
                                    Row {
                                        IconButton(onClick = { every = stepEvery(every, false) }, enabled = every > 1) { Icon(Icons.Filled.Remove, stringResource(R.string.fewer_minutes)) }
                                        IconButton(onClick = { every = stepEvery(every, true) }, enabled = every < EVERY_MAX) { Icon(Icons.Filled.Add, stringResource(R.string.more_minutes)) }
                                    }
                                },
                            ) { Text(stringResource(R.string.every_min, every)) }
                        }
                        AutomationTrigger.Daily -> {
                            add { shapes ->
                                SegmentedListItem(onClick = { picking = "daily" }, shapes = shapes, trailingContent = { Plain(timeOfDay(hour, minute)) }) { Text(stringResource(R.string.at)) }
                            }
                            add { shapes ->
                                SegmentedListItem(shapes = shapes) {
                                    val names = weekdays()
                                    // Toggle buttons, a picked day in the primary colour, wrapping onto a second line on a
                                    // narrow phone: seven segmented buttons in one line were each too small to hit, with
                                    // no room for the tick that says which are on.
                                    FlowRow(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                                        for (i in 0..6) {
                                            ToggleButton(i in days, { days = if (it) days + i else days - i }, Modifier.heightIn(min = 48.dp)) { Text(names[i], maxLines = 1) }
                                        }
                                    }
                                }
                            }
                        }
                        AutomationTrigger.Once -> add { shapes ->
                            SegmentedListItem(onClick = { picking = "day" }, shapes = shapes, trailingContent = { Plain(DateUtils.formatDateTime(context, once, DATE_TIME)) }) {
                                Text(stringResource(R.string.at))
                            }
                        }
                        AutomationTrigger.Hand -> {}
                    }
                })
            }
            if (trigger == AutomationTrigger.Daily) item { Footer(stringResource(R.string.daily_detail)) }

            gap()
            item { SwitchRow(stringResource(R.string.webhook), webhook, one) { webhook = it } }
            item { Footer(stringResource(R.string.webhook_detail)) }
        }
    }
    // A time gone by is held to now, as the iPhone's picker holds it: only a time to come is a run to come.
    val soon = { ms: Long -> maxOf(ms, System.currentTimeMillis()) }
    val at = remember(once, picking) { Calendar.getInstance().apply { timeInMillis = once } }
    when (picking) {
        "daily" -> TimeDialog(hour, minute, { picking = "" }) { h, m ->
            hour = h
            minute = m
            picking = ""
        }
        "day" -> {
            val today = remember { pickerDay(System.currentTimeMillis()) }
            val state = rememberDatePickerState(
                initialSelectedDateMillis = pickerDay(once),
                selectableDates = object : SelectableDates {
                    override fun isSelectableDate(utcTimeMillis: Long) = utcTimeMillis >= today
                },
            )
            DatePickerDialog(
                onDismissRequest = { picking = "" },
                confirmButton = {
                    TextButton(onClick = {
                        state.selectedDateMillis?.let { once = soon(onPickerDay(once, it)) }
                        picking = "time"
                    }) { Text(stringResource(R.string.ok)) }
                },
                dismissButton = { TextButton(onClick = { picking = "" }) { Text(stringResource(R.string.cancel)) } },
            ) { DatePicker(state) }
        }
        "time" -> TimeDialog(at.get(Calendar.HOUR_OF_DAY), at.get(Calendar.MINUTE), { picking = "" }) { h, m ->
            once = soon((at.clone() as Calendar).apply {
                set(Calendar.HOUR_OF_DAY, h)
                set(Calendar.MINUTE, m)
                set(Calendar.SECOND, 0)
                set(Calendar.MILLISECOND, 0)
            }.timeInMillis)
            picking = ""
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** A name or a message, as it is written to a person. */
private val SENTENCES = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences)

/** The system's clock to pick a time of day on, 24-hour or not as the phone is set. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TimeDialog(hour: Int, minute: Int, onDismiss: () -> Unit, onPick: (Int, Int) -> Unit) {
    val state = rememberTimePickerState(hour, minute, DateFormat.is24HourFormat(LocalContext.current))
    TimePickerDialog(
        onDismissRequest = onDismiss,
        confirmButton = { TextButton(onClick = { onPick(state.hour, state.minute) }) { Text(stringResource(R.string.ok)) } },
        title = { Text(stringResource(R.string.at)) },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    ) { TimePicker(state) }
}
