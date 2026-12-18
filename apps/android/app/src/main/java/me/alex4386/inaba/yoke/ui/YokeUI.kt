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
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.material.icons.filled.Warning
import androidx.compose.material.icons.outlined.AdminPanelSettings
import androidx.compose.material.icons.outlined.Apps
import androidx.compose.material.icons.outlined.BarChart
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.NoAccounts
import androidx.compose.material.icons.outlined.Password
import android.content.Intent
import android.provider.Settings
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.NotificationsActive
import androidx.compose.material.icons.outlined.NotificationsOff
import androidx.compose.material.icons.outlined.Smartphone
import androidx.core.app.NotificationManagerCompat
import java.util.Locale
import me.alex4386.inaba.yoke.BuildConfig
import me.alex4386.inaba.yoke.thread.AGENT_LANGUAGES
import androidx.compose.foundation.Image
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.core.graphics.drawable.toBitmap
import androidx.core.net.toUri
import me.alex4386.inaba.yoke.thread.serverName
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
import androidx.compose.material3.TopAppBar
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
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEvent
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.isAltPressed
import androidx.compose.ui.input.key.isCtrlPressed
import androidx.compose.ui.input.key.isShiftPressed
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.type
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
    // Who it is, asked again each time the app comes to the front: a name, a picture, or a sign-in that ended meanwhile.
    LifecycleEventEffect(Lifecycle.Event.ON_START) { app.scope.launch { app.refreshUser() } }
    // Notifications allowed at the system's prompt, which the app comes back from, or in the system's settings since.
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { app.scope.launch { Push.allowed(app) } }
    val nav = rememberNavController()
    // One per window, as iOS keeps one per scene: the driver seat is this window's.
    val clientId = rememberSaveable { UUID.randomUUID().toString() }
    // A host just added or linked to: its threads, over the list of hosts and nothing else.
    // The first screen's tab, kept by its entry so a screen over it can go back to it on another (Recent, Projects); only
    // Recent or Projects is kept on this device, not Search, as on iOS.
    val pickTab = { entry: NavBackStackEntry, tab: HomeTab ->
        entry.savedStateHandle["tab"] = tab.name
        if (tab != HomeTab.SEARCH) app.store.recentThreads = tab == HomeTab.RECENT
    }
    // A host's own list is the Projects tab's: Back from it goes to the hosts, not to Recent or Search it was opened from.
    val openHost = { host: String ->
        pickTab(nav.getBackStackEntry("hosts"), HomeTab.PROJECTS)
        nav.popBackStack("hosts", inclusive = false)
        nav.navigate("threads/${Uri.encode(host)}")
    }
    // Added from an administrator's Hosts list in Settings, Add a Host closes and that list stays (SettingsView's AddHostView).
    val addedHost = { host: String -> if (!nav.popBackStack("settings/admin/hosts", inclusive = false)) openHost(host) }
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
                    // Not a second copy of the thread already on top, which Back would have to leave twice.
                    link.thread != null -> nav.navigate("thread/$host/${Uri.encode(link.thread)}") { launchSingleTop = true }
                    else -> {
                        openHost(link.host)
                        // A project's threads, or a new thread in it, over its host.
                        if (link.project != null) HostRoutes(nav, link.host).run { if (link.projectThreads) projects(link.project) else newThread(link.project) }
                    }
                }
            }
        }
    }
    // Recent or Projects from a screen over the first one: back to it, on that tab.
    val home = { tab: HomeTab ->
        pickTab(nav.getBackStackEntry("hosts"), tab)
        nav.popBackStack("hosts", inclusive = false)
    }
    // Recent and Search: every host's threads, or those found, of the host given while it is picked.
    val recent = @Composable { bar: @Composable () -> Unit, searching: Boolean, searchHost: String? ->
        RecentScreen(
            app, signedIn, clientId, bar, onThread = { host, thread -> nav.navigate("thread/${Uri.encode(host)}/${Uri.encode(thread)}") },
            onSettings = { nav.navigate("settings") }, onAdd = { nav.navigate("addhost") }, searching = searching, searchHost = searchHost,
            // A project found: its threads over its host's list, as a link to them opens.
            onProject = { host, project -> openHost(host); HostRoutes(nav, host).projects(project) },
        )
    }
    NavHost(nav, startDestination = "hosts") {
        // Recent, every host's threads in one list, or the hosts: whichever was picked last on this device; or Search, over
        // Recent's threads.
        composable("hosts") { entry ->
            val picked by entry.savedStateHandle.getStateFlow("tab", (if (app.store.recentThreads) HomeTab.RECENT else HomeTab.PROJECTS).name).collectAsState()
            val tab = HomeTab.valueOf(picked)
            val bar = @Composable { HomeBar(tab) { pickTab(entry, it) } }
            if (tab != HomeTab.PROJECTS) {
                recent(bar, tab == HomeTab.SEARCH, null)
            } else {
                HostsScreen(
                    signedIn, onHost = { nav.navigate("threads/${it.id}") }, onSettings = { nav.navigate("settings") },
                    onAdd = { nav.navigate("addhost") }, onHostSettings = { nav.navigate("hostsettings/${it.id}") }, bar = bar,
                )
            }
        }
        composable("addhost") {
            AddHostScreen(signedIn.server, onBack = { nav.popBackStack() }, onManual = { nav.navigate("addhost/manual") }, onInvite = { nav.navigate("addhost/invite") })
        }
        composable("addhost/manual") { ManualSetupScreen(signedIn.server, onBack = { nav.popBackStack() }, onCode = { nav.navigate("addhost/code") }) }
        // With a code or a token, from a link opened in the app; without, from Add a Host, to type one.
        composable("addhost/code?code={code}", arguments = listOf(navArgument("code") { type = NavType.StringType; defaultValue = "" })) { entry ->
            ApproveMachineScreen(signedIn, entry.arguments?.getString("code").orEmpty(), onBack = { nav.popBackStack() }, onOpen = addedHost)
        }
        composable("addhost/invite?token={token}", arguments = listOf(navArgument("token") { type = NavType.StringType; defaultValue = "" })) { entry ->
            AcceptInviteScreen(signedIn, entry.arguments?.getString("token").orEmpty(), onBack = { nav.popBackStack() }, onJoined = addedHost)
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
            screen(hostId, viewModel(owner) { HostWorkspace(app, signedIn, hostId, clientId) }, remember(hostId) { HostRoutes(nav, hostId) }, entry)
        }
        // Under the app's tabs, on Projects: Search from here looks through this host first (RootView's searchHost).
        host("threads/{host}") { _, vm, to, _ ->
            WorkspaceScreen(signedIn, app.store, vm, to) { HomeBar(HomeTab.PROJECTS) { if (it == HomeTab.SEARCH) to.search() else home(it) } }
        }
        // Search from a host's screen, over it, so Projects goes back to it.
        composable("search?host={host}", arguments = listOf(navArgument("host") { type = NavType.StringType; nullable = true })) { entry ->
            recent(@Composable { HomeBar(HomeTab.SEARCH) { if (it == HomeTab.PROJECTS) nav.popBackStack() else if (it == HomeTab.RECENT) home(it) } }, true, entry.arguments?.getString("host"))
        }
        host("projects/{host}") { _, vm, to, _ -> ProjectsScreen(vm, to) }
        host("projects/{host}/{project}") { _, vm, to, entry -> ProjectThreadsScreen(signedIn, vm, entry.arguments?.getString("project").orEmpty(), to) }
        // New Thread: its project, when one was picked, is the "project" argument.
        host("new/{host}", optional = "project") { hostId, vm, to, entry -> NewThreadScreen(app, signedIn, vm, hostId, entry.arguments?.getString("project"), to) }
        host("projectsettings/{host}/{project}") { _, vm, to, entry -> ProjectSettingsScreen(app.store, signedIn, vm, entry.arguments?.getString("project").orEmpty(), to) }
        host("addproject/{host}") { _, vm, to, _ -> AddProjectScreen(signedIn, vm, to) }
        // At Software Update when "page" says so, as the update alert opens it.
        host("hostsettings/{host}", optional = "page") { _, vm, to, entry -> HostSettingsScreen(signedIn, vm, entry.arguments?.getString("page"), to) }
        host("hostsettings/{host}/usage") { _, vm, to, _ -> HostUsageScreen(signedIn, vm, to) }
        host("hostsettings/{host}/sharing") { _, vm, to, _ -> HostSharingScreen(signedIn, vm, to) }
        host("hostsettings/{host}/providers") { _, vm, to, _ -> HostProvidersScreen(signedIn, vm, to) }
        host("hostsettings/{host}/modules") { _, vm, to, _ -> HostModulesScreen(signedIn, vm, to) }
        host("hostsettings/{host}/mcp") { _, vm, to, _ -> HostMcpScreen(signedIn, vm, to) }
        host("hostsettings/{host}/instructions") { _, vm, to, _ -> HostInstructionsScreen(signedIn, vm, to) }
        host("hostsettings/{host}/automations") { _, vm, to, _ -> HostAutomationsScreen(app.store, signedIn, vm, to) }
        host("hostsettings/{host}/housekeeping") { _, vm, to, _ -> HostHousekeepingScreen(signedIn, vm, to) }
        host("thread/{host}/{thread}") { hostId, vm, to, entry ->
            val threadId = entry.arguments?.getString("thread") ?: return@host
            // A box, so the thread's changes lie over its conversation.
            Box { ConversationScreen(app, vm, to, threadId, clientId) }
        }
        host("hostterminal/{host}/{terminal}") { _, vm, to, entry ->
            HostTerminalScreen(app.store, vm.terminals, entry.arguments?.getString("terminal") ?: return@host, to::back)
        }
        composable("settings") { SettingsScreen(app, signedIn, onBack = { nav.popBackStack() }, onOpen = { nav.navigate("settings/$it") }) }
        composable("settings/profile") { ProfileScreen(app, signedIn, onBack = { nav.popBackStack() }) }
        composable("settings/usage") { AccountUsageScreen(signedIn, onBack = { nav.popBackStack() }) { nav.navigate("hostsettings/$it/usage") } }
        composable("settings/sessions") { SessionsScreen(signedIn, onBack = { nav.popBackStack() }) }
        composable("settings/apps") { AppsScreen(signedIn, onBack = { nav.popBackStack() }) }
        composable("settings/tokens") { TokensScreen(app, signedIn, onBack = { nav.popBackStack() }) }
        composable("settings/devices") { DevicesScreen(app, signedIn, onBack = { nav.popBackStack() }) }
        composable("settings/channels") { ChannelsScreen(signedIn, onBack = { nav.popBackStack() }) }
        composable("settings/muted") { MutedScreen(signedIn, onBack = { nav.popBackStack() }) }
        // The whole server's, for an administrator; the server refuses anyone else who finds the way here.
        val admin = AdminRoutes(nav, openHost)
        composable("settings/admin") { AdministrationScreen(admin) }
        composable("settings/admin/overview") { AdminOverviewScreen(signedIn, admin) }
        composable("settings/admin/accounts") { AccountsScreen(app, signedIn, admin) }
        composable("settings/admin/accounts/{user}") { entry -> AccountDetailScreen(app, signedIn, entry.arguments?.getString("user").orEmpty(), admin) }
        composable("settings/admin/hosts") { AdminHostsScreen(signedIn, admin) }
        composable("settings/admin/hosts/{host}") { entry -> AdminHostScreen(app, signedIn, entry.arguments?.getString("host").orEmpty(), admin) }
        composable("settings/admin/housekeeping") { HousekeepingScreen(signedIn, admin) }
        composable("settings/admin/geoip") { GeoIpScreen(signedIn, admin) }
        composable("settings/admin/mcp") { McpEndpointScreen(signedIn, admin) }
    }
    BatteryPrompt(app)
}

private const val SET_UP = "https://github.com/Alex4386/inaba#try-it"
private const val REPOSITORY = "https://github.com/Alex4386/inaba"
private const val PRIVACY = "$REPOSITORY/blob/main/docs/YOKE-PRIVACY.md"
private const val SUPPORT = "$REPOSITORY/issues"

/**
 * The sign-in: the server, then its own sign-in page in the browser, which offers whatever the server does and hands
 * the app back a code; or, on Android alone, a code to approve on another device (SignInView.swift).
 */
@Composable
private fun SignInScreen(app: YokeApp, activity: MainActivity) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val device: DeviceSignIn = viewModel()
    val deviceServer by device.server.collectAsState()
    deviceServer?.let {
        DeviceSignInScreen(device, it)
        return
    }
    var typed by rememberSaveable { mutableStateOf(app.store.pendingServer ?: "") }
    var problem by remember { mutableStateOf<String?>(null) }
    // Which of the two ways is checking the server, or null.
    var busy by remember { mutableStateOf<Boolean?>(null) }
    val finishing by activity.signInProblem.collectAsState()
    val reason by app.signedOutReason.collectAsState()
    val tooOld = remember { webViewTooOld(context) }
    // The launcher's icon as the home screen draws it: adaptive, so not a resource a painter reads.
    val icon = remember { runCatching { context.packageManager.getApplicationIcon(context.packageName).toBitmap(192, 192).asImageBitmap() }.getOrNull() }
    val badServer = stringResource(R.string.sign_in_bad_server)
    val browse = { url: String -> runCatching { CustomTabsIntent.Builder().build().launchUrl(context, url.toUri()) }; Unit }
    val go = go@{ inBrowser: Boolean ->
        if (typed.isBlank() || busy != null) return@go
        activity.signInProblem.value = null
        val server = runCatching { Libinaba.serverURL(typed) }.getOrNull()
        if (server == null) {
            problem = badServer
            return@go
        }
        problem = null
        busy = inBrowser
        scope.launch {
            try {
                val why = SignIn.whyNot(app, server)
                if (why != null) problem = why else if (inBrowser) SignIn.begin(context, app, server) else device.start(server)
            } finally {
                busy = null
            }
        }
    }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { if (typed.isEmpty()) runCatching { focus.requestFocus() } }
    val error = problem ?: finishing
    // Felt as well as read, as the iPhone's error feedback.
    val haptics = LocalHapticFeedback.current
    LaunchedEffect(error) { if (error != null) haptics.performHapticFeedback(HapticFeedbackType.Reject) }
    Scaffold(topBar = { TopAppBar(title = { Text(stringResource(R.string.sign_in)) }) }) { padding ->
        // Centred, and scrolling when the keyboard leaves it no room.
        BoxWithConstraints(Modifier.fillMaxSize().padding(padding).imePadding()) {
            Column(
                Modifier.verticalScroll(rememberScrollState()).heightIn(min = maxHeight).fillMaxWidth().padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
            ) {
                // What yoke is, for someone who has just installed it: it needs a server, and where to get one.
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    icon?.let { Image(it, null, Modifier.size(80.dp)) }
                    Text(stringResource(R.string.sign_in_connects), style = MaterialTheme.typography.bodyLarge, textAlign = TextAlign.Center)
                    TextButton(onClick = { browse(SET_UP) }) { Text(stringResource(R.string.sign_in_set_up), textAlign = TextAlign.Center) }
                }
                reason?.let { Notice(Icons.Outlined.NoAccounts, it, MaterialTheme.colorScheme.onSurface) }
                OutlinedTextField(
                    value = typed,
                    onValueChange = { typed = it },
                    label = { Text(stringResource(R.string.server)) },
                    placeholder = { Text("inaba.example.com") },
                    singleLine = true,
                    isError = problem != null,
                    supportingText = { Text(stringResource(R.string.sign_in_address_detail)) },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go, autoCorrectEnabled = false),
                    keyboardActions = KeyboardActions(onGo = { go(!tooOld) }),
                    modifier = Modifier.fillMaxWidth().focusRequester(focus),
                )
                Text(
                    stringResource(if (tooOld) R.string.sign_in_browser_too_old else R.string.sign_in_token_detail),
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                error?.let { Notice(Icons.Filled.Warning, it, MaterialTheme.colorScheme.error) }
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    val signingIn = stringResource(R.string.signing_in)
                    val wait = @Composable { CircularProgressIndicator(Modifier.size(18.dp).semantics { contentDescription = signingIn }, strokeWidth = 2.dp) }
                    if (!tooOld) {
                        Button(onClick = { go(true) }, enabled = typed.isNotBlank() && busy == null, modifier = Modifier.fillMaxWidth()) {
                            if (busy == true) wait() else Text(stringResource(R.string.sign_in))
                        }
                    }
                    val other = @Composable { if (busy == false) wait() else Text(stringResource(R.string.sign_in_other_device)) }
                    if (tooOld) {
                        Button(onClick = { go(false) }, enabled = typed.isNotBlank() && busy == null, modifier = Modifier.fillMaxWidth()) { other() }
                    } else {
                        OutlinedButton(onClick = { go(false) }, enabled = typed.isNotBlank() && busy == null, modifier = Modifier.fillMaxWidth()) { other() }
                    }
                }
                TextButton(onClick = { browse(PRIVACY) }, modifier = Modifier.align(Alignment.CenterHorizontally)) { Text(stringResource(R.string.privacy_policy)) }
            }
        }
    }
}

/** A line of the sign-in that came by itself, why the app signed out or what went wrong: with its mark, and said aloud as it appears. */
@Composable
private fun Notice(icon: ImageVector, text: String, color: Color) {
    Row(
        Modifier.fillMaxWidth().semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, null, tint = color)
        Text(text, color = color, style = MaterialTheme.typography.bodyMedium)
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

/** Whether a key just pressed is a shortcut's: Ctrl with the key, where the iPhone app's commands have Command, and Shift only where asked. */
internal fun KeyEvent.isShortcut(key: Key, shift: Boolean = false): Boolean =
    type == KeyEventType.KeyDown && isCtrlPressed && !isAltPressed && isShiftPressed == shift && this.key == key

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun Screen(
    title: String,
    onBack: (() -> Unit)? = null,
    actions: @Composable () -> Unit = {},
    // Settings' grouped rows are the surface's color, so they sit on a container of their own.
    background: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.surface,
    fab: @Composable () -> Unit = {},
    bottomBar: @Composable () -> Unit = {},
    content: @Composable (PaddingValues) -> Unit,
) {
    val scroll = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    Scaffold(
        modifier = Modifier.nestedScroll(scroll.nestedScrollConnection),
        containerColor = background,
        floatingActionButton = fab,
        bottomBar = bottomBar,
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

@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun SettingsScreen(app: YokeApp, inaba: Inaba, onBack: () -> Unit, onOpen: (String) -> Unit) {
    val context = LocalContext.current
    val user by app.user.collectAsState()
    LaunchedEffect(Unit) { app.refreshUser() }
    val scope = rememberCoroutineScope()
    var mode by remember { mutableStateOf(app.store.pushMode) }
    val problem by Push.problem.collectAsState()
    var restricted by remember { mutableStateOf(Push.batteryRestricted(context)) }
    var promotionOff by remember { mutableStateOf(LiveUpdates.promotionOff(context)) }
    // Whether the system lets the app post any: off there, no way of getting them shows one.
    var allowed by remember { mutableStateOf(NotificationManagerCompat.from(context).areNotificationsEnabled()) }
    // Whether the server sends to the apps through FCM (push.relay.enable); null until it has said.
    var offered by remember { mutableStateOf<Boolean?>(null) }
    var serverVersion by remember { mutableStateOf("") }
    LaunchedEffect(inaba) {
        serverVersion = runCatching { inaba.auth.getConfig(Server.GetConfigRequest.getDefaultInstance()).getOrThrow().version }.getOrDefault("")
    }
    // Asked each time the app comes to the front, as the server's operator may have turned them on since.
    LifecycleEventEffect(Lifecycle.Event.ON_START) {
        if (Relay.available) {
            scope.launch {
                offered = runCatching { inaba.notifications.getPushConfig(Server.GetPushConfigRequest.getDefaultInstance()).getOrThrow() }.getOrNull()?.let { it.relayEnabled && it.relayKey.isNotEmpty() } ?: offered
            }
        }
    }
    var agentLanguage by remember { mutableStateOf(app.store.agentLanguage) }
    val browse = { url: String -> runCatching { CustomTabsIntent.Builder().build().launchUrl(context, url.toUri()) }; Unit }
    var terminalTheme by remember { mutableStateOf(app.store.terminalTheme) }
    var hapticFeedback by remember { mutableStateOf(app.store.hapticFeedback) }
    // Only where the device can be felt, as iOS shows it only on an iPhone.
    val canVibrate = remember { Haptics.vibrator(context) != null }
    var pickingTheme by remember { mutableStateOf(false) }
    val themes = listOf(
        TerminalTheme.GLOBAL to R.string.theme_follow_global, TerminalTheme.SYSTEM to R.string.theme_system,
        TerminalTheme.LIGHT to R.string.theme_light, TerminalTheme.DARK to R.string.theme_dark,
    )
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        restricted = Push.batteryRestricted(context)
        promotionOff = LiveUpdates.promotionOff(context)
        allowed = NotificationManagerCompat.from(context).areNotificationsEnabled()
    }
    // The connection kept in the background: the system's own prompt to let it run, after notifications are allowed.
    val askBattery = {
        if (app.store.pushMode == PushMode.DIRECT && Push.batteryRestricted(context)) {
            app.store.batteryAsked = true
            context.startActivity(Push.batteryRequest(context))
        }
    }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        allowed = it
        askBattery()
    }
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
            // The account first, as the system's Settings opens on its own. Before the server has said who it is, the
            // server and the way out alone.
            val u = user
            if (u != null) item { ProfileRow(inaba, u, ListItemDefaults.segmentedShapes(0, 2)) { onOpen("profile") } }
            item {
                SegmentedListItem(
                    shapes = ListItemDefaults.segmentedShapes(if (u != null) 1 else 0, 2),
                    supportingContent = { Text(serverName(inaba.server)) },
                ) { Text(stringResource(R.string.server)) }
            }
            if (u == null) {
                item { SignOutRow(app, ListItemDefaults.segmentedShapes(1, 2)) }
            } else {
                item { Header(stringResource(R.string.security)) }
                item {
                    // How the account signs in is changed on the server's website, not here: the arrow says it leaves the app.
                    SegmentedListItem(
                        onClick = { browse("${inaba.server}/ui/") },
                        shapes = ListItemDefaults.segmentedShapes(0, 4),
                        leadingContent = { Icon(Icons.Outlined.Password, null) },
                        trailingContent = { Icon(Icons.AutoMirrored.Outlined.OpenInNew, null) },
                    ) { Text(stringResource(R.string.password_and_sign_in)) }
                }
                item { EntryRow(stringResource(R.string.signed_in_browsers), Icons.Outlined.Devices, ListItemDefaults.segmentedShapes(1, 4)) { onOpen("sessions") } }
                item { EntryRow(stringResource(R.string.signed_in_apps), Icons.Outlined.Apps, ListItemDefaults.segmentedShapes(2, 4)) { onOpen("apps") } }
                item { EntryRow(stringResource(R.string.api_tokens), Icons.Outlined.Key, ListItemDefaults.segmentedShapes(3, 4)) { onOpen("tokens") } }
                item { Footer(stringResource(if (u.oidc) R.string.security_oidc_detail else R.string.security_password_detail)) }
                // Every host the account uses, added up.
                item { Box(Modifier.padding(top = 8.dp)) { EntryRow(stringResource(R.string.usage), Icons.Outlined.BarChart) { onOpen("usage") } } }
            }
            item { Header(stringResource(R.string.notifications)) }
            itemsIndexed(modes) { i, (m, title, detail) ->
                // Not where it cannot be: the server sends none to the apps, and the row says so in place of what it is.
                val refused = m == PushMode.RELAY && offered == false
                SegmentedListItem(
                    selected = mode == m,
                    onClick = { choose(m) },
                    enabled = !refused,
                    shapes = ListItemDefaults.segmentedShapes(i, modes.size),
                    supportingContent = (if (refused) R.string.relay_not_offered else detail)?.let { { Text(stringResource(it)) } },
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
            // A way is chosen and the system shows none of it: where to turn them on.
            if (mode != PushMode.OFF && !allowed) {
                item {
                    SegmentedListItem(
                        onClick = { Push.notificationSettings(context) },
                        shapes = ListItemDefaults.segmentedShapes(0, 1),
                        supportingContent = { Text(stringResource(R.string.notifications_denied)) },
                        trailingContent = { Icon(Icons.AutoMirrored.Outlined.OpenInNew, null) },
                        modifier = Modifier.padding(top = 8.dp),
                    ) { Text(stringResource(R.string.turn_on_in_settings)) }
                }
            }
            if (mode == PushMode.RELAY && problem != null) {
                item {
                    Column(Modifier.padding(8.dp)) {
                        Text(problem!!, color = MaterialTheme.colorScheme.error)
                        TextButton(onClick = { Push.apply(app) }) { Text(stringResource(R.string.try_again)) }
                    }
                }
            } else if (mode == PushMode.RELAY && allowed) {
                item { Footer(stringResource(R.string.push_sealed_detail)) }
            }
            // Who else gets them, and what is kept quiet (DevicesView, ChannelsView, MutedView).
            item {
                Box(Modifier.padding(top = 8.dp)) {
                    Group(
                        listOf(
                            { EntryRow(stringResource(R.string.devices), Icons.Outlined.Smartphone, it) { onOpen("devices") } },
                            { EntryRow(stringResource(R.string.channels), Icons.Outlined.NotificationsActive, it) { onOpen("channels") } },
                            { EntryRow(stringResource(R.string.muted), Icons.Outlined.NotificationsOff, it) { onOpen("muted") } },
                        ),
                    )
                }
            }
            item { Header(stringResource(R.string.language)) }
            item {
                val own = stringResource(R.string.language_tag)
                Group(
                    listOfNotNull(
                        // The app's own language is the system's to set, per app, from Android 13; before it the app follows the phone's.
                        if (Build.VERSION.SDK_INT >= 33) {
                            { shapes ->
                                SegmentedListItem(
                                    onClick = { runCatching { context.startActivity(Intent(Settings.ACTION_APP_LOCALE_SETTINGS, Uri.parse("package:${context.packageName}"))) } },
                                    shapes = shapes,
                                    leadingContent = { Icon(Icons.Outlined.Language, null) },
                                    trailingContent = { Value(Locale.forLanguageTag(own).let { it.getDisplayName(it) }, Icons.AutoMirrored.Outlined.OpenInNew) },
                                ) { Text(stringResource(R.string.language)) }
                            }
                        } else {
                            null
                        },
                        { shapes ->
                            val picks = buildList {
                                add(Pick("interface", stringResource(R.string.same_as_yoke)))
                                add(Pick("auto", stringResource(R.string.whatever_i_write_in)))
                                for ((tag, name) in AGENT_LANGUAGES) add(Pick(tag, name))
                            }
                            PickerRow(stringResource(R.string.agent_language), agentLanguage, picks, shapes) {
                                agentLanguage = it
                                app.store.agentLanguage = it
                            }
                        },
                    ),
                )
            }
            item { Footer(stringResource(if (Build.VERSION.SDK_INT >= 33) R.string.app_language_detail else R.string.agent_language_detail)) }
            item { Header(stringResource(R.string.appearance)) }
            item {
                SegmentedListItem(
                    onClick = { pickingTheme = true },
                    shapes = ListItemDefaults.segmentedShapes(0, 1),
                    leadingContent = { Icon(Icons.Outlined.Terminal, null) },
                    supportingContent = { Text(stringResource(themes.first { it.first == terminalTheme }.second)) },
                ) { Text(stringResource(R.string.terminal_theme)) }
            }
            if (canVibrate) {
                item { Header(stringResource(R.string.haptics)) }
                item { SwitchRow(stringResource(R.string.haptic_feedback), hapticFeedback, ListItemDefaults.segmentedShapes(0, 1)) { hapticFeedback = it; app.store.hapticFeedback = it } }
                item { Footer(stringResource(R.string.haptic_feedback_detail)) }
            }
            item { Header(stringResource(R.string.about)) }
            item {
                // A page of the project's own, in the browser: the arrow says it leaves the app.
                val link = { title: Int, url: String ->
                    val row: SheetRow = { shapes ->
                        SegmentedListItem(onClick = { browse(url) }, shapes = shapes, trailingContent = { Icon(Icons.AutoMirrored.Outlined.OpenInNew, null) }) { Text(stringResource(title)) }
                    }
                    row
                }
                Group(
                    listOfNotNull(
                        { ValueRow(stringResource(R.string.app_version), it) { Plain("${BuildConfig.VERSION_NAME} (${BuildConfig.VERSION_CODE})") } },
                        if (serverVersion.isEmpty()) null else ({ ValueRow(stringResource(R.string.server_version), it) { Plain(serverVersion) } }),
                        link(R.string.source_code, REPOSITORY),
                        link(R.string.license, "$REPOSITORY/blob/main/LICENSE"),
                        link(R.string.third_party_notices, "$REPOSITORY/blob/main/THIRD_PARTY_NOTICES.txt"),
                        link(R.string.privacy_policy, PRIVACY),
                        link(R.string.support, SUPPORT),
                    ),
                )
            }
            // The server's own, at the foot and for administrators alone (SettingsView's Administration).
            if (u?.admin == true) {
                item {
                    Box(Modifier.padding(top = 16.dp)) { EntryRow(stringResource(R.string.administration), Icons.Outlined.AdminPanelSettings, ListItemDefaults.segmentedShapes(0, 1)) { onOpen("admin") } }
                }
            }
            item { Box(Modifier.padding(bottom = 24.dp)) }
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
    val check = { show = app.store.pushMode == PushMode.DIRECT && !app.store.batteryAsked && Push.batteryRestricted(context) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { check() }
    // Turned on by allowing the system's prompt: the connection is chosen after the app is back in front.
    val turnedOn by Push.turnedOn.collectAsState()
    LaunchedEffect(turnedOn) { check() }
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
