package me.alex4386.inaba.yoke.ui

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.People
import androidx.compose.material.icons.outlined.PersonAdd
import androidx.compose.material.icons.outlined.PersonRemove
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.text.drawText
import androidx.compose.ui.text.rememberTextMeasurer
import android.icu.text.NumberFormat
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import inaba.v1.Host
import inaba.v1.Server
import java.util.Locale
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.accountsMatching
import me.alex4386.inaba.yoke.thread.adminHostsListed
import me.alex4386.inaba.yoke.thread.bytes
import me.alex4386.inaba.yoke.thread.cpuSamples
import me.alex4386.inaba.yoke.thread.platformName
import me.alex4386.inaba.yoke.thread.share
import me.alex4386.inaba.yoke.thread.shownName

// Every host on the server, for an administrator, and one of them: Inaba Yoke's Admin/AdminHostsView.swift
// (AdminHostsView, AdminHostDetailView, AddMemberView). Swift Charts draws the CPU's last minute there, a Canvas here.

/** How often a host's system is read again while its page is up: the chart's step. */
private const val STATUS_EVERY = 2_000L

/** Whether a host is online, when it last was, or that it never connected. */
@Composable
private fun seen(host: Server.Host): String = when {
    host.online -> stringResource(R.string.online)
    host.hasLastSeen() -> stringResource(R.string.last_seen_at, relativeTime(ThreadLog.ms(host.lastSeen)))
    else -> stringResource(R.string.never_connected)
}

/** Every host on the server, others' personal ones too (AdminHostsView). */
@Composable
internal fun AdminHostsScreen(inaba: Inaba, to: AdminRoutes) {
    var hosts by remember { mutableStateOf<List<Server.Host>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var query by rememberSaveable { mutableStateOf("") }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            hosts = inaba.hosts.listHosts(EVERY_HOST).getOrThrow().hostsList
            error = null
        }
    }
    // Again each time the list comes back, as from Add a Host.
    LaunchedEffect(Unit) { load() }
    AdminScreen(
        stringResource(R.string.hosts), to::back, hosts != null, error, load, grouped = false,
        actions = { IconButton(onClick = to::addHost) { Icon(Icons.Filled.Add, stringResource(R.string.add_host)) } },
    ) {
        val listed = adminHostsListed(hosts.orEmpty(), query)
        filtered(query, { query = it }, R.string.search, listed.isEmpty(), Icons.Outlined.Dns, R.string.no_hosts)
        items(listed, key = { it.id }) { h ->
            val whose = if (h.shared) stringResource(if (h.restricted) R.string.shared_members_only else R.string.shared) else h.ownerName
            ListItem(
                onClick = { to.host(h.id) },
                modifier = Modifier.semantics(mergeDescendants = true) {},
                leadingContent = { HostIcon(h, 40.dp) },
                supportingContent = {
                    Column {
                        Text(listOf(whose, platformName(h.os, h.arch)).filter { it.isNotEmpty() }.joinToString(" · "))
                        Text(seen(h))
                    }
                },
            ) { Text(h.name) }
        }
        item { Spacer(Modifier.height(24.dp)) }
    }
}

/** One host, for an administrator: how it is doing, what it is, who may use it, and its invites (AdminHostDetailView). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AdminHostScreen(app: YokeApp, inaba: Inaba, hostId: String, to: AdminRoutes) {
    val scope = rememberCoroutineScope()
    val me by app.user.collectAsState()
    var host by remember { mutableStateOf<Server.Host?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var info by remember { mutableStateOf<Host.SystemInfo?>(null) }
    var cpu by remember { mutableStateOf<List<Double>>(emptyList()) }
    var members by remember { mutableStateOf<List<Server.HostMember>?>(null) }
    var adding by rememberSaveable { mutableStateOf(false) }
    var problem by remember { mutableStateOf<String?>(null) }
    val failed = { why: String -> problem = why }
    val gone = stringResource(R.string.host_gone)
    // Changes made to the host here, counted.
    val edits = remember { intArrayOf(0) }
    val loadHost: suspend () -> Unit = {
        val edit = edits[0]
        attempt({ error = it }) {
            // The server has no call for one host: it is found among them all, as the list that led here read it.
            val found = inaba.hosts.listHosts(EVERY_HOST).getOrThrow().hostsList.find { it.id == hostId }
            // An answer older than a change made here would put the switch back.
            if (found != null && edit == edits[0]) host = found
            // Removed since the list that led here was read: said, where the page would wait for it forever.
            error = if (found == null) gone else null
        }
    }
    val loadMembers: suspend () -> Unit = {
        attempt(failed) { members = inaba.hosts.listHostMembers(Server.ListHostMembersRequest.newBuilder().setHostId(hostId).build()).getOrThrow().membersList }
    }
    val setRole = { user: String, role: String ->
        scope.launch {
            attempt(failed) { inaba.hosts.setHostMember(Server.SetHostMemberRequest.newBuilder().setHostId(hostId).setUserId(user).setRole(role).build()).getOrThrow() }
            loadMembers()
        }
        Unit
    }
    // Read again as the hosts are, so it going on or offline shows, and starts or stops its status.
    Every(HOSTS_EVERY, hostId) { loadHost() }
    LaunchedEffect(hostId) { loadMembers() }
    val online = host?.online == true
    if (online) {
        Every(STATUS_EVERY, hostId) {
            // A read that fails leaves the last one up, and the chart without a point.
            attempt({}) {
                val i = inaba.system(hostId).getSystemInfo(Host.GetSystemInfoRequest.getDefaultInstance()).getOrThrow()
                info = i
                cpu = cpuSamples(cpu, i.cpuPercent)
            }
        }
    }
    val h = host
    AdminScreen(
        h?.name.orEmpty(), to::back, h != null, error,
        load = {
            loadHost()
            loadMembers()
        },
    ) {
        if (h == null) return@AdminScreen
        item {
            Row(
                Modifier.fillMaxWidth().padding(8.dp).semantics(mergeDescendants = true) {},
                horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically,
            ) {
                HostIcon(h, 52.dp)
                Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Text(h.name, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.Bold)
                    Text(seen(h), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
        item { ActionRow(stringResource(R.string.go_to_workspace), Icons.AutoMirrored.Outlined.ArrowForward, ListItemDefaults.segmentedShapes(0, 1)) { to.workspace(h.id) } }
        info?.let { i ->
            item { Header(stringResource(R.string.status)) }
            item {
                Group(buildList<SheetRow> {
                    add { MeterRow(stringResource(R.string.cpu), percent(i.cpuPercent / 100), "", i.cpuPercent / 100, it) }
                    // A line needs two points.
                    if (cpu.size > 1) add { shapes -> SegmentedListItem(shapes = shapes) { CpuChart(cpu) } }
                    add {
                        val full = share(i.memoryUsed, i.memoryTotal)
                        MeterRow(stringResource(R.string.memory), percent(full), "${bytes(i.memoryUsed)} / ${bytes(i.memoryTotal)}", full, it)
                    }
                    add {
                        val full = share(i.diskUsed, i.diskTotal)
                        MeterRow(stringResource(R.string.disk), percent(full), "${bytes(i.diskUsed)} / ${bytes(i.diskTotal)}", full, it)
                    }
                    add { ValueRow(stringResource(R.string.threads_working), it) { Plain("${i.threadsRunning} / ${i.threads}") } }
                    add { ValueRow(stringResource(R.string.load), it) { Plain(listOf(i.load1, i.load5, i.load15).joinToString(" · ") { n -> String.format(Locale.getDefault(), "%.2f", n) }) } }
                    add { ValueRow(stringResource(R.string.uptime), it) { Plain(uptime(i.uptimeSeconds)) } }
                })
            }
        }
        item { Header(stringResource(R.string.details)) }
        item {
            // As it is now, or as it said it was when it last connected.
            val s = info ?: h.system
            Group(buildList<SheetRow> {
                add { shapes ->
                    ValueRow(stringResource(R.string.id), shapes) { SelectionContainer { Text(h.id, style = MaterialTheme.typography.bodySmall, fontFamily = FontFamily.Monospace) } }
                }
                add { ValueRow(stringResource(R.string.role_owner), it) { Plain(if (h.shared) stringResource(R.string.shared) else h.ownerName) } }
                if (s.hostname.isNotEmpty()) add { ValueRow(stringResource(R.string.hostname), it) { Plain(s.hostname) } }
                if (s.platform.isNotEmpty()) add { ValueRow(stringResource(R.string.system), it) { Plain(s.platform) } }
                if (s.kernel.isNotEmpty()) add { ValueRow(stringResource(R.string.kernel), it) { Plain(s.kernel) } }
                if (s.cpuModel.isNotEmpty()) add { ValueRow(stringResource(R.string.cpu), it) { Plain(stringResource(R.string.cpu_model_cores, s.cpuModel, s.cpuCores)) } }
                if (s.memoryTotal != 0L) add { ValueRow(stringResource(R.string.memory), it) { Plain(bytes(s.memoryTotal)) } }
                if (s.diskTotal != 0L) add { ValueRow(stringResource(R.string.disk), it) { Plain(bytes(s.diskTotal)) } }
                if (s.inabaVersion.isNotEmpty()) add { ValueRow(stringResource(R.string.version), it) { Plain(s.inabaVersion) } }
            })
        }
        item { Header(stringResource(R.string.members)) }
        item {
            Group(buildList<SheetRow> {
                if (h.shared) {
                    add { shapes ->
                        SwitchRow(stringResource(R.string.members_only), h.restricted, shapes) { on ->
                            scope.launch {
                                attempt(failed) {
                                    val changed = inaba.hosts.updateHost(Server.UpdateHostRequest.newBuilder().setId(hostId).setRestricted(on).build()).getOrThrow()
                                    // The answer is the host as anyone sees it; the rest of it stays as an administrator read it.
                                    edits[0]++
                                    host = host?.toBuilder()?.setRestricted(changed.restricted)?.build()
                                }
                            }
                        }
                    }
                }
                for (m in members.orEmpty()) {
                    add { shapes ->
                        AccessRow(
                            m.name, null, m.role, listOf("member", "manager").map { Pick(it, stringResource(roleLabel(it))) },
                            // Taken away at the swipe, as the iPhone does: the member can be added again at once.
                            listOf(RowAction(R.string.remove_access, Icons.Outlined.PersonRemove, danger = true) { setRole(m.userId, "none") }),
                            shapes, leading = { Avatar(inaba, m.userId, m.avatarUrl, m.name, 40.dp) },
                        ) { setRole(m.userId, it) }
                    }
                }
                if (members?.isEmpty() == true) add { shapes -> SegmentedListItem(shapes = shapes) { Text(stringResource(R.string.no_members), color = MaterialTheme.colorScheme.onSurfaceVariant) } }
                add { ActionRow(stringResource(R.string.add_member_more), Icons.Outlined.PersonAdd, it) { adding = true } }
            })
        }
        item {
            Footer(stringResource(if (!h.shared) R.string.members_detail_personal else if (h.restricted) R.string.members_detail_restricted else R.string.members_detail_open))
        }
        // Whoever looks after the host's members, and any administrator.
        if (h.role == "owner" || h.role == "manager" || me?.admin == true) {
            item { Header(stringResource(R.string.invite_links)) }
            // Its rows are the surface's, drawn here on settings' container: rounded as the groups above are.
            item { Box(Modifier.clip(MaterialTheme.shapes.large)) { InvitesSection(inaba, h) } }
        }
    }
    if (adding && h != null) {
        AddMemberSheet(inaba, h, members.orEmpty().map { it.userId }.toSet() + h.ownerId) { added ->
            adding = false
            if (added) scope.launch { loadMembers() }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}

/** The CPU's last minute as a line over what it fills, of the whole of the CPU whatever was read. */
@Composable
private fun CpuChart(samples: List<Double>) {
    val color = MaterialTheme.colorScheme.primary
    val label = stringResource(R.string.cpu_last_minute)
    // The value axis at the trailing edge, 0 to 100 with a grid line at each mark, as Swift Charts draws it.
    val grid = MaterialTheme.colorScheme.outlineVariant
    val style = MaterialTheme.typography.labelSmall.copy(color = MaterialTheme.colorScheme.onSurfaceVariant)
    val measurer = rememberTextMeasurer()
    val count = remember { NumberFormat.getIntegerInstance() }
    val marks = remember(style) { listOf(0, 50, 100).map { it to measurer.measure(count.format(it), style) } }
    Canvas(Modifier.fillMaxWidth().height(70.dp).semantics { contentDescription = label }) {
        val gap = 6.dp.toPx()
        val width = size.width - marks.maxOf { it.second.size.width } - gap
        val head = marks.last().second.size.height / 2f
        val high = size.height - head
        val at = { percent: Double -> size.height - high * (percent.coerceIn(0.0, 100.0) / 100).toFloat() }
        for ((v, text) in marks) {
            val y = at(v.toDouble())
            drawLine(grid, Offset(0f, y), Offset(width, y), 1.dp.toPx(), alpha = if (v == 0) 1f else 0.6f)
            drawText(text, topLeft = Offset(width + gap, y - text.size.height / 2f))
        }
        val step = width / (samples.size - 1)
        val line = Path()
        samples.forEachIndexed { n, percent ->
            val y = at(percent)
            if (n == 0) line.moveTo(0f, y) else line.lineTo(n * step, y)
        }
        val under = Path().apply {
            addPath(line)
            lineTo(width, size.height)
            lineTo(0f, size.height)
            close()
        }
        drawPath(under, color.copy(alpha = 0.15f))
        drawPath(line, color, style = Stroke(2.dp.toPx(), cap = StrokeCap.Round, join = StrokeJoin.Round))
    }
}

/** Picking an account to let into a host, as a member or manager; done says whether one was added (AddMemberView). */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AddMemberSheet(inaba: Inaba, host: Server.Host, taken: Set<String>, done: (added: Boolean) -> Unit) {
    val scope = rememberCoroutineScope()
    var users by remember { mutableStateOf<List<Server.User>?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var role by rememberSaveable { mutableStateOf("member") }
    var query by rememberSaveable { mutableStateOf("") }
    var problem by remember { mutableStateOf<String?>(null) }
    val load: suspend () -> Unit = {
        attempt({ error = it }) {
            users = inaba.admin.listUsers(Server.ListUsersRequest.getDefaultInstance()).getOrThrow().usersList
            error = null
        }
    }
    LaunchedEffect(Unit) { load() }
    // On the surface, which the rows of a plain list are.
    ModalBottomSheet(onDismissRequest = { done(false) }, containerColor = MaterialTheme.colorScheme.surface) {
        Text(stringResource(R.string.add_member), Modifier.padding(horizontal = 24.dp), style = MaterialTheme.typography.titleLarge)
        val all = users
        LazyColumn(Modifier.fillMaxWidth().navigationBarsPadding()) {
            item {
                SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
                    listOf("member", "manager").forEachIndexed { i, r ->
                        SegmentedButton(role == r, { role = r }, SegmentedButtonDefaults.itemShape(i, 2)) { Text(stringResource(roleLabel(r))) }
                    }
                }
            }
            if (all == null) {
                item { Box(Modifier.fillMaxWidth().height(240.dp)) { Unread(error) { scope.launch { load() } } } }
                return@LazyColumn
            }
            val listed = accountsMatching(all, query).filter { it.id !in taken }
            filtered(query, { query = it }, R.string.search, listed.isEmpty(), Icons.Outlined.People, R.string.accounts)
            items(listed, key = { it.id }) { u ->
                ListItem(
                    onClick = {
                        scope.launch {
                            val request = Server.SetHostMemberRequest.newBuilder().setHostId(host.id).setUserId(u.id).setRole(role).build()
                            if (attempt({ problem = it }) { inaba.hosts.setHostMember(request).getOrThrow() }) done(true)
                        }
                    },
                    leadingContent = { Avatar(inaba, u.id, u.avatarUrl, u.shownName, 40.dp) },
                    supportingContent = { Text("@${u.name}") },
                ) { Text(u.shownName) }
            }
        }
    }
    problem?.let { ProblemDialog(stringResource(R.string.something_went_wrong), it) { problem = null } }
}
