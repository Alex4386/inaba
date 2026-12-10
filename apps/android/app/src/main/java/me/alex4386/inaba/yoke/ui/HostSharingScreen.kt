package me.alex4386.inaba.yoke.ui

import androidx.compose.runtime.retain.retain
import android.content.Intent
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.PersonRemove
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import inaba.v1.Server
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.inviteURL

// Who a host is shared with: the people invited, and the invite links still waiting. For its owner and managers, whom
// Host Settings alone shows the way here. Inaba Yoke's HostSettings/HostSharingView.swift (HostSharingView,
// InvitesSection, CreateInviteView).

/** The longest note an invite takes, as the web UI and iOS cut it. */
private const val MAX_NOTE = 200

/** A caller's place on a host, by the names the server sends (HostRole.label in HostSettingsSupport.swift). */
internal fun roleLabel(role: String): Int = when (role) {
    "owner" -> R.string.role_owner
    "manager" -> R.string.role_manager
    "member" -> R.string.role_member
    "everyone" -> R.string.everyone
    else -> R.string.no_access
}

/** What the invite links ask before one or all of them go. */
private sealed interface InviteAsk {
    class Revoke(val invite: Server.PendingHostInvite) : InviteAsk
    data object RevokeAll : InviteAsk
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostSharingScreen(inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val scope = rememberCoroutineScope()
    var members by remember { mutableStateOf<List<Server.HostMember>?>(null) }
    // Counted up to have the invite links read again, as the members are when the list is pulled.
    var reads by remember { mutableIntStateOf(0) }
    var error by remember { mutableStateOf<String?>(null) }
    var problem by remember { mutableStateOf<String?>(null) }
    var removing by remember { mutableStateOf<Server.HostMember?>(null) }
    var refreshing by remember { mutableStateOf(false) }
    /** Does one thing with the server, and says once why it could not. */
    suspend fun attempt(failed: (String) -> Unit = { problem = it }, body: suspend () -> Unit) {
        try {
            body()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed(Problem.describe(e))
        }
    }
    suspend fun loadMembers() = attempt({ error = it }) {
        members = inaba.hosts.listHostMembers(Server.ListHostMembersRequest.newBuilder().setHostId(vm.hostId).build()).getOrThrow().membersList
        error = null
    }
    LaunchedEffect(vm) {
        // Opened from the hosts list, the workspace has not read its host yet: whether it is shared words what is said here.
        if (vm.host == null) launch { vm.refreshHost() }
        loadMembers()
    }
    val host = vm.host
    Screen(stringResource(R.string.sharing), onBack = to::back) { padding ->
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                refreshing = true
                reads++
                scope.launch { loadMembers() }.invokeOnCompletion { refreshing = false }
            },
            modifier = Modifier.padding(padding).fillMaxSize(),
        ) {
            LazyColumn(Modifier.fillMaxSize()) {
                item { Header(stringResource(R.string.people_invited)) }
                items(members.orEmpty(), key = { "member:" + it.userId }) { m ->
                    ActedRow(
                        m.name, stringResource(roleLabel(m.role)),
                        listOf(RowAction(R.string.remove, Icons.Outlined.PersonRemove, danger = true) { removing = m }),
                        leading = { Avatar(inaba, m.userId, m.avatarUrl, m.name, 40.dp) },
                    )
                }
                if (members?.isEmpty() == true) item { ListItem { Text(stringResource(R.string.no_one_yet), color = MaterialTheme.colorScheme.onSurfaceVariant) } }
                if (members == null) {
                    val why = error
                    item {
                        if (why == null) {
                            Box(Modifier.fillMaxWidth().height(96.dp)) { Unread(null) {} }
                        } else {
                            ListItem(supportingContent = { TextButton(onClick = { scope.launch { loadMembers() } }) { Text(stringResource(R.string.try_again)) } }) {
                                Text(why, color = MaterialTheme.colorScheme.error)
                            }
                        }
                    }
                }
                if (host != null) item { Footer(stringResource(if (host.shared) R.string.sharing_detail_shared else R.string.sharing_detail_personal)) }
                item { Header(stringResource(R.string.invite_links)) }
                if (host != null) item { InvitesSection(inaba, host, reads) }
                item { Spacer(Modifier.height(24.dp)) }
            }
        }
    }
    removing?.let { m ->
        ConfirmDialog(stringResource(R.string.remove_member_confirm, m.name), stringResource(R.string.remove_member_detail), stringResource(R.string.remove), { removing = null }) {
            scope.launch {
                attempt {
                    inaba.hosts.removeHostMember(Server.RemoveHostMemberRequest.newBuilder().setHostId(vm.hostId).setUserId(m.userId).build()).getOrThrow()
                    members = members?.filter { it.userId != m.userId }
                }
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/**
 * A host's invite links still waiting, to make one more or take them back: under Sharing, and under the host as an
 * administrator sees it (InvitesSection). reads is counted up to have them read again.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun InvitesSection(inaba: Inaba, host: Server.Host, reads: Int = 0) {
    val scope = rememberCoroutineScope()
    var invites by remember { mutableStateOf<List<Server.PendingHostInvite>?>(null) }
    var asking by remember { mutableStateOf<InviteAsk?>(null) }
    var creating by rememberSaveable { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    suspend fun load() = attempt({ problem = it }) {
        invites = inaba.hosts.listHostInvites(Server.ListHostInvitesRequest.newBuilder().setHostId(host.id).build()).getOrThrow().invitesList
    }
    LaunchedEffect(host.id, reads) { load() }
    Column {
        for (i in invites.orEmpty()) {
            key(i.id) {
                val made = if (i.createdBy.isEmpty()) null else stringResource(R.string.made_by, i.createdBy)
                val expires = stringResource(R.string.expires, relativeTime(ThreadLog.ms(i.expiresAt)))
                ActedRow(
                    listOf(stringResource(roleLabel(i.role)), i.note).filter { it.isNotEmpty() }.joinToString(" · "),
                    listOfNotNull(made, expires).joinToString(" · "),
                    // Worded apart from a token's Revoke: Korean cancels an invite but revokes a token.
                    listOf(RowAction(R.string.invite_revoke, Icons.Outlined.Delete, danger = true) { asking = InviteAsk.Revoke(i) }),
                )
            }
        }
        ActionRow(stringResource(R.string.invite_more), Icons.Filled.Add, ListItemDefaults.segmentedShapes(0, 1)) { creating = true }
        invites?.let { list ->
            if (list.size > 1) {
                ActionRow(stringResource(R.string.revoke_all_count, list.size), Icons.Outlined.Delete, ListItemDefaults.segmentedShapes(0, 1), danger = true) { asking = InviteAsk.RevokeAll }
            }
            if (list.isEmpty()) Footer(stringResource(R.string.no_pending_invites))
        }
    }
    if (creating) {
        CreateInviteSheet(inaba, host) {
            creating = false
            scope.launch { load() }
        }
    }
    val dismiss = { asking = null }
    when (val a = asking) {
        is InviteAsk.Revoke -> ConfirmDialog(
            stringResource(R.string.revoke_invite_confirm), stringResource(R.string.revoke_invite_detail), stringResource(R.string.invite_revoke), dismiss,
        ) {
            scope.launch {
                attempt({ problem = it }) { inaba.hosts.revokeHostInvite(Server.RevokeHostInviteRequest.newBuilder().setHostId(host.id).setId(a.invite.id).build()).getOrThrow() }
                load()
            }
        }
        InviteAsk.RevokeAll -> ConfirmDialog(
            stringResource(R.string.revoke_invites_confirm), stringResource(R.string.revoke_invites_detail), stringResource(R.string.revoke_all), dismiss,
        ) {
            scope.launch {
                attempt({ problem = it }) { inaba.hosts.revokeHostInvites(Server.RevokeHostInvitesRequest.newBuilder().setHostId(host.id).build()).getOrThrow() }
                load()
            }
        }
        null -> {}
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** Making an invite link: the role it gives and a note, then the link, shown once, to share (CreateInviteView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun CreateInviteSheet(inaba: Inaba, host: Server.Host, onDismiss: () -> Unit) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    // Everyone uses an open shared host already: an invite to it is for making a manager.
    val open = host.shared && !host.restricted
    var role by rememberSaveable { mutableStateOf(if (open) "manager" else "member") }
    var note by rememberSaveable { mutableStateOf("") }
    // Kept over rotation: the server tells it once.
    // Kept over rotation in memory alone: the link lets whoever has it in, so it is not handed to saved state.
    var link by retain { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    RowsSheet(stringResource(R.string.invite_to, host.name), onDismiss) {
        Spacer(Modifier.height(16.dp))
        if (link.isNotEmpty()) {
            Group(listOf<SheetRow>(
                { shapes -> SegmentedListItem(shapes = shapes) { SelectionContainer { Text(link, style = MaterialTheme.typography.bodyMedium, fontFamily = FontFamily.Monospace) } } },
                { shapes ->
                    ActionRow(stringResource(R.string.share_link), Icons.Outlined.Share, shapes) {
                        runCatching { context.startActivity(Intent.createChooser(Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, link), null)) }
                    }
                },
                // Whoever has it can join: kept out of the clipboard's preview, as a token is.
                { shapes -> ActionRow(stringResource(R.string.copy_link), Icons.Outlined.ContentCopy, shapes) { copySecret(context, link) } },
            ))
            Footer(stringResource(R.string.invite_link_detail))
            return@RowsSheet
        }
        Group(listOf<SheetRow>(
            { shapes ->
                PickerRow(stringResource(R.string.role), role, listOf("member", "manager").map { Pick(it, stringResource(roleLabel(it))) }, shapes) { role = it }
            },
            { shapes ->
                SegmentedListItem(shapes = shapes) {
                    OutlinedTextField(
                        note, { note = it.take(MAX_NOTE) }, Modifier.fillMaxWidth(), singleLine = true,
                        label = { Text(stringResource(R.string.note)) }, placeholder = { Text(stringResource(R.string.note_prompt)) },
                    )
                }
            },
        ))
        Footer(stringResource(if (open) R.string.invite_open_detail else R.string.invite_role_detail))
        Button(
            onClick = {
                scope.launch {
                    busy = true
                    try {
                        val request = Server.CreateHostInviteRequest.newBuilder().setHostId(host.id).setRole(role).setNote(note.trim()).build()
                        link = inviteURL(inaba.server, inaba.hosts.createHostInvite(request).getOrThrow().token)
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        problem = Problem.describe(e)
                    } finally {
                        busy = false
                    }
                }
            },
            enabled = !busy, modifier = Modifier.fillMaxWidth().padding(top = 8.dp),
        ) { Text(stringResource(R.string.create)) }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
