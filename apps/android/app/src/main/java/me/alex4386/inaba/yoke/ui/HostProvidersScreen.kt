package me.alex4386.inaba.yoke.ui

import androidx.compose.runtime.retain.retain
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.util.LruCache
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.HideImage
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.Restore
import androidx.compose.material.icons.outlined.SearchOff
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.ProvideTextStyle
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.caverock.androidsvg.SVG
import com.connectrpc.getOrThrow
import inaba.v1.Host
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.agentIcon
import me.alex4386.inaba.yoke.thread.agentsMatching
import me.alex4386.inaba.yoke.thread.editedProvider
import me.alex4386.inaba.yoke.thread.hidingModels
import me.alex4386.inaba.yoke.thread.modelsMatching
import me.alex4386.inaba.yoke.thread.pairLines
import me.alex4386.inaba.yoke.thread.pairs
import me.alex4386.inaba.yoke.thread.providerFrom
import me.alex4386.inaba.yoke.thread.providersCheckedAt
import me.alex4386.inaba.yoke.thread.providersStale
import me.alex4386.inaba.yoke.thread.validProviderID
import me.alex4386.inaba.yoke.thread.words

// The agents a host runs, from its config file: whether each starts, turning them on and off, changing them, the
// models offered for each, and adding one from the ACP registry or by hand. Inaba Yoke's HostSettings/ProvidersView.swift
// (ProvidersView, ProviderStatusLine, AgentIcon, ProviderDetailView, ProviderModelsView) and AddProviderView.swift
// (AddProviderView, NewProviderForm). A stack and a sheet there; pages taking each other's place on one route here.

/** At most this much of an agent's picture, as the data: URL the host keeps (ProviderConfig.icon in host.proto). */
private const val MAX_AGENT_ICON = 128 shl 10

/** The side of an agent's picture as the host keeps it, in pixels (ProviderDetailView.usePhoto). */
private const val AGENT_ICON_SIDE = 64

/** The side the registry's drawings are made pictures at: enough for the largest they are shown. */
private const val MARK_SIDE = 128

/** A command, an id, a variable: typed as it is, with nothing put right. */
internal val CODE = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false)

/** A picture read from an address; mark when it is a drawing in one colour, to be shown in the text's. */
internal class AgentPicture(val image: ImageBitmap, val mark: Boolean)

/** The registry's pictures by their address. */
private val agentPictures = LruCache<String, AgentPicture>(64)

/** What was read made a picture: one Android decodes, or the SVG the registry keeps its icons as. */
private fun agentPicture(bytes: ByteArray): AgentPicture? =
    BitmapFactory.decodeByteArray(bytes, 0, bytes.size)?.let { AgentPicture(it.asImageBitmap(), false) } ?: runCatching {
        // The switch is AndroidSVG-wide; set as SvgPreview does, so neither depends on which ran first.
        SVG.setInternalEntitiesEnabled(false)
        val svg = SVG.getFromInputStream(bytes.inputStream())
        // Without a view box it would be drawn at its own size in a corner, not scaled to fill.
        if (svg.documentViewBox == null && svg.documentWidth > 0 && svg.documentHeight > 0) svg.setDocumentViewBox(0f, 0f, svg.documentWidth, svg.documentHeight)
        svg.documentWidth = MARK_SIDE.toFloat()
        svg.documentHeight = MARK_SIDE.toFloat()
        val bitmap = Bitmap.createBitmap(MARK_SIDE, MARK_SIDE, Bitmap.Config.ARGB_8888)
        svg.renderToCanvas(Canvas(bitmap))
        AgentPicture(bitmap.asImageBitmap(), true)
    }.getOrNull()

/** An agent's picture: its own, or the ACP registry's from its address; a chip when it has none (AgentIcon, RemoteImage). */
@Composable
internal fun AgentIcon(inaba: Inaba, source: String, size: Dp = 26.dp) {
    val own = remember(source) { picture(source) }
    val fetched = remotePicture(inaba, source)
    val shape = RoundedCornerShape(6.dp)
    val read = fetched
    when {
        own != null -> Image(own, null, Modifier.size(size).clip(shape), contentScale = ContentScale.Crop)
        // The registry's marks are drawn in black: in the text's colour they show in the dark too, as the web UI inverts them.
        read != null -> Image(
            read.image, null, Modifier.size(size).clip(shape), contentScale = ContentScale.Fit,
            colorFilter = if (read.mark) ColorFilter.tint(MaterialTheme.colorScheme.onSurface) else null,
        )
        else -> Icon(Icons.Outlined.Memory, null, Modifier.size(size), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** The picture at an http(s) address, read once and kept by it (RemoteImage's AsyncImage); null until read, or for anything else. */
@Composable
internal fun remotePicture(inaba: Inaba?, source: String): AgentPicture? {
    val fetched by produceState(agentPictures.get(source), inaba, source) {
        value = agentPictures.get(source)
        if (value == null && inaba != null && source.startsWith("http")) {
            value = inaba.outside(source)?.let { withContext(Dispatchers.Default) { agentPicture(it) } }?.also { agentPictures.put(source, it) }
        }
    }
    return fetched
}

/** Whether a provider's agent starts, from the last check (ProviderStatusLine). */
@Composable
private fun ProviderStatus(c: Host.ProviderConfig, checking: Boolean = false) {
    val colors = MaterialTheme.colorScheme
    val plain = when {
        !c.enabled -> R.string.provider_off
        c.builtin -> R.string.built_in
        !c.status.hasCheckedAt() -> if (checking) R.string.checking else R.string.not_checked_yet
        else -> null
    }
    if (plain != null) {
        Text(stringResource(plain), color = colors.onSurfaceVariant)
        return
    }
    val ok = c.status.ok
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Icon(if (ok) Icons.Filled.CheckCircle else Icons.Filled.Warning, null, Modifier.size(16.dp), tint = if (ok) Green else colors.error)
        if (ok) {
            // What the agent calls itself and its version; Ready for one that says neither.
            val named = listOf(c.status.name, c.status.version).filter { it.isNotEmpty() }.joinToString(" ")
            Text(if (c.status.name.isEmpty()) stringResource(R.string.ready) else named, color = colors.onSurfaceVariant)
        } else {
            Text(c.status.error.ifEmpty { stringResource(R.string.not_found) }, color = colors.error, maxLines = 2, overflow = TextOverflow.Ellipsis)
        }
    }
}

private fun title(c: Host.ProviderConfig) = c.displayName.ifEmpty { c.id }

/** A provider's page as it is being changed, kept while its models are looked at (ProviderDetailView's draft). */
private class ProviderDraft(saved: Host.ProviderConfig) {
    var icon by mutableStateOf("")
    var name by mutableStateOf("")
    var enabled by mutableStateOf(false)
    var suggestions by mutableStateOf(true)
    var command by mutableStateOf("")
    var terminal by mutableStateOf("")
    var resume by mutableStateOf("")
    /** Lock Version turned on before a version is typed: the field stays until it is turned off. */
    var locking by mutableStateOf(false)
    val env = mutableStateListOf<Pair<String, String>>()

    init {
        take(saved)
    }

    /** What the host has, over whatever was typed. */
    fun take(saved: Host.ProviderConfig) {
        icon = saved.icon
        name = saved.displayName
        enabled = saved.enabled
        suggestions = !saved.noPromptSuggestions
        command = saved.commandList.joinToString(" ")
        terminal = saved.terminalList.joinToString(" ")
        resume = saved.terminalResumeList.joinToString(" ")
        env.clear()
        env.addAll(saved.envMap.toSortedMap().toList())
    }

    fun edited(saved: Host.ProviderConfig) = editedProvider(saved, icon, name, enabled, suggestions, command, terminal, resume, env)
}

/** The agents a host runs, and the pages that change them (ProvidersView). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostProvidersScreen(inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val scope = rememberCoroutineScope()
    val api = remember(inaba, vm.hostId) { inaba.providers(vm.hostId) }
    // Retained, so a provider's page is there in the first frame after the phone is turned, and its draft with it.
    var configs by retain { mutableStateOf<List<Host.ProviderConfig>?>(null) }
    var path by remember { mutableStateOf("") }
    var registry by retain { mutableStateOf<List<Host.AcpAgent>>(emptyList()) }
    var error by remember { mutableStateOf<String?>(null) }
    var checking by remember { mutableStateOf(false) }
    var refreshing by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    // The provider whose page is up, by its id, and whether its models are; then adding one, and the one being added.
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    var models by rememberSaveable { mutableStateOf(false) }
    var adding by rememberSaveable { mutableStateOf(false) }
    // The registry's agent picked for New Provider, kept over rotation as the form is.
    var added by retain { mutableStateOf<Host.ProviderConfig?>(null) }

    /** Does one thing with the host, and says once why it could not; whether it did. */
    suspend fun attempt(failed: (String) -> Unit = { problem = it }, body: suspend () -> Unit): Boolean = try {
        body()
        true
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        failed(Problem.describe(e))
        false
    }
    fun take(r: Host.ListProviderConfigsResponse) {
        configs = r.configsList
        path = r.path
        error = null
    }
    suspend fun check() {
        checking = true
        try {
            attempt { take(api.checkProviders(Host.CheckProvidersRequest.getDefaultInstance()).getOrThrow()) }
        } finally {
            checking = false
        }
    }
    suspend fun load(checkIfStale: Boolean = false, again: Boolean = false) {
        attempt({ error = it }) {
            val r = api.listProviderConfigs(Host.ListProviderConfigsRequest.getDefaultInstance()).getOrThrow()
            take(r)
            // Checking starts every agent and can take minutes: the registry's pictures do not wait for it.
            if (checkIfStale && !checking && providersStale(r.configsList)) scope.launch { check() }
        }
        // The ids the host suggests are free ones, so once one is taken they are read again. Without the registry the list still works.
        if (registry.isEmpty() || again) attempt({}) { registry = api.listAcpAgents(Host.ListAcpAgentsRequest.getDefaultInstance()).getOrThrow().agentsList }
    }
    suspend fun save(c: Host.ProviderConfig) = attempt { api.saveProviderConfig(Host.SaveProviderConfigRequest.newBuilder().setConfig(c).build()).getOrThrow() }
    LaunchedEffect(api) { load(checkIfStale = true) }

    val saved = configs?.find { it.id == open }
    // Taken once: coming back from the models, or turning the phone, keeps what was typed. Retained, not saved: its
    // environment may hold secrets, which saved state would hand to the system to write down.
    val drafted = retain(open) { mutableStateOf<ProviderDraft?>(null) }
    if (drafted.value == null && saved != null) drafted.value = ProviderDraft(saved)
    val draft = drafted.value.takeIf { saved != null }
    val picking = added
    BackHandler(enabled = picking != null || adding || saved != null) {
        when {
            picking != null -> added = null
            adding -> adding = false
            models -> models = false
            else -> open = null
        }
    }
    when {
        picking != null -> NewProviderPage(picking, onBack = { added = null }, add = { c ->
            save(c).also { ok ->
                if (ok) {
                    load(again = true)
                    added = null
                    adding = false
                    // Checking can take minutes: the list is back once it is read again.
                    scope.launch { check() }
                }
            }
        })
        adding -> AddProviderPage(inaba, registry, onBack = { adding = false }) { added = it }
        saved != null && draft != null && models -> ProviderModelsPage(saved, onBack = { models = false }) { hidden ->
            scope.launch {
                save(hidingModels(saved, hidden))
                load()
            }
        }
        saved != null && draft != null -> ProviderDetailPage(
            inaba, saved, draft, registry, onBack = { open = null }, onModels = { models = true },
            save = { save(draft.edited(saved)).also { ok -> if (ok) { load(); open = null } } },
            remove = {
                attempt { api.deleteProviderConfig(Host.DeleteProviderConfigRequest.newBuilder().setId(saved.id).build()).getOrThrow() }.also { ok -> if (ok) { load(); open = null } }
            },
            onProblem = { problem = it },
        )
        else -> Screen(
            stringResource(R.string.providers), onBack = to::back,
            actions = {
                IconButton(onClick = { scope.launch { check() } }, enabled = !checking && configs != null) { Icon(Icons.Outlined.Refresh, stringResource(R.string.check_now)) }
                IconButton(onClick = { adding = true }, enabled = configs != null) { Icon(Icons.Filled.Add, stringResource(R.string.add_provider)) }
            },
        ) { padding ->
            val list = configs
            if (list == null) {
                Box(Modifier.padding(padding).fillMaxSize()) { Unread(error) { scope.launch { load(checkIfStale = true) } } }
                return@Screen
            }
            // Pulling checks every agent again, as Check Now does.
            PullToRefreshBox(
                isRefreshing = refreshing,
                onRefresh = {
                    refreshing = true
                    scope.launch { check() }.invokeOnCompletion { refreshing = false }
                },
                modifier = Modifier.padding(padding).fillMaxSize(),
            ) {
                LazyColumn(Modifier.fillMaxSize()) {
                    items(list, key = { it.id }) { c ->
                        val offered = stringResource(R.string.provider_offered)
                        ListItem(
                            onClick = {
                                models = false
                                open = c.id
                            },
                            leadingContent = { AgentIcon(inaba, agentIcon(c.id, c.commandList, c.icon, registry).orEmpty()) },
                            supportingContent = { ProviderStatus(c, checking) },
                            trailingContent = {
                                Switch(
                                    c.enabled,
                                    { on ->
                                        // Shown at once; the host's answer, read after, has the last word.
                                        configs = list.map { if (it.id == c.id) it.toBuilder().setEnabled(on).build() else it }
                                        scope.launch {
                                            save(c.toBuilder().setEnabled(on).build())
                                            load()
                                        }
                                    },
                                    Modifier.semantics { contentDescription = "$offered, ${title(c)}" },
                                )
                            },
                        ) { Text(title(c)) }
                    }
                    providersCheckedAt(list)?.let { at -> item { Footer(stringResource(R.string.providers_checked, relativeTime(at))) } }
                    if (path.isNotEmpty()) item { Footer(stringResource(R.string.providers_kept, path)) }
                    item { Spacer(Modifier.height(24.dp)) }
                }
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** A field for a command or a name in it, in the letters a terminal shows it in. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun CodeField(label: Int, value: String, prompt: String, shapes: ListItemShapes, minLines: Int = 1, onChange: (String) -> Unit) {
    SegmentedListItem(shapes = shapes) {
        OutlinedTextField(
            value, onChange, Modifier.fillMaxWidth(), minLines = minLines, maxLines = 8,
            label = { Text(stringResource(label)) }, placeholder = { Text(prompt, fontFamily = FontFamily.Monospace) },
            textStyle = LocalTextStyle.current.copy(fontFamily = FontFamily.Monospace), keyboardOptions = CODE,
        )
    }
}

/** Save, Add: what a page of settings is finished with, in its bar; a spinner while it is done. */
@Composable
internal fun BarAction(label: Int, busy: Boolean, enabled: Boolean, onClick: () -> Unit) {
    if (busy) {
        CircularProgressIndicator(Modifier.padding(horizontal = 16.dp).size(24.dp), strokeWidth = 2.dp)
    } else {
        TextButton(onClick = onClick, enabled = enabled) { Text(stringResource(label)) }
    }
}

/** The three commands an agent runs by: speaking ACP, its own CLI, and that CLI going on with a session. */
private fun MutableList<SheetRow>.commands(command: String, terminal: String, resume: String, onCommand: (String) -> Unit, onTerminal: (String) -> Unit, onResume: (String) -> Unit) {
    add { shapes -> CodeField(R.string.command, command, "npx -y @agentclientprotocol/claude-agent-acp", shapes, onChange = onCommand) }
    add { shapes -> CodeField(R.string.terminal_command, terminal, "claude", shapes, onChange = onTerminal) }
    add { shapes -> CodeField(R.string.resume_command, resume, "claude --resume {session}", shapes, onChange = onResume) }
}

/** One provider: its picture and name, how it runs, its environment, and the models offered for it (ProviderDetailView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ProviderDetailPage(
    inaba: Inaba, saved: Host.ProviderConfig, draft: ProviderDraft, registry: List<Host.AcpAgent>,
    onBack: () -> Unit, onModels: () -> Unit, save: suspend () -> Boolean, remove: suspend () -> Boolean, onProblem: (String) -> Unit,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf(false) }
    val changed = draft.edited(saved) != saved
    val tooLarge = stringResource(R.string.picture_too_large)
    val photo = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) {
            scope.launch {
                val url = withContext(Dispatchers.IO) { pictureDataURL(context, uri, AGENT_ICON_SIDE) } ?: return@launch
                if (url.length > MAX_AGENT_ICON) onProblem(tooLarge) else draft.icon = url
            }
        }
    }
    val run = { what: suspend () -> Boolean ->
        scope.launch {
            busy = true
            try {
                what()
            } finally {
                busy = false
            }
        }
        Unit
    }
    Screen(
        title(saved), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = { BarAction(R.string.save, busy, changed) { run(save) } },
    ) { padding ->
        SettingsList(padding) {
            item {
                Row(
                    Modifier.fillMaxWidth().padding(8.dp).semantics(mergeDescendants = true) {},
                    horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically,
                ) {
                    AgentIcon(inaba, agentIcon(saved.id, saved.commandList, draft.icon, registry).orEmpty(), 44.dp)
                    Column {
                        Text(saved.id, style = MaterialTheme.typography.titleMedium, fontFamily = FontFamily.Monospace)
                        ProvideTextStyle(MaterialTheme.typography.bodySmall) { ProviderStatus(saved) }
                    }
                }
            }
            item {
                Group(buildList<SheetRow> {
                    add { shapes -> ActionRow(stringResource(R.string.change_icon), Icons.Outlined.Image, shapes) { photo.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) } }
                    if (draft.icon.isNotEmpty()) add { shapes -> ActionRow(stringResource(R.string.use_registry_icon), Icons.Outlined.HideImage, shapes) { draft.icon = "" } }
                    add { shapes ->
                        SegmentedListItem(shapes = shapes) {
                            OutlinedTextField(
                                draft.name, { draft.name = it }, Modifier.fillMaxWidth(), singleLine = true,
                                label = { Text(stringResource(R.string.display_name)) }, placeholder = { Text(saved.id) },
                            )
                        }
                    }
                    add { shapes -> SwitchRow(stringResource(R.string.offered_for_new_threads), draft.enabled, shapes) { draft.enabled = it } }
                })
            }
            // A built-in one runs as inaba has it: only its picture, its name and whether it is offered can change.
            if (!saved.builtin) {
                item { Header(stringResource(R.string.runtime)) }
                item {
                    Group(buildList<SheetRow> {
                        commands(draft.command, draft.terminal, draft.resume, { draft.command = it }, { draft.terminal = it }, { draft.resume = it })
                        val version = Libinaba.packageVersion(words(draft.command))
                        if (version != null) {
                            val lock = { v: String -> draft.command = Libinaba.withPackageVersion(words(draft.command), v).joinToString(" ") }
                            add { shapes ->
                                SwitchRow(stringResource(R.string.lock_version), draft.locking || version.isNotEmpty(), shapes) { on ->
                                    draft.locking = on
                                    // On, it keeps the version the agent last said it was, when the host checked it.
                                    lock(if (on) saved.status.version else "")
                                }
                            }
                            if (draft.locking || version.isNotEmpty()) add { shapes -> CodeField(R.string.version, version, "1.2.3", shapes, onChange = lock) }
                        }
                        add { shapes -> SwitchRow(stringResource(R.string.prompt_suggestions), draft.suggestions, shapes) { draft.suggestions = it } }
                    })
                }
                item { Footer(stringResource(R.string.provider_runtime_detail) + "\n\n" + stringResource(R.string.lock_version_detail)) }
                item { Header(stringResource(R.string.environment)) }
                val rows = draft.env.size + 1
                itemsIndexed(draft.env) { i, (key, value) ->
                    val shapes = ListItemDefaults.segmentedShapes(i, rows)
                    val colors = MaterialTheme.colorScheme
                    // Swiped away as on the iPhone; its own button too, as a row of fields is not plainly a row to swipe.
                    SwipeActions(emptyList(), listOf(SwipeAction(R.string.delete, Icons.Outlined.Delete, colors.error, colors.onError) { draft.env.removeAt(i) }), shapes.shape) {
                        SegmentedListItem(
                            shapes = shapes,
                            trailingContent = { IconButton(onClick = { draft.env.removeAt(i) }) { Icon(Icons.Outlined.Delete, stringResource(R.string.delete)) } },
                        ) {
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                val mono = LocalTextStyle.current.copy(fontFamily = FontFamily.Monospace)
                                OutlinedTextField(key, { draft.env[i] = it to value }, Modifier.weight(1f), singleLine = true, label = { Text(stringResource(R.string.name)) }, textStyle = mono, keyboardOptions = CODE)
                                OutlinedTextField(value, { draft.env[i] = key to it }, Modifier.weight(1f), singleLine = true, label = { Text(stringResource(R.string.value)) }, textStyle = mono, keyboardOptions = CODE)
                            }
                        }
                    }
                }
                item { ActionRow(stringResource(R.string.add_variable), Icons.Filled.Add, ListItemDefaults.segmentedShapes(rows - 1, rows)) { draft.env.add("" to "") } }
            }
            if (saved.modelsCount > 0) {
                item { Spacer(Modifier.height(16.dp)) }
                item {
                    SegmentedListItem(
                        onClick = onModels, shapes = ListItemDefaults.segmentedShapes(0, 1),
                        trailingContent = {
                            Value(stringResource(R.string.models_shown, saved.modelsCount - saved.hiddenModelsCount, saved.modelsCount), Icons.AutoMirrored.Filled.KeyboardArrowRight)
                        },
                    ) { Text(stringResource(R.string.models)) }
                }
            }
            item { Spacer(Modifier.height(16.dp)) }
            item {
                Group(buildList<SheetRow> {
                    add { shapes -> ActionRow(stringResource(R.string.revert_changes), Icons.Outlined.Restore, shapes, enabled = changed && !busy) { draft.take(saved) } }
                    if (!saved.builtin) add { shapes -> ActionRow(stringResource(R.string.remove_provider), Icons.Outlined.Delete, shapes, danger = true, enabled = !busy) { removing = true } }
                })
            }
        }
    }
    if (removing) {
        ConfirmDialog(stringResource(R.string.remove_member_confirm, saved.id), stringResource(R.string.remove_provider_detail), stringResource(R.string.remove), { removing = false }) { run(remove) }
    }
}

/** The models a provider's agent offered, each shown in the pickers or left out of them; every change is saved at once (ProviderModelsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ProviderModelsPage(saved: Host.ProviderConfig, onBack: () -> Unit, onHide: (Set<String>) -> Unit) {
    // Shown as switched, ahead of the host's answer.
    var hidden by remember(saved.id) { mutableStateOf(saved.hiddenModelsList.toSet()) }
    var query by rememberSaveable { mutableStateOf("") }
    var menu by remember { mutableStateOf(false) }
    val hide = { now: Set<String> ->
        hidden = now
        onHide(now)
    }
    val listed = modelsMatching(saved.modelsList, query)
    Screen(
        stringResource(R.string.models), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = {
            Box {
                IconButton(onClick = { menu = true }) { Icon(Icons.Outlined.Visibility, stringResource(R.string.show_or_hide_all)) }
                DropdownMenu(menu, { menu = false }) {
                    DropdownMenuItem(text = { Text(stringResource(R.string.show_all)) }, onClick = {
                        menu = false
                        hide(emptySet())
                    })
                    DropdownMenuItem(text = { Text(stringResource(R.string.hide_all)) }, onClick = {
                        menu = false
                        hide(saved.modelsList.map { it.value }.toSet())
                    })
                }
            }
        },
    ) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize().imePadding(), verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap)) {
            filtered(query, { query = it }, R.string.search_models, listed.isEmpty(), Icons.Outlined.SearchOff, R.string.models)
            itemsIndexed(listed, key = { _, m -> m.value }) { i, m ->
                SwitchRow(
                    m.name.ifEmpty { m.value }, m.value !in hidden, ListItemDefaults.segmentedShapes(i, listed.size), Modifier.padding(horizontal = 16.dp),
                    detail = m.description,
                ) { on -> hide(if (on) hidden - m.value else hidden + m.value) }
            }
            item { Footer(stringResource(R.string.hidden_models_detail)) }
            item { Spacer(Modifier.height(24.dp)) }
        }
    }
}

/**
 * Adding a provider: which agent, from the well-known ones or the ACP registry, as the host lists them with the ids
 * they would take; Something Else for one whose command is typed by hand (AddProviderView).
 */
@Composable
private fun AddProviderPage(inaba: Inaba, registry: List<Host.AcpAgent>, onBack: () -> Unit, onPick: (Host.ProviderConfig) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    val featured = registry.filter { it.featured }
    val listed = agentsMatching(registry.filter { !it.featured }, query)
    Screen(stringResource(R.string.add_provider), onBack = onBack) { padding ->
        LazyColumn(Modifier.padding(padding).fillMaxSize().imePadding()) {
            filtered(query, { query = it }, R.string.search_registry, false, Icons.Outlined.SearchOff, R.string.acp_registry)
            // An older host lists no featured agents, only the registry.
            if (query.isEmpty() && featured.isNotEmpty()) {
                item { Header(stringResource(R.string.featured)) }
                items(featured, key = { "featured:" + it.id }) { a ->
                    ListItem(onClick = { onPick(providerFrom(a)) }, leadingContent = { AgentIcon(inaba, a.icon) }) { Text(a.name) }
                }
            }
            item { Header(stringResource(R.string.acp_registry)) }
            items(listed, key = { "registry:" + it.id }) { a ->
                ListItem(
                    onClick = { onPick(providerFrom(a)) },
                    leadingContent = { AgentIcon(inaba, a.icon) },
                    supportingContent = a.description.takeIf { it.isNotEmpty() }?.let { { Text(it, maxLines = 2, overflow = TextOverflow.Ellipsis) } },
                ) { Text(a.name) }
            }
            item {
                ListItem(onClick = { onPick(Host.ProviderConfig.newBuilder().setEnabled(true).build()) }, leadingContent = { Icon(Icons.Outlined.Memory, null, Modifier.size(26.dp)) }) {
                    Text(stringResource(R.string.something_else))
                }
            }
            if (registry.none { !it.featured }) item { Footer(stringResource(R.string.registry_unreachable)) }
            item { Spacer(Modifier.height(24.dp)) }
        }
    }
}

/** What to call the new provider and how it runs, then adding it (NewProviderForm). add says whether the host took it. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun NewProviderPage(picked: Host.ProviderConfig, onBack: () -> Unit, add: suspend (Host.ProviderConfig) -> Boolean) {
    val scope = rememberCoroutineScope()
    var id by retain(picked) { mutableStateOf(picked.id) }
    var name by retain(picked) { mutableStateOf(picked.displayName) }
    var command by retain(picked) { mutableStateOf(picked.commandList.joinToString(" ")) }
    var terminal by retain(picked) { mutableStateOf(picked.terminalList.joinToString(" ")) }
    var resume by retain(picked) { mutableStateOf(picked.terminalResumeList.joinToString(" ")) }
    var env by retain(picked) { mutableStateOf(pairLines(picked.envMap, "=")) }
    var busy by remember { mutableStateOf(false) }
    Screen(
        name.ifEmpty { stringResource(R.string.new_provider) }, onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = {
            BarAction(R.string.add, busy, validProviderID(id) && words(command).isNotEmpty()) {
                scope.launch {
                    busy = true
                    try {
                        add(editedProvider(picked.toBuilder().setId(id).build(), "", name, true, true, command, terminal, resume, pairs(env, "=").toList()))
                    } finally {
                        busy = false
                    }
                }
            }
        },
    ) { padding ->
        SettingsList(padding) {
            item { Header(stringResource(R.string.identity)) }
            item {
                Group(listOf<SheetRow>(
                    { shapes -> CodeField(R.string.id, id, "", shapes) { id = it } },
                    { shapes ->
                        SegmentedListItem(shapes = shapes) {
                            OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.display_name)) })
                        }
                    },
                ))
            }
            item { Footer(stringResource(R.string.provider_id_detail)) }
            item { Header(stringResource(R.string.runtime)) }
            item { Group(buildList<SheetRow> { commands(command, terminal, resume, { command = it }, { terminal = it }, { resume = it }) }) }
            item { Footer(stringResource(R.string.new_provider_runtime_detail)) }
            item { Header(stringResource(R.string.environment)) }
            item { CodeField(R.string.environment, env, "KEY=value", ListItemDefaults.segmentedShapes(0, 1), minLines = 2) { env = it } }
        }
    }
}
