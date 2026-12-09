package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.BackHand
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.deviceCode
import me.alex4386.inaba.yoke.thread.inviteToken

/**
 * What `inaba login` links to (/ui/device?code=…): checking a machine's code, then approving it as a host, or not
 * (ApproveMachineView.swift). onOpen gets the approved host's id, to open it; onBack leaves, as Done does when denied.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun ApproveMachineScreen(inaba: Inaba, initial: String, onBack: () -> Unit, onOpen: (hostId: String) -> Unit) {
    val scope = rememberCoroutineScope()
    var code by rememberSaveable { mutableStateOf(initial.uppercase().take(9)) }
    var login by remember { mutableStateOf<Server.HostLogin?>(null) }
    var name by rememberSaveable { mutableStateOf("") }
    var shared by rememberSaveable { mutableStateOf(false) }
    var canShare by remember { mutableStateOf(false) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }
    // How it ended, kept over a turn of the screen, when the code no longer leads anywhere: the host's id and name, or
    // an empty id when it was denied.
    var doneId by rememberSaveable { mutableStateOf<String?>(null) }
    var doneName by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }

    // One call at a time, with why it failed in the server's words, or yoke's for the network's.
    val send = { call: suspend () -> Unit ->
        if (!busy) {
            busy = true
            error = ""
            scope.launch {
                try {
                    call()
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
    val look = {
        deviceCode(code)?.let { c ->
            send {
                val l = inaba.hosts.getHostLogin(Server.GetHostLoginRequest.newBuilder().setUserCode(c).build()).getOrThrow()
                // The name typed already stays, over a turn of the screen.
                if (name.isEmpty()) name = l.name
                login = l
            }
        }
        Unit
    }
    LaunchedEffect(Unit) {
        if (doneId != null) return@LaunchedEffect
        if (deviceCode(code) != null) look() else runCatching { focus.requestFocus() }
        // Sharing with every account is for those who may add shared hosts.
        canShare = runCatching { inaba.auth.whoAmI(Server.WhoAmIRequest.getDefaultInstance()).getOrThrow() }.getOrNull()
            ?.let { it.admin || Server.Permission.PERMISSION_MANAGE_HOSTS in it.permissionsList } == true
    }

    Form(stringResource(R.string.connect_a_host), onBack) {
        val ended = doneId
        val l = login
        when {
            ended != null -> Unavailable(
                if (ended.isEmpty()) Icons.Outlined.BackHand else Icons.Outlined.CheckCircle,
                if (ended.isEmpty()) stringResource(R.string.sign_in_denied) else stringResource(R.string.is_connected, doneName),
                stringResource(if (ended.isEmpty()) R.string.sign_in_denied_detail else R.string.is_connected_detail),
                tint = if (ended.isEmpty()) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary,
            ) {
                Button(onClick = { if (ended.isEmpty()) onBack() else onOpen(ended) }) { Text(stringResource(if (ended.isEmpty()) R.string.done else R.string.open_the_host)) }
            }
            l == null -> {
                OutlinedTextField(
                    value = code,
                    // As typed: capitals, and no longer than a code with its dash.
                    onValueChange = { code = it.uppercase().take(9) },
                    label = { Text(stringResource(R.string.code)) },
                    placeholder = { Text("BCDF-GHJK", Modifier.fillMaxWidth(), textAlign = TextAlign.Center) },
                    singleLine = true,
                    textStyle = MaterialTheme.typography.headlineMedium.copy(fontFamily = FontFamily.Monospace, textAlign = TextAlign.Center),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false, keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { look() }),
                    modifier = Modifier.fillMaxWidth().padding(top = 8.dp).focusRequester(focus),
                )
                Footer(stringResource(R.string.enter_code_detail))
                Failure(error)
                BusyButton(stringResource(R.string.continue_), busy, enabled = deviceCode(code) != null, onClick = look)
            }
            else -> {
                val spelled = stringResource(R.string.code_spelled, l.userCode.toList().joinToString(" "))
                SegmentedListItem(
                    shapes = ListItemDefaults.segmentedShapes(0, 1),
                    leadingContent = { Icon(Icons.Outlined.Laptop, null) },
                    supportingContent = if (l.address.isEmpty()) null else ({ Text(stringResource(R.string.from_address, l.address)) }),
                    trailingContent = {
                        Text(
                            l.userCode, Modifier.semantics { contentDescription = spelled },
                            style = MaterialTheme.typography.titleMedium, fontFamily = FontFamily.Monospace, fontWeight = FontWeight.SemiBold,
                        )
                    },
                ) { Text(l.name.ifEmpty { stringResource(R.string.unnamed_machine) }) }
                Footer(stringResource(R.string.check_code_detail))
                Header(stringResource(R.string.host_name))
                OutlinedTextField(
                    name, { name = it }, Modifier.fillMaxWidth().padding(top = 8.dp), singleLine = true,
                    label = { Text(stringResource(R.string.host_name)) },
                )
                if (canShare) {
                    Header(stringResource(R.string.who_can_use_it))
                    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(top = 8.dp)) {
                        listOf(false to R.string.only_me, true to R.string.everyone).forEachIndexed { i, (value, label) ->
                            SegmentedButton(shared == value, { shared = value }, SegmentedButtonDefaults.itemShape(i, 2)) { Text(stringResource(label)) }
                        }
                    }
                    Footer(stringResource(if (shared) R.string.shared_host_detail else R.string.own_host_detail))
                }
                Failure(error)
                BusyButton(stringResource(R.string.approve), busy, enabled = name.isNotBlank()) {
                    send {
                        val host = inaba.hosts.approveHostLogin(
                            Server.ApproveHostLoginRequest.newBuilder().setUserCode(l.userCode).setName(name.trim()).setShared(canShare && shared).build(),
                        ).getOrThrow()
                        doneName = host.name
                        doneId = host.id
                    }
                }
                OutlinedButton(
                    onClick = {
                        send {
                            inaba.hosts.denyHostLogin(Server.DenyHostLoginRequest.newBuilder().setUserCode(l.userCode).build()).getOrThrow()
                            doneId = ""
                        }
                    },
                    enabled = !busy,
                    colors = ButtonDefaults.outlinedButtonColors(contentColor = MaterialTheme.colorScheme.error),
                    modifier = Modifier.fillMaxWidth(),
                ) { Text(stringResource(R.string.deny)) }
            }
        }
    }
}

/**
 * An invite to a host (/ui/invite/{token}), opened: what it leads to and grants, and joining it. Without a token it
 * asks for the link or code first (AcceptInviteView.swift). onJoined gets the host's id, to open it.
 */
@Composable
internal fun AcceptInviteScreen(inaba: Inaba, initial: String, onBack: () -> Unit, onJoined: (hostId: String) -> Unit) {
    val scope = rememberCoroutineScope()
    var typed by rememberSaveable { mutableStateOf(initial) }
    var invite by remember { mutableStateOf<Server.HostInvite?>(null) }
    var token by remember { mutableStateOf("") }
    // The caller's role on the host now, when it is listed: a member opening a manager's invite is raised.
    var current by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf("") }

    val send = { call: suspend () -> Unit ->
        if (!busy) {
            busy = true
            error = ""
            scope.launch {
                try {
                    call()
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
    val look = {
        inviteToken(typed)?.let { t ->
            send {
                val i = inaba.hosts.getHostInvite(Server.GetHostInviteRequest.newBuilder().setToken(t).build()).getOrThrow()
                current = runCatching { inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow() }.getOrNull()
                    ?.hostsList?.firstOrNull { it.id == i.hostId }?.role.orEmpty()
                token = t
                invite = i
            }
        }
        Unit
    }
    LaunchedEffect(Unit) { if (inviteToken(typed) != null) look() }

    Form(stringResource(R.string.invite), onBack) {
        val i = invite
        if (i == null) {
            OutlinedTextField(
                typed, { typed = it }, Modifier.fillMaxWidth().padding(top = 8.dp), singleLine = true,
                label = { Text(stringResource(R.string.invite_link_or_code)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                keyboardActions = KeyboardActions(onGo = { look() }),
            )
            Footer(stringResource(R.string.invite_paste_detail))
            Failure(error)
            BusyButton(stringResource(R.string.continue_), busy, enabled = inviteToken(typed) != null, onClick = look)
        } else {
            val raises = i.joined && i.role == "manager" && current == "member"
            Column(Modifier.padding(horizontal = 16.dp, vertical = 16.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.join_host, i.hostName), style = MaterialTheme.typography.headlineSmall)
                Text(
                    when {
                        raises -> stringResource(R.string.invite_raises)
                        i.joined -> stringResource(R.string.invite_joined_already)
                        i.ownerName.isEmpty() -> stringResource(R.string.invited_to_host)
                        else -> stringResource(R.string.invited_to_host_by, i.ownerName)
                    },
                    style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (!i.joined) Text(stringResource(if (i.role == "manager") R.string.join_as_manager else R.string.join_as_member), style = MaterialTheme.typography.bodyLarge)
            }
            Failure(error)
            BusyButton(stringResource(if (raises) R.string.become_manager else if (i.joined) R.string.open else R.string.join), busy) {
                send { onJoined(inaba.hosts.acceptHostInvite(Server.AcceptHostInviteRequest.newBuilder().setToken(token).build()).getOrThrow().id) }
            }
        }
    }
}

/** A page of fields and their buttons, on Settings' ground, scrolling over the keyboard. */
@Composable
private fun Form(title: String, onBack: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    Screen(title, onBack = onBack, background = MaterialTheme.colorScheme.surfaceContainer) { padding ->
        Column(
            Modifier.padding(padding).fillMaxSize().imePadding().verticalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, bottom = 24.dp),
            content = content,
        )
    }
}

/** Why a call failed, said aloud as it appears; nothing when it did not. */
@Composable
private fun Failure(error: String) {
    if (error.isEmpty()) return
    Row(
        Modifier.fillMaxWidth().padding(16.dp).semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Outlined.WarningAmber, null, tint = MaterialTheme.colorScheme.error)
        Text(error, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
    }
}

/** The page's main button, which turns while its call is out. */
@Composable
private fun BusyButton(text: String, busy: Boolean, enabled: Boolean = true, onClick: () -> Unit) {
    Button(onClick = onClick, enabled = enabled && !busy, modifier = Modifier.fillMaxWidth().padding(top = 16.dp)) {
        Box(contentAlignment = Alignment.Center) {
            // Named by what it stands in for, so the button still says what is under way.
            if (busy) CircularProgressIndicator(Modifier.size(18.dp).semantics { contentDescription = text }, strokeWidth = 2.dp) else Text(text)
        }
    }
}
