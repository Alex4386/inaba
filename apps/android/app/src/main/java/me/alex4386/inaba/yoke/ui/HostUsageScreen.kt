package me.alex4386.inaba.yoke.ui

import kotlin.math.roundToInt
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import android.icu.text.CompactDecimalFormat
import android.icu.text.RelativeDateTimeFormatter
import android.text.format.DateUtils
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.ListItemDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.connectrpc.getOrThrow
import com.google.protobuf.Timestamp
import inaba.v1.Host
import inaba.v1.Server
import java.text.NumberFormat
import java.text.SimpleDateFormat
import java.util.Currency
import java.util.Locale
import kotlin.math.abs
import kotlinx.coroutines.CancellationException
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.DayBar
import me.alex4386.inaba.yoke.thread.axisTicks
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.drawText
import androidx.compose.ui.platform.LocalDensity
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.ThreadLog
import me.alex4386.inaba.yoke.thread.barAt
import me.alex4386.inaba.yoke.thread.byCost
import me.alex4386.inaba.yoke.thread.dayBars
import me.alex4386.inaba.yoke.thread.usageShare

// What a host's agents used over 7, 30 or 90 days: totals, each day by provider, limits, and where it went. Inaba Yoke's
// HostSettings/HostUsageView.swift; Swift Charts draws its chart, a Canvas this one.

/** The ranges offered, in days; the host sums no more than the last of them. */
private val RANGES = listOf(7, 30, 90)

/** How far off a time is, in its largest unit, as the phone says it: "in 6 days", "3 hours ago". */
internal fun relativeTime(ms: Long, now: Long = System.currentTimeMillis()): String {
    val d = ms - now
    val (n, unit) = when {
        abs(d) >= DateUtils.DAY_IN_MILLIS -> d / DateUtils.DAY_IN_MILLIS to RelativeDateTimeFormatter.RelativeUnit.DAYS
        abs(d) >= DateUtils.HOUR_IN_MILLIS -> d / DateUtils.HOUR_IN_MILLIS to RelativeDateTimeFormatter.RelativeUnit.HOURS
        else -> d / DateUtils.MINUTE_IN_MILLIS to RelativeDateTimeFormatter.RelativeUnit.MINUTES
    }
    val direction = if (d < 0) RelativeDateTimeFormatter.Direction.LAST else RelativeDateTimeFormatter.Direction.NEXT
    return RelativeDateTimeFormatter.getInstance().format(abs(n).toDouble(), direction, unit)
}

/** A day the host names as YYYY-MM-DD, as the phone writes dates; the host's own word when it is not one. */
@Composable
private fun dayName(date: String): String {
    val context = LocalContext.current
    val at = remember(date) { runCatching { SimpleDateFormat("yyyy-MM-dd", Locale.US).parse(date) }.getOrNull() } ?: return date
    return DateUtils.formatDateTime(context, at.time, DATE)
}

@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun HostUsageScreen(inaba: Inaba, vm: HostWorkspace, to: HostRoutes) {
    val background = MaterialTheme.colorScheme.surfaceContainer
    var days by rememberSaveable { mutableIntStateOf(30) }
    var summary by remember { mutableStateOf<Host.UsageSummary?>(null) }
    var error by remember { mutableStateOf<String?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    var refreshing by remember { mutableStateOf(false) }
    // The day touched in the chart, by its date.
    var picked by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(days, tries) {
        try {
            val from = (System.currentTimeMillis() - days * DateUtils.DAY_IN_MILLIS) / 1000
            val request = Host.GetUsageSummaryRequest.newBuilder().setFrom(Timestamp.newBuilder().setSeconds(from)).build()
            summary = inaba.usage(vm.hostId).getUsageSummary(request).getOrThrow()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
        refreshing = false
    }
    // The names of projects and agents are the workspace's; opened from the hosts list, it has read neither yet.
    LaunchedEffect(vm) {
        if (vm.projects == null) vm.refresh()
        if (!vm.providersRead) vm.refreshAccount()
    }
    val s = summary
    val byCost = s?.byCost == true
    val money = remember(s?.currency) {
        NumberFormat.getCurrencyInstance().apply { currency = runCatching { Currency.getInstance(s?.currency) }.getOrDefault(Currency.getInstance("USD")) }
    }
    val compact = remember { CompactDecimalFormat.getInstance(Locale.getDefault(), CompactDecimalFormat.CompactStyle.SHORT) }
    val count = remember { NumberFormat.getIntegerInstance() }
    val tokens = stringResource(R.string.n_tokens, "%s")
    val amount = { t: Host.UsageTotals -> if (byCost) money.format(t.cost) else tokens.format(compact.format(t.totalTokens)) }
    val noProject = stringResource(R.string.no_project)
    val project = { id: String -> if (id.isEmpty()) noProject else vm.project(id)?.name ?: id }
    Screen(stringResource(R.string.usage), onBack = to::back, background = background) { padding ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
            ) {
                item {
                    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(bottom = 8.dp)) {
                        RANGES.forEachIndexed { i, n ->
                            SegmentedButton(days == n, { days = n }, SegmentedButtonDefaults.itemShape(i, RANGES.size)) { Text(stringResource(R.string.days_range, n)) }
                        }
                    }
                }
                if (s == null) {
                    item { Box(Modifier.fillParentMaxHeight(0.7f).fillMaxWidth()) { Unread(error) { tries++ } } }
                    return@LazyColumn
                }
                item {
                    Group(buildList<SheetRow> {
                        add { shapes -> ValueRow(stringResource(if (byCost) R.string.usage_cost else R.string.usage_tokens), shapes) { Plain(amount(s.totals)) } }
                        add { shapes -> ValueRow(stringResource(R.string.turns), shapes) { Plain(count.format(s.totals.turns)) } }
                        add { shapes -> ValueRow(stringResource(R.string.threads), shapes) { Plain(count.format(s.totals.threads)) } }
                        s.providersList.firstOrNull()?.let { top -> add { shapes -> ValueRow(stringResource(R.string.top_provider), shapes) { Plain(vm.agentName(top.id)) } } }
                    })
                }
                item { Header(stringResource(if (byCost) R.string.cost_by_day else R.string.tokens_by_day)) }
                item {
                    SegmentedListItem(shapes = ListItemDefaults.segmentedShapes(0, 1)) {
                        val bars = remember(s) { dayBars(s) }
                        // An agent keeps its colour whichever day it is on: the host lists them the same way each time, most used first.
                        val palette = MaterialTheme.colorScheme.let { listOf(it.primary, it.tertiary, it.secondary, it.error, it.outline, it.inversePrimary) }
                        val agents = remember(s) { (s.providersList.map { it.id } + bars.flatMap { b -> b.parts.map { it.first } }).distinct() }
                        val colors = agents.withIndex().associate { (i, id) -> id to palette[i % palette.size] }
                        DayChart(
                            bars, colors, stringResource(if (byCost) R.string.cost_by_day else R.string.tokens_by_day),
                            picked = s.daysList.find { it.date == picked }?.let { "${dayName(it.date)}: ${amount(it.totals)}" },
                            pickedAt = bars.indexOfFirst { it.date == picked },
                            first = bars.firstOrNull()?.let { dayName(it.date) }.orEmpty(), last = bars.lastOrNull()?.let { dayName(it.date) }.orEmpty(),
                            legend = agents.map { vm.agentName(it) to colors.getValue(it) },
                            axis = { v -> if (byCost) money.format(v) else compact.format(v) },
                        ) { i -> picked = i?.let { bars[it].date } }
                    }
                }
                if (s.limitsList.any { it.limitsCount > 0 }) {
                    item { Header(stringResource(R.string.limits)) }
                    item {
                        val percent = remember { NumberFormat.getPercentInstance() }
                        Group(s.limitsList.flatMap { p ->
                            p.limitsList.map<Host.UsageLimit, SheetRow> { l ->
                                { shapes ->
                                    val resets = if (l.hasResetsAt()) stringResource(R.string.resets_at, relativeTime(ThreadLog.ms(l.resetsAt))) else ""
                                    MeterRow("${vm.agentName(p.provider)} · ${l.name}", percent.format(l.usedFraction), resets, l.usedFraction, shapes)
                                }
                            }
                        })
                    }
                }
                for ((title, groups, name) in listOf(
                    Triple(R.string.by_provider, s.providersList, vm::agentName),
                    Triple(R.string.by_project, s.projectsList, project),
                )) {
                    if (groups.isEmpty()) continue
                    item { Header(stringResource(title)) }
                    item {
                        Group(groups.map<Host.UsageSummary.Group, SheetRow> { g -> { shapes -> MeterRow(name(g.id), amount(g.totals), "", usageShare(g.totals, s.totals, byCost), shapes) } })
                    }
                }
                if (s.topThreadsCount > 0) {
                    item { Header(stringResource(R.string.top_threads)) }
                    item {
                        Group(s.topThreadsList.map<Host.UsageSummary.ThreadUsage, SheetRow> { t ->
                            { shapes ->
                                val where = listOf(vm.agentName(t.provider), vm.project(t.projectId)?.name.orEmpty()).filter { it.isNotEmpty() }.joinToString(" · ")
                                SegmentedListItem(
                                    onClick = { to.threadFromSettings(t.threadId) }, shapes = shapes,
                                    supportingContent = if (where.isEmpty()) null else ({ Text(where) }),
                                    trailingContent = { Plain(amount(t.totals)) },
                                ) { Text(t.title.ifEmpty { stringResource(R.string.untitled) }, maxLines = 2, overflow = TextOverflow.Ellipsis) }
                            }
                        })
                    }
                }
            }
            // What was read before stays, with why the newer could not be.
            if (s != null) error?.let { ProblemBanner(it, Modifier.align(Alignment.BottomCenter)) }
        }
    }
}

/**
 * What every host the account uses spent, added up by the server (GetUsageAcrossHosts): the account's Settings › Usage.
 * Its chart stacks each day by host, and a host's row opens that host's own Usage.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun AccountUsageScreen(inaba: Inaba, onBack: () -> Unit, onHost: (String) -> Unit) {
    val background = MaterialTheme.colorScheme.surfaceContainer
    var days by rememberSaveable { mutableIntStateOf(30) }
    var usage by remember { mutableStateOf<Server.UsageAcrossHosts?>(null) }
    var names by remember { mutableStateOf<Map<String, String>>(emptyMap()) }
    var error by remember { mutableStateOf<String?>(null) }
    var tries by remember { mutableIntStateOf(0) }
    var refreshing by remember { mutableStateOf(false) }
    var picked by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(days, tries) {
        try {
            val from = (System.currentTimeMillis() - days * DateUtils.DAY_IN_MILLIS) / 1000
            val request = Server.GetUsageAcrossHostsRequest.newBuilder().setFrom(Timestamp.newBuilder().setSeconds(from)).build()
            usage = inaba.hosts.getUsageAcrossHosts(request).getOrThrow()
            error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
        refreshing = false
    }
    // The hosts' names; without them, their ids.
    LaunchedEffect(tries) {
        attempt({}) { names = inaba.hosts.listHosts(Server.ListHostsRequest.getDefaultInstance()).getOrThrow().hostsList.associate { it.id to it.name } }
    }
    val host = { id: String -> names[id]?.ifEmpty { null } ?: id }
    val s = usage
    val byCost = s?.currency?.isNotEmpty() == true
    val money = remember(s?.currency) {
        NumberFormat.getCurrencyInstance().apply { currency = runCatching { Currency.getInstance(s?.currency) }.getOrDefault(Currency.getInstance("USD")) }
    }
    val compact = remember { CompactDecimalFormat.getInstance(Locale.getDefault(), CompactDecimalFormat.CompactStyle.SHORT) }
    val count = remember { NumberFormat.getIntegerInstance() }
    val tokens = stringResource(R.string.n_tokens, "%s")
    val amount = { t: Host.UsageTotals -> if (byCost) money.format(t.cost) else tokens.format(compact.format(t.totalTokens)) }
    Screen(stringResource(R.string.usage), onBack = onBack, background = background) { padding ->
        PullToRefreshBox(isRefreshing = refreshing, onRefresh = { refreshing = true; tries++ }, modifier = Modifier.padding(padding).fillMaxSize()) {
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
                verticalArrangement = Arrangement.spacedBy(ListItemDefaults.SegmentedGap),
            ) {
                item {
                    SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(bottom = 8.dp)) {
                        RANGES.forEachIndexed { i, n ->
                            SegmentedButton(days == n, { days = n }, SegmentedButtonDefaults.itemShape(i, RANGES.size)) { Text(stringResource(R.string.days_range, n)) }
                        }
                    }
                }
                item { Footer(stringResource(R.string.usage_across_hosts_detail)) }
                if (s == null) {
                    item { Box(Modifier.fillParentMaxHeight(0.7f).fillMaxWidth()) { Unread(error) { tries++ } } }
                    return@LazyColumn
                }
                item {
                    Group(listOf<SheetRow>(
                        { shapes -> ValueRow(stringResource(if (byCost) R.string.usage_cost else R.string.usage_tokens), shapes) { Plain(amount(s.totals)) } },
                        { shapes -> ValueRow(stringResource(R.string.turns), shapes) { Plain(count.format(s.totals.turns)) } },
                        { shapes -> ValueRow(stringResource(R.string.threads), shapes) { Plain(count.format(s.totals.threads)) } },
                        { shapes -> ValueRow(stringResource(R.string.hosts), shapes) { Plain(count.format(s.hostsCount)) } },
                    ))
                }
                item { Header(stringResource(if (byCost) R.string.cost_by_day else R.string.tokens_by_day)) }
                item {
                    SegmentedListItem(shapes = ListItemDefaults.segmentedShapes(0, 1)) {
                        val bars = remember(s) { dayBars(s.daysList, byCost) }
                        // A host keeps its colour whichever day it is on: the server lists them most used first.
                        val palette = MaterialTheme.colorScheme.let { listOf(it.primary, it.tertiary, it.secondary, it.error, it.outline, it.inversePrimary) }
                        val hosts = remember(s) { (s.hostsList.map { it.id } + bars.flatMap { b -> b.parts.map { it.first } }).distinct() }
                        val colors = hosts.withIndex().associate { (i, id) -> id to palette[i % palette.size] }
                        DayChart(
                            bars, colors, stringResource(if (byCost) R.string.cost_by_day else R.string.tokens_by_day),
                            picked = s.daysList.find { it.date == picked }?.let { "${dayName(it.date)}: ${amount(it.totals)}" },
                            pickedAt = bars.indexOfFirst { it.date == picked },
                            first = bars.firstOrNull()?.let { dayName(it.date) }.orEmpty(), last = bars.lastOrNull()?.let { dayName(it.date) }.orEmpty(),
                            legend = hosts.map { host(it) to colors.getValue(it) },
                            axis = { v -> if (byCost) money.format(v) else compact.format(v) },
                        ) { i -> picked = i?.let { bars[it].date } }
                    }
                }
                if (s.hostsCount > 0) {
                    item { Header(stringResource(R.string.hosts)) }
                    item {
                        Group(s.hostsList.map<Host.UsageSummary.Group, SheetRow> { g ->
                            { shapes ->
                                SegmentedListItem(
                                    onClick = { onHost(g.id) }, shapes = shapes,
                                    supportingContent = { Text(pluralStringResource(R.plurals.turns_count, g.totals.turns.toInt(), count.format(g.totals.turns))) },
                                    trailingContent = { Plain(amount(g.totals)) },
                                ) { Text(host(g.id)) }
                            }
                        })
                    }
                }
                if (s.providersCount > 0) {
                    item { Header(stringResource(R.string.by_provider)) }
                    item {
                        Group(s.providersList.map<Host.UsageSummary.Group, SheetRow> { g -> { shapes -> MeterRow(g.id, amount(g.totals), "", usageShare(g.totals, s.totals, byCost), shapes) } })
                    }
                }
                if (s.leftOutCount > 0) item { Footer(stringResource(R.string.usage_left_out, s.leftOutList.joinToString(", ") { host(it) })) }
            }
            if (s != null) error?.let { ProblemBanner(it, Modifier.align(Alignment.BottomCenter)) }
        }
    }
}

/**
 * A bar a day, each stacked by agent, the day touched or dragged over named above it with its total (the Chart of
 * HostUsageView). Under it the first and last day, and which colour is which agent.
 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun DayChart(
    bars: List<DayBar>, colors: Map<String, Color>, label: String, picked: String?, pickedAt: Int,
    first: String, last: String, legend: List<Pair<String, Color>>, axis: (Double) -> String, onPick: (Int?) -> Unit,
) {
    val line = MaterialTheme.colorScheme.outlineVariant
    val small = MaterialTheme.typography.labelSmall
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    // The value axis at the trailing edge, with a grid line at each mark, as Swift Charts draws it.
    val ticks = remember(bars) { axisTicks(bars.maxOfOrNull { it.height } ?: 0.0) }
    val measurer = rememberTextMeasurer()
    val labels = remember(ticks, axis, small, quiet) { ticks.map { measurer.measure(axis(it), small.copy(color = quiet)) } }
    val gutter = with(LocalDensity.current) { (labels.maxOfOrNull { it.size.width } ?: 0) + 6.dp.roundToPx() }
    Column(Modifier.padding(vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (picked != null) Text(picked, style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.SemiBold)
        Canvas(
            Modifier.fillMaxWidth().height(180.dp)
                // For TalkBack and Switch Access, which cannot drag over it: a day at a time, as a slider is moved, each
                // read with its total; activating it picks the newest day, or lets go.
                .semantics {
                    contentDescription = label
                    stateDescription = picked ?: "$first – $last"
                    if (bars.size > 1) {
                        progressBarRangeInfo = ProgressBarRangeInfo(maxOf(pickedAt, 0).toFloat(), 0f..bars.lastIndex.toFloat(), bars.size - 2)
                        setProgress { to ->
                            onPick(to.roundToInt().coerceIn(0, bars.lastIndex))
                            true
                        }
                    }
                    onClick {
                        onPick(if (pickedAt < 0 && bars.isNotEmpty()) bars.lastIndex else null)
                        true
                    }
                }
                // Touching the day already picked lets go of it.
                .pointerInput(bars, pickedAt, gutter) { detectTapGestures { at -> onPick(barAt(at.x, (size.width - gutter).toFloat(), bars.size).takeIf { it != pickedAt }) } }
                .pointerInput(bars, gutter) { detectHorizontalDragGestures { change, _ -> onPick(barAt(change.position.x, (size.width - gutter).toFloat(), bars.size)) } },
        ) {
            val tallest = ticks.last().takeIf { it > 0 } ?: 1.0
            val plot = size.width - gutter
            // Half a label's height kept free above, so the top mark's label is not cut.
            val head = (labels.lastOrNull()?.size?.height ?: 0) / 2f
            val high = size.height - head
            ticks.forEachIndexed { i, t ->
                val y = size.height - (t / tallest * high).toFloat()
                if (i > 0) drawLine(line, Offset(0f, y), Offset(plot, y), 1.dp.toPx(), alpha = 0.6f)
                drawText(labels[i], topLeft = Offset(plot + 6.dp.toPx(), y - labels[i].size.height / 2f))
            }
            val slot = plot / maxOf(bars.size, 1)
            bars.forEachIndexed { i, bar ->
                var top = size.height
                for ((agent, value) in bar.parts) {
                    val h = (value / tallest * high).toFloat()
                    top -= h
                    drawRect(
                        colors[agent] ?: line, Offset(i * slot + slot * 0.15f, top), Size(slot * 0.7f, h),
                        alpha = if (pickedAt < 0 || pickedAt == i) 1f else 0.4f,
                    )
                }
            }
            drawLine(line, Offset(0f, size.height), Offset(plot, size.height), 1.dp.toPx())
        }
        Row(Modifier.fillMaxWidth().padding(end = with(LocalDensity.current) { gutter.toDp() }), horizontalArrangement = Arrangement.SpaceBetween) {
            Text(first, style = small, color = quiet)
            Text(last, style = small, color = quiet)
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            for ((name, color) in legend) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    Box(Modifier.size(8.dp).background(color, CircleShape))
                    Text(name, style = small, color = quiet)
                }
            }
        }
    }
}
