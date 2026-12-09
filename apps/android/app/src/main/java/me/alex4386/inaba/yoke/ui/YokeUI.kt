package me.alex4386.inaba.yoke.ui

import android.Manifest
import android.content.pm.PackageManager
import android.os.Build
import android.text.format.DateUtils
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Settings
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
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.MainActivity
import me.alex4386.inaba.yoke.PushMode
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.SignIn
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.notify.Push
import me.alex4386.inaba.yoke.notify.Relay

@Composable
fun YokeUI(app: YokeApp, activity: MainActivity) {
    val inaba by app.inaba.collectAsState()
    val signedIn = inaba
    if (signedIn == null) {
        SignInScreen(app, activity)
        return
    }
    val nav = rememberNavController()
    NavHost(nav, startDestination = "hosts") {
        composable("hosts") {
            HostsScreen(signedIn, onHost = { nav.navigate("threads/${it.id}") }, onSettings = { nav.navigate("settings") })
        }
        composable("threads/{host}") { entry ->
            val hostId = entry.arguments?.getString("host") ?: return@composable
            ThreadsScreen(signedIn, hostId, onBack = { nav.popBackStack() }, onThread = { activity.openThread(hostId, it.id) })
        }
        composable("settings") { SettingsScreen(app, onBack = { nav.popBackStack() }) }
    }
    BatteryPrompt(app)
}

@Composable
private fun SignInScreen(app: YokeApp, activity: MainActivity) {
    val context = LocalContext.current
    var typed by rememberSaveable { mutableStateOf(app.store.pendingServer ?: "") }
    var problem by remember { mutableStateOf<String?>(null) }
    val finishing by activity.signInProblem.collectAsState()
    val badServer = stringResource(R.string.sign_in_bad_server)
    val go = {
        val server = runCatching { Libinaba.serverURL(typed) }.getOrNull()
        if (server == null) {
            problem = badServer
        } else {
            problem = null
            SignIn.begin(context, app, server)
        }
    }
    Scaffold { padding ->
        Column(
            Modifier.fillMaxSize().padding(padding).imePadding().padding(24.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp, Alignment.CenterVertically),
        ) {
            Text(stringResource(R.string.app_name), style = MaterialTheme.typography.displaySmall)
            Text(stringResource(R.string.sign_in_explain), style = MaterialTheme.typography.bodyLarge)
            OutlinedTextField(
                value = typed,
                onValueChange = { typed = it },
                label = { Text(stringResource(R.string.server)) },
                placeholder = { Text("inaba.example.com") },
                singleLine = true,
                isError = problem != null,
                supportingText = (problem ?: finishing)?.let { { Text(it) } },
                keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go, autoCorrectEnabled = false),
                keyboardActions = KeyboardActions(onGo = { go() }),
                modifier = Modifier.fillMaxWidth(),
            )
            Button(onClick = go, enabled = typed.isNotBlank(), modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.sign_in))
            }
        }
    }
}

/** Loads with load() on first show, and again when pulled. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun <T> Loaded(load: suspend () -> List<T>, padding: PaddingValues, empty: String, row: @Composable (T) -> Unit) {
    var items by remember { mutableStateOf<List<T>?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var tries by remember { mutableIntStateOf(0) }
    LaunchedEffect(tries) {
        try {
            items = load()
            problem = null
        } catch (e: Exception) {
            problem = e.message ?: e.toString()
        }
        refreshing = false
    }
    // Back from the browser or another app: what is listed may have moved on.
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { if (items != null) tries++ }
    PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
        val list = items
        when {
            list == null && problem == null -> LoadingIndicator(Modifier.align(Alignment.Center))
            list.isNullOrEmpty() -> LazyColumn(Modifier.fillMaxSize()) {
                item { Text(problem ?: empty, Modifier.fillMaxWidth().padding(24.dp), style = MaterialTheme.typography.bodyLarge) }
            }
            else -> LazyColumn(Modifier.fillMaxSize()) {
                problem?.let { item { Text(it, Modifier.padding(horizontal = 16.dp), color = MaterialTheme.colorScheme.error) } }
                items(list) { row(it) }
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun Screen(
    title: String,
    onBack: (() -> Unit)? = null,
    actions: @Composable () -> Unit = {},
    // Settings' grouped rows are the surface's color, so they sit on a container of their own.
    background: androidx.compose.ui.graphics.Color = MaterialTheme.colorScheme.surface,
    content: @Composable (PaddingValues) -> Unit,
) {
    val scroll = TopAppBarDefaults.exitUntilCollapsedScrollBehavior()
    Scaffold(
        modifier = Modifier.nestedScroll(scroll.nestedScrollConnection),
        containerColor = background,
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
private fun HostsScreen(inaba: Inaba, onHost: (Server.Host) -> Unit, onSettings: () -> Unit) {
    Screen(
        stringResource(R.string.hosts),
        actions = { IconButton(onClick = onSettings) { Icon(Icons.Outlined.Settings, stringResource(R.string.settings)) } },
    ) { padding ->
        Loaded(
            load = { inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList },
            padding = padding,
            empty = stringResource(R.string.no_hosts),
        ) { host ->
            ListItem(
                onClick = { onHost(host) },
                supportingContent = { Text(stringResource(if (host.online) R.string.online else R.string.offline)) },
                leadingContent = { Icon(Icons.Outlined.Computer, null) },
            ) { Text(host.name) }
        }
    }
}

@Composable
private fun ThreadsScreen(inaba: Inaba, hostId: String, onBack: () -> Unit, onThread: (Host.Thread) -> Unit) {
    Screen(stringResource(R.string.threads), onBack = onBack) { padding ->
        Loaded(
            load = { inaba.threads(hostId).listThreads(Host.ListThreadsRequest.getDefaultInstance()).getOrThrow().threadsList.sortedByDescending { it.updatedAt.seconds } },
            padding = padding,
            empty = stringResource(R.string.no_threads),
        ) { thread ->
            val status = when {
                thread.status == Host.ThreadStatus.THREAD_STATUS_WAITING || thread.waitingForCount > 0 -> stringResource(R.string.needs_you)
                thread.status == Host.ThreadStatus.THREAD_STATUS_RUNNING -> thread.activity.ifEmpty { stringResource(R.string.working) }
                else -> DateUtils.getRelativeTimeSpanString(thread.updatedAt.seconds * 1000).toString()
            }
            ListItem(
                onClick = { onThread(thread) },
                supportingContent = { Text(status, maxLines = 1) },
            ) { Text(thread.title.ifEmpty { stringResource(R.string.new_thread) }, maxLines = 2) }
        }
    }
}

@Composable
private fun SettingsScreen(app: YokeApp, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var mode by remember { mutableStateOf(app.store.pushMode) }
    val problem by Push.problem.collectAsState()
    var restricted by remember { mutableStateOf(Push.batteryRestricted(context)) }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { restricted = Push.batteryRestricted(context) }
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
            if (mode == PushMode.RELAY && problem != null) {
                item { Text(problem!!, Modifier.padding(8.dp), color = MaterialTheme.colorScheme.error) }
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
}

@Composable
private fun Header(text: String) {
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
