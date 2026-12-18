package me.alex4386.inaba.yoke.ui

import androidx.activity.compose.LocalActivity
import me.alex4386.inaba.yoke.YokeApp
import android.icu.text.MeasureFormat
import android.icu.util.Measure
import android.icu.util.MeasureUnit
import android.text.format.DateUtils
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.outlined.BarChart
import androidx.compose.material.icons.outlined.CleaningServices
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.People
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Memory
import androidx.compose.material.icons.outlined.RestartAlt
import androidx.compose.material.icons.outlined.SystemUpdateAlt
import androidx.compose.material.icons.outlined.Update
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalIconToggleButton
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.viewModelScope
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import java.util.Locale
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.UptimeUnit
import me.alex4386.inaba.yoke.thread.archiveChoices
import me.alex4386.inaba.yoke.thread.bytes
import me.alex4386.inaba.yoke.thread.platformName
import me.alex4386.inaba.yoke.thread.share
import me.alex4386.inaba.yoke.thread.uptimeParts
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.input.KeyboardCapitalization
import me.alex4386.inaba.yoke.thread.may

// One host's settings, and the machine itself: Inaba Yoke's HostSettings/HostSettingsView.swift and HostAboutView.swift
// (with its HostUpdateSection, and MeterRow of HostSettingsSupport.swift). A sheet with a stack of its own there; a
// screen here, About and Software Update taking its place as a project's settings pages do, the rest on routes of their own.

/** How often an online host's system is read again while About is up, as yoke's on iOS does. */
private const val SYSTEM_EVERY = 3_000L

private fun LazyListScope.group(rows: List<SheetRow>) = item { Group(rows) }

private fun LazyListScope.gap() = item { Spacer(Modifier.height(16.dp)) }

/** Settings' list of grouped rows, under the bar. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun SettingsList(padding: PaddingValues, content: LazyListScope.() -> Unit) {
    LazyColumn(
        Modifier.padding(padding).fillMaxSize().imePadding(),
        contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        content = content,
    )
}

/**
 * One host's settings: about, usage, sharing, agents, modules, automations, housekeeping, archiving quiet threads, and removing it
 * (HostSettingsView). openAt is the page to open on: "update" from the update alert.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostSettingsScreen(inaba: Inaba, vm: HostWorkspace, openAt: String?, to: HostRoutes) {
    val background = MaterialTheme.colorScheme.surfaceContainer
    val scope = rememberCoroutineScope()
    val lifecycle = LocalLifecycleOwner.current
    var error by remember { mutableStateOf<String?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    // Read again every few seconds, as the hosts are: one coming online opens its settings.
    LaunchedEffect(vm, tries) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                error = vm.refreshHost()
                delay(HOSTS_EVERY)
            }
        }
    }
    val host = vm.host
    if (host == null) {
        Screen(stringResource(R.string.host_settings), onBack = to::back, background = background) { padding ->
            Box(Modifier.padding(padding).fillMaxSize()) { Unread(error) { tries++ } }
        }
        return
    }
    var page by rememberSaveable { mutableStateOf(openAt) }
    BackHandler(enabled = page != null) { page = null }
    // The host's archive policy; null until read, or when it could not be.
    var archiveDays by remember { mutableStateOf<Int?>(null) }
    LaunchedEffect(host.online) {
        // An older host without the policy, or one that does not answer, simply has no row for it.
        if (host.online) archiveDays = runCatching { inaba.housekeeping(host.id).getArchivePolicy(Host.GetArchivePolicyRequest.getDefaultInstance()).getOrThrow().afterDays }.getOrNull()
    }
    // The folder Clone Repository clones into, as saved and as typed; null until read, or when it could not be.
    var cloneFolder by remember { mutableStateOf<String?>(null) }
    var cloneTyped by remember { mutableStateOf("") }
    val mayChange = host.may(Server.Permission.PERMISSION_HOST_SETTINGS)
    LaunchedEffect(host.online, mayChange) {
        // An older host that cannot clone has no row for it.
        if (!host.online || !mayChange) return@LaunchedEffect
        runCatching { inaba.projects(host.id).getCloneTarget(Host.GetCloneTargetRequest.getDefaultInstance()).getOrThrow().folder }.getOrNull()?.let {
            cloneFolder = it
            cloneTyped = it
        }
    }
    var removing by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val saveCloneFolder = {
        if (cloneTyped != cloneFolder) {
            scope.launch {
                try {
                    val req = Host.SetCloneFolderRequest.newBuilder().setFolder(cloneTyped.trim()).build()
                    val saved = inaba.projects(host.id).setCloneFolder(req).getOrThrow().folder
                    cloneFolder = saved
                    cloneTyped = saved
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                }
            }
        }
    }
    when (page) {
        "about" -> HostAboutPage(inaba, vm, host) { page = null }
        "update" -> Screen(stringResource(R.string.software_update), onBack = { page = null }, background = background) { padding ->
            // About's own update rows, on a page of their own: they sit at About's foot.
            // Live from the host, as About reads it; the server's copy until it answers.
            val live by produceState<String?>(null, host.id, host.online) {
                if (host.online) value = runCatching { inaba.system(host.id).getSystemInfo(Host.GetSystemInfoRequest.getDefaultInstance()).getOrThrow().updateChannel }.getOrNull()
            }
            val update = rememberHostUpdate(inaba, vm, live?.takeIf { it.isNotEmpty() } ?: host.system.updateChannel)
            SettingsList(padding) { hostUpdate(update, host.name) }
            HostUpdateDialogs(update, host.name)
        }
        else -> Screen(stringResource(R.string.host_settings), onBack = to::back, background = background) { padding ->
            SettingsList(padding) {
                item { HostHeader(host) }
                gap()
                group(buildList<SheetRow> {
                    add { shapes -> ActionRow(stringResource(R.string.about), Icons.Outlined.Info, shapes, more = true) { page = "about" } }
                    add { shapes -> ActionRow(stringResource(R.string.usage), Icons.Outlined.BarChart, shapes, more = true, enabled = host.online) { to.hostSetting("usage") } }
                    // Its owner or a manager: who looks after its members and invites (Host.canShare).
                    if (host.role == "owner" || host.role == "manager") {
                        add { shapes -> ActionRow(stringResource(R.string.sharing), Icons.Outlined.People, shapes, more = true) { to.hostSetting("sharing") } }
                    }
                })
                gap()
                group(buildList<SheetRow> {
                    add { shapes -> ActionRow(stringResource(R.string.providers), Icons.Outlined.Memory, shapes, more = true, enabled = host.online) { to.hostSetting("providers") } }
                    add { shapes -> ActionRow(stringResource(R.string.modules), Icons.Outlined.Extension, shapes, more = true, enabled = host.online) { to.hostSetting("modules") } }
                    add { shapes -> ActionRow(stringResource(R.string.automations), Icons.Outlined.Update, shapes, more = true, enabled = host.online) { to.hostSetting("automations") } }
                    // Its owner, managers and members, as the server grants it, not only the server's administrators.
                    if (host.may(Server.Permission.PERMISSION_HOUSEKEEPING)) {
                        add { shapes -> ActionRow(stringResource(R.string.housekeeping), Icons.Outlined.CleaningServices, shapes, more = true, enabled = host.online) { to.hostSetting("housekeeping") } }
                    }
                })
                if (!host.online) item { Footer(stringResource(R.string.host_offline_settings, host.name)) }
                val days = archiveDays
                if (host.online && days != null) {
                    gap()
                    item {
                        val picks = archiveChoices(days).map { d -> Pick(d.toString(), if (d == 0) stringResource(R.string.never) else pluralStringResource(R.plurals.after_days, d, d)) }
                        PickerRow(stringResource(R.string.archive_quiet_threads), days.toString(), picks, ListItemDefaults.segmentedShapes(0, 1)) { picked ->
                            scope.launch {
                                try {
                                    val policy = Host.ArchivePolicy.newBuilder().setAfterDays(picked.toInt()).build()
                                    archiveDays = inaba.housekeeping(host.id).setArchivePolicy(policy).getOrThrow().afterDays
                                } catch (e: CancellationException) {
                                    throw e
                                } catch (e: Exception) {
                                    problem = Problem.describe(e)
                                }
                            }
                        }
                    }
                    item { Footer(stringResource(R.string.archive_quiet_detail)) }
                }
                if (host.online) {
                    gap()
                    item { AutoResumeRow(inaba, host.id, enabled = mayChange) }
                    gap()
                    item { AutoContinueRow(inaba, host.id, enabled = mayChange) }
                }
                val saved = cloneFolder
                if (host.online && saved != null) {
                    gap()
                    item {
                        val mono = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr)
                        OutlinedTextField(
                            cloneTyped, { cloneTyped = it }, Modifier.fillMaxWidth(), singleLine = true, textStyle = mono,
                            label = { Text(stringResource(R.string.clone_folder)) }, placeholder = { Text("~", style = mono) },
                            trailingIcon = if (cloneTyped != saved) ({ TextButton(onClick = { saveCloneFolder() }) { Text(stringResource(R.string.save)) } }) else null,
                            keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, imeAction = ImeAction.Done),
                            keyboardActions = KeyboardActions(onDone = { saveCloneFolder() }),
                        )
                    }
                    item { Footer(stringResource(R.string.clone_folder_detail)) }
                }
                if (host.removable) {
                    gap()
                    item { ActionRow(stringResource(R.string.remove_host), Icons.Outlined.Delete, ListItemDefaults.segmentedShapes(0, 1), danger = true) { removing = true } }
                }
            }
        }
    }
    if (removing) {
        ConfirmDialog(
            stringResource(R.string.remove_host_confirm, host.name),
            stringResource(if (host.shared) R.string.remove_host_shared else R.string.remove_host_personal),
            stringResource(R.string.remove_host), { removing = false },
        ) {
            scope.launch {
                try {
                    inaba.hosts.deleteHost(Server.DeleteHostRequest.newBuilder().setId(host.id).build()).getOrThrow()
                    // Nothing of it is left to show: the hosts, without it.
                    to.hosts()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                }
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** The host these settings are of: its icon, name, whether it is online and whose it is, and what it runs on. */
@Composable
private fun HostHeader(host: Server.Host) {
    val platform = platformName(host.os, host.arch)
    Row(
        Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 8.dp).semantics(mergeDescendants = true) {},
        horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        HostIcon(host, 52.dp)
        Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
            Text(host.name, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
            val state = stringResource(if (host.online) R.string.online else R.string.offline) + " · " + stringResource(if (host.shared) R.string.shared else R.string.personal)
            Text(state, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            if (platform.isNotEmpty()) Text(platform, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

// About

/** A host's name and look, what its machine is and how busy, how it connects, and restarting or updating it (HostAboutView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun HostAboutPage(inaba: Inaba, vm: HostWorkspace, host: Server.Host, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val lifecycle = LocalLifecycleOwner.current
    var name by rememberSaveable { mutableStateOf(host.name) }
    var info by remember { mutableStateOf<Host.SystemInfo?>(null) }
    var noInfo by remember { mutableStateOf(false) }
    // Calls reach the host straight, not through the server (Inaba.isDirect), as last looked.
    var direct by remember { mutableStateOf(false) }
    var saving by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(host.id, host.online) {
        if (!host.online) return@LaunchedEffect
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                try {
                    info = inaba.system(host.id).getSystemInfo(Host.GetSystemInfoRequest.getDefaultInstance()).getOrThrow()
                    noInfo = false
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    noInfo = info == null
                }
                direct = inaba.isDirect(host.id)
                delay(SYSTEM_EVERY)
            }
        }
    }
    val change = { edit: Server.UpdateHostRequest.Builder.() -> Unit ->
        saving = true
        scope.launch {
            try {
                val updated = inaba.hosts.updateHost(Server.UpdateHostRequest.newBuilder().setId(host.id).apply(edit).build()).getOrThrow()
                vm.hostChanged(updated)
                name = updated.name
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
            } finally {
                saving = false
            }
        }
        Unit
    }
    val typed = name.trim()
    val renamed = host.removable && typed.isNotEmpty() && typed != host.name
    val rename = { if (renamed && !saving) change { setName(typed) } }
    val tooLarge = stringResource(R.string.picture_too_large)
    val photo = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) {
            scope.launch {
                val url = withContext(Dispatchers.IO) { pictureDataURL(context, uri) } ?: return@launch
                if (url.length > MAX_ICON) problem = tooLarge else change { setImage(url) }
            }
        }
    }
    val update = rememberHostUpdate(inaba, vm, info?.updateChannel?.takeIf { it.isNotEmpty() } ?: host.system.updateChannel)
    Screen(stringResource(R.string.about), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        SettingsList(padding) {
            if (host.online) liveSystem(info, noInfo) else lastKnownSystem(host)
            item { Header(stringResource(R.string.name)) }
            item {
                OutlinedTextField(
                    name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, enabled = host.removable,
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done), keyboardActions = KeyboardActions(onDone = { rename() }),
                )
            }
            if (renamed) item { Button(onClick = rename, enabled = !saving, modifier = Modifier.padding(top = 8.dp)) { Text(stringResource(R.string.save_name)) } }
            item { Footer(stringResource(R.string.host_name_detail)) }
            item { Header(stringResource(R.string.icon)) }
            group(buildList<SheetRow> {
                add { shapes ->
                    SegmentedListItem(shapes = shapes) {
                        Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            val chosen = { icon: String -> host.image.isEmpty() && host.icon == icon }
                            val pick = { icon: String -> change { setIcon(icon).setImage("") } }
                            IconChoice(systemSymbol(host.os), stringResource(R.string.icon_its_system), chosen(""), !saving) { pick("") }
                            for ((icon, symbol, label) in HOST_ICONS) IconChoice(symbol, stringResource(label), chosen(icon), !saving) { pick(icon) }
                        }
                    }
                }
                add { shapes ->
                    ActionRow(stringResource(if (host.image.isEmpty()) R.string.use_picture else R.string.change_picture), Icons.Outlined.Image, shapes, enabled = !saving) {
                        photo.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                    }
                }
                if (host.image.isNotEmpty()) {
                    add { shapes -> ActionRow(stringResource(R.string.remove_picture), Icons.Outlined.Delete, shapes, danger = true, enabled = !saving) { change { setImage("") } } }
                }
            })
            item { Footer(stringResource(R.string.host_icon_detail)) }
            // Only a personal host has an owner; the server lets its owner and administrators change this (removable).
            if (!host.shared) {
                gap()
                item {
                    SwitchRow(stringResource(R.string.owner_takes_over), host.ownerTakesSeats, ListItemDefaults.segmentedShapes(0, 1), enabled = host.removable && !saving) { on ->
                        change { setOwnerTakesSeats(on) }
                    }
                }
                item { Footer(stringResource(R.string.owner_takes_over_detail)) }
            }
            gap()
            group(listOf<SheetRow>(
                { shapes ->
                    val state = if (!host.online) R.string.offline else if (direct) R.string.straight_to_host else R.string.through_server
                    ValueRow(stringResource(R.string.connection), shapes) { Plain(stringResource(state)) }
                },
                { shapes -> ValueRow(stringResource(R.string.version), shapes) { Plain(info?.inabaVersion ?: host.system.inabaVersion.ifEmpty { "—" }) } },
                { shapes ->
                    SegmentedListItem(
                        shapes = shapes,
                        supportingContent = { SelectionContainer { Text(host.id, style = MaterialTheme.typography.bodyMedium.copy(fontFamily = FontFamily.Monospace)) } },
                    ) { Text(stringResource(R.string.id)) }
                },
            ))
            if (host.removable && host.online) hostUpdate(update, host.name)
        }
    }
    HostUpdateDialogs(update, host.name)
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** One of the icons a host can be given, the one it has marked. */
@Composable
private fun IconChoice(symbol: ImageVector, label: String, chosen: Boolean, enabled: Boolean, onPick: () -> Unit) {
    FilledTonalIconToggleButton(checked = chosen, onCheckedChange = { onPick() }, enabled = enabled) { Icon(symbol, label) }
}

internal fun percent(share: Double?): String = share?.let { String.format(Locale.getDefault(), "%.0f%%", it * 100) } ?: "—"

/** How long it has been up, in the phone's language: "3 days, 4 hr" as the system abbreviates it (Amount.uptime). */
internal fun uptime(seconds: Long): String {
    val measures = uptimeParts(seconds).map { (n, unit) ->
        Measure(n, when (unit) {
            UptimeUnit.DAYS -> MeasureUnit.DAY
            UptimeUnit.HOURS -> MeasureUnit.HOUR
            UptimeUnit.MINUTES -> MeasureUnit.MINUTE
        })
    }
    return MeasureFormat.getInstance(Locale.getDefault(), MeasureFormat.FormatWidth.SHORT).formatMeasures(*measures.toTypedArray())
}

private fun joined(vararg parts: String) = parts.filter { it.isNotEmpty() }.joinToString(" · ")

/** What an online host's machine is doing now: CPU, memory and disk as meters, its load, uptime and threads at work. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
private fun LazyListScope.liveSystem(info: Host.SystemInfo?, noInfo: Boolean) {
    item { Header(stringResource(R.string.system)) }
    if (info == null) {
        item {
            SegmentedListItem(shapes = ListItemDefaults.segmentedShapes(0, 1)) {
                if (noInfo) {
                    Text(stringResource(R.string.no_system_info), color = MaterialTheme.colorScheme.onSurfaceVariant)
                } else {
                    Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { LoadingIndicator() }
                }
            }
        }
        return
    }
    group(listOf<SheetRow>(
        { shapes ->
            val cores = pluralStringResource(R.plurals.cores, info.cpuCores, info.cpuCores)
            MeterRow(stringResource(R.string.cpu), percent(info.cpuPercent / 100), joined(cores, info.cpuModel), info.cpuPercent / 100, shapes)
        },
        { shapes ->
            val full = share(info.memoryUsed, info.memoryTotal)
            MeterRow(stringResource(R.string.memory), percent(full), "${bytes(info.memoryUsed)} / ${bytes(info.memoryTotal)}", full, shapes)
        },
        { shapes ->
            val full = share(info.diskUsed, info.diskTotal)
            MeterRow(stringResource(R.string.disk), percent(full), "${bytes(info.diskUsed)} / ${bytes(info.diskTotal)}", full, shapes)
        },
        { shapes ->
            val over = stringResource(R.string.load_over)
            SegmentedListItem(
                shapes = shapes, modifier = Modifier.semantics { stateDescription = over },
                trailingContent = { Plain(listOf(info.load1, info.load5, info.load15).joinToString(" · ") { String.format(Locale.getDefault(), "%.2f", it) }) },
            ) { Text(stringResource(R.string.load)) }
        },
        { shapes -> ValueRow(stringResource(R.string.uptime), shapes) { Plain(uptime(info.uptimeSeconds)) } },
        { shapes -> ValueRow(stringResource(R.string.threads_working), shapes) { Plain("${info.threadsRunning} / ${info.threads}") } },
    ))
    joined(info.hostname, info.platform, info.kernel).let { if (it.isNotEmpty()) item { Footer(it) } }
}

/** A figure with a meter of how full it is, and what it is of (MeterRow). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun MeterRow(title: String, value: String, detail: String, share: Double?, shapes: ListItemShapes) {
    SegmentedListItem(
        shapes = shapes,
        // One thing to hear: the figure says what the meter draws.
        modifier = Modifier.semantics(mergeDescendants = true) {},
        supportingContent = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                if (share != null) LinearProgressIndicator(progress = { share.coerceIn(0.0, 1.0).toFloat() }, modifier = Modifier.fillMaxWidth().padding(top = 6.dp))
                if (detail.isNotEmpty()) Text(detail)
            }
        },
        trailingContent = { Plain(value) },
    ) { Text(title) }
}

/** What an offline host said of itself when it last connected, and when that was. */
private fun LazyListScope.lastKnownSystem(host: Server.Host) {
    item { Header(stringResource(R.string.last_known_system)) }
    group(buildList<SheetRow> {
        add { shapes ->
            ValueRow(stringResource(R.string.last_seen), shapes) {
                val seen = if (host.hasLastSeen()) {
                    DateUtils.getRelativeTimeSpanString(host.lastSeen.seconds * 1000, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString()
                } else {
                    stringResource(R.string.never_connected)
                }
                Plain(seen)
            }
        }
        if (host.hasSystem()) {
            val s = host.system
            add { shapes -> ValueRow(stringResource(R.string.cpu), shapes) { Plain(pluralStringResource(R.plurals.cores, s.cpuCores, s.cpuCores)) } }
            if (s.cpuModel.isNotEmpty()) add { shapes -> ValueRow(stringResource(R.string.model), shapes) { Plain(s.cpuModel) } }
            add { shapes -> ValueRow(stringResource(R.string.memory), shapes) { Plain(bytes(s.memoryTotal)) } }
            add { shapes -> ValueRow(stringResource(R.string.disk), shapes) { Plain(stringResource(R.string.disk_used_then, bytes(s.diskTotal), bytes(s.diskUsed))) } }
        }
    })
    if (host.hasSystem()) joined(host.system.hostname, host.system.platform, host.system.kernel).let { if (it.isNotEmpty()) item { Footer(it) } }
}

// Software Update

/** What Software Update asks before it acts. */
private enum class UpdateAsk { GH, UPGRADE, RESTART }

/**
 * Updating the host's inaba from a channel, checked first, how often the host checks by itself, and restarting it
 * (HostUpdateSection). What it starts runs on in the app's scope, and it is kept with it (updates): an update is not
 * dropped, nor how it went left unsaid, by turning the phone or leaving the page.
 */
private class HostUpdate(val inaba: Inaba, private val hostId: String, private val scope: CoroutineScope) {
    /** The channel to check and update from: the one the running build came from, when it is one of these. */
    var channel by mutableStateOf("release")
        private set

    /** What the last check of the channel found; null before one. */
    var checked by mutableStateOf<Host.CheckUpgradeResponse?>(null)
        private set
    var busy by mutableStateOf(false)
        private set
    var asking by mutableStateOf<UpdateAsk?>(null)

    /** What an update did, and that a restart began: each said once. */
    var upgraded by mutableStateOf<Host.UpgradeHostResponse?>(null)
    var restarting by mutableStateOf(false)
    var problem by mutableStateOf<String?>(null)

    /** How often the host checks by itself, in hours; null until it says, and left so by a host too old to. */
    var checkEvery by mutableStateOf<Int?>(null)
        private set

    private val system get() = inaba.system(hostId)
    private val request get() = Host.UpgradeHostRequest.newBuilder().setChannel(channel).setUseGh(channel == "nightly").build()

    fun pick(c: String) {
        if (c == channel) return
        channel = c
        checked = null
    }

    /** Back on the channel the host runs, each time the page opens, unless a call it started is still running. */
    fun seed(current: String) {
        if (!busy && current in CHANNELS.map { it.first }) pick(current)
    }

    /** A check's result is the page's alone: forgotten when the page is left, unless an update is under way. */
    fun leave() {
        if (!busy) checked = null
    }

    suspend fun load() {
        checkEvery = runCatching { system.getUpdateCheck(Host.GetUpdateCheckRequest.getDefaultInstance()).getOrThrow().everyHours }.getOrNull()
    }

    fun setCheckEvery(hours: Int) = act { checkEvery = system.setUpdateCheck(Host.UpdateCheck.newBuilder().setEveryHours(hours).build()).getOrThrow().everyHours }

    fun check() = act {
        busy = true
        try {
            checked = system.checkUpgrade(request).getOrThrow()
        } catch (e: ConnectException) {
            if (e.code != Code.UNIMPLEMENTED) throw e
            // A host older than the check can still be updated, without knowing to what first.
            checked = Host.CheckUpgradeResponse.newBuilder().setAvailable(true).build()
        } finally {
            busy = false
        }
    }

    fun upgrade() = act {
        busy = true
        try {
            upgraded = system.upgradeHost(request).getOrThrow()
        } finally {
            busy = false
            checked = null
        }
    }

    fun restart() = act {
        system.restartHost(Host.RestartHostRequest.getDefaultInstance()).getOrThrow()
        restarting = true
    }

    private fun act(body: suspend () -> Unit) {
        scope.launch {
            try {
                body()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
            }
        }
    }

    companion object {
        val CHANNELS = listOf("release" to R.string.channel_release, "pre-release" to R.string.channel_pre_release, "nightly" to R.string.channel_nightly)

        /** The hours the host's automatic check may be set to (the host's updateEvery); 0 never. */
        val CHECK_EVERY = listOf(0 to R.string.never, 1 to R.string.every_hour, 6 to R.string.every_6_hours, 24 to R.string.every_day, 168 to R.string.every_week)
    }
}

/** Each host's Software Update, by its id, for as long as the app runs. Read and written on the main thread alone. */
private val updates = HashMap<String, HostUpdate>()

@Composable
private fun rememberHostUpdate(inaba: Inaba, vm: HostWorkspace, current: String): HostUpdate {
    val app = LocalContext.current.applicationContext as YokeApp
    val activity = LocalActivity.current
    // Under another sign-in the host is another's: begun again.
    val update = remember(inaba, vm.hostId) {
        updates[vm.hostId]?.takeIf { it.inaba === inaba } ?: HostUpdate(inaba, vm.hostId, app.scope).also { updates[vm.hostId] = it }
    }
    LaunchedEffect(update) { update.load() }
    // The channel the host runs, as it says now: when the page opens, and when the host's own copy is read.
    LaunchedEffect(update, current) { update.seed(current) }
    DisposableEffect(update) {
        onDispose { if (activity?.isChangingConfigurations != true) update.leave() }
    }
    return update
}

/** Software Update's rows: the channel, checking it and what it found, how often the host checks by itself, and Restart Host. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
private fun LazyListScope.hostUpdate(u: HostUpdate, name: String) {
    item { Header(stringResource(R.string.software_update)) }
    group(buildList<SheetRow> {
        add { shapes -> PickerRow(stringResource(R.string.channel), u.channel, HostUpdate.CHANNELS.map { (c, label) -> Pick(c, stringResource(label)) }, shapes, onPick = u::pick) }
        val checked = u.checked
        val busy: (@Composable () -> Unit)? = if (u.busy) { { CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp) } } else null
        when {
            checked == null -> add { shapes ->
                SegmentedListItem(onClick = { if (u.channel == "nightly") u.asking = UpdateAsk.GH else u.check() }, shapes = shapes, enabled = !u.busy, trailingContent = busy) {
                    Text(stringResource(R.string.check_for_update), color = MaterialTheme.colorScheme.primary)
                }
            }
            checked.available -> {
                add { shapes ->
                    if (checked.latest.isNotEmpty()) {
                        ValueRow(stringResource(R.string.available), shapes) { Plain(checked.latest) }
                    } else {
                        SegmentedListItem(shapes = shapes) { Text(stringResource(R.string.cannot_check_first), color = MaterialTheme.colorScheme.onSurfaceVariant) }
                    }
                }
                add { shapes ->
                    SegmentedListItem(
                        onClick = { u.asking = UpdateAsk.UPGRADE }, shapes = shapes, enabled = !u.busy,
                        leadingContent = { Icon(Icons.Outlined.SystemUpdateAlt, null) }, trailingContent = busy,
                    ) { Text(stringResource(R.string.update_now), color = MaterialTheme.colorScheme.primary) }
                }
            }
            else -> add { shapes ->
                SegmentedListItem(shapes = shapes, leadingContent = { Icon(Icons.Filled.CheckCircle, null) }) {
                    Text(stringResource(R.string.runs_newest, name), color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    })
    item { Footer(stringResource(R.string.software_update_detail)) }
    val every = u.checkEvery
    if (every != null) {
        gap()
        item {
            val picks = HostUpdate.CHECK_EVERY.map { (hours, label) -> Pick(hours.toString(), stringResource(label)) }
            PickerRow(stringResource(R.string.check_automatically), every.toString(), picks, ListItemDefaults.segmentedShapes(0, 1)) { u.setCheckEvery(it.toInt()) }
        }
        item { Footer(stringResource(R.string.check_automatically_detail)) }
    }
    gap()
    item { ActionRow(stringResource(R.string.restart_host), Icons.Outlined.RestartAlt, ListItemDefaults.segmentedShapes(0, 1), danger = true) { u.asking = UpdateAsk.RESTART } }
    item { Footer(stringResource(R.string.restart_host_detail)) }
}

/** What Software Update asks before fetching nightlies with gh, updating and restarting, and what came of each. */
@Composable
private fun HostUpdateDialogs(u: HostUpdate, name: String) {
    val dismiss = { u.asking = null }
    when (u.asking) {
        UpdateAsk.GH -> AlertDialog(
            onDismissRequest = dismiss,
            title = { Text(stringResource(R.string.nightly_gh)) },
            text = { Text(stringResource(R.string.nightly_gh_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    dismiss()
                    u.check()
                }) { Text(stringResource(R.string.use_gh)) }
            },
            dismissButton = { TextButton(onClick = dismiss) { Text(stringResource(R.string.cancel)) } },
        )
        UpdateAsk.UPGRADE -> ConfirmDialog(
            stringResource(R.string.update_confirm, name), stringResource(R.string.update_confirm_detail), stringResource(R.string.update), dismiss, u::upgrade,
        )
        UpdateAsk.RESTART -> ConfirmDialog(
            stringResource(R.string.restart_host_confirm, name), stringResource(R.string.restart_host_confirm_detail), stringResource(R.string.restart), dismiss, u::restart,
        )
        null -> {}
    }
    val notice = u.upgraded?.let { if (it.updated) stringResource(R.string.updated_restarting, name, it.to) else stringResource(R.string.runs_newest, name) }
        ?: if (u.restarting) stringResource(R.string.host_restarting, name) else null
    if (notice != null) {
        val seen = {
            u.upgraded = null
            u.restarting = false
        }
        AlertDialog(onDismissRequest = seen, text = { Text(notice) }, confirmButton = { TextButton(onClick = seen) { Text(stringResource(R.string.ok)) } })
    }
    u.problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { u.problem = null } }
}
