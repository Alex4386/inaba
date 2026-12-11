package me.alex4386.inaba.yoke.ui

import androidx.compose.runtime.retain.retain
import kotlinx.coroutines.CancellationException
import me.alex4386.inaba.yoke.Problem
import android.net.Uri
import android.text.format.DateUtils
import androidx.activity.compose.BackHandler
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.automirrored.outlined.Sort
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.UnfoldMore
import androidx.compose.material.icons.outlined.AccountTree
import androidx.compose.material.icons.outlined.AdminPanelSettings
import androidx.compose.material.icons.outlined.AutoFixHigh
import androidx.compose.material.icons.outlined.CleaningServices
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.People
import androidx.compose.material.icons.outlined.PersonRemove
import androidx.compose.material.icons.outlined.Place
import androidx.compose.material.icons.outlined.Speed
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.navigation.NavController
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import java.text.NumberFormat
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.AccountSort
import me.alex4386.inaba.yoke.thread.MIN_PASSWORD
import me.alex4386.inaba.yoke.thread.MeterLevel
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.accountsListed
import me.alex4386.inaba.yoke.thread.bytes
import me.alex4386.inaba.yoke.thread.meterLevel
import me.alex4386.inaba.yoke.thread.ownedHosts
import me.alex4386.inaba.yoke.thread.randomPassword
import me.alex4386.inaba.yoke.thread.share
import me.alex4386.inaba.yoke.thread.shownName
import me.alex4386.inaba.yoke.thread.validPassword

// The server's administration, for administrators: one row at the foot of Settings, its pages behind it. Inaba Yoke's
// AdministrationView (SettingsView.swift) and Admin/AdminOverviewView.swift, AccountsView.swift, AccountDetailView.swift
// and HousekeepingView.swift; every host of the server is in AdminHostsScreen.kt. Sheets and pushed views there; routes
// under settings/admin here, a form taking its list's place as a project's settings pages do.

/** Where administration's screens lead: every route under settings/admin is written here and in YokeUI's NavHost. */
internal class AdminRoutes(private val nav: NavController, private val openHost: (String) -> Unit) {
    fun back() {
        nav.popBackStack()
    }

    /** One of administration's own lists: overview, accounts, hosts, housekeeping, geoip, mcp. */
    fun page(name: String) = nav.navigate("settings/admin/$name")
    fun account(id: String) = nav.navigate("settings/admin/accounts/${Uri.encode(id)}")
    fun host(id: String) = nav.navigate("settings/admin/hosts/${Uri.encode(id)}")
    fun addHost() = nav.navigate("addhost")

    /** A host's threads, leaving Settings for them (onOpenHost). */
    fun workspace(hostId: String) = openHost(hostId)
}

/** Every host of the server, others' personal ones too: what an administrator's lists ask for. */
internal val EVERY_HOST: Server.ListHostsRequest = Server.ListHostsRequest.newBuilder().setAll(true).build()

/** What an administrator can allow an account to do, with what each is called (Permissions.all). */
private val PERMISSIONS = listOf(
    Triple(Server.Permission.PERMISSION_MANAGE_HOSTS, R.string.perm_manage_hosts, R.string.perm_manage_hosts_detail),
    Triple(Server.Permission.PERMISSION_MANAGE_PROJECTS, R.string.perm_manage_projects, R.string.perm_manage_projects_detail),
    Triple(Server.Permission.PERMISSION_THREADS_ANYWHERE, R.string.perm_threads_anywhere, R.string.perm_threads_anywhere_detail),
    Triple(Server.Permission.PERMISSION_AUTOMATIONS, R.string.automations, R.string.perm_automations_detail),
    Triple(Server.Permission.PERMISSION_HOST_SETTINGS, R.string.host_settings, R.string.perm_host_settings_detail),
    Triple(Server.Permission.PERMISSION_HOUSEKEEPING, R.string.housekeeping, R.string.perm_housekeeping_detail),
)

private fun LazyListScope.gap() = item { Spacer(Modifier.height(16.dp)) }

private fun count(n: Int): String = NumberFormat.getIntegerInstance().format(n)

/** Reads again every so often while the screen is up, and not while the app is away. */
@Composable
internal fun Every(ms: Long, key: Any? = Unit, read: suspend () -> Unit) {
    val lifecycle = LocalLifecycleOwner.current
    LaunchedEffect(key) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) {
            while (true) {
                read()
                delay(ms)
            }
        }
    }
}

/**
 * One of administration's screens: on its way or why it did not come until it is read, then its rows, pulled to read
 * again; a later read that fails says so over what was read (loading in Shared.swift). Grouped rows sit on settings'
 * container; a plain list, as Accounts and Hosts are, on the surface.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AdminScreen(
    title: String, onBack: () -> Unit, loaded: Boolean, error: String?, load: suspend () -> Unit,
    grouped: Boolean = true, actions: @Composable () -> Unit = {}, rows: LazyListScope.() -> Unit,
) {
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    val background = if (grouped) MaterialTheme.colorScheme.surfaceContainer else MaterialTheme.colorScheme.surface
    Screen(title, onBack = onBack, actions = actions, background = background) { padding ->
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                refreshing = true
                scope.launch { load() }.invokeOnCompletion { refreshing = false }
            },
            modifier = Modifier.padding(padding).fillMaxSize(),
        ) {
            when {
                // In a list, so it can be pulled to read again.
                !loaded -> LazyColumn(Modifier.fillMaxSize()) { item { Box(Modifier.fillParentMaxSize()) { Unread(error) { scope.launch { load() } } } } }
                grouped -> SettingsList(PaddingValues(), rows)
                else -> LazyColumn(Modifier.fillMaxSize(), content = rows)
            }
            if (loaded) error?.let { ProblemBanner(it, Modifier.align(Alignment.BottomCenter)) }
        }
    }
}

/** A figure that leads to the list it counts. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun LinkRow(label: String, value: String, shapes: ListItemShapes, onClick: () -> Unit) {
    SegmentedListItem(onClick = onClick, shapes = shapes, trailingContent = { Value(value, Icons.AutoMirrored.Filled.KeyboardArrowRight) }) { Text(label) }
}

/** Administration's pages (AdministrationView). */
@Composable
internal fun AdministrationScreen(to: AdminRoutes) {
    Screen(stringResource(R.string.administration), onBack = to::back, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        SettingsList(padding) {
            item {
                Group(listOf(
                    { EntryRow(stringResource(R.string.overview), Icons.Outlined.Speed, it) { to.page("overview") } },
                    { EntryRow(stringResource(R.string.accounts), Icons.Outlined.People, it) { to.page("accounts") } },
                    { EntryRow(stringResource(R.string.hosts), Icons.Outlined.Dns, it) { to.page("hosts") } },
                    { EntryRow(stringResource(R.string.housekeeping), Icons.Outlined.CleaningServices, it) { to.page("housekeeping") } },
                    { EntryRow(stringResource(R.string.geoip), Icons.Outlined.Place, it) { to.page("geoip") } },
                    { EntryRow(stringResource(R.string.mcp_connections), Icons.Outlined.Hub, it) { to.page("mcp") } },
                ))
            }
        }
    }
}

// Overview

/** A host's system as it is now; null when it did not say. */
private suspend fun systemOf(inaba: Inaba, hostId: String): Host.SystemInfo? {
    var info: Host.SystemInfo? = null
    attempt({}) { info = inaba.system(hostId).getSystemInfo(Host.GetSystemInfoRequest.getDefaultInstance()).getOrThrow() }
    return info
}

/** The server at a glance: hosts up, threads running, accounts and how they sign in, and each host's load (AdminOverviewView). */
@Composable
internal fun AdminOverviewScreen(inaba: Inaba, to: AdminRoutes) {
    var hosts by remember { mutableStateOf<List<Server.Host>?>(null) }
    var users by remember { mutableStateOf<List<Server.User>>(emptyList()) }
    var systems by remember { mutableStateOf<Map<String, Host.SystemInfo>>(emptyMap()) }
    var error by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            hosts = inaba.hosts.listHosts(EVERY_HOST).getOrThrow().hostsList
            error = null
        }
        attempt({}) { users = inaba.admin.listUsers(Server.ListUsersRequest.getDefaultInstance()).getOrThrow().usersList }
        // Afresh, so a host gone offline drops its last reading.
        val online = hosts.orEmpty().filter { it.online }
        systems = coroutineScope { online.map { h -> async { h.id to systemOf(inaba, h.id) } }.awaitAll() }.mapNotNull { (id, info) -> info?.let { id to it } }.toMap()
    }
    Every(HOSTS_EVERY) { load() }
    val all = hosts
    AdminScreen(stringResource(R.string.overview), to::back, all != null, error, load) {
        if (all == null) return@AdminScreen
        val online = all.count { it.online }
        val never = all.count { !it.online && !it.hasLastSeen() }
        val password = users.filter { !it.oidc }
        val twoStep = password.count { it.totp }
        item {
            Group(listOf(
                // The two counts that have a list each lead to it.
                { LinkRow(stringResource(R.string.hosts_online), "$online / ${all.size}", it) { to.page("hosts") } },
                { ValueRow(stringResource(R.string.threads_running), it) { Plain(count(systems.values.sumOf { s -> s.threadsRunning })) } },
                { LinkRow(stringResource(R.string.accounts), count(users.size), it) { to.page("accounts") } },
                { shapes ->
                    ValueRow(stringResource(R.string.two_step_sign_in), shapes) {
                        // Orange while a password account signs in without it.
                        Text(stringResource(R.string.two_step_of, twoStep, password.size), color = if (twoStep < password.size) Orange else MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                },
            ))
        }
        item { Header(stringResource(R.string.fleet)) }
        item {
            Group(listOf(
                { ValueRow(stringResource(R.string.online), it) { Plain(count(online)) } },
                { ValueRow(stringResource(R.string.offline), it) { Plain(count(all.size - online - never)) } },
                { ValueRow(stringResource(R.string.never_connected_title), it) { Plain(count(never)) } },
            ))
        }
        item { Header(stringResource(R.string.sign_in_section)) }
        item {
            Group(listOf(
                { ValueRow(stringResource(R.string.two_step_title), it) { Plain(count(twoStep)) } },
                { ValueRow(stringResource(R.string.single_sign_on_title), it) { Plain(count(users.count { u -> u.oidc })) } },
                { ValueRow(stringResource(R.string.password_only), it) { Plain(count(password.size - twoStep)) } },
            ))
        }
        item { Header(stringResource(R.string.resources)) }
        // Offline first: those are the ones to look at.
        val listed = all.sortedWith(compareBy({ it.online }, { it.name }))
        itemsIndexed(listed, key = { _, h -> h.id }) { i, h -> ResourceRow(h, systems[h.id], ListItemDefaults.segmentedShapes(i, listed.size)) { to.host(h.id) } }
    }
}

/** One host's load: CPU, memory and disk, threads working and uptime; when it was last seen if offline (ResourceRow). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ResourceRow(host: Server.Host, info: Host.SystemInfo?, shapes: ListItemShapes, onClick: () -> Unit) {
    val state = when {
        info != null -> stringResource(R.string.working_up, info.threadsRunning, uptime(info.uptimeSeconds))
        host.hasLastSeen() -> stringResource(R.string.last_seen_at, relativeTime(ThreadLog.ms(host.lastSeen)))
        else -> stringResource(if (host.online) R.string.online else R.string.never_connected)
    }
    SegmentedListItem(
        onClick = onClick, shapes = shapes, modifier = Modifier.semantics(mergeDescendants = true) {},
        leadingContent = { HostIcon(host, 32.dp) },
        supportingContent = {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text(state)
                if (info != null) {
                    Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                        Gauge(stringResource(R.string.cpu), info.cpuPercent / 100, Modifier.weight(1f))
                        Gauge(stringResource(R.string.memory), share(info.memoryUsed, info.memoryTotal) ?: 0.0, Modifier.weight(1f))
                        Gauge(stringResource(R.string.disk), share(info.diskUsed, info.diskTotal) ?: 0.0, Modifier.weight(1f))
                    }
                }
            }
        },
    ) { Text(host.name) }
}

/** How full one thing is, small: orange over three quarters, red over nine tenths. */
@Composable
private fun Gauge(title: String, share: Double, modifier: Modifier) {
    val color = when (meterLevel(share)) {
        MeterLevel.FULL -> MaterialTheme.colorScheme.error
        MeterLevel.HIGH -> Orange
        MeterLevel.FINE -> MaterialTheme.colorScheme.primary
    }
    Column(modifier) {
        Row {
            Text(title, Modifier.weight(1f), style = MaterialTheme.typography.labelSmall, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(percent(share), style = MaterialTheme.typography.labelSmall)
        }
        LinearProgressIndicator(progress = { share.coerceIn(0.0, 1.0).toFloat() }, modifier = Modifier.fillMaxWidth().padding(top = 2.dp), color = color)
    }
}

// Accounts

/** Every account on the server: who, their role, how they sign in, and the hosts they own (AccountsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AccountsScreen(app: YokeApp, inaba: Inaba, to: AdminRoutes) {
    val scope = rememberCoroutineScope()
    val me by app.user.collectAsState()
    var users by remember { mutableStateOf<List<Server.User>?>(null) }
    var owned by remember { mutableStateOf<Map<String, Int>>(emptyMap()) }
    var error by remember { mutableStateOf<String?>(null) }
    var query by rememberSaveable { mutableStateOf("") }
    var sort by rememberSaveable { mutableStateOf(AccountSort.NAME) }
    var adding by rememberSaveable { mutableStateOf(false) }
    var settingPassword by remember { mutableStateOf<Server.User?>(null) }
    var removing by remember { mutableStateOf<Server.User?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            users = inaba.admin.listUsers(Server.ListUsersRequest.getDefaultInstance()).getOrThrow().usersList
            error = null
        }
        attempt({}) { owned = ownedHosts(inaba.hosts.listHosts(EVERY_HOST).getOrThrow().hostsList) }
    }
    LaunchedEffect(Unit) { load() }
    if (adding) {
        BackHandler { adding = false }
        AddAccountPage(inaba, onBack = { adding = false }) {
            adding = false
            scope.launch { load() }
        }
        return
    }
    val all = users
    AdminScreen(
        stringResource(R.string.accounts), to::back, all != null, error, load, grouped = false,
        actions = {
            var sorting by remember { mutableStateOf(false) }
            Box {
                IconButton(onClick = { sorting = true }) { Icon(Icons.AutoMirrored.Outlined.Sort, stringResource(R.string.sort_by)) }
                DropdownMenu(sorting, { sorting = false }) {
                    for ((s, label) in listOf(AccountSort.NAME to R.string.name, AccountSort.ROLE to R.string.role, AccountSort.HOSTS to R.string.hosts_owned)) {
                        DropdownMenuItem(
                            text = { Text(stringResource(label)) },
                            onClick = {
                                sorting = false
                                sort = s
                            },
                            trailingIcon = { if (s == sort) Icon(Icons.Filled.Check, stringResource(R.string.selected)) },
                        )
                    }
                }
            }
            IconButton(onClick = { adding = true }) { Icon(Icons.Filled.Add, stringResource(R.string.add_account)) }
        },
    ) {
        val listed = accountsListed(all.orEmpty(), query, sort, owned)
        filtered(query, { query = it }, R.string.search, listed.isEmpty(), Icons.Outlined.People, R.string.accounts)
        items(listed, key = { it.id }) { u ->
            val you = u.id == me?.id
            AccountRow(
                inaba, u, you, owned[u.id] ?: 0,
                buildList {
                    // Both swiped from the end, Remove outermost, as on the iPhone.
                    if (!u.oidc) add(RowAction(R.string.set_password, Icons.Outlined.Key, swipe = true) { settingPassword = u })
                    if (!you) add(RowAction(R.string.remove_account, Icons.Outlined.PersonRemove, danger = true) { removing = u })
                },
            ) { to.account(u.id) }
        }
        item { Spacer(Modifier.height(24.dp)) }
    }
    settingPassword?.let { u -> SetPasswordSheet(inaba, u) { settingPassword = null } }
    removing?.let { u ->
        RemoveAccountDialog(u, owned[u.id] ?: 0, { removing = null }) {
            scope.launch {
                attempt({ problem = it }) { inaba.admin.deleteUser(Server.DeleteUserRequest.newBuilder().setUser(u.id).build()).getOrThrow() }
                load()
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** One account in the list: tapped, its page; swiped or held, what can be done to it (AccountRow). */
@Composable
private fun AccountRow(inaba: Inaba, user: Server.User, you: Boolean, hosts: Int, actions: List<RowAction>, onOpen: () -> Unit) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    val facts = listOfNotNull(
        stringResource(if (user.admin) R.string.admin else R.string.role_member),
        stringResource(if (user.oidc) R.string.single_sign_on else R.string.password),
        if (user.totp) stringResource(R.string.two_step) else null,
        if (hosts > 0) stringResource(R.string.hosts_count, hosts) else null,
    ).joinToString(" · ")
    SwipeActions(
        emptyList(),
        actions.filter { it.swipe }.map {
            if (it.danger) SwipeAction(it.label, it.icon, colors.error, colors.onError, it.run) else SwipeAction(it.label, it.icon, colors.primary, colors.onPrimary, it.run)
        },
    ) {
        Box {
            ListItem(
                onClick = onOpen,
                // A row with nothing to offer has no menu to hold it down for.
                onLongClick = if (actions.isNotEmpty()) ({ menu = true }) else null,
                onLongClickLabel = stringResource(R.string.more),
                leadingContent = { Avatar(inaba, user.id, user.avatarUrl, user.shownName, 40.dp) },
                supportingContent = {
                    Column {
                        Text("@${user.name}")
                        Text(facts)
                    }
                },
            ) { Text(if (you) "${user.shownName} ${stringResource(R.string.you_mark)}" else user.shownName) }
            DropdownMenu(menu, { menu = false }) {
                for (a in actions) {
                    Item(stringResource(a.label), a.icon, danger = a.danger) {
                        menu = false
                        a.run()
                    }
                }
            }
        }
    }
}

/** Asks before removing an account, saying which hosts go with it (removeAccountDialog); remove is what the screen under it does then. */
@Composable
private fun RemoveAccountDialog(user: Server.User, owned: Int, onDismiss: () -> Unit, remove: () -> Unit) {
    ConfirmDialog(
        stringResource(R.string.remove_member_confirm, user.shownName),
        if (owned > 0) stringResource(R.string.remove_account_detail_hosts, owned) else stringResource(R.string.remove_account_detail),
        stringResource(R.string.remove_account), onDismiss, remove,
    )
}

/** A password set for someone else: shown, not masked, to pass on; with a generator (PasswordSection). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun PasswordFields(password: String, onChange: (String) -> Unit) {
    val context = LocalContext.current
    Column {
        SegmentedListItem(shapes = ListItemDefaults.segmentedShapes(0, 1)) {
            OutlinedTextField(
                password, onChange, Modifier.fillMaxWidth(), singleLine = true,
                label = { Text(stringResource(R.string.password)) },
                isError = !validPassword(password),
                textStyle = LocalTextStyle.current.copy(fontFamily = FontFamily.Monospace), keyboardOptions = CODE,
                trailingIcon = {
                    Row {
                        IconButton(onClick = { onChange(randomPassword()) }) { Icon(Icons.Outlined.AutoFixHigh, stringResource(R.string.generate)) }
                        // Whoever has it signs in as the account: kept out of the clipboard's preview, as a token is.
                        IconButton(onClick = { copySecret(context, password) }) { Icon(Icons.Outlined.ContentCopy, stringResource(R.string.copy)) }
                    }
                },
            )
        }
        Footer(stringResource(R.string.password_rule, MIN_PASSWORD))
    }
}

/** A new password account: its name, a password shown to pass on, and what it may do (AddAccountView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun AddAccountPage(inaba: Inaba, onBack: () -> Unit, onAdded: () -> Unit) {
    val scope = rememberCoroutineScope()
    var name by rememberSaveable { mutableStateOf("") }
    // Kept over rotation in memory alone, not in saved state, which the system writes down.
    var password by retain { mutableStateOf(randomPassword()) }
    var admin by rememberSaveable { mutableStateOf(false) }
    // By number, which is what is kept over a rotation.
    var allowed by rememberSaveable { mutableStateOf(listOf<Int>()) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val add = {
        scope.launch {
            busy = true
            val request = Server.CreateUserRequest.newBuilder().setName(name.trim()).setPassword(password).setAdmin(admin)
                .addAllPermissions(if (admin) emptyList() else PERMISSIONS.map { it.first }.filter { it.number in allowed }).build()
            val added = attempt({ problem = it }) { inaba.admin.createUser(request).getOrThrow() }
            busy = false
            if (added) onAdded()
        }
        Unit
    }
    Screen(
        stringResource(R.string.add_account), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = { BarAction(R.string.add, busy, name.isNotBlank() && validPassword(password), add) },
    ) { padding ->
        SettingsList(padding) {
            item {
                SegmentedListItem(shapes = ListItemDefaults.segmentedShapes(0, 1)) {
                    OutlinedTextField(name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, label = { Text(stringResource(R.string.username)) }, keyboardOptions = CODE)
                }
            }
            gap()
            item { PasswordFields(password) { password = it } }
            gap()
            item { SwitchRow(stringResource(R.string.administrator), admin, ListItemDefaults.segmentedShapes(0, 1)) { admin = it } }
            item { Footer(stringResource(R.string.administrator_detail)) }
            if (!admin) {
                item { Header(stringResource(R.string.permissions)) }
                itemsIndexed(PERMISSIONS) { i, (p, title, detail) ->
                    SwitchRow(stringResource(title), p.number in allowed, ListItemDefaults.segmentedShapes(i, PERMISSIONS.size), detail = stringResource(detail)) { on ->
                        allowed = if (on) allowed + p.number else allowed - p.number
                    }
                }
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** Setting a password account's password, which signs it out everywhere (SetPasswordView). */
@Composable
private fun SetPasswordSheet(inaba: Inaba, user: Server.User, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    // Kept over rotation in memory alone, not in saved state, which the system writes down.
    var password by retain { mutableStateOf(randomPassword()) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    RowsSheet(stringResource(R.string.set_password), onDismiss) {
        Spacer(Modifier.height(16.dp))
        PasswordFields(password) { password = it }
        Footer(stringResource(R.string.signed_out_everywhere, user.shownName))
        Button(
            onClick = {
                scope.launch {
                    busy = true
                    val set = attempt({ problem = it }) {
                        inaba.admin.setPassword(Server.SetPasswordRequest.newBuilder().setUser(user.id).setPassword(password).build()).getOrThrow()
                    }
                    busy = false
                    if (set) onDismiss()
                }
            },
            enabled = !busy && validPassword(password), modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
        ) { Text(stringResource(R.string.set)) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

// One account

/** What an account's page asks before it does it. */
private enum class AccountAsk { TOTP, SIGN_OUT, REMOVE }

/** One account in full: who it is, what it may do, its place on every host, and how it signs in (AccountDetailView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AccountDetailScreen(app: YokeApp, inaba: Inaba, userId: String, to: AdminRoutes) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val me by app.user.collectAsState()
    var detail by remember { mutableStateOf<Server.UserDetail?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var onHosts by rememberSaveable { mutableStateOf(false) }
    var settingPassword by remember { mutableStateOf(false) }
    var asking by remember { mutableStateOf<AccountAsk?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    // While access is being saved: each save sends the whole set, so a second one waits for the first.
    var saving by remember { mutableStateOf(false) }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            detail = inaba.admin.getUserDetail(Server.GetUserDetailRequest.newBuilder().setUser(userId).build()).getOrThrow()
            error = null
        }
    }
    /** Does one thing to the account and reads it again; whether it was done. */
    suspend fun act(call: suspend () -> Unit): Boolean {
        val done = attempt({ problem = it }, call)
        load()
        return done
    }
    val setAccess = { admin: Boolean, permissions: List<Server.Permission> ->
        scope.launch {
            saving = true
            act { inaba.admin.setAccess(Server.SetAccessRequest.newBuilder().setUser(userId).setAdmin(admin).addAllPermissions(permissions).build()).getOrThrow() }
            saving = false
        }
        Unit
    }
    LaunchedEffect(userId) { load() }
    val d = detail
    val problems: @Composable () -> Unit = { problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } } }
    if (onHosts && d != null) {
        BackHandler { onHosts = false }
        AccountHostsPage(d, onBack = { onHosts = false }, to::workspace) { host, role ->
            scope.launch { act { inaba.hosts.setHostMember(Server.SetHostMemberRequest.newBuilder().setHostId(host.id).setUserId(userId).setRole(role).build()).getOrThrow() } }
        }
        problems()
        return
    }
    val you = userId == me?.id
    AdminScreen(
        d?.user?.shownName.orEmpty(), to::back, d != null, error, load,
        actions = {
            val u = d?.user
            if (u != null && !you) {
                var menu by remember { mutableStateOf(false) }
                Box {
                    IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, stringResource(R.string.actions)) }
                    DropdownMenu(menu, { menu = false }) {
                        Item(stringResource(if (u.admin) R.string.revoke_administrator else R.string.make_administrator), Icons.Outlined.AdminPanelSettings, enabled = !saving) {
                            menu = false
                            setAccess(!u.admin, u.permissionsList)
                        }
                        Item(stringResource(R.string.remove_account), Icons.Outlined.PersonRemove, danger = true) {
                            menu = false
                            asking = AccountAsk.REMOVE
                        }
                    }
                }
            }
        },
    ) {
        if (d == null) return@AdminScreen
        val u = d.user
        item {
            Group(buildList<SheetRow> {
                add { shapes ->
                    SegmentedListItem(
                        shapes = shapes, modifier = Modifier.semantics(mergeDescendants = true) {},
                        leadingContent = { Avatar(inaba, u.id, u.avatarUrl, u.shownName, 52.dp) },
                        supportingContent = { Text("@${u.name}") },
                    ) { Text(u.shownName, style = MaterialTheme.typography.titleLarge) }
                }
                add { ValueRow(stringResource(R.string.role), it) { Plain(stringResource(if (u.admin) R.string.administrator else R.string.role_member)) } }
                add { ValueRow(stringResource(R.string.hosts_usable), it) { Plain(count(d.hostsList.count { h -> h.role.isNotEmpty() })) } }
                if (d.hasCreatedAt()) add { ValueRow(stringResource(R.string.created), it) { Plain(DateUtils.formatDateTime(context, ThreadLog.ms(d.createdAt), DATE)) } }
            })
        }
        val places = listOf("owner", "manager", "member", "everyone", "").map { role -> role to d.hostsList.count { it.role == role } }.filter { it.second > 0 }
        if (places.isNotEmpty()) {
            item { Header(stringResource(R.string.access)) }
            item { Group(buildList<SheetRow> { for ((role, n) in places) add { shapes -> ValueRow(stringResource(roleLabel(role)), shapes) { Plain(count(n)) } } }) }
        }
        item { Header(stringResource(R.string.permissions)) }
        itemsIndexed(PERMISSIONS) { i, (p, title, text) ->
            // An administrator's are all on, and not theirs to turn off one by one.
            SwitchRow(
                stringResource(title), u.admin || p in u.permissionsList, ListItemDefaults.segmentedShapes(i, PERMISSIONS.size),
                detail = stringResource(text), enabled = !u.admin && !saving,
            ) { on ->
                val set = if (on) u.permissionsList + p else u.permissionsList - p
                setAccess(u.admin, PERMISSIONS.map { it.first }.filter { it in set })
            }
        }
        if (u.admin) item { Footer(stringResource(R.string.admin_has_all)) }
        gap()
        item { LinkRow(stringResource(R.string.hosts), count(d.hostsCount), ListItemDefaults.segmentedShapes(0, 1)) { onHosts = true } }
        item { Header(stringResource(R.string.security)) }
        item {
            Group(buildList<SheetRow> {
                add { ValueRow(stringResource(R.string.signs_in_with), it) { Plain(stringResource(if (u.oidc) R.string.single_sign_on else R.string.password)) } }
                if (!u.oidc) add { ActionRow(stringResource(R.string.set_password_more), Icons.Outlined.Key, it) { settingPassword = true } }
                add { ValueRow(stringResource(R.string.two_step_sign_in), it) { Plain(stringResource(if (u.totp) R.string.on else R.string.off)) } }
                if (u.totp) add { ActionRow(stringResource(R.string.turn_off_two_step), null, it, danger = true) { asking = AccountAsk.TOTP } }
                add { ValueRow(stringResource(R.string.passkeys), it) { Plain(count(d.passkeys)) } }
                add { ValueRow(stringResource(R.string.browsers_signed_in), it) { Plain(count(d.sessions)) } }
                if (d.sessions > 0) add { ActionRow(stringResource(R.string.sign_out_everywhere), null, it, danger = true) { asking = AccountAsk.SIGN_OUT } }
            })
        }
    }
    val u = d?.user
    if (settingPassword && u != null) {
        SetPasswordSheet(inaba, u) {
            settingPassword = false
            // Its browsers are signed out with it.
            scope.launch { load() }
        }
    }
    val dismiss = { asking = null }
    when (asking) {
        AccountAsk.TOTP -> ConfirmDialog(
            stringResource(R.string.turn_off_two_step_confirm), stringResource(R.string.turn_off_two_step_detail), stringResource(R.string.turn_off), dismiss,
        ) { scope.launch { act { inaba.admin.disableUserTotp(Server.DisableUserTotpRequest.newBuilder().setUser(userId).build()).getOrThrow() } } }
        AccountAsk.SIGN_OUT -> {
            val done = stringResource(R.string.signed_out_notice)
            ConfirmDialog(
                stringResource(R.string.sign_out_everywhere_confirm), stringResource(R.string.sign_out_everywhere_detail), stringResource(R.string.sign_out_everywhere), dismiss,
            ) {
                scope.launch {
                    // Said only once it is so.
                    if (act { inaba.admin.endUserSessions(Server.EndUserSessionsRequest.newBuilder().setUser(userId).build()).getOrThrow() }) notice = done
                }
            }
        }
        AccountAsk.REMOVE -> if (u != null) {
            RemoveAccountDialog(u, d?.hostsList.orEmpty().count { it.role == "owner" }, dismiss) {
                scope.launch {
                    // Nothing of it is left to show: the accounts, without it.
                    if (attempt({ problem = it }) { inaba.admin.deleteUser(Server.DeleteUserRequest.newBuilder().setUser(userId).build()).getOrThrow() }) to.back()
                }
            }
        }
        null -> {}
    }
    notice?.let { said ->
        AlertDialog(onDismissRequest = { notice = null }, text = { Text(said) }, confirmButton = { TextButton(onClick = { notice = null }) { Text(stringResource(R.string.ok)) } })
    }
    problems()
}

/** An account's place on every host: none, member or manager, picked per host; its own hosts shown fixed (AccountHostsView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun AccountHostsPage(detail: Server.UserDetail, onBack: () -> Unit, onOpenHost: (String) -> Unit, set: (Server.Host, String) -> Unit) {
    var query by rememberSaveable { mutableStateOf("") }
    Screen(stringResource(R.string.hosts), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        SettingsList(padding) {
            val q = query.trim().lowercase()
            val listed = detail.hostsList.filter { q.isEmpty() || q in it.host.name.lowercase() }.sortedBy { it.host.name.lowercase() }
            filtered(query, { query = it }, R.string.search, listed.isEmpty(), Icons.Outlined.Dns, R.string.no_hosts)
            itemsIndexed(listed, key = { _, a -> a.host.id }) { i, a ->
                val host = a.host
                val open = host.shared && !host.restricted
                AccessRow(
                    host.name, stringResource(if (!host.shared) R.string.personal else if (host.restricted) R.string.shared_members_only else R.string.shared),
                    // No place of its own is one of the choices, whatever the server calls it on this host.
                    if (a.role.isEmpty() || a.role == "everyone") "none" else a.role,
                    // Its own host is its own: nothing to pick.
                    if (a.role == "owner") emptyList() else listOf(
                        // On an open shared host, no place of its own still lets it in.
                        Pick("none", stringResource(roleLabel(if (open) "everyone" else ""))),
                        Pick("member", stringResource(R.string.role_member)), Pick("manager", stringResource(R.string.role_manager)),
                    ),
                    buildList {
                        add(RowAction(R.string.go_to_workspace, Icons.AutoMirrored.Outlined.ArrowForward, swipe = false) { onOpenHost(host.id) })
                        if (a.role == "member" || a.role == "manager") add(RowAction(R.string.remove_access, Icons.Outlined.PersonRemove, danger = true, swipe = false) { set(host, "none") })
                    },
                    ListItemDefaults.segmentedShapes(i, listed.size), leading = { HostIcon(host, 32.dp) },
                ) { set(host, it) }
            }
        }
    }
}

/**
 * A row with a place on a host to pick: an account's on one of the hosts, or a member's on this one. Tapped, the
 * choices, as the iPhone's inline picker; held, all its actions; swiped from the end, those marked to swipe, which are
 * in the held menu too, for those who do not swipe.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AccessRow(
    title: String, detail: String?, role: String, picks: List<Pick>, actions: List<RowAction>, shapes: ListItemShapes,
    leading: @Composable () -> Unit, onPick: (String) -> Unit,
) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    var held by remember { mutableStateOf(false) }
    val shown = picks.find { it.value == role }?.name ?: stringResource(roleLabel(role))
    val menuActions = actions
    SwipeActions(emptyList(), actions.filter { it.swipe }.map { SwipeAction(it.label, it.icon, colors.error, colors.onError, it.run) }, shapes.shape) {
        Box {
            SegmentedListItem(
                onClick = { menu = picks.isNotEmpty() }, shapes = shapes,
                onLongClick = if (menuActions.isNotEmpty()) ({ held = true }) else null,
                onLongClickLabel = if (menuActions.isNotEmpty()) stringResource(R.string.more) else null,
                leadingContent = leading,
                supportingContent = detail?.let { { Text(it) } },
                trailingContent = { if (picks.isEmpty()) Plain(shown) else Value(shown, Icons.Filled.UnfoldMore) },
            ) { Text(title) }
            DropdownMenu(menu, { menu = false }) {
                for (p in picks) {
                    DropdownMenuItem(
                        text = { Text(p.name) },
                        onClick = {
                            menu = false
                            if (p.value != role) onPick(p.value)
                        },
                        trailingIcon = { if (p.value == role) Icon(Icons.Filled.Check, stringResource(R.string.selected)) },
                    )
                }
            }
            DropdownMenu(held, { held = false }) {
                for (a in menuActions) {
                    Item(stringResource(a.label), a.icon, danger = a.danger) {
                        held = false
                        a.run()
                    }
                }
            }
        }
    }
}

// Housekeeping

/** What Housekeeping asks before it deletes what cannot be made again. */
private enum class HouseAsk { WORKTREES, SNAPSHOTS }

/** What the server and each host keep that may be cleared: databases, expired sign-ins, worktrees and snapshots (HousekeepingView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HousekeepingScreen(inaba: Inaba, to: AdminRoutes) {
    val scope = rememberCoroutineScope()
    var server by remember { mutableStateOf<Server.ServerHousekeeping?>(null) }
    var hosts by remember { mutableStateOf<List<Server.Host>>(emptyList()) }
    var hostId by rememberSaveable { mutableStateOf("") }
    var kept by remember { mutableStateOf<Host.Housekeeping?>(null) }
    // Which action is at work, by a name of its own; one at a time.
    var busy by remember { mutableStateOf("") }
    var asking by remember { mutableStateOf<HouseAsk?>(null) }
    var notice by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val failed = { why: String -> problem = why }
    suspend fun loadHost() {
        val id = hostId
        if (id.isEmpty()) {
            kept = null
            return
        }
        val read = runCatching { inaba.housekeeping(id).getHousekeeping(Host.GetHousekeepingRequest.getDefaultInstance()).getOrThrow() }
        // Another host picked since: this answer is not about the one shown.
        if (id != hostId) return
        kept = read.getOrNull()
        read.exceptionOrNull()?.let { if (it is CancellationException) throw it else failed(Problem.describe(it)) }
    }
    val load: suspend () -> Unit = {
        attempt(failed) { server = inaba.admin.getServerHousekeeping(Server.GetServerHousekeepingRequest.getDefaultInstance()).getOrThrow() }
        attempt({}) {
            hosts = inaba.hosts.listHosts(EVERY_HOST).getOrThrow().hostsList.filter { it.online }.sortedBy { it.name.lowercase() }
            // Picking a host reads it, through the effect on hostId.
            if (hosts.none { it.id == hostId }) hostId = hosts.firstOrNull()?.id.orEmpty()
        }
    }
    val run = { id: String, work: suspend () -> Unit ->
        scope.launch {
            busy = id
            work()
            busy = ""
        }
        Unit
    }
    val cleanServer = { compact: Boolean ->
        run(if (compact) "server-compact" else "server-expired") {
            val request = Server.CleanUpServerRequest.newBuilder().setCompactDatabase(compact).setExpiredTokens(!compact).build()
            attempt(failed) { server = inaba.admin.cleanUpServer(request).getOrThrow() }
        }
    }
    val cleanHost = { id: String, change: Host.CleanUpRequest.Builder.() -> Unit ->
        // The host it was asked of, should another be picked before it runs or answers.
        val asked = hostId
        run(id) {
            attempt(failed) {
                val r = inaba.housekeeping(asked).cleanUp(Host.CleanUpRequest.newBuilder().apply(change).build()).getOrThrow()
                if (asked == hostId) kept = r.housekeeping
                if (r.keptCount > 0) notice = r.keptList.joinToString("\n")
            }
        }
    }
    LaunchedEffect(Unit) { load() }
    LaunchedEffect(hostId) {
        kept = null
        loadHost()
    }
    val leftover = kept?.worktreesList.orEmpty().filter { it.threadId.isEmpty() }
    val action: @Composable (Int, String, ListItemShapes, Boolean, Boolean, () -> Unit) -> Unit = { label, id, shapes, danger, enabled, onClick ->
        val on = enabled && busy.isEmpty()
        SegmentedListItem(
            onClick = onClick, shapes = shapes, enabled = on,
            trailingContent = if (busy == id) ({ CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp) }) else null,
        ) { if (danger && on) Text(stringResource(label), color = MaterialTheme.colorScheme.error) else Text(stringResource(label)) }
    }
    val spinner: SheetRow = { shapes -> SegmentedListItem(shapes = shapes) { Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) { LoadingIndicator() } } }
    AdminScreen(
        stringResource(R.string.housekeeping), to::back, true, null,
        load = {
            load()
            loadHost()
        },
    ) {
        item { Header(stringResource(R.string.server)) }
        item {
            val s = server
            Group(if (s == null) listOf(spinner) else listOf<SheetRow>(
                { ValueRow(stringResource(R.string.database), it) { Plain(bytes(s.databaseBytes)) } },
                { action(R.string.compact_database, "server-compact", it, false, true) { cleanServer(true) } },
                { ValueRow(stringResource(R.string.expired_tokens), it) { Plain(count(s.expiredTokens)) } },
                { ValueRow(stringResource(R.string.active_sign_ins), it) { Plain(count(s.activeSignIns)) } },
                { action(R.string.delete_expired, "server-expired", it, false, s.expiredTokens > 0) { cleanServer(false) } },
            ))
        }
        item { Header(stringResource(R.string.host)) }
        val k = kept
        item {
            Group(buildList<SheetRow> {
                add { PickerRow(stringResource(R.string.host), hostId, hosts.map { h -> Pick(h.id, h.name) }, it, enabled = hosts.isNotEmpty() && busy.isEmpty()) { picked -> hostId = picked } }
                if (k != null) {
                    add { ValueRow(stringResource(R.string.database), it) { Plain(bytes(k.databaseBytes)) } }
                    add { action(R.string.compact_database, "host-compact", it, false, true) { cleanHost("host-compact") { setCompactDatabase(true) } } }
                } else if (hostId.isNotEmpty()) {
                    add(spinner)
                }
            })
        }
        if (hosts.isEmpty()) item { Footer(stringResource(R.string.no_host_online)) }
        if (k == null) return@AdminScreen
        item { Header(stringResource(R.string.worktrees)) }
        item {
            Group(buildList<SheetRow> {
                for (w in k.worktreesList) {
                    add { shapes ->
                        SegmentedListItem(
                            shapes = shapes, modifier = Modifier.semantics(mergeDescendants = true) {},
                            supportingContent = {
                                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                                    if (w.branch.isNotEmpty()) {
                                        Icon(Icons.Outlined.AccountTree, null, Modifier.size(14.dp))
                                        Text(w.branch, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    }
                                    if (w.threadId.isEmpty()) Text(stringResource(R.string.leftover), color = Orange)
                                    if (w.dirty) Text(stringResource(R.string.uncommitted_changes_plain), color = MaterialTheme.colorScheme.error)
                                }
                            },
                        ) { Text(w.threadTitle.ifEmpty { w.path }, maxLines = 2, overflow = TextOverflow.Ellipsis) }
                    }
                }
                add { action(R.string.remove_leftover_worktrees, "worktrees", it, true, leftover.isNotEmpty()) { asking = HouseAsk.WORKTREES } }
            })
        }
        item { Footer(stringResource(R.string.worktrees_detail)) }
        item { Header(stringResource(R.string.snapshots)) }
        item {
            Group(buildList<SheetRow> {
                for (s in k.snapshotsList) {
                    add { shapes ->
                        SegmentedListItem(shapes = shapes, supportingContent = { Text(stringResource(R.string.leftover_of, s.leftoverRefs, s.refs)) }) {
                            Text(s.repository, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace, maxLines = 2, overflow = TextOverflow.Ellipsis)
                        }
                    }
                }
                add { action(R.string.remove_leftover_snapshots, "snapshots", it, true, k.snapshotsList.any { s -> s.leftoverRefs > 0 }) { asking = HouseAsk.SNAPSHOTS } }
            })
        }
    }
    val dismiss = { asking = null }
    when (asking) {
        // Two ways to go on, where a question has one: keeping what would be lost, or not.
        HouseAsk.WORKTREES -> AlertDialog(
            onDismissRequest = dismiss,
            title = { Text(stringResource(R.string.remove_worktrees_confirm)) },
            text = { Text(stringResource(R.string.remove_worktrees_detail)) },
            confirmButton = {
                Column(horizontalAlignment = Alignment.End) {
                    TextButton(onClick = {
                        dismiss()
                        cleanHost("worktrees") { setLeftoverWorktrees(true) }
                    }) { Text(stringResource(R.string.remove_keeping), color = MaterialTheme.colorScheme.error) }
                    if (leftover.any { it.dirty }) {
                        TextButton(onClick = {
                            dismiss()
                            cleanHost("worktrees") { setLeftoverWorktrees(true).setDiscardChanges(true) }
                        }) { Text(stringResource(R.string.remove_discarding), color = MaterialTheme.colorScheme.error) }
                    }
                    TextButton(onClick = dismiss) { Text(stringResource(R.string.cancel)) }
                }
            },
        )
        // Restore points cannot be made again, and this is rare: asked first, as the worktrees are.
        HouseAsk.SNAPSHOTS -> ConfirmDialog(
            stringResource(R.string.remove_snapshots_confirm), stringResource(R.string.remove_snapshots_detail), stringResource(R.string.remove), dismiss,
        ) { cleanHost("snapshots") { setLeftoverSnapshots(true) } }
        null -> {}
    }
    notice?.let { ProblemDialog(stringResource(R.string.things_kept), it) { notice = null } }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
