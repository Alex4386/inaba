package me.alex4386.inaba.yoke.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Extension
import androidx.compose.material.icons.outlined.FormatQuote
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import com.google.protobuf.MessageLite
import inaba.v1.Browser
import inaba.v1.Desktop
import inaba.v1.Devices
import inaba.v1.Files
import inaba.v1.Host
import inaba.v1.InstructionsOuterClass.GetInstructionsRequest
import inaba.v1.InstructionsOuterClass.Instruction
import inaba.v1.InstructionsOuterClass.Instructions
import inaba.v1.InstructionsOuterClass.SaveHostInstructionsRequest
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.nonEmptyLines
import me.alex4386.inaba.yoke.thread.showFlags

// A host's optional parts, the settings of those that have their own, and its instructions: Inaba Yoke's
// HostSettings/ModulesView.swift and InstructionsView.swift. A module's own page takes the screen's place, as a
// project's settings pages do; MCP servers (HostMcpScreen.kt) and instructions are on routes of their own.

private fun LazyListScope.gap() = item { Spacer(Modifier.height(16.dp)) }

/** Keeps a message across the activity being made again (turned, the theme changed), as its bytes. */
internal fun <T : MessageLite> protoSaver(parse: (ByteArray) -> T) = Saver<T?, ByteArray>({ it?.toByteArray() }, { parse(it) })

/** The modules whose Settings row leads to a page here, and those that lead to a route of their own. */
private val MODULE_PAGES = setOf("files", "browser", "desktop", "devices", "agent-tools")
private val MODULE_ROUTES = setOf("mcp", "instructions")

/** A host's optional parts, turned on and off while it runs, and the settings of those that have their own (ModulesView). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostModulesScreen(inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val api = remember(inaba, vm.hostId) { inaba.modules(vm.hostId) }
    val scope = rememberCoroutineScope()
    val background = MaterialTheme.colorScheme.surfaceContainer
    var modules by remember { mutableStateOf<List<Host.Module>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    // The name of the module being switched.
    var busy by remember { mutableStateOf("") }
    var refreshing by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    var page by rememberSaveable { mutableStateOf<String?>(null) }
    suspend fun load() {
        attempt({ error = it }) {
            modules = api.listModules(Host.ListModulesRequest.getDefaultInstance()).getOrThrow().modulesList
            error = null
        }
    }
    LaunchedEffect(api) { load() }
    BackHandler(enabled = page != null) { page = null }
    val leave = { page = null }
    when (page) {
        "browser" -> BrowserSettingsPage(inaba, vm.hostId, leave)
        "desktop" -> DesktopSettingsPage(inaba, vm.hostId, vm.host?.os, leave)
        "devices" -> DevicesSettingsPage(inaba, vm.hostId, leave)
        "files" -> FilesSettingsPage(inaba, vm.hostId, leave)
        "agent-tools" -> ReachPage(inaba, vm.hostId, "", leave)
        else -> Screen(stringResource(R.string.modules), onBack = to::back, background = background) { padding ->
            val list = modules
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
                        item { Unavailable(Icons.Outlined.Extension, stringResource(R.string.no_modules), stringResource(R.string.no_modules_detail)) }
                    } else {
                        // Said once, above the first: it scrolls with the list, as Settings' explanations do.
                        item { Footer(stringResource(R.string.modules_detail)) }
                    }
                    for (m in list) {
                        item(key = m.name) {
                            val switching = busy == m.name
                            Group(buildList<SheetRow> {
                                add { shapes ->
                                    SegmentedListItem(
                                        checked = m.enabled,
                                        onCheckedChange = { on ->
                                            busy = m.name
                                            scope.launch {
                                                attempt({ problem = it }) {
                                                    val next = api.setModule(Host.SetModuleRequest.newBuilder().setName(m.name).setEnabled(on).build()).getOrThrow()
                                                    modules = modules?.map { if (it.name == next.name) next else it }
                                                }
                                                busy = ""
                                            }
                                        },
                                        shapes = shapes,
                                        enabled = !switching,
                                        trailingContent = {
                                            if (switching) CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp) else Switch(m.enabled, null)
                                        },
                                    ) { Text(m.title.ifEmpty { m.name }) }
                                }
                                // Its settings are there only while it runs.
                                if (m.enabled && m.error.isEmpty() && (m.name in MODULE_PAGES || m.name in MODULE_ROUTES)) {
                                    add { shapes ->
                                        ActionRow(stringResource(R.string.settings), Icons.Outlined.Settings, shapes, more = true) {
                                            if (m.name in MODULE_ROUTES) to.hostSetting(m.name) else page = m.name
                                        }
                                    }
                                }
                            })
                        }
                        if (m.description.isNotEmpty()) item { Footer(m.description) }
                        if (m.error.isNotEmpty()) item { Footer(stringResource(R.string.module_failed, m.error), MaterialTheme.colorScheme.error) }
                        gap()
                    }
                }
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** A module's settings, read once and saved as a whole, as the web UI's useModuleSettings does (ModuleSettings in ModulesView.swift). */
private class ModuleSettings<T : Any> {
    var value by mutableStateOf<T?>(null)
    var error by mutableStateOf<String?>(null)
    var saving by mutableStateOf(false)
    var problem by mutableStateOf<String?>(null)

    suspend fun load(read: suspend () -> T) = attempt({ error = it }) {
        value = read()
        error = null
    }

    /** Whether it was saved; why not is the problem. One save at a time. */
    suspend fun save(write: suspend () -> T): Boolean {
        if (saving) return false
        saving = true
        try {
            return attempt({ problem = it }) { value = write() }
        } finally {
            saving = false
        }
    }
}

/** A module's page of settings: its rows once they are read, Save in the bar, and why a save failed. */
@Composable
private fun <T : Any> ModulePage(title: Int, model: ModuleSettings<T>, changed: Boolean, onBack: () -> Unit, retry: () -> Unit, save: () -> Unit, rows: LazyListScope.(T) -> Unit) {
    Screen(
        stringResource(title), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = { BarAction(R.string.save, model.saving, model.value != null && changed, save) },
    ) { padding ->
        val value = model.value
        if (value == null) {
            Box(Modifier.padding(padding).fillMaxSize()) { Unread(model.error, retry) }
        } else {
            SettingsList(padding) { rows(value) }
        }
    }
    model.problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { model.problem = null } }
}

/** Whether agents may use the host's screen, keeping it awake, and what it can see and do now (DesktopSettingsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun DesktopSettingsPage(inaba: Inaba, hostId: String, os: String?, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.desktop(hostId) }
    val scope = rememberCoroutineScope()
    val model = remember { ModuleSettings<Desktop.DesktopSettings>() }
    var state by remember { mutableStateOf<Desktop.DesktopState?>(null) }
    // What the switches show; taken from the host once, so what was changed outlives the activity being made again.
    var draft by rememberSaveable(stateSaver = protoSaver { Desktop.DesktopSettings.parseFrom(it) }) { mutableStateOf<Desktop.DesktopSettings?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    // The Windows desktop helper as a request last said, and whether a request is on its way or was made.
    var helper by remember { mutableStateOf<Desktop.DesktopHelper?>(null) }
    var asking by remember { mutableStateOf(false) }
    var asked by remember { mutableStateOf(false) }
    LaunchedEffect(tries) {
        if (model.load { api.getDesktopSettings(Desktop.GetDesktopSettingsRequest.getDefaultInstance()).getOrThrow() } && draft == null) draft = model.value
        // Without its state the settings still work.
        attempt({}) { state = api.getDesktopState(Desktop.GetDesktopStateRequest.getDefaultInstance()).getOrThrow() }
    }
    // The person at the machine answers when they do: read the helper again until the question is gone.
    val helperAsking = (helper ?: model.value?.helper)?.asking ?: Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_UNSPECIFIED
    LaunchedEffect(helperAsking) {
        while (helperAsking != Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_UNSPECIFIED) {
            delay(3_000)
            attempt({}) { helper = api.getDesktopSettings(Desktop.GetDesktopSettingsRequest.getDefaultInstance()).getOrThrow().helper }
        }
    }
    val shown = draft ?: Desktop.DesktopSettings.getDefaultInstance()
    ModulePage(
        R.string.icon_desktop, model, changed = draft != null && draft != model.value, onBack = onBack, retry = { tries++ },
        save = {
            scope.launch {
                // The helper is the host's to say, and desktopHelper sent true would ask to install it.
                val next = shown.toBuilder().setHeadlessSize(shown.headlessSize.trim()).setHeadlessSession(shown.headlessSession.trim())
                    .setDesktopHelper(false).clearHelper().build()
                if (model.save { api.saveDesktopSettings(next).getOrThrow() }) {
                    draft = model.value
                    helper = null
                    // What it shows changes with the desktop it is.
                    attempt({}) { state = api.getDesktopState(Desktop.GetDesktopStateRequest.getDefaultInstance()).getOrThrow() }
                }
            }
        },
    ) {
        // Shared per project or per thread, the host's own screen is not the desktop threads get: its state would mislead.
        val saved = model.value
        state?.takeUnless { saved != null && saved.headless && saved.headlessSharing != Desktop.DesktopSharing.DESKTOP_SHARING_UNSPECIFIED }?.let { s ->
            item { Header(stringResource(R.string.status)) }
            item {
                Group(buildList<SheetRow> {
                    if (s.available) {
                        add { shapes -> ValueRow(stringResource(R.string.displays), shapes) { Plain("%,d".format(s.displaysCount)) } }
                        add { shapes -> ValueRow(stringResource(R.string.screen), shapes) { Plain(stringResource(permission(s.permissions.capture))) } }
                        add { shapes -> ValueRow(stringResource(R.string.input), shapes) { Plain(stringResource(permission(s.permissions.input))) } }
                    } else {
                        add { shapes -> SegmentedListItem(shapes = shapes) { Text(s.detail, color = MaterialTheme.colorScheme.onSurfaceVariant) } }
                    }
                })
            }
            if (s.permissions.hint.isNotEmpty()) item { Footer(s.permissions.hint) }
            gap()
        }
        item { SwitchRow(stringResource(R.string.desktop_agents), shown.agentAccess, ListItemDefaults.segmentedShapes(0, 1)) { on -> draft = shown.toBuilder().setAgentAccess(on).build() } }
        item { Footer(stringResource(R.string.desktop_agents_detail)) }
        gap()
        item { SwitchRow(stringResource(R.string.desktop_auto_allow), shown.agentAutoAllow, ListItemDefaults.segmentedShapes(0, 1), enabled = shown.agentAccess) { on -> draft = shown.toBuilder().setAgentAutoAllow(on).build() } }
        item { Footer(stringResource(R.string.desktop_auto_allow_detail)) }
        gap()
        item { SwitchRow(stringResource(R.string.keep_awake), shown.keepAwake, ListItemDefaults.segmentedShapes(0, 1)) { on -> draft = shown.toBuilder().setKeepAwake(on).build() } }
        item { Footer(stringResource(R.string.keep_awake_detail)) }
        // The desktop helper is Windows' alone, and installed, updated and removed only at the machine: these ask the person
        // there. A desktop of the host's own is Linux's.
        val h = helper ?: saved?.helper ?: Desktop.DesktopHelper.getDefaultInstance()
        if (os == "windows" || h.state != Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_UNSPECIFIED) {
            gap()
            val ours = h.state == Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_STOPPED || h.state == Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_RUNNING
            val waiting = asking || h.asking != Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_UNSPECIFIED
            val actions = buildList {
                if (h.state == Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_NOT_INSTALLED) add(R.string.desktop_helper_install to Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_INSTALL)
                if (ours && h.update.isNotEmpty()) add(R.string.desktop_helper_update_action to Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_UPDATE)
                if (ours) add(R.string.desktop_helper_remove to Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_REMOVE)
            }
            item {
                Group(buildList<SheetRow> {
                    add { shapes -> ValueRow(stringResource(R.string.desktop_helper), shapes) { Plain(helperState(h)) } }
                    for ((label, action) in actions) {
                        add { shapes ->
                            ActionRow(stringResource(label), null, shapes, danger = action == Desktop.DesktopHelperAction.DESKTOP_HELPER_ACTION_REMOVE, enabled = !waiting) {
                                scope.launch {
                                    asking = true
                                    attempt({ model.problem = it }) {
                                        helper = api.requestDesktopHelper(Desktop.RequestDesktopHelperRequest.newBuilder().setAction(action).build()).getOrThrow()
                                        asked = true
                                    }
                                    asking = false
                                }
                            }
                        }
                    }
                })
            }
            if (waiting) item { Footer(stringResource(R.string.desktop_helper_asking)) }
            if (asked) item { Footer(stringResource(R.string.desktop_helper_asked)) }
            item { Footer(stringResource(R.string.desktop_helper_detail)) }
        }
        if (os == "linux" || shown.gnomeDirect) {
            gap()
            item { SwitchRow(stringResource(R.string.desktop_gnome_direct), shown.gnomeDirect, ListItemDefaults.segmentedShapes(0, 1)) { on -> draft = shown.toBuilder().setGnomeDirect(on).build() } }
            item { Footer(stringResource(R.string.desktop_gnome_direct_detail)) }
        }
        if (os == "linux" || shown.headless) {
            gap()
            item { SwitchRow(stringResource(R.string.desktop_headless), shown.headless, ListItemDefaults.segmentedShapes(0, 1)) { on -> draft = shown.toBuilder().setHeadless(on).build() } }
            item { Footer(stringResource(R.string.desktop_headless_detail)) }
            // The headless display's size, which a GNOME session with no monitor gets one of too.
            if (shown.headless || shown.gnomeDirect) {
                item { Header(stringResource(R.string.desktop_headless_size)) }
                item { CodeField(R.string.desktop_headless_size, shown.headlessSize, "1920x1080", ListItemDefaults.segmentedShapes(0, 1)) { draft = shown.toBuilder().setHeadlessSize(it).build() } }
            }
            if (shown.headless) {
                item { Header(stringResource(R.string.desktop_headless_session)) }
                item { CodeField(R.string.desktop_headless_session, shown.headlessSession, "startxfce4", ListItemDefaults.segmentedShapes(0, 1)) { draft = shown.toBuilder().setHeadlessSession(it).build() } }
                item { Footer(stringResource(R.string.desktop_headless_session_detail)) }
                item { Header(stringResource(R.string.desktop_sharing)) }
                item {
                    Group(buildList<SheetRow> {
                        for ((choice, label, detail) in listOf(
                            Triple(Desktop.DesktopSharing.DESKTOP_SHARING_UNSPECIFIED, R.string.desktop_sharing_host, R.string.desktop_sharing_host_detail),
                            Triple(Desktop.DesktopSharing.DESKTOP_SHARING_PROJECT, R.string.desktop_sharing_project, R.string.desktop_sharing_project_detail),
                            Triple(Desktop.DesktopSharing.DESKTOP_SHARING_THREAD, R.string.desktop_sharing_thread, R.string.desktop_sharing_thread_detail),
                        )) {
                            add { shapes ->
                                SegmentedListItem(
                                    selected = shown.headlessSharing == choice, onClick = { draft = shown.toBuilder().setHeadlessSharing(choice).build() }, shapes = shapes,
                                    leadingContent = { RadioButton(shown.headlessSharing == choice, null) }, supportingContent = { Text(stringResource(detail)) },
                                ) { Text(stringResource(label)) }
                            }
                        }
                    })
                }
                item { Footer(stringResource(R.string.desktop_sharing_detail)) }
            }
        }
    }
}

/** The desktop helper's state, its version, or the update waiting. */
@Composable
private fun helperState(h: Desktop.DesktopHelper): String {
    if (h.update.isNotEmpty()) return stringResource(R.string.desktop_helper_update, h.version, h.update)
    val state = stringResource(
        when (h.state) {
            Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_NOT_INSTALLED -> R.string.desktop_helper_not_installed
            Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_STOPPED -> R.string.desktop_helper_stopped
            Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_RUNNING -> R.string.desktop_helper_running
            Desktop.DesktopHelperState.DESKTOP_HELPER_STATE_OTHER_USER -> R.string.desktop_helper_other
            else -> R.string.unknown
        },
    )
    return if (h.version.isEmpty()) state else "$state (${h.version})"
}

private fun permission(p: Desktop.DesktopPermission): Int = when (p) {
    Desktop.DesktopPermission.DESKTOP_PERMISSION_GRANTED -> R.string.allowed
    Desktop.DesktopPermission.DESKTOP_PERMISSION_DENIED -> R.string.not_allowed
    else -> R.string.unknown
}

/** Whether agents may use the host's simulators and emulators, and where its Android SDK is (DevicesSettingsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun DevicesSettingsPage(inaba: Inaba, hostId: String, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.devices(hostId) }
    val scope = rememberCoroutineScope()
    val model = remember { ModuleSettings<Devices.DevicesSettings>() }
    var draft by rememberSaveable(stateSaver = protoSaver { Devices.DevicesSettings.parseFrom(it) }) { mutableStateOf<Devices.DevicesSettings?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    LaunchedEffect(tries) {
        if (model.load { api.getDevicesSettings(Devices.GetDevicesSettingsRequest.getDefaultInstance()).getOrThrow() } && draft == null) draft = model.value
    }
    val shown = draft ?: Devices.DevicesSettings.getDefaultInstance()
    ModulePage(
        R.string.devices, model, changed = draft != null && draft != model.value, onBack = onBack, retry = { tries++ },
        save = {
            scope.launch {
                val next = shown.toBuilder().setAndroidSdkPath(shown.androidSdkPath.trim()).build()
                if (model.save { api.saveDevicesSettings(next).getOrThrow() }) draft = model.value
            }
        },
    ) {
        item { SwitchRow(stringResource(R.string.devices_agents), shown.agentAccess, ListItemDefaults.segmentedShapes(0, 1)) { on -> draft = shown.toBuilder().setAgentAccess(on).build() } }
        item { Footer(stringResource(R.string.devices_agents_detail)) }
        item { Header(stringResource(R.string.android_sdk_folder)) }
        item {
            CodeField(R.string.android_sdk_folder, shown.androidSdkPath, "/opt/android-sdk", ListItemDefaults.segmentedShapes(0, 1)) { draft = shown.toBuilder().setAndroidSdkPath(it).build() }
        }
        item { Footer(stringResource(R.string.android_sdk_detail)) }
    }
}

/** Whether files outside a thread's folder may be viewed (FilesSettingsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun FilesSettingsPage(inaba: Inaba, hostId: String, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.files(hostId) }
    val scope = rememberCoroutineScope()
    val model = remember { ModuleSettings<Files.FilesSettings>() }
    var draft by rememberSaveable(stateSaver = protoSaver { Files.FilesSettings.parseFrom(it) }) { mutableStateOf<Files.FilesSettings?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    LaunchedEffect(tries) {
        if (model.load { api.getFilesSettings(Files.GetFilesSettingsRequest.getDefaultInstance()).getOrThrow() } && draft == null) draft = model.value
    }
    val shown = draft ?: Files.FilesSettings.getDefaultInstance()
    ModulePage(
        R.string.files, model, changed = draft != null && draft != model.value, onBack = onBack, retry = { tries++ },
        save = { scope.launch { if (model.save { api.saveFilesSettings(shown).getOrThrow() }) draft = model.value } },
    ) {
        item { SwitchRow(stringResource(R.string.files_outside), shown.outside, ListItemDefaults.segmentedShapes(0, 1)) { on -> draft = shown.toBuilder().setOutside(on).build() } }
        item { Footer(stringResource(R.string.files_outside_detail)) }
    }
}

/** How the host's browsers start: Chrome and its switches; and the named profiles projects may pick (BrowserSettingsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun BrowserSettingsPage(inaba: Inaba, hostId: String, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.browser(hostId) }
    val scope = rememberCoroutineScope()
    val colors = MaterialTheme.colorScheme
    val model = remember { ModuleSettings<Browser.BrowserSettings>() }
    var chrome by rememberSaveable { mutableStateOf("") }
    var flags by rememberSaveable { mutableStateOf("") }
    // Whether they were taken from the host once: read again after the activity is made again, what was typed stays.
    var taken by rememberSaveable { mutableStateOf(false) }
    var newProfile by rememberSaveable { mutableStateOf("") }
    var deleting by remember { mutableStateOf<String?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    val take = {
        model.value?.let { s ->
            chrome = s.chromePath
            flags = showFlags(s.defaults.flagsList)
        }
    }
    LaunchedEffect(tries) {
        if (model.load { api.getBrowserSettings(Browser.GetBrowserSettingsRequest.getDefaultInstance()).getOrThrow() } && !taken) {
            take()
            taken = true
        }
    }
    val create = {
        // The host takes lowercase names alone.
        val name = newProfile.trim().lowercase()
        if (name.isNotEmpty()) {
            scope.launch {
                if (model.save { api.createBrowserProfile(Browser.CreateBrowserProfileRequest.newBuilder().setProfile(name).build()).getOrThrow() }) newProfile = ""
            }
        }
    }
    ModulePage(
        R.string.browser, model, changed = true, onBack = onBack, retry = { tries++ },
        save = {
            model.value?.let { s ->
                val next = s.toBuilder().setChromePath(chrome.trim()).setDefaults(s.defaults.toBuilder().clearFlags().addAllFlags(nonEmptyLines(flags))).build()
                scope.launch { if (model.save { api.saveBrowserSettings(next).getOrThrow() }) take() }
            }
        },
    ) { s ->
        val mono = FontFamily.Monospace
        item { Header(stringResource(R.string.chrome)) }
        item { CodeField(R.string.chrome, chrome, s.chromeInUse.ifEmpty { "/usr/bin/google-chrome" }, ListItemDefaults.segmentedShapes(0, 1)) { chrome = it } }
        item {
            if (s.chromeInUse.isEmpty()) Footer(stringResource(R.string.no_chrome), colors.error) else Footer(stringResource(R.string.chrome_detail, s.chromeInUse))
        }
        item { Header(stringResource(R.string.chrome_switches)) }
        item { CodeField(R.string.chrome_switches, flags, "--lang=ko", ListItemDefaults.segmentedShapes(0, 1), minLines = 3) { flags = it } }
        item { Footer(stringResource(R.string.host_switches_detail)) }
        item { Header(stringResource(R.string.profiles)) }
        item {
            Group(s.profilesList.map<String, SheetRow> { p ->
                { shapes ->
                    SwipeActions(emptyList(), listOf(SwipeAction(R.string.delete, Icons.Outlined.Delete, colors.error, colors.onError) { deleting = p }), shapes.shape) {
                        SegmentedListItem(
                            shapes = shapes,
                            trailingContent = { TextButton(onClick = { deleting = p }, enabled = !model.saving) { Text(stringResource(R.string.delete), color = colors.error) } },
                        ) { Text(p, fontFamily = mono, style = LocalTextStyle.current.copy(textDirection = TextDirection.Ltr)) }
                    }
                }
            } + { shapes ->
                SegmentedListItem(shapes = shapes) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        OutlinedTextField(
                            newProfile, { newProfile = it }, Modifier.weight(1f), singleLine = true,
                            label = { Text(stringResource(R.string.new_profile)) }, placeholder = { Text("work", fontFamily = mono) },
                            textStyle = LocalTextStyle.current.copy(fontFamily = mono), keyboardOptions = CODE, keyboardActions = KeyboardActions(onDone = { create() }),
                        )
                        Button(onClick = { create() }, enabled = newProfile.isNotBlank() && !model.saving) { Text(stringResource(R.string.create)) }
                    }
                }
            })
        }
        item { Footer(stringResource(R.string.profiles_detail)) }
    }
    deleting?.let { p ->
        ConfirmDialog(stringResource(R.string.delete_title, p), stringResource(R.string.delete_profile_detail), stringResource(R.string.delete), { deleting = null }) {
            scope.launch { model.save { api.deleteBrowserProfile(Browser.DeleteBrowserProfileRequest.newBuilder().setProfile(p).build()).getOrThrow() } }
        }
    }
}

// Instructions

/**
 * The host's instructions to its threads' agents, for every project, as the web UI's: saved whole, in order. Each is
 * tapped to edit, switched on and off, and swiped or held to edit or delete (InstructionsView).
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostInstructionsScreen(inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val api = remember(inaba, vm.hostId) { inaba.instructions(vm.hostId) }
    val scope = rememberCoroutineScope()
    var loaded by remember { mutableStateOf<Instructions?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var tries by remember { mutableIntStateOf(0) }
    var editing by rememberSaveable(stateSaver = protoSaver { Instruction.parseFrom(it) }) { mutableStateOf<Instruction?>(null) }
    var deleting by remember { mutableStateOf<Instruction?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    // The host keeps the list whole, so saves go one at a time in the order they were made, each built from the one before.
    val order = remember { Mutex() }
    val saves = remember { intArrayOf(0) }
    LaunchedEffect(tries) {
        attempt({ error = it }) {
            loaded = api.getInstructions(GetInstructionsRequest.getDefaultInstance()).getOrThrow()
            error = null
        }
        refreshing = false
    }
    // Changes the list as it is now, not as a row was drawn, shows it at once and saves it whole: two switches flipped
    // quickly both count. Throws so an editor stays open on a failure.
    val store: suspend ((List<Instruction>) -> List<Instruction>) -> Unit = { change ->
        // An editor brought back (the phone turned) is up before the list is read: saving from nothing would delete the rest.
        val had = loaded ?: api.getInstructions(GetInstructionsRequest.getDefaultInstance()).getOrThrow()
        val save = ++saves[0]
        val next = change(had.hostList)
        loaded = had.toBuilder().clearHost().addAllHost(next).build()
        try {
            val answer = order.withLock { api.saveHostInstructions(SaveHostInstructionsRequest.newBuilder().addAllHost(next).build()).getOrThrow() }
            // A later save has what is newer on screen already; its answer has this one in it.
            if (save == saves[0]) loaded = answer
        } catch (e: Exception) {
            // What was shown was not kept: what the host has is read again.
            tries++
            throw e
        }
    }
    val save = { change: (List<Instruction>) -> List<Instruction> ->
        scope.launch { attempt({ problem = it }) { store(change) } }
        Unit
    }
    val add = { editing = Instruction.newBuilder().setEnabled(true).build() }
    editing?.let { i ->
        InstructionEditor(i, stringResource(R.string.host_instruction_detail), onBack = { editing = null }) { edited ->
            // In place of the one with its id, or added at the end.
            store { all -> if (edited.id.isEmpty()) all + edited else all.map { if (it.id == edited.id) edited else it } }
        }
        return
    }
    Screen(
        stringResource(R.string.instructions), onBack = to::back, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = { IconButton(onClick = add, enabled = loaded != null) { Icon(Icons.Filled.Add, stringResource(R.string.add_instruction)) } },
    ) { padding ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
            val all = loaded
            if (all == null) {
                Unread(error) { tries++ }
                return@PullToRefreshBox
            }
            SettingsList(PaddingValues()) {
                if (all.hostList.isEmpty()) {
                    item {
                        Box(Modifier.fillParentMaxHeight(0.7f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                            Unavailable(Icons.Outlined.FormatQuote, stringResource(R.string.no_instructions)) { Button(onClick = add) { Text(stringResource(R.string.add_instruction)) } }
                        }
                    }
                } else {
                    item {
                        Group(all.hostList.map<Instruction, SheetRow> { i ->
                            { shapes ->
                                SwitchedRow(
                                    i.name, i.enabled, shapes, onEdit = { editing = i }, onDelete = { deleting = i },
                                    onTurn = { on -> save { list -> list.map { if (it.id == i.id) it.toBuilder().setEnabled(on).build() else it } } },
                                ) { Text(i.text, maxLines = 2, overflow = TextOverflow.Ellipsis) }
                            }
                        })
                    }
                }
                item { Footer(stringResource(R.string.host_instructions_detail)) }
            }
        }
    }
    deleting?.let { i ->
        ConfirmDialog(stringResource(R.string.delete_title, i.name), stringResource(R.string.delete_instruction_detail), stringResource(R.string.delete), { deleting = null }) {
            save { list -> list.filter { it.id != i.id } }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
