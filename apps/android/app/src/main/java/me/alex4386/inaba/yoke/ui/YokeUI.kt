package me.alex4386.inaba.yoke.ui

import android.Manifest
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.ui.semantics.Role
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.outlined.CloudOff
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LargeFlexibleTopAppBar
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBarDefaults
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.viewmodel.compose.viewModel
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.Link
import me.alex4386.inaba.yoke.thread.link
import me.alex4386.inaba.yoke.thread.TerminalTheme
import androidx.navigation.NavBackStackEntry
import androidx.navigation.navArgument
import androidx.navigation.NavType
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.DeviceSignIn
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.MainActivity
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.SignIn
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.LiveUpdates
import me.alex4386.inaba.yoke.notify.Push
import me.alex4386.inaba.yoke.notify.Relay
import me.alex4386.inaba.yoke.webViewTooOld
import java.util.UUID

@Composable
fun YokeUI(app: YokeApp, activity: MainActivity) {
    val inaba by app.inaba.collectAsState()
    val signedIn = inaba
    if (signedIn == null) {
        SignInScreen(app, activity)
        return
    }
    val nav = rememberNavController()
    // One per window, as iOS keeps one per scene: the driver seat is this window's.
    val clientId = rememberSaveable { UUID.randomUUID().toString() }
    // A host just added or linked to: its threads, over the list of hosts and nothing else.
    val openHost = { host: String ->
        nav.popBackStack("hosts", inclusive = false)
        nav.navigate("threads/${Uri.encode(host)}")
    }
    // An address opened in the app, a notification's thread among them (RootView's onOpenURL).
    val opening by activity.opened.collectAsState()
    LaunchedEffect(opening) {
        val address = opening ?: return@LaunchedEffect
        activity.opened.value = null
        when (val link = link(address)) {
            null -> {}
            is Link.Approve -> nav.navigate("addhost/code?code=${Uri.encode(link.code)}")
            is Link.Join -> nav.navigate("addhost/invite?token=${Uri.encode(link.token)}")
            is Link.Place -> {
                val host = Uri.encode(link.host)
                when {
                    // As a notification's does: the thread alone, with the hosts under it.
                    link.thread != null -> nav.navigate("thread/$host/${Uri.encode(link.thread)}")
                    else -> {
                        openHost(link.host)
                        // A project's threads, or a new thread in it, over its host.
                        if (link.project != null) HostRoutes(nav, link.host).run { if (link.projectThreads) projects(link.project) else newThread(link.project) }
                    }
                }
            }
        }
    }
    NavHost(nav, startDestination = "hosts") {
        composable("hosts") {
            HostsScreen(
                signedIn, onHost = { nav.navigate("threads/${it.id}") }, onSettings = { nav.navigate("settings") },
                onAdd = { nav.navigate("addhost") }, onHostSettings = { nav.navigate("hostsettings/${it.id}") },
            )
        }
        composable("addhost") {
            AddHostScreen(signedIn.server, onBack = { nav.popBackStack() }, onManual = { nav.navigate("addhost/manual") }, onInvite = { nav.navigate("addhost/invite") })
        }
        composable("addhost/manual") { ManualSetupScreen(signedIn.server, onBack = { nav.popBackStack() }, onCode = { nav.navigate("addhost/code") }) }
        // With a code or a token, from a link opened in the app; without, from Add a Host, to type one.
        composable("addhost/code?code={code}", arguments = listOf(navArgument("code") { type = NavType.StringType; defaultValue = "" })) { entry ->
            ApproveMachineScreen(signedIn, entry.arguments?.getString("code").orEmpty(), onBack = { nav.popBackStack() }, onOpen = openHost)
        }
        composable("addhost/invite?token={token}", arguments = listOf(navArgument("token") { type = NavType.StringType; defaultValue = "" })) { entry ->
            AcceptInviteScreen(signedIn, entry.arguments?.getString("token").orEmpty(), onBack = { nav.popBackStack() }, onJoined = openHost)
        }
        // A host's screens share its workspace, kept by the host's own screen under them, so each opens on what is
        // already read, and a thread of the list is there on the way back, with its marks.
        fun host(route: String, optional: String? = null, screen: @Composable (hostId: String, vm: HostWorkspace, to: HostRoutes, entry: NavBackStackEntry) -> Unit) = composable(
            route + (optional?.let { "?$it={$it}" } ?: ""),
            // Declared as one that can be left out, or the route without it leads nowhere.
            arguments = listOfNotNull(optional?.let { navArgument(it) { type = NavType.StringType; nullable = true } }),
        ) { entry ->
            val hostId = entry.arguments?.getString("host") ?: return@composable
            // The host's own screen under this one; not another host's, as under a thread opened from a notification.
            val owner = remember(entry) {
                runCatching { nav.getBackStackEntry("threads/{host}") }.getOrNull()?.takeIf { it.arguments?.getString("host") == hostId } ?: entry
            }
            screen(hostId, viewModel(owner) { HostWorkspace(signedIn, hostId, clientId) }, remember(hostId) { HostRoutes(nav, hostId) }, entry)
        }
        host("threads/{host}") { _, vm, to, _ -> WorkspaceScreen(signedIn, app.store, vm, to) }
        host("projects/{host}") { _, vm, to, _ -> ProjectsScreen(vm, to) }
        host("projects/{host}/{project}") { _, vm, to, entry -> ProjectThreadsScreen(signedIn, vm, entry.arguments?.getString("project").orEmpty(), to) }
        // New Thread: its project, when one was picked, is the "project" argument.
        host("new/{host}", optional = "project") { hostId, vm, to, entry -> NewThreadScreen(app, signedIn, vm, hostId, entry.arguments?.getString("project"), to) }
        host("projectsettings/{host}/{project}") { _, vm, to, entry -> ProjectSettingsScreen(app.store, signedIn, vm, entry.arguments?.getString("project").orEmpty(), to) }
        host("addproject/{host}") { _, vm, to, _ -> AddProjectScreen(signedIn, vm, to) }
        // TODO(android-parity): not built; a line of docs/ai/android-parity.md.
        host("hostsettings/{host}") { _, _, to, _ -> NotBuiltScreen(stringResource(R.string.host_settings), to::back) }
        host("thread/{host}/{thread}") { hostId, vm, to, entry ->
            val threadId = entry.arguments?.getString("thread") ?: return@host
            // A box, so the thread's changes lie over its conversation.
            Box { ConversationScreen(app, vm, to, hostId, threadId, clientId) }
        }
        host("hostterminal/{host}/{terminal}") { _, vm, to, entry ->
            HostTerminalScreen(app.store, vm.terminals, entry.arguments?.getString("terminal") ?: return@host, to::back)
        }
        composable("settings") { SettingsScreen(app, onBack = { nav.popBackStack() }) }
    }
    BatteryPrompt(app)
}

@Composable
private fun SignInScreen(app: YokeApp, activity: MainActivity) {
    val context = LocalContext.current
    val device: DeviceSignIn = viewModel()
    val deviceServer by device.server.collectAsState()
    deviceServer?.let {
        DeviceSignInScreen(device, it)
        return
    }
    var typed by rememberSaveable { mutableStateOf(app.store.pendingServer ?: "") }
    var problem by remember { mutableStateOf<String?>(null) }
    val finishing by activity.signInProblem.collectAsState()
    val tooOld = remember { webViewTooOld(context) }
    val badServer = stringResource(R.string.sign_in_bad_server)
    val go = { inBrowser: Boolean ->
        val server = runCatching { Libinaba.serverURL(typed) }.getOrNull()
        if (server == null) {
            problem = badServer
        } else {
            problem = null
            if (inBrowser) SignIn.begin(context, app, server) else device.start(server)
        }
    }
    Scaffold { padding ->
        Column(
            Modifier.fillMaxSize().padding(padding).imePadding().padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
        ) {
            Text(stringResource(R.string.app_name), style = MaterialTheme.typography.displaySmall)
            Text(stringResource(if (tooOld) R.string.sign_in_browser_too_old else R.string.sign_in_explain), style = MaterialTheme.typography.bodyLarge)
            OutlinedTextField(
                value = typed,
                onValueChange = { typed = it },
                label = { Text(stringResource(R.string.server)) },
                placeholder = { Text("inaba.example.com") },
                singleLine = true,
                isError = problem != null,
                supportingText = (problem ?: finishing)?.let { { Text(it) } },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go, autoCorrectEnabled = false),
                keyboardActions = KeyboardActions(onGo = { go(!tooOld) }),
                modifier = Modifier.fillMaxWidth(),
            )
            if (tooOld) {
                Button(onClick = { go(false) }, enabled = typed.isNotBlank(), modifier = Modifier.fillMaxWidth()) {
                    Text(stringResource(R.string.sign_in_other_device))
                }
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Button(onClick = { go(true) }, enabled = typed.isNotBlank(), modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.sign_in))
                    }
                    OutlinedButton(onClick = { go(false) }, enabled = typed.isNotBlank(), modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.sign_in_other_device))
                    }
                }
            }
        }
    }
}

/** A sign-in on another device: the address and the code to enter there, while the app waits for it to be approved. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun DeviceSignInScreen(device: DeviceSignIn, server: String) {
    val state by device.state.collectAsState()
    BackHandler { device.cancel() }
    Scaffold { padding ->
        // Centred as the sign-in screen is, and scrolling when the code and the address do not fit.
        BoxWithConstraints(Modifier.fillMaxSize().padding(padding)) {
        Column(
            Modifier.verticalScroll(rememberScrollState()).heightIn(min = maxHeight).fillMaxWidth().padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
        ) {
            Text(stringResource(R.string.sign_in_other_device), style = MaterialTheme.typography.headlineMedium)
            when (val s = state) {
                DeviceSignIn.State.Starting -> LoadingIndicator(Modifier.align(Alignment.CenterHorizontally))
                is DeviceSignIn.State.Waiting -> {
                    Text(stringResource(R.string.device_sign_in_explain), style = MaterialTheme.typography.bodyLarge)
                    SelectionContainer {
                        Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                            Text(s.code.verificationUri, style = MaterialTheme.typography.titleMedium, color = MaterialTheme.colorScheme.primary)
                            Text(
                                s.code.userCode,
                                style = MaterialTheme.typography.displayMedium.copy(fontFamily = FontFamily.Monospace),
                                modifier = Modifier.fillMaxWidth(),
                                textAlign = TextAlign.Center,
                            )
                        }
                    }
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        LoadingIndicator(Modifier.size(32.dp))
                        Text(stringResource(R.string.device_sign_in_waiting), style = MaterialTheme.typography.bodyLarge)
                    }
                }
                DeviceSignIn.State.Denied -> Text(stringResource(R.string.device_sign_in_denied), style = MaterialTheme.typography.bodyLarge)
                DeviceSignIn.State.Expired -> Text(stringResource(R.string.device_sign_in_expired), style = MaterialTheme.typography.bodyLarge)
                is DeviceSignIn.State.Failed -> Text(s.message, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.error)
            }
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                if (state is DeviceSignIn.State.Denied || state is DeviceSignIn.State.Expired || state is DeviceSignIn.State.Failed) {
                    Button(onClick = { device.start(server) }, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.try_again)) }
                }
                OutlinedButton(onClick = { device.cancel() }, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.cancel)) }
            }
        }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun Screen(
    title: String,
    onBack: (() -> Unit)? = null,
    actions: @Composable () -> Unit = {},
    // Settings' grouped rows are the surface's color, so they sit on a container of their own.
    background: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.surface,
    fab: @Composable () -> Unit = {},
    content: @Composable (PaddingValues) -> Unit,
) {
    val scroll = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    Scaffold(
        modifier = Modifier.nestedScroll(scroll.nestedScrollConnection),
        containerColor = background,
        floatingActionButton = fab,
        topBar = {
            LargeFlexibleTopAppBar(
                title = { Text(title) },
                navigationIcon = {
                    if (onBack != null) {
                        IconButton(onClick = onBack) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) }
                    }
                },
                actions = { actions() },
                colors = TopAppBarDefaults.topAppBarColors(containerColor = background, scrolledContainerColor = background),
                scrollBehavior = scroll,
            )
        },
        content = content,
    )
}

@Composable
private fun SettingsScreen(app: YokeApp, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var mode by remember { mutableStateOf(app.store.pushMode) }
    val problem by Push.problem.collectAsState()
    var restricted by remember { mutableStateOf(Push.batteryRestricted(context)) }
    var promotionOff by remember { mutableStateOf(LiveUpdates.promotionOff(context)) }
    var terminalTheme by remember { mutableStateOf(app.store.terminalTheme) }
    var pickingTheme by remember { mutableStateOf(false) }
    val themes = listOf(
        TerminalTheme.GLOBAL to R.string.theme_follow_global, TerminalTheme.SYSTEM to R.string.theme_system,
        TerminalTheme.LIGHT to R.string.theme_light, TerminalTheme.DARK to R.string.theme_dark,
    )
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        restricted = Push.batteryRestricted(context)
        promotionOff = LiveUpdates.promotionOff(context)
    }
    // The connection kept in the background: the system's own prompt to let it run, after notifications are allowed.
    val askBattery = {
        if (app.store.pushMode == PushMode.DIRECT && Push.batteryRestricted(context)) {
            app.store.batteryAsked = true
            context.startActivity(Push.batteryRequest(context))
        }
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { askBattery() }
    val choose = { m: PushMode ->
        mode = m
        scope.launch {
            Push.choose(app, m)
            if (m != PushMode.OFF && Build.VERSION.SDK_INT >= 33 &&
                context.checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED
            ) {
                permission.launch(Manifest.permission.POST_NOTIFICATIONS)
            } else {
                askBattery()
            }
        }
        Unit
    }
    val modes = buildList {
        add(Triple(PushMode.OFF, R.string.push_off, null))
        add(Triple(PushMode.DIRECT, R.string.push_direct, R.string.push_direct_detail))
        if (Relay.available) add(Triple(PushMode.RELAY, R.string.push_relay, R.string.push_relay_detail))
    }
    Screen(stringResource(R.string.settings), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        LazyColumn(
            Modifier.padding(padding).fillMaxSize(),
            contentPadding = PaddingValues(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
        ) {
            item { Header(stringResource(R.string.notifications)) }
            itemsIndexed(modes) { i, (m, title, detail) ->
                SegmentedListItem(
                    selected = mode == m,
                    onClick = { choose(m) },
                    shapes = ListItemDefaults.segmentedShapes(i, modes.size),
                    supportingContent = detail?.let { { Text(stringResource(it)) } },
                    leadingContent = { RadioButton(selected = mode == m, onClick = null) },
                ) { Text(stringResource(title)) }
            }
            if (mode == PushMode.DIRECT && restricted) {
                item {
                    SegmentedListItem(
                        onClick = { context.startActivity(Push.batteryRequest(context)) },
                        shapes = ListItemDefaults.segmentedShapes(0, 1),
                        supportingContent = { Text(stringResource(R.string.battery_detail)) },
                        modifier = Modifier.padding(top = 8.dp),
                    ) { Text(stringResource(R.string.battery_title)) }
                }
            }
            // Running turns follow by the notifications chosen; the system keeps them out of the status bar until allowed.
            if (mode != PushMode.OFF && promotionOff) {
                item {
                    SegmentedListItem(
                        onClick = { LiveUpdates.promotionSettings(context) },
                        shapes = ListItemDefaults.segmentedShapes(0, 1),
                        supportingContent = { Text(stringResource(R.string.live_updates_detail)) },
                        modifier = Modifier.padding(top = 8.dp),
                    ) { Text(stringResource(R.string.live_updates_title)) }
                }
            }
            if (mode == PushMode.RELAY && problem != null) {
                item { Text(problem!!, Modifier.padding(8.dp), color = MaterialTheme.colorScheme.error) }
            }
            item { Header(stringResource(R.string.appearance)) }
            item {
                SegmentedListItem(
                    onClick = { pickingTheme = true },
                    shapes = ListItemDefaults.segmentedShapes(0, 1),
                    leadingContent = { Icon(Icons.Outlined.Terminal, null) },
                    supportingContent = { Text(stringResource(themes.first { it.first == terminalTheme }.second)) },
                ) { Text(stringResource(R.string.terminal_theme)) }
            }
            item { Header(stringResource(R.string.account)) }
            item {
                SegmentedListItem(
                    shapes = ListItemDefaults.segmentedShapes(0, 2),
                    supportingContent = { Text(app.store.server ?: "") },
                ) { Text(stringResource(R.string.server)) }
            }
            item {
                SegmentedListItem(
                    onClick = { scope.launch { app.signOut() } },
                    shapes = ListItemDefaults.segmentedShapes(1, 2),
                ) { Text(stringResource(R.string.sign_out), color = MaterialTheme.colorScheme.error) }
            }
        }
    }
    if (pickingTheme) {
        ChoiceDialog(stringResource(R.string.terminal_theme), themes, terminalTheme, { pickingTheme = false }) {
            terminalTheme = it
            app.store.terminalTheme = it
            pickingTheme = false
        }
    }
}

/** One of a few choices, as the system's Settings asks: a dialog of them, the one in force marked. */
@Composable
private fun <T> ChoiceDialog(title: String, choices: List<Pair<T, Int>>, chosen: T, onDismiss: () -> Unit, onPick: (T) -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column {
                for ((value, label) in choices) {
                    Row(
                        Modifier.fillMaxWidth().selectable(value == chosen, role = Role.RadioButton) { onPick(value) }.padding(vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp),
                    ) {
                        RadioButton(selected = value == chosen, onClick = null)
                        Text(stringResource(label), style = MaterialTheme.typography.bodyLarge)
                    }
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

@Composable
internal fun Header(text: String) {
    Text(
        text,
        style = MaterialTheme.typography.titleSmall,
        color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 24.dp, bottom = 8.dp - ListItemDefaults.SegmentedGap),
    )
}

/**
 * Notifications over the app's own connection, on a phone that may close it in the background to save battery: asks
 * once to let the app run unrestricted, with the system's own prompt. Not Now leaves it to Settings.
 */
@Composable
private fun BatteryPrompt(app: YokeApp) {
    val context = LocalContext.current
    var show by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        show = app.store.pushMode == PushMode.DIRECT && !app.store.batteryAsked && Push.batteryRestricted(context)
    }
    if (!show) return
    AlertDialog(
        onDismissRequest = { show = false },
        title = { Text(stringResource(R.string.battery_prompt_title)) },
        text = { Text(stringResource(R.string.battery_prompt)) },
        confirmButton = {
            TextButton(onClick = {
                show = false
                app.store.batteryAsked = true
                context.startActivity(Push.batteryRequest(context))
            }) { Text(stringResource(R.string.allow)) }
        },
        dismissButton = {
            TextButton(onClick = {
                show = false
                app.store.batteryAsked = true
            }) { Text(stringResource(R.string.not_now)) }
        },
    )
}
