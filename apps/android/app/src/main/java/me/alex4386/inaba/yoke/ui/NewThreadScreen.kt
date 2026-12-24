package me.alex4386.inaba.yoke.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.Star
import androidx.compose.material.icons.filled.UnfoldMore
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.SearchOff
import androidx.compose.material.icons.outlined.StarBorder
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconToggleButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import inaba.v1.Host
import java.text.DateFormat
import java.util.Date
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.Store
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.Push
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.agentLanguageTag
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.NewThread
import me.alex4386.inaba.yoke.thread.models
import me.alex4386.inaba.yoke.thread.ordered
import me.alex4386.inaba.yoke.thread.shownName

// Starting a thread: Inaba Yoke's Workspace/NewThreadView.swift (NewThreadView, WhereCard, ImportSessionsView) and
// Workspace/AgentOptions.swift (AgentOptions, SessionOptionRows, ModelList). A sheet there; a screen of its own here, as
// Android's full-screen dialogs are, with its pages (an agent's models, its sessions) taking its place in turn.

/**
 * A new thread on a host: its project (picked here unless it was opened for one), the first message, the agent and what
 * that agent offers, and in a git repository a worktree of its own. Started, it opens in this screen's place.
 */
@Composable
internal fun NewThreadScreen(app: YokeApp, inaba: Inaba, workspace: HostWorkspace, hostId: String, projectId: String?, to: HostRoutes) {
    val vm = viewModel { NewThread(app, inaba, hostId, projectId) }
    val context = LocalContext.current
    // The Agent Language chosen in Settings: the app's own unless another was picked (AgentLanguageSetting.tag).
    val language = agentLanguageTag(app.store.agentLanguage, stringResource(R.string.language_tag))
    val tooLong = stringResource(R.string.message_too_long, MAX_CHARS)
    var modelOption by rememberSaveable { mutableStateOf<String?>(null) }
    var importing by rememberSaveable { mutableStateOf(false) }
    var browsing by rememberSaveable { mutableStateOf(false) }
    val askNotifications = rememberNotificationAsk(app.store)
    val (provider, project) = vm.provider to vm.project
    vm.started?.let { LaunchedEffect(it.id) { to.started(it) } }
    val model = provider?.optionsList?.find { it.id == modelOption }
    when {
        model != null -> ModelList(app.store, model, vm.chosen[model.id] ?: model.value, onBack = { modelOption = null }) {
            vm.choose(model.id, it)
            modelOption = null
        }
        importing && provider != null && project != null -> ImportSessions(vm, provider, project, language, onBack = { importing = false }, onThread = to::started)
        browsing && project != null -> ProjectFilesScreen(inaba, hostId, project.id, onClose = { browsing = false })
        else -> Form(
            vm, workspace.host?.name.orEmpty(), onClose = to::back, onModel = { modelOption = it }, onImport = { importing = true }, onFiles = { browsing = true },
            onStart = {
                askNotifications()
                vm.start(language, MAX_CHARS, tooLong)
            },
        )
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun Form(vm: NewThread, hostName: String, onClose: () -> Unit, onModel: (String) -> Unit, onImport: () -> Unit, onFiles: () -> Unit, onStart: () -> Unit) {
    var discarding by remember { mutableStateOf(false) }
    var info by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    val focus = remember { FocusRequester() }
    val (project, provider, providers) = Triple(vm.project, vm.provider, vm.providers)
    val background = MaterialTheme.colorScheme.surfaceContainer
    // Leaving with something typed asks first, by the bar's Close and by the system's back alike.
    BackHandler(enabled = vm.text.isNotEmpty() || vm.attachments.isNotEmpty()) { discarding = true }
    // A file that does not fit is said in the screen's own dialog, as on iPhone.
    val attach = rememberAttach(vm.attaching, held = { vm.attachments }, add = { vm.attachments += it }, refused = { vm.problem = it })
    // A terminal wants a keyboard and a wide screen, so a phone starts agents in the chat.
    val wide = LocalConfiguration.current.smallestScreenWidthDp >= 600
    val agentRows = buildList<@Composable (ListItemShapes) -> Unit> {
        if (provider == null || providers == null) return@buildList
        add { shapes ->
            val picks = providers.map { Pick(it.id, it.shownName, if (it.structured) Icons.Outlined.ChatBubbleOutline else Icons.Outlined.Terminal) }
            PickerRow(stringResource(R.string.agent), provider.id, picks, shapes, onPick = vm::pickProvider)
        }
        if (provider.structured && provider.terminal && wide) {
            add { shapes -> SwitchRow(stringResource(R.string.start_in_terminal), vm.terminalMode, shapes) { vm.terminalMode = it } }
        }
        // In its terminal the agent's CLI has its own settings.
        if (vm.structured) {
            for (o in provider.optionsList.ordered()) {
                val value = vm.chosen[o.id] ?: o.value
                add { shapes -> OptionRow(o, value, shapes, onModel = { onModel(o.id) }) { vm.choose(o.id, it) } }
            }
        }
    }
    Scaffold(
        // Ctrl-Return on a keyboard starts it, from the message or anywhere on the form, as Command-Return does on the iPhone.
        modifier = Modifier.onPreviewKeyEvent { e ->
            val start = e.isShortcut(Key.Enter) || e.isShortcut(Key.NumPadEnter)
            if (start && vm.canStart && attach.reading == 0) onStart()
            start
        },
        containerColor = background,
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.new_thread)) },
                navigationIcon = {
                    IconButton(onClick = { if (vm.text.isEmpty() && vm.attachments.isEmpty()) onClose() else discarding = true }) { Icon(Icons.Filled.Close, stringResource(R.string.cancel)) }
                },
                actions = {
                    Button(onClick = onStart, enabled = vm.canStart && attach.reading == 0) {
                        if (vm.starting) {
                            CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                        } else {
                            Icon(if (vm.structured) Icons.Filled.ArrowUpward else Icons.Outlined.Terminal, null, Modifier.size(18.dp))
                            Spacer(Modifier.width(8.dp))
                            Text(stringResource(if (vm.structured) R.string.start else R.string.open_terminal))
                        }
                    }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, stringResource(R.string.more)) }
                        DropdownMenu(menu, { menu = false }) {
                            if (vm.files && project != null) {
                                Item(stringResource(R.string.files), Icons.Outlined.Folder) {
                                    menu = false
                                    onFiles()
                                }
                            }
                            Item(stringResource(R.string.import_session_ellipsis), Icons.Outlined.History, enabled = provider?.structured == true && project != null) {
                                menu = false
                                onImport()
                            }
                            Item(stringResource(R.string.info), Icons.Outlined.Info, enabled = project != null) {
                                menu = false
                                info = true
                            }
                        }
                    }
                },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = background, scrolledContainerColor = background),
            )
        },
    ) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize().imePadding(),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        ) {
            val projects = vm.projects
            if (vm.projectId == null && projects != null) {
                item {
                    PickerRow(
                        stringResource(R.string.project), vm.picked, projects.filter { !it.archived }.map { Pick(it.id, it.name) },
                        ListItemDefaults.segmentedShapes(0, 1), onPick = vm::pick,
                    )
                }
            }
            if (project != null) {
                item {
                    Column(Modifier.padding(start = 16.dp, end = 16.dp, top = 16.dp, bottom = 8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(stringResource(R.string.work_on_in, project.name), style = MaterialTheme.typography.titleMedium)
                        // A path reads left to right in every language, and its end says the most.
                        Text(
                            project.cwd, maxLines = 1, overflow = TextOverflow.StartEllipsis, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr),
                        )
                    }
                }
            }
            item {
                if (vm.structured) {
                    OutlinedTextField(
                        vm.text, { vm.text = it }, Modifier.fillMaxWidth().focusRequester(focus), enabled = !vm.starting,
                        placeholder = { Text(stringResource(R.string.ask_for_anything)) }, minLines = 4, maxLines = 12,
                        keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                    )
                    // Typing need not wait for the lists. Not with something typed: coming back from a page should not raise the keyboard again.
                    LaunchedEffect(Unit) { if (vm.text.isEmpty()) focus.requestFocus() }
                    if (vm.attachments.isNotEmpty() || attach.reading > 0) {
                        Box(Modifier.padding(top = 8.dp)) {
                            AttachmentRow(vm.attachments, attach.reading > 0, enabled = !vm.starting, progress = vm.progress) { i -> vm.attachments = vm.attachments.filterIndexed { k, _ -> k != i } }
                        }
                    }
                    AttachMenu(attach, enabled = !vm.starting)
                } else {
                    Text(
                        stringResource(R.string.starts_in_terminal), Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
                        style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
            }
            item { Header(stringResource(R.string.agent)) }
            when {
                providers == null -> item { Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) { LoadingIndicator() } }
                providers.isEmpty() -> item { Footer(stringResource(R.string.no_agents)) }
                else -> itemsIndexed(agentRows) { i, row -> row(ListItemDefaults.segmentedShapes(i, agentRows.size)) }
            }
            if (vm.inRepository) {
                item {
                    SwitchRow(stringResource(R.string.new_worktree), vm.worktree, ListItemDefaults.segmentedShapes(0, 1), Modifier.padding(top = 24.dp), onChange = vm::wantWorktree)
                }
                if (vm.worktree) {
                    item {
                        OutlinedTextField(
                            vm.branch, { vm.branch = it }, Modifier.fillMaxWidth().padding(top = 8.dp), singleLine = true, isError = vm.branchInvalid,
                            label = { Text(stringResource(R.string.branch)) }, placeholder = { Text(stringResource(R.string.branch_optional)) },
                            textStyle = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace),
                            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
                        )
                    }
                    if (vm.branches.isNotEmpty()) {
                        item {
                            val from = if (vm.base in vm.branches) vm.branches else listOf(vm.base) + vm.branches
                            PickerRow(stringResource(R.string.from), vm.base, from.map { Pick(it, it) }, ListItemDefaults.segmentedShapes(0, 1), Modifier.padding(top = 8.dp)) { vm.base = it }
                        }
                    }
                }
                item {
                    if (vm.worktree && vm.branchInvalid) Footer(stringResource(R.string.branch_invalid), MaterialTheme.colorScheme.error) else Footer(stringResource(R.string.worktree_detail))
                }
            }
        }
    }
    if (info && project != null) WhereSheet(hostName, project.cwd, vm.git) { info = false }
    if (discarding) {
        AlertDialog(
            onDismissRequest = { discarding = false },
            title = { Text(stringResource(R.string.discard_title)) },
            confirmButton = {
                TextButton(onClick = {
                    discarding = false
                    onClose()
                }) { Text(stringResource(R.string.discard), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { discarding = false }) { Text(stringResource(R.string.keep_editing)) } },
        )
    }
    vm.problem?.let {
        AlertDialog(
            onDismissRequest = { vm.problem = null },
            title = { Text(stringResource(R.string.cant_start)) },
            text = { Text(it) },
            confirmButton = { TextButton(onClick = { vm.problem = null }) { Text(stringResource(R.string.ok)) } },
        )
    }
}

/** One of the options an agent offers, as its kind of row: a switch, a page of models, or a menu (SessionOptionRows). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun OptionRow(o: Host.SessionOption, value: String, shapes: ListItemShapes, enabled: Boolean = true, onModel: () -> Unit, onChoose: (String) -> Unit) {
    when {
        o.boolean -> SwitchRow(o.name, value == "true", shapes, enabled = enabled) { onChoose(if (it) "true" else "false") }
        // A page of its own: an agent can offer more models than a menu holds.
        o.category == "model" -> SegmentedListItem(
            onClick = onModel,
            shapes = shapes,
            enabled = enabled,
            trailingContent = { Value(o.choicesList.find { it.value == value }?.name ?: value, Icons.AutoMirrored.Filled.KeyboardArrowRight) },
        ) { Text(o.name) }
        else -> PickerRow(o.name, value, o.choicesList.map { Pick(it.value, it.name) }, shapes, enabled = enabled, onPick = onChoose)
    }
}

/**
 * Asks the system to allow notifications if this has not asked yet: called as a thread starts or a message is sent, when
 * "tell me when the agent needs me" means something, and a turn shows as a Live Update, a notification here (Pusher.ask).
 * Allowed, they are on with nothing more to do (Push.allowed): YokeUI sees to it as the app comes back from the prompt,
 * since the screen that asked may be gone by then; where the system has no prompt (before Android 13) or already
 * allows them, at once.
 */
@Composable
internal fun rememberNotificationAsk(store: Store): () -> Unit {
    val context = LocalContext.current
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    return {
        if (!store.notificationsAsked) {
            store.notificationsAsked = true
            if (Build.VERSION.SDK_INT >= 33 && context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
                launcher.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                val app = context.applicationContext as YokeApp
                app.scope.launch { Push.allowed(app) }
            }
        }
    }
}

/** One of a row's choices: what is kept, what is shown for it, and a symbol when the choices have them. */
internal class Pick(val value: String, val name: String, val icon: ImageVector? = null)

/** What a row is set to, at its end, with the mark of what tapping it does. */
@Composable
internal fun Value(text: String, mark: ImageVector) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(text, Modifier.widthIn(max = 200.dp), maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodyLarge)
        Icon(mark, null)
    }
}

/** A row set to one of a few choices, picked from a menu on it (SwiftUI's Picker in a Form). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun PickerRow(label: String, value: String, picks: List<Pick>, shapes: ListItemShapes, modifier: Modifier = Modifier, enabled: Boolean = true, onPick: (String) -> Unit) {
    var open by remember { mutableStateOf(false) }
    val shown = picks.find { it.value == value }
    Box(modifier) {
        SegmentedListItem(
            onClick = { open = true },
            shapes = shapes,
            enabled = enabled,
            leadingContent = shown?.icon?.let { { Icon(it, null) } },
            trailingContent = { Value(shown?.name ?: value, Icons.Filled.UnfoldMore) },
        ) { Text(label) }
        DropdownMenu(open, { open = false }) {
            for (p in picks) {
                DropdownMenuItem(
                    text = { Text(p.name) },
                    onClick = {
                        open = false
                        onPick(p.value)
                    },
                    leadingIcon = p.icon?.let { { Icon(it, null) } },
                    trailingIcon = { if (p.value == value) Icon(Icons.Filled.Check, stringResource(R.string.selected)) },
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun SwitchRow(
    label: String, checked: Boolean, shapes: ListItemShapes, modifier: Modifier = Modifier,
    /** What is said under the label, cut after detailLines lines. */
    detail: String? = null, detailLines: Int = Int.MAX_VALUE, enabled: Boolean = true, onChange: (Boolean) -> Unit,
) {
    SegmentedListItem(
        checked = checked, onCheckedChange = onChange, shapes = shapes, modifier = modifier, enabled = enabled,
        supportingContent = detail?.takeIf { it.isNotEmpty() }?.let { { Text(it, maxLines = detailLines, overflow = TextOverflow.Ellipsis) } },
        trailingContent = { Switch(checked, null, enabled = enabled) },
    ) { Text(label) }
}

/** What is said under a group of rows. */
@Composable
internal fun Footer(text: String, color: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.onSurfaceVariant) {
    Text(text, Modifier.padding(horizontal = 16.dp, vertical = 8.dp), style = MaterialTheme.typography.bodySmall, color = color)
}

/** Where a thread here would run: the host, the folder, and its git branch and changes (WhereCard). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WhereSheet(hostName: String, cwd: String, git: Host.GitStatus?, onDismiss: () -> Unit) {
    val row = @Composable { label: String, value: @Composable () -> Unit ->
        Row(Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 12.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            Text(label, style = MaterialTheme.typography.bodyLarge)
            Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) { value() }
        }
    }
    val plain = @Composable { text: String -> Text(text, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant) }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Column(Modifier.navigationBarsPadding().padding(bottom = 16.dp)) {
            Text(stringResource(R.string.info), Modifier.padding(horizontal = 24.dp, vertical = 8.dp), style = MaterialTheme.typography.titleLarge)
            row(stringResource(R.string.host)) { plain(hostName) }
            row(stringResource(R.string.folder)) {
                SelectionContainer {
                    Text(
                        cwd, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr),
                    )
                }
            }
            if (git != null && git.repository) {
                row(stringResource(R.string.branch)) { plain(git.branch) }
                row(stringResource(R.string.changes)) {
                    plain(if (git.filesCount == 0) stringResource(R.string.no_changes) else pluralStringResource(R.plurals.changed_files_count, git.filesCount, git.filesCount))
                }
            } else if (git != null) {
                row(stringResource(R.string.branch)) { plain(stringResource(R.string.not_a_repository)) }
            }
        }
    }
}

/** The models an agent offers: searched, starred by swiping or holding a row, and the starred ones alone (ModelList). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ModelList(store: Store, option: Host.SessionOption, value: String, onBack: () -> Unit, onPick: (String) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    var onlyFavorites by rememberSaveable { mutableStateOf(false) }
    var favorites by remember { mutableStateOf(store.favoriteModels) }
    val toggle = { model: String ->
        favorites = if (model in favorites) favorites - model else favorites + model
        store.favoriteModels = favorites
    }
    val colors = MaterialTheme.colorScheme
    val shown = remember(option, query, onlyFavorites, favorites) { option.models(query, favorites.takeIf { onlyFavorites }) }
    BackHandler(onBack = onBack)
    Screen(
        option.name,
        onBack = onBack,
        actions = {
            IconToggleButton(onlyFavorites, { onlyFavorites = it }) {
                Icon(if (onlyFavorites) Icons.Filled.Star else Icons.Outlined.StarBorder, stringResource(R.string.favorites_only))
            }
        },
    ) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize().imePadding()) {
            // No Favorites only when it is the favourites that leave nothing; otherwise nothing matched, as ModelList.swift says it.
            filtered(query, { query = it }, R.string.search_models, shown.isEmpty() && (onlyFavorites || query.isNotBlank()), Icons.Outlined.StarBorder, R.string.no_favorites, R.string.no_favorites_detail)
            if (shown.isEmpty() && !onlyFavorites && query.isBlank()) item { Unavailable(Icons.Outlined.SearchOff, stringResource(R.string.no_results, "")) }
            items(shown) { c ->
                val on = c.value in favorites
                val (label, icon) = if (on) stringResource(R.string.unfavorite) to Icons.Outlined.StarBorder else stringResource(R.string.favorite) to Icons.Filled.Star
                var menu by remember { mutableStateOf(false) }
                SwipeActions(listOf(SwipeAction(if (on) R.string.unfavorite else R.string.favorite, icon, colors.tertiary, colors.onTertiary) { toggle(c.value) }), emptyList()) {
                    Box {
                        ListItem(
                            onClick = { onPick(c.value) },
                            onLongClick = { menu = true },
                            onLongClickLabel = stringResource(R.string.more),
                            supportingContent = c.description.takeIf { it.isNotEmpty() }?.let { { Text(it) } },
                            trailingContent = {
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    if (on) Icon(Icons.Filled.Star, stringResource(R.string.favorite), tint = colors.tertiary)
                                    if (c.value == value) Icon(Icons.Filled.Check, stringResource(R.string.selected), tint = colors.primary)
                                }
                            },
                        ) { Text(c.name) }
                        DropdownMenu(menu, { menu = false }) {
                            Item(label, icon) {
                                menu = false
                                toggle(c.value)
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * The sessions an agent keeps for the project's folder, as ones started at a terminal outside inaba: taking one up
 * makes a thread of it; one a thread already goes on with opens that thread (ImportSessionsView).
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ImportSessions(vm: NewThread, provider: Host.Provider, project: Host.Project, language: String, onBack: () -> Unit, onThread: (Host.Thread) -> Unit) {
    var sessions by remember { mutableStateOf<List<Host.ProviderSession>?>(null) }
    var error by remember { mutableStateOf("") }
    var taking by remember { mutableStateOf<String?>(null) }
    val scope = rememberCoroutineScope()
    val unlisted = stringResource(R.string.no_session_list, provider.shownName)
    // Says why a call failed in the page's place, as iOS does, and hands on the thread when it did not.
    val run = { call: suspend () -> Host.Thread ->
        scope.launch {
            try {
                onThread(call())
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = Conversation.describe(e)
            }
        }
        Unit
    }
    BackHandler(onBack = onBack)
    LaunchedEffect(provider.id, project.id) {
        try {
            val listed = vm.sessions(provider, project)
            if (listed == null) error = unlisted else sessions = listed
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Conversation.describe(e)
        }
    }
    Screen(stringResource(R.string.import_session), onBack = onBack) { padding ->
        val listed = sessions
        LazyColumn(Modifier.padding(padding).fillMaxSize()) {
            when {
                error.isNotEmpty() -> item { Unavailable(Icons.Outlined.Warning, stringResource(R.string.cant_list_sessions), error) }
                listed == null -> item { Box(Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) { LoadingIndicator() } }
                else -> {
                    if (listed.isEmpty()) item { Unavailable(Icons.Outlined.History, stringResource(R.string.no_sessions)) }
                    items(listed) { s ->
                        Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(s.title.ifEmpty { s.id }, maxLines = 2, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodyLarge)
                                val at = DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(s.updatedAt.seconds * 1000))
                                Text("$at · ${s.id}", style = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace), color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            if (s.threadId.isEmpty()) {
                                Button(
                                    onClick = {
                                        taking = s.id
                                        run { try { vm.take(s, provider, project, language) } finally { taking = null } }
                                    },
                                    enabled = taking == null,
                                ) { Text(stringResource(R.string.import_action)) }
                            } else {
                                OutlinedButton(onClick = { run { vm.thread(s.threadId) } }) { Text(stringResource(R.string.open)) }
                            }
                        }
                    }
                    item { Footer(stringResource(R.string.sessions_detail, provider.shownName)) }
                }
            }
        }
    }
}
