package me.alex4386.inaba.yoke.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.os.PersistableBundle
import android.text.format.DateUtils
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.selection.selectable
import androidx.compose.material3.Checkbox
import androidx.compose.material3.RadioButton
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import me.alex4386.inaba.yoke.thread.SCOPE_ACT
import me.alex4386.inaba.yoke.thread.SCOPE_READ
import me.alex4386.inaba.yoke.thread.tokenScopes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.Logout
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Apps
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.Photo
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.TabletMac
import androidx.compose.material.icons.outlined.Watch
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.Button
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
import androidx.compose.material3.LoadingIndicator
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogProperties
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.browserName
import me.alex4386.inaba.yoke.thread.capped
import me.alex4386.inaba.yoke.thread.shownName
import me.alex4386.inaba.yoke.thread.signInDetail

/** The account as others see it, leading to its page: picture, name, sign-in name, and whether it is an administrator (ProfileHeader). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ProfileRow(inaba: Inaba, user: Server.User, shapes: ListItemShapes, onClick: () -> Unit) {
    SegmentedListItem(
        onClick = onClick,
        shapes = shapes,
        leadingContent = { Avatar(inaba, user.id, user.avatarUrl, user.shownName, 56.dp) },
        supportingContent = {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("@${user.name}")
                if (user.admin) {
                    Badge(containerColor = MaterialTheme.colorScheme.primaryContainer, contentColor = MaterialTheme.colorScheme.onPrimaryContainer) { Text(stringResource(R.string.admin)) }
                }
            }
        },
    ) { Text(user.shownName, style = MaterialTheme.typography.titleMedium) }
}

/** How others see the account: its picture, its name, and for an administrator, stealth mode; signing out at its foot (ProfileView.swift). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ProfileScreen(app: YokeApp, inaba: Inaba, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val user by app.user.collectAsState()
    var name by rememberSaveable(user?.displayName) { mutableStateOf(user?.displayName.orEmpty()) }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val update = { change: Server.UpdateProfileRequest.Builder.() -> Unit ->
        scope.launch {
            busy = true
            try {
                app.user.value = inaba.auth.updateProfile(Server.UpdateProfileRequest.newBuilder().apply(change).build()).getOrThrow()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
            } finally {
                busy = false
            }
        }
        Unit
    }
    val unreadable = stringResource(R.string.photo_unreadable)
    val photo = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) {
            scope.launch {
                // The size and format the Swift sends (Picture.dataURL): a 128 pixel square PNG.
                val url = withContext(Dispatchers.IO) { pictureDataURL(context, uri) }
                if (url == null) problem = unreadable else update { setAvatar(url) }
            }
        }
    }
    val saveName = {
        val typed = name.trim()
        if (!busy && user != null && typed != user?.displayName) update { setDisplayName(typed) }
    }
    val one = ListItemDefaults.segmentedShapes(0, 1)
    Setup(stringResource(R.string.profile), onBack) {
        user?.let { u ->
            val has = u.avatarUrl.isNotEmpty()
            item {
                Box(Modifier.fillMaxWidth().padding(vertical = 16.dp), contentAlignment = Alignment.Center) {
                    Avatar(inaba, u.id, u.avatarUrl, u.shownName, 96.dp)
                    if (busy) LoadingIndicator()
                }
            }
            item {
                ActionRow(stringResource(if (has) R.string.change_photo else R.string.choose_photo), Icons.Outlined.Photo, ListItemDefaults.segmentedShapes(0, if (has) 2 else 1), enabled = !busy) {
                    runCatching { photo.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) }
                }
            }
            if (has) {
                item { ActionRow(stringResource(R.string.remove_photo), Icons.Outlined.Delete, ListItemDefaults.segmentedShapes(1, 2), danger = true, enabled = !busy) { update { setAvatar("") } } }
            }
            item { Footer(stringResource(R.string.photo_detail)) }
            item { Header(stringResource(R.string.display_name)) }
            item {
                OutlinedTextField(
                    name, { name = capped(it) }, Modifier.fillMaxWidth().padding(top = 8.dp), singleLine = true,
                    label = { Text(stringResource(R.string.display_name)) },
                    placeholder = { Text(u.name) },
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Words, imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { saveName() }),
                )
            }
            item { Footer(stringResource(R.string.display_name_detail)) }
            item {
                Button(onClick = saveName, enabled = !busy && name.trim() != u.displayName, modifier = Modifier.fillMaxWidth()) { Text(stringResource(R.string.save)) }
            }
            if (u.admin) {
                item { SwitchRow(stringResource(R.string.stealth_mode), u.stealth, one, Modifier.padding(top = 24.dp), enabled = !busy) { on -> update { setStealth(on) } } }
                item { Footer(stringResource(R.string.stealth_mode_detail)) }
            }
        }
        // At the foot of the account's own page. Not confirmed: signing out loses nothing and ends nobody's work
        // (decisions.md); the app goes back to the sign-in by itself.
        item { Box(Modifier.padding(top = 24.dp)) { SignOutRow(app, one) } }
        item { Footer(stringResource(R.string.sign_out_detail)) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** Sign Out: at once, with the token revoked behind it. */
@Composable
internal fun SignOutRow(app: YokeApp, shapes: ListItemShapes) {
    ActionRow(stringResource(R.string.sign_out), Icons.AutoMirrored.Outlined.Logout, shapes, danger = true) { app.signOut() }
}

/** A list of the account's own that is read once and again when pulled: on its way, why it did not come, that there is none, or its rows. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun <T> AccountList(
    title: String, onBack: () -> Unit, list: List<T>?, error: String?, load: suspend () -> Unit,
    actions: @Composable () -> Unit = {},
    /** What stands above the rows, and above there being none. */
    top: (LazyListScope.() -> Unit)? = null,
    empty: @Composable () -> Unit, rows: LazyListScope.(List<T>) -> Unit,
) {
    val scope = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { load() }
    Screen(title, onBack = onBack, actions = actions) { padding ->
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                refreshing = true
                scope.launch {
                    load()
                    refreshing = false
                }
            },
            modifier = Modifier.padding(padding).fillMaxSize(),
        ) {
            // The states too are in a list, so they can be pulled to read again.
            LazyColumn(Modifier.fillMaxSize()) {
                when {
                    list == null -> item { Box(Modifier.fillParentMaxSize()) { Unread(error) { scope.launch { load() } } } }
                    else -> {
                        top?.invoke(this)
                        if (list.isEmpty()) item { empty() } else rows(list)
                    }
                }
            }
            if (list != null) error?.let { ProblemBanner(it, Modifier.align(Alignment.BottomCenter)) }
        }
    }
}

/** One thing a row offers, in its menu and where it is swiped: one that takes the row away from the end, another from the start when swipe says so. */
internal class RowAction(val label: Int, val icon: ImageVector, val danger: Boolean = false, val swipe: Boolean = danger, val run: () -> Unit)

/**
 * A row with its actions: tapped or held, a menu of them; swiped from the end, the ones that take it away, and from the
 * start, the others it is swiped for, or with swipeFromEnd all of them from the end, the one that takes it away outermost.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ActedRow(
    title: String, detail: String, actions: List<RowAction>, busy: Boolean = false,
    leading: (@Composable () -> Unit)? = null, trailing: (@Composable () -> Unit)? = null,
    /** What went wrong with it, under its detail. */
    failure: String? = null,
    /** The title's type, for one that is an id and not a name. */
    titleFont: FontFamily? = null,
    swipeFromEnd: Boolean = false,
    /** What a tap opens, where it is not the menu, which a long press still is. */
    onClick: (() -> Unit)? = null,
) {
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    val others = actions.filter { it.swipe && !it.danger }.map { SwipeAction(it.label, it.icon, colors.primary, colors.onPrimary, it.run) }
    val removing = actions.filter { it.swipe && it.danger }.map { SwipeAction(it.label, it.icon, colors.error, colors.onError, it.run) }
    SwipeActions(if (swipeFromEnd) emptyList() else others, if (swipeFromEnd) others + removing else removing) {
        Box {
            ListItem(
                onClick = onClick ?: { menu = true },
                onLongClick = { menu = true },
                onLongClickLabel = stringResource(R.string.more),
                enabled = !busy,
                leadingContent = leading,
                supportingContent = {
                    Column {
                        Text(detail)
                        failure?.let { Text(it, color = colors.error) }
                    }
                },
                trailingContent = if (busy) ({ CircularProgressIndicator(Modifier.size(24.dp), strokeWidth = 2.dp) }) else trailing,
            ) { Text(title, fontFamily = titleFont) }
            DropdownMenu(menu, { menu = false }) {
                for (a in actions) {
                    val color = if (a.danger) colors.error else colors.onSurface
                    DropdownMenuItem(
                        text = { Text(stringResource(a.label), color = color) },
                        leadingIcon = { Icon(a.icon, null, tint = color) },
                        onClick = {
                            menu = false
                            a.run()
                        },
                    )
                }
            }
        }
    }
}

/** The browsers the account is signed in to, to sign any of them out. The app and others are under Signed-In Apps (SessionsView.swift). */
@Composable
internal fun SessionsScreen(inaba: Inaba, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    var sessions by remember { mutableStateOf<List<Server.LoginSession>?>(null) }
    var credit by remember { mutableStateOf<Server.LocationCredit?>(null) }
    var opened by remember { mutableStateOf<SignInFacts?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var revoking by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        try {
            val read = inaba.auth.listSessions(Server.ListSessionsRequest.getDefaultInstance()).getOrThrow()
            sessions = read.sessionsList
            credit = read.locationCredit.takeIf { read.hasLocationCredit() }
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }
    val revoke = { s: Server.LoginSession ->
        scope.launch {
            revoking = s.id
            try {
                inaba.auth.revokeSession(Server.RevokeSessionRequest.newBuilder().setId(s.id).build()).getOrThrow()
                sessions = sessions?.filter { it.id != s.id }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
            } finally {
                revoking = null
            }
        }
        Unit
    }
    opened?.let { return SignInPage(inaba, it) { opened = null } }
    AccountList(
        stringResource(R.string.signed_in_browsers), onBack, sessions, error, load,
        empty = { Unavailable(Icons.Outlined.Devices, stringResource(R.string.no_browsers), stringResource(R.string.no_browsers_detail)) },
    ) { list ->
        items(list, key = { it.id }) { s ->
            val agent = s.userAgent
            ActedRow(
                // An older server does not say; the browser's own words are read here then.
                s.device.ifEmpty { browserName(agent) }, signInDetail(s.createdAt, s.hasLastUsedAt(), s.lastUsedAt, placeOf(s.location, s.localNetwork), s.lastIp),
                listOf(RowAction(R.string.sign_out, Icons.AutoMirrored.Outlined.Logout, danger = true) { revoke(s) }),
                busy = revoking == s.id,
                onClick = { opened = factsOf(s) },
                // As SessionsView.symbol tells a phone, a tablet and a computer apart.
                leading = { Icon(if ("iPhone" in agent || "Android" in agent) Icons.Outlined.Smartphone else if ("iPad" in agent) Icons.Outlined.TabletMac else Icons.Outlined.Laptop, null) },
            )
        }
        item { Footer(stringResource(R.string.browsers_detail)) }
        item { CreditFooter(credit) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** When a sign-in was made and last used, and where from, a line each: a browser's or an app's (SignInDetails in SessionsView.swift). */
@Composable
private fun signInDetail(created: com.google.protobuf.Timestamp, used: Boolean, lastUsed: com.google.protobuf.Timestamp, location: String, ip: String): String {
    val context = LocalContext.current
    val at = DateUtils.formatDateTime(context, ThreadLog.ms(created), DATE or DateUtils.FORMAT_SHOW_TIME)
    val ago = if (used) stringResource(R.string.last_used, DateUtils.getRelativeTimeSpanString(ThreadLog.ms(lastUsed), System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS).toString()) else null
    return signInDetail(stringResource(R.string.signed_in_at, at), ago, location, ip)
}

/** The apps the account is signed in to (this one on each device, and others that signed in the same way), to sign any of them out (AppsView.swift). */
@Composable
internal fun AppsScreen(inaba: Inaba, onBack: () -> Unit) {
    val scope = rememberCoroutineScope()
    var apps by remember { mutableStateOf<List<Server.SignedInApp>?>(null) }
    var credit by remember { mutableStateOf<Server.LocationCredit?>(null) }
    var opened by remember { mutableStateOf<SignInFacts?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var signingOut by remember { mutableStateOf<Server.SignedInApp?>(null) }
    var revoking by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val tooOld = stringResource(R.string.apps_server_too_old)
    val load: suspend () -> Unit = {
        try {
            val read = inaba.auth.listApps(Server.ListAppsRequest.getDefaultInstance()).getOrThrow()
            apps = read.appsList
            credit = read.locationCredit.takeIf { read.hasLocationCredit() }
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // A server from before ListApps keeps apps among its API tokens, as the web UI says by hiding the list.
            error = if ((e as? ConnectException)?.code == Code.UNIMPLEMENTED) tooOld else Problem.describe(e)
        }
    }
    val revoke = { a: Server.SignedInApp ->
        scope.launch {
            revoking = a.id
            try {
                inaba.auth.revokeApp(Server.RevokeAppRequest.newBuilder().setId(a.id).build()).getOrThrow()
                apps = apps?.filter { it.id != a.id }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                problem = Problem.describe(e)
            } finally {
                revoking = null
            }
        }
        Unit
    }
    opened?.let { return SignInPage(inaba, it) { opened = null } }
    AccountList(
        stringResource(R.string.signed_in_apps), onBack, apps, error, load,
        empty = { Unavailable(Icons.Outlined.Apps, stringResource(R.string.no_apps), stringResource(R.string.no_apps_detail)) },
    ) { list ->
        items(list, key = { it.id }) { a ->
            // An MCP client's grant: the name it gave itself, said to be its own, where it sends the browser back to, and what it may do.
            val grant = if (a.clientName.isEmpty()) emptyList() else listOf(
                stringResource(R.string.mcp_client_claim) + " · " + if (a.redirectHost.isEmpty()) stringResource(R.string.returns_to_device) else stringResource(R.string.returns_to, a.redirectHost),
                scopesShown(a.scopesList),
            )
            ActedRow(
                a.clientName.ifEmpty { a.name },
                (listOf(listOf(a.device, a.os).filter { it.isNotEmpty() }.joinToString(" · ")) + grant +
                    signInDetail(a.createdAt, a.hasLastUsedAt(), a.lastUsedAt, placeOf(a.location, a.localNetwork), a.lastIp)).filter { it.isNotEmpty() }.joinToString("\n"),
                // This device signs out from Settings' own Sign Out, as the web UI keeps its own browser's.
                if (a.current) emptyList() else listOf(RowAction(R.string.sign_out, Icons.AutoMirrored.Outlined.Logout, danger = true) { signingOut = a }),
                busy = revoking == a.id,
                onClick = { opened = factsOf(a) },
                // From its model, or the name it signed in with, as AppsView.symbol does.
                leading = {
                    val of = a.model + " " + a.name
                    Icon(if (a.clientName.isNotEmpty()) Icons.Outlined.Key else if ("iPad" in of) Icons.Outlined.TabletMac else if ("Watch" in of) Icons.Outlined.Watch else if ("Mac" in of) Icons.Outlined.Laptop else Icons.Outlined.Smartphone, null)
                },
                trailing = if (a.current) ({ Text(stringResource(R.string.this_device)) }) else null,
            )
        }
        item { CreditFooter(credit) }
    }
    signingOut?.let { a ->
        ConfirmDialog(a.clientName.ifEmpty { a.name }, stringResource(if (a.clientName.isEmpty()) R.string.sign_out_app_detail else R.string.revoke_grant_detail), stringResource(R.string.sign_out), { signingOut = null }) { revoke(a) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

internal const val DATE = DateUtils.FORMAT_SHOW_DATE or DateUtils.FORMAT_SHOW_YEAR or DateUtils.FORMAT_ABBREV_MONTH

/** The account's API tokens: scripts send one as an Authorization: Bearer header to act as the person (TokensView.swift). */
@Composable
internal fun TokensScreen(app: YokeApp, inaba: Inaba, onBack: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val copy = rememberCopy()
    // The token this app signed in with.
    val own = remember { app.store.tokenId }
    var tokens by remember { mutableStateOf<List<Server.Token>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var creating by rememberSaveable { mutableStateOf(false) }
    var revoking by remember { mutableStateOf<Server.Token?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        try {
            tokens = inaba.auth.listTokens(Server.ListTokensRequest.getDefaultInstance()).getOrThrow().tokensList
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }
    val revoke = { t: Server.Token ->
        // Its own: signing out revokes it, and leaves this screen.
        if (t.id == own) {
            app.signOut()
        } else {
            scope.launch {
                try {
                    inaba.auth.revokeToken(Server.RevokeTokenRequest.newBuilder().setId(t.id).build()).getOrThrow()
                    tokens = tokens?.filter { it.id != t.id }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    problem = Problem.describe(e)
                }
            }
        }
        Unit
    }
    AccountList(
        stringResource(R.string.api_tokens), onBack, tokens, error, load,
        actions = { IconButton(onClick = { creating = true }) { Icon(Icons.Filled.Add, stringResource(R.string.new_token)) } },
        empty = {
            Unavailable(Icons.Outlined.Key, stringResource(R.string.no_api_tokens)) { Button(onClick = { creating = true }) { Text(stringResource(R.string.new_token)) } }
        },
    ) { list ->
        items(list, key = { it.id }) { t ->
            ActedRow(
                t.name, stringResource(R.string.created_at, DateUtils.formatDateTime(context, ThreadLog.ms(t.createdAt), DATE)) + "\n" + scopesShown(t.scopesList),
                listOf(
                    RowAction(R.string.copy_name, Icons.Outlined.ContentCopy) { copy(t.name) },
                    RowAction(R.string.revoke, Icons.Outlined.Delete, danger = true) { revoking = t },
                ),
                trailing = if (t.id == own) ({ Text(stringResource(R.string.this_device)) }) else null,
            )
        }
        item { Footer(stringResource(R.string.tokens_detail)) }
    }
    if (creating) {
        NewTokenDialog(inaba) {
            creating = false
            scope.launch { load() }
        }
    }
    revoking?.let { t ->
        AlertDialog(
            onDismissRequest = { revoking = null },
            title = { Text(t.name) },
            text = { Text(stringResource(if (t.id == own) R.string.revoke_own_token_detail else R.string.revoke_token_detail)) },
            confirmButton = {
                TextButton(onClick = {
                    revoking = null
                    revoke(t)
                }) { Text(stringResource(R.string.revoke_token), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { revoking = null }) { Text(stringResource(R.string.cancel)) } },
        )
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** Naming a new token, then its secret, shown this once: neither a tap beside it nor back closes that, only Done, as it cannot be shown again (NewTokenView). */
@Composable
private fun NewTokenDialog(inaba: Inaba, onDone: () -> Unit) {
    val scope = rememberCoroutineScope()
    var name by rememberSaveable { mutableStateOf("") }
    // Kept over rotation: it cannot be asked for again.
    var secret by rememberSaveable { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    // Full access, or a token for MCP clients with the boxes' scopes; the server takes the latter only while MCP connections are on.
    var forMcp by rememberSaveable { mutableStateOf(false) }
    var read by rememberSaveable { mutableStateOf(true) }
    var act by rememberSaveable { mutableStateOf(false) }
    var mcpOn by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { mcpOn = runCatching { inaba.auth.getConfig(Server.GetConfigRequest.getDefaultInstance()).getOrThrow().mcpEnabled }.getOrDefault(false) }
    val scopes = if (forMcp) tokenScopes(read, act) else emptyList()
    val ready = name.isNotBlank() && (!forMcp || scopes.isNotEmpty())
    val create = {
        val n = name.trim()
        if (ready && !busy) {
            scope.launch {
                busy = true
                try {
                    secret = inaba.auth.createToken(Server.CreateTokenRequest.newBuilder().setName(n).addAllScopes(scopes).build()).getOrThrow().secret
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    error = Problem.describe(e)
                } finally {
                    busy = false
                }
            }
        }
    }
    AlertDialog(
        onDismissRequest = onDone,
        properties = DialogProperties(dismissOnBackPress = secret.isEmpty(), dismissOnClickOutside = secret.isEmpty()),
        title = { Text(stringResource(R.string.new_token)) },
        text = {
            if (secret.isEmpty()) {
                Column(Modifier.verticalScroll(rememberScrollState())) {
                    OutlinedTextField(
                        name, { name = it }, Modifier.fillMaxWidth(), singleLine = true,
                        label = { Text(stringResource(R.string.name)) },
                        isError = error.isNotEmpty(),
                        supportingText = if (error.isEmpty()) null else ({ Text(error) }),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Done),
                        keyboardActions = KeyboardActions(onDone = { create() }),
                    )
                    PickRow(stringResource(R.string.token_full_access), stringResource(R.string.token_full_access_detail), !forMcp, Role.RadioButton, onClick = { forMcp = false }) { RadioButton(!forMcp, null) }
                    PickRow(stringResource(R.string.token_for_mcp), stringResource(if (mcpOn) R.string.token_for_mcp_detail else R.string.token_mcp_off), forMcp, Role.RadioButton, enabled = mcpOn || forMcp, onClick = { forMcp = true }) { RadioButton(forMcp, null, enabled = mcpOn || forMcp) }
                    if (forMcp) {
                        // Act brings Read: checking Act checks Read, and unchecking Read unchecks Act.
                        PickRow(stringResource(R.string.scope_read), stringResource(R.string.scope_read_detail), read, Role.Checkbox, onClick = { read = !read; if (!read) act = false }) { Checkbox(read, null) }
                        PickRow(stringResource(R.string.scope_act), stringResource(R.string.scope_act_detail), act, Role.Checkbox, onClick = { act = !act; if (act) read = true }) { Checkbox(act, null) }
                    }
                }
            } else {
                SecretShown(stringResource(R.string.secret), secret, stringResource(R.string.secret_detail))
            }
        },
        confirmButton = {
            if (secret.isNotEmpty()) {
                TextButton(onClick = onDone) { Text(stringResource(R.string.done)) }
            } else if (busy) {
                CircularProgressIndicator(Modifier.padding(12.dp).size(24.dp), strokeWidth = 2.dp)
            } else {
                TextButton(onClick = { create() }, enabled = ready) { Text(stringResource(R.string.create)) }
            }
        },
        dismissButton = if (secret.isEmpty()) ({ TextButton(onClick = onDone) { Text(stringResource(R.string.cancel)) } }) else null,
    )
}

/** A choice in a dialog, a radio button or a box, with what it means under it. */
@Composable
private fun PickRow(title: String, detail: String, picked: Boolean, role: Role, enabled: Boolean = true, onClick: () -> Unit, control: @Composable () -> Unit) {
    Row(Modifier.fillMaxWidth().selectable(picked, enabled = enabled, role = role, onClick = onClick).heightIn(min = 56.dp).padding(vertical = 4.dp), verticalAlignment = Alignment.CenterVertically) {
        control()
        Column(Modifier.padding(start = 8.dp)) {
            Text(title, style = MaterialTheme.typography.bodyLarge, color = if (enabled) Color.Unspecified else MaterialTheme.colorScheme.onSurface.copy(alpha = 0.38f))
            Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }
}

/** What a token or a grant may do, as its scopes say; none is the whole API. */
@Composable
internal fun scopesShown(scopes: List<String>): String =
    if (scopes.isEmpty()) stringResource(R.string.token_full_access)
    else scopes.map { when (it) { SCOPE_READ -> stringResource(R.string.scope_read); SCOPE_ACT -> stringResource(R.string.scope_act); else -> it } }.joinToString(", ")

/** A secret shown once: selectable, with Copy and Share (SecretSection). */
@Composable
internal fun SecretShown(title: String, secret: String, footer: String) {
    val context = LocalContext.current
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(title, style = MaterialTheme.typography.labelLarge)
        SelectionContainer { Text(secret, fontFamily = FontFamily.Monospace) }
        Row {
            TextButton(onClick = { copySecret(context, secret) }) { Text(stringResource(R.string.copy)) }
            TextButton(onClick = {
                runCatching { context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, secret), null)) }
            }) { Text(stringResource(R.string.share)) }
        }
        Text(footer, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/** A secret on the clipboard, marked as one so the system does not show it in the clipboard's preview. */
internal fun copySecret(context: Context, secret: String) {
    val clip = ClipData.newPlainText(null, secret)
    clip.description.extras = PersistableBundle().apply { putBoolean("android.content.extra.IS_SENSITIVE", true) }
    context.getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
}
