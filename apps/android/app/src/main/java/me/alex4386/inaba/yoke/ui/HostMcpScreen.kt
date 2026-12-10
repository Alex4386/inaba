package me.alex4386.inaba.yoke.ui

import androidx.compose.runtime.retain.retain
import androidx.activity.compose.BackHandler
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Login
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.FileDownload
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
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
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextDirection
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Mcp
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.editedMcpServer
import me.alex4386.inaba.yoke.thread.mcpProjects
import me.alex4386.inaba.yoke.thread.mcpRedirect
import me.alex4386.inaba.yoke.thread.mcpTaken
import me.alex4386.inaba.yoke.thread.mcpTarget
import me.alex4386.inaba.yoke.thread.mcpUnasked
import me.alex4386.inaba.yoke.thread.pairLines

// The MCP servers a host gives its threads' agents, on top of their own: Inaba Yoke's HostSettings/McpServersView.swift.
// Sheets there; here the editor and the import take the screen's place, as a project's settings pages do.

private fun LazyListScope.gap() = item { Spacer(Modifier.height(16.dp)) }

/** The import picker's choice for pasted text: a space starts no agent's name. */
private const val PASTE = " paste"

/** A server's command or address, in the letters a terminal shows it in, on one line. */
@Composable
private fun Target(m: Mcp.McpServer) {
    Text(mcpTarget(m), maxLines = 1, overflow = TextOverflow.Ellipsis, fontFamily = FontFamily.Monospace, style = MaterialTheme.typography.bodySmall.copy(textDirection = TextDirection.Ltr))
}

/** Whose threads get a server: every thread, or the projects named. */
@Composable
private fun scopeText(m: Mcp.McpServer, projects: List<Host.Project>): String =
    mcpProjects(m, projects).ifEmpty { listOf(stringResource(R.string.every_thread)) }.joinToString(", ")

/** The host's MCP servers, each turned on and off, edited, signed in to and deleted, and more added or imported (McpServersView). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostMcpScreen(inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val hostId = vm.hostId
    val api = remember(inaba, hostId) { inaba.mcp(hostId) }
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current
    // Retained, so an editor open over the list is there in the first frame after the phone is turned, and keeps what
    // was typed in it.
    var servers by retain { mutableStateOf<List<Mcp.McpServer>?>(null) }
    var projects by remember { mutableStateOf(emptyList<Host.Project>()) }
    // null on a host from before the setting, which then shows none.
    var settings by remember { mutableStateOf<Mcp.McpSettings?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    // Which server is open in the editor, by id ("" for a new one), not the server: its headers and environment hold
    // tokens, which saved state would hand to the system to keep.
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var importing by rememberSaveable { mutableStateOf(false) }
    var deleting by remember { mutableStateOf<Mcp.McpServer?>(null) }
    var adding by remember { mutableStateOf(false) }
    val blank = remember { Mcp.McpServer.newBuilder().setEnabled(true).build() }
    val editing = editingId?.let { id -> if (id.isEmpty()) blank else servers?.find { it.id == id } }

    suspend fun load() {
        attempt({ error = it }) {
            servers = api.listMcpServers(Mcp.ListMcpServersRequest.getDefaultInstance()).getOrThrow().serversList
            error = null
        }
        // Without the projects a scope shows their ids; without the setting its switch is not shown.
        attempt({}) { projects = inaba.projects(hostId).listProjects(Host.ListProjectsRequest.getDefaultInstance()).getOrThrow().projectsList }
        var read: Mcp.McpSettings? = null
        attempt({}) { read = api.getMcpSettings(Mcp.GetMcpSettingsRequest.getDefaultInstance()).getOrThrow() }
        settings = read
    }
    // A sign-in finishes in the browser, which says nothing back: coming back from it shows how it went.
    LaunchedEffect(api) { lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) { load() } }

    /** Saves a server, new or changed; throws so the editor stays open on a failure. */
    suspend fun save(m: Mcp.McpServer) {
        (if (m.id.isEmpty()) api.createMcpServer(m) else api.updateMcpServer(m)).getOrThrow()
        load()
        // The host asks an address server whether it wants a sign-in after it is saved; one look later shows the answer.
        if (mcpUnasked(servers.orEmpty())) {
            scope.launch {
                delay(3_000)
                load()
            }
        }
    }
    suspend fun delete(m: Mcp.McpServer) {
        attempt({ problem = it }) { api.deleteMcpServer(Mcp.DeleteMcpServerRequest.newBuilder().setId(m.id).build()).getOrThrow() }
        load()
    }

    /**
     * Opens the server's sign-in page in a Custom Tab; says whether it opened. Its callback comes back to the host
     * through this inaba server, or, with local sign-in, to the host's loopback, which this device cannot load: then
     * the person pastes the address it ended at (the editor's Sign In Manually).
     */
    suspend fun signIn(m: Mcp.McpServer): Boolean {
        var opened = false
        val began = attempt({ problem = it }) {
            val request = Mcp.BeginMcpServerSignInRequest.newBuilder().setId(m.id).setRedirectUri(mcpRedirect(inaba.server, hostId)).build()
            val url = api.beginMcpServerSignIn(request).getOrThrow().authorizationUrl.toUri()
            // The address is the MCP server's word: only a web page is opened, never another app's scheme.
            if (url.scheme == "https" || url.scheme == "http") {
                CustomTabsIntent.Builder().build().launchUrl(context, url)
                opened = true
            }
        }
        if (!began) load()
        return opened
    }

    BackHandler(enabled = editing != null || importing) {
        if (importing) {
            importing = false
            scope.launch { load() }
        } else {
            editingId = null
        }
    }
    val edited = editing
    when {
        importing -> ImportMcpPage(inaba, hostId, servers.orEmpty(), projects) {
            importing = false
            scope.launch { load() }
        }
        edited != null -> McpServerEditor(
            inaba, hostId, edited, projects, onBack = { editingId = null }, save = { save(it) }, signIn = { signIn(it) },
            signOut = {
                attempt({ problem = it }) { api.signOutMcpServer(Mcp.SignOutMcpServerRequest.newBuilder().setId(edited.id).build()).getOrThrow() }
                load()
            },
            delete = { delete(edited) }, reload = { load() },
        )
        else -> Screen(
            stringResource(R.string.mcp_servers), onBack = to::back, background = MaterialTheme.colorScheme.surfaceContainer,
            actions = {
                Box {
                    IconButton(onClick = { adding = true }, enabled = servers != null) { Icon(Icons.Filled.Add, stringResource(R.string.add_mcp_server)) }
                    DropdownMenu(adding, { adding = false }) {
                        Item(stringResource(R.string.new_mcp_server), Icons.Filled.Add) {
                            adding = false
                            editingId = ""
                        }
                        Item(stringResource(R.string.import_from_agents), Icons.Outlined.FileDownload) {
                            adding = false
                            importing = true
                        }
                    }
                }
            },
        ) { padding ->
            val list = servers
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
                    settings?.let { s ->
                        item {
                            SwitchRow(stringResource(R.string.mcp_agents_set_up), s.agentsSetUp, ListItemDefaults.segmentedShapes(0, 1)) { on ->
                                val next = s.toBuilder().setAgentsSetUp(on).build()
                                // Shown at once; the host's answer has the last word.
                                settings = next
                                scope.launch { if (!attempt({ problem = it }) { settings = api.saveMcpSettings(next).getOrThrow() }) load() }
                            }
                        }
                        item { Footer(stringResource(R.string.mcp_agents_set_up_detail)) }
                        gap()
                    }
                    // Only on a host too old for the setting: with its switch above, the bar's button adds the first one.
                    if (list.isEmpty() && settings == null) {
                        item {
                            Unavailable(Icons.Outlined.Dns, stringResource(R.string.no_mcp_servers)) {
                                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                    Button(onClick = { editingId = "" }) { Text(stringResource(R.string.add_mcp_server)) }
                                    OutlinedButton(onClick = { importing = true }) { Text(stringResource(R.string.import_from_agents)) }
                                }
                            }
                        }
                    }
                    item {
                        Group(list.map<Mcp.McpServer, SheetRow> { m ->
                            { shapes ->
                                // Shortcuts only: signing in, and deleting, are in the server's own page.
                                SwitchedRow(
                                    m.name, m.enabled, shapes, onEdit = { editingId = m.id }, onDelete = { deleting = m },
                                    onTurn = { on ->
                                        servers = servers?.map { if (it.id == m.id) it.toBuilder().setEnabled(on).build() else it }
                                        scope.launch { if (!attempt({ problem = it }) { save(m.toBuilder().setEnabled(on).build()) }) load() }
                                    },
                                    icon = if (m.url.isEmpty()) Icons.Outlined.Terminal else Icons.Outlined.Language,
                                ) {
                                    Column {
                                        Target(m)
                                        val signIn = when (m.signIn) {
                                            Mcp.McpSignIn.MCP_SIGN_IN_SIGNED_IN -> R.string.signed_in
                                            Mcp.McpSignIn.MCP_SIGN_IN_SIGNED_OUT -> R.string.not_signed_in
                                            Mcp.McpSignIn.MCP_SIGN_IN_EXPIRED -> R.string.sign_in_expired
                                            else -> null
                                        }
                                        Text(listOfNotNull(scopeText(m, projects), signIn?.let { stringResource(it) }).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                                    }
                                }
                            }
                        })
                    }
                    item { Footer(stringResource(R.string.mcp_servers_detail)) }
                }
            }
        }
    }
    deleting?.let { m ->
        ConfirmDialog(stringResource(R.string.delete_title, m.name), stringResource(R.string.delete_mcp_detail), stringResource(R.string.delete), { deleting = null }) {
            scope.launch { delete(m) }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** Adding or changing an MCP server: a command with its arguments and environment, or an address with headers; and which projects get it (McpServerEditor). */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun McpServerEditor(
    inaba: Inaba, hostId: String, server: Mcp.McpServer, projects: List<Host.Project>, onBack: () -> Unit,
    save: suspend (Mcp.McpServer) -> Unit, signIn: suspend (Mcp.McpServer) -> Boolean, signOut: suspend () -> Unit, delete: suspend () -> Unit, reload: suspend () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var name by rememberSaveable { mutableStateOf(server.name) }
    var http by rememberSaveable { mutableStateOf(server.url.isNotEmpty()) }
    var enabled by rememberSaveable { mutableStateOf(server.enabled) }
    var command by rememberSaveable { mutableStateOf(server.command) }
    var args by rememberSaveable { mutableStateOf(server.argsList.joinToString("\n")) }
    // Tokens are typed in these three: retained over rotation in memory, and not in saved state, which the system keeps on disk.
    var env by retain { mutableStateOf(pairLines(server.envMap, "=")) }
    var url by rememberSaveable { mutableStateOf(server.url) }
    var headers by retain { mutableStateOf(pairLines(server.headersMap, ": ")) }
    var clientId by rememberSaveable { mutableStateOf(server.oauthClientId) }
    var clientSecret by retain { mutableStateOf("") }
    var localSignIn by rememberSaveable { mutableStateOf(server.localSignIn) }
    var scoped by rememberSaveable { mutableStateOf(server.projectIdsList.toSet()) }
    var busy by remember { mutableStateOf(false) }
    var pasting by rememberSaveable { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val one = ListItemDefaults.segmentedShapes(0, 1)
    Screen(
        stringResource(if (server.id.isEmpty()) R.string.add_mcp_server else R.string.edit_mcp_server), onBack = onBack,
        background = MaterialTheme.colorScheme.surfaceContainer,
        actions = {
            BarAction(R.string.save, busy, name.isNotBlank() && (if (http) url else command).isNotBlank()) {
                busy = true
                scope.launch {
                    val next = editedMcpServer(server, name, enabled, http, command, args, env, url, headers, clientId, clientSecret, localSignIn, scoped, projects.map { it.id })
                    if (attempt({ problem = it }) { save(next) }) onBack()
                    busy = false
                }
            }
        },
    ) { padding ->
        SettingsList(padding) {
            item {
                Group(listOf<SheetRow>(
                    { shapes -> CodeField(R.string.name, name, "", shapes) { name = it } },
                    { shapes ->
                        SegmentedListItem(shapes = shapes, supportingContent = {
                            SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(top = 4.dp)) {
                                SegmentedButton(!http, { http = false }, SegmentedButtonDefaults.itemShape(0, 2)) { Text(stringResource(R.string.command)) }
                                SegmentedButton(http, { http = true }, SegmentedButtonDefaults.itemShape(1, 2)) { Text(stringResource(R.string.address)) }
                            }
                        }) { Text(stringResource(R.string.runs_as)) }
                    },
                    { shapes -> SwitchRow(stringResource(R.string.turned_on), enabled, shapes) { enabled = it } },
                ))
            }
            item { Footer(stringResource(R.string.runs_as_detail)) }
            if (http) {
                item { CodeField(R.string.address, url, "https://example.com/mcp", one) { url = it } }
                item { Footer(stringResource(R.string.mcp_address_detail)) }
                item { Header(stringResource(R.string.headers)) }
                item { CodeField(R.string.headers, headers, "Authorization: Bearer …", one, minLines = 2) { headers = it } }
                item { Header("OAuth") }
                item {
                    Group(listOf<SheetRow>(
                        { shapes -> CodeField(R.string.client_id, clientId, "", shapes) { clientId = it } },
                        { shapes ->
                            // Write-only: the host never sends a stored secret back, so empty keeps it, for the same client ID.
                            val kept = server.oauthClientSecretSet && clientId.trim() == server.oauthClientId
                            SegmentedListItem(shapes = shapes) {
                                OutlinedTextField(
                                    clientSecret, { clientSecret = it }, Modifier.fillMaxWidth(), singleLine = true, visualTransformation = PasswordVisualTransformation(),
                                    label = { Text(stringResource(R.string.client_secret)) }, placeholder = { Text(stringResource(if (kept) R.string.unchanged else R.string.optional)) },
                                    keyboardOptions = CODE,
                                )
                            }
                        },
                    ))
                }
                item { Footer(stringResource(R.string.oauth_client_detail)) }
                gap()
                item { SwitchRow(stringResource(R.string.local_sign_in), localSignIn, one) { localSignIn = it } }
                item { Footer(stringResource(R.string.local_sign_in_detail)) }
            } else {
                item { Header(stringResource(R.string.command)) }
                item { CodeField(R.string.command, command, "npx", one) { command = it } }
                item { Header(stringResource(R.string.arguments)) }
                item { CodeField(R.string.arguments, args, "-y\n@modelcontextprotocol/server-everything", one, minLines = 2) { args = it } }
                item { Footer(stringResource(R.string.one_per_line)) }
                item { Header(stringResource(R.string.environment)) }
                item { CodeField(R.string.environment, env, "KEY=value", one, minLines = 2) { env = it } }
            }
            // Signing in to a saved address server that asks for it: in a Custom Tab; with local sign-in, which comes
            // back to the host's loopback this device cannot load, by hand, pasting the address it ended at.
            val local = server.localSignIn && server.oauthClientId.isEmpty()
            when (server.signIn) {
                Mcp.McpSignIn.MCP_SIGN_IN_SIGNED_OUT, Mcp.McpSignIn.MCP_SIGN_IN_EXPIRED -> {
                    item { Header(stringResource(R.string.sign_in_section)) }
                    item {
                        val label = if (local) R.string.sign_in_manually else if (server.signIn == Mcp.McpSignIn.MCP_SIGN_IN_EXPIRED) R.string.sign_in_again else R.string.sign_in
                        ActionRow(stringResource(label), Icons.AutoMirrored.Outlined.Login, one) {
                            // Signed in in the browser, the list shows how it went once the app is come back to.
                            scope.launch { if (signIn(server)) { if (local) pasting = true else onBack() } }
                        }
                    }
                    if (local) item { Footer(stringResource(R.string.local_sign_in_here)) }
                }
                Mcp.McpSignIn.MCP_SIGN_IN_SIGNED_IN -> {
                    item { Header(stringResource(R.string.sign_in_section)) }
                    item {
                        ActionRow(stringResource(R.string.sign_out), Icons.AutoMirrored.Outlined.Logout, one) {
                            scope.launch {
                                signOut()
                                onBack()
                            }
                        }
                    }
                }
                else -> {}
            }
            item { Header(stringResource(R.string.projects)) }
            item {
                Group(projects.map<Host.Project, SheetRow> { p ->
                    { shapes ->
                        val on = p.id in scoped
                        SegmentedListItem(checked = on, onCheckedChange = { scoped = if (it) scoped + p.id else scoped - p.id }, shapes = shapes, trailingContent = { Checkbox(on, null) }) { Text(p.name) }
                    }
                })
            }
            item { Footer(stringResource(R.string.mcp_projects_detail)) }
            if (server.id.isNotEmpty()) {
                gap()
                item { ActionRow(stringResource(R.string.delete_mcp_server), Icons.Outlined.Delete, one, danger = true) { deleting = true } }
            }
        }
    }
    if (pasting) {
        McpSignInAddressDialog(inaba, hostId, server, onDismiss = { pasting = false }) {
            pasting = false
            scope.launch { reload() }
            onBack()
        }
    }
    if (deleting) {
        ConfirmDialog(stringResource(R.string.delete_title, server.name), stringResource(R.string.delete_mcp_detail), stringResource(R.string.delete), { deleting = false }) {
            scope.launch {
                delete()
                onBack()
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/**
 * Finishing a local sign-in from a browser not on the host: the address it ended at, which does not load there, is
 * pasted and handed to the host, which takes the sign-in from it (McpSignInAddressView). A screen pushed on the editor
 * there; a dialog over it here, so what the editor has typed stays.
 */
@Composable
private fun McpSignInAddressDialog(inaba: Inaba, hostId: String, server: Mcp.McpServer, onDismiss: () -> Unit, done: () -> Unit) {
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val clipboard = LocalClipboard.current
    var address by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    AlertDialog(
        onDismissRequest = { if (!busy) onDismiss() },
        title = { Text(stringResource(R.string.paste_the_address)) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.paste_address_detail, server.name))
                OutlinedTextField(
                    address, { address = it }, Modifier.fillMaxWidth(), maxLines = 6, enabled = !busy,
                    label = { Text(stringResource(R.string.address)) }, placeholder = { Text("http://127.0.0.1:…/oauth/mcp/callback?code=…", fontFamily = FontFamily.Monospace) },
                    textStyle = LocalTextStyle.current.copy(fontFamily = FontFamily.Monospace, textDirection = TextDirection.Ltr), keyboardOptions = CODE,
                    trailingIcon = {
                        IconButton(onClick = { scope.launch { address = clipboard.getClipEntry()?.clipData?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.toString().orEmpty() } }) {
                            Icon(Icons.Outlined.ContentPaste, stringResource(R.string.paste))
                        }
                    },
                )
                error?.let { Text(it, color = MaterialTheme.colorScheme.error) }
            }
        },
        confirmButton = {
            if (busy) {
                CircularProgressIndicator(Modifier.padding(horizontal = 16.dp).size(24.dp), strokeWidth = 2.dp)
            } else {
                TextButton(
                    enabled = address.isNotBlank(),
                    onClick = {
                        busy = true
                        error = null
                        scope.launch {
                            val request = Mcp.CompleteMcpServerSignInRequest.newBuilder().setId(server.id).setCallbackUrl(address.trim()).build()
                            val ok = attempt({ error = it }) { inaba.mcp(hostId).completeMcpServerSignIn(request).getOrThrow() }
                            busy = false
                            if (ok) done()
                        }
                    },
                ) { Text(stringResource(R.string.sign_in)) }
            }
        },
        dismissButton = { TextButton(onClick = onDismiss, enabled = !busy) { Text(stringResource(R.string.cancel)) } },
    )
}

/** Other agents' MCP servers on the host, or those in pasted text, each picked to add as it is, as the web UI's (ImportMcpServersView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun ImportMcpPage(inaba: Inaba, hostId: String, have: List<Mcp.McpServer>, projects: List<Host.Project>, onBack: () -> Unit) {
    val api = remember(inaba, hostId) { inaba.mcp(hostId) }
    val scope = rememberCoroutineScope()
    // What was found and ticked is retained over rotation: the servers' environment may hold tokens, kept out of saved state.
    var agents by retain { mutableStateOf<List<String>?>(null) }
    var agent by rememberSaveable { mutableStateOf("") }
    var found by retain { mutableStateOf<List<Mcp.ImportableMcpServer>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var picked by retain { mutableStateOf(emptyList<Int>()) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    var text by rememberSaveable { mutableStateOf("") }
    var reading by remember { mutableStateOf(false) }
    var pasteError by remember { mutableStateOf<String?>(null) }
    var tries by retain { mutableIntStateOf(0) }
    // The agent and try last read, so the phone turned reads nothing again and keeps the ticks.
    var readFor by retain { mutableStateOf<Pair<String, Int>?>(null) }
    val pasted = agent == PASTE
    // Nothing is read until an agent is chosen: first only which agents there are, then the chosen one's servers.
    LaunchedEffect(agent, tries) {
        if (readFor == agent to tries) return@LaunchedEffect
        found = null
        picked = emptyList()
        val asked = agent
        val now = tries
        if (asked == PASTE) {
            readFor = asked to now
            return@LaunchedEffect
        }
        val failed: (String) -> Unit = { why ->
            if (asked.isEmpty()) {
                error = why
            } else {
                found = emptyList()
                problem = why
            }
        }
        attempt(failed) {
            val r = api.listImportableMcpServers(Mcp.ListImportableMcpServersRequest.newBuilder().setAgent(asked).build()).getOrThrow()
            if (asked.isEmpty()) {
                agents = r.agentsList
                error = null
            } else {
                found = r.serversList
            }
            readFor = asked to now
        }
    }
    // The host reads the text, as JSON or an install link, and its message for text it cannot read is shown under it.
    val read = {
        found = null
        picked = emptyList()
        pasteError = null
        reading = true
        scope.launch {
            attempt({ pasteError = it }) { found = api.listImportableMcpServers(Mcp.ListImportableMcpServersRequest.newBuilder().setText(text).build()).getOrThrow().serversList }
            reading = false
        }
        Unit
    }
    val servers = found?.map { it.server }
    Screen(
        stringResource(R.string.import_mcp_servers), onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer,
        actions = {
            BarAction(R.string.add, busy, picked.isNotEmpty()) {
                busy = true
                scope.launch {
                    if (attempt({ problem = it }) { for (i in picked) api.createMcpServer(servers.orEmpty()[i]).getOrThrow() }) onBack()
                    busy = false
                }
            }
        },
    ) { padding ->
        val names = agents
        if (names == null) {
            Box(Modifier.padding(padding).fillMaxSize()) { Unread(error) { tries++ } }
            return@Screen
        }
        val one = ListItemDefaults.segmentedShapes(0, 1)
        SettingsList(padding) {
            item {
                val picks = listOf(Pick("", stringResource(R.string.choose_agent))) + names.map { Pick(it, it) } + Pick(PASTE, stringResource(R.string.pasted_text))
                PickerRow(stringResource(R.string.agent), agent, picks, one, enabled = !busy && !reading) { agent = it }
            }
            if (pasted) {
                item { CodeField(R.string.pasted_text, text, "", one, minLines = 5) { text = it } }
                item { Button(onClick = read, enabled = !reading && !busy && text.isNotBlank(), modifier = Modifier.padding(top = 8.dp)) { Text(stringResource(R.string.find_servers)) } }
                pasteError?.let { why -> item { Footer(why, MaterialTheme.colorScheme.error) } }
                item { Footer(stringResource(R.string.paste_mcp_detail)) }
            }
            gap()
            if (servers == null) {
                if (if (pasted) reading else agent.isNotEmpty()) item { Box(Modifier.fillMaxWidth().padding(24.dp), contentAlignment = Alignment.Center) { LoadingIndicator() } }
            } else if (servers.isEmpty()) {
                item {
                    Unavailable(
                        Icons.Outlined.Dns, stringResource(R.string.no_mcp_to_import),
                        if (pasted) stringResource(R.string.no_mcp_in_text) else stringResource(R.string.no_mcp_in_agent, agent),
                    )
                }
            } else {
                item {
                    Group(servers.mapIndexed<Mcp.McpServer, SheetRow> { i, m ->
                        { shapes ->
                            val on = i in picked
                            SegmentedListItem(
                                checked = on, onCheckedChange = { picked = if (it) picked + i else picked - i }, shapes = shapes,
                                enabled = !busy && !mcpTaken(servers, have, picked, i),
                                leadingContent = { Checkbox(on, null) },
                                supportingContent = {
                                    Column {
                                        Target(m)
                                        val added = if (have.any { it.name == m.name }) stringResource(R.string.already_added) else null
                                        Text(listOfNotNull(scopeText(m, projects), added).joinToString(" · "), style = MaterialTheme.typography.bodySmall)
                                    }
                                },
                            ) { Text(m.name) }
                        }
                    })
                }
            }
            if (!pasted) item { Footer(stringResource(R.string.import_mcp_detail)) }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
