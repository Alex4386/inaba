package me.alex4386.inaba.yoke.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.ScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.CallSplit
import androidx.compose.material.icons.automirrored.outlined.FormatListBulleted
import androidx.compose.material.icons.automirrored.outlined.Undo
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.outlined.ArrowDownward
import androidx.compose.material.icons.outlined.ArrowUpward
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.FilterList
import androidx.compose.material.icons.outlined.UnfoldLess
import androidx.compose.material.icons.outlined.UnfoldMore
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Badge
import androidx.compose.material3.BadgedBox
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.VerticalDivider
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.viewmodel.compose.viewModel
import inaba.v1.Host
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.Diff
import me.alex4386.inaba.yoke.thread.DiffFile
import me.alex4386.inaba.yoke.thread.DiffLine
import me.alex4386.inaba.yoke.thread.GitRepo

/** Opens a turn's changes from inside the conversation, by its before and after snapshots; null where they cannot be opened. */
internal val LocalOpenChanges = compositionLocalOf<((from: String, to: String) -> Unit)?> { null }

// The green the conversation's rows give what was added (ConversationRows); what was removed takes the theme's error red.
private val DiffGreen = Color(0xFF2E9E4F)
private val DiffStyle = TextStyle(fontFamily = FontFamily.Monospace, fontSize = 12.sp, lineHeight = 18.sp)

/** The lines one text holds where a file's lines scroll sideways together: enough that a hunk is few texts, few enough that each is laid out quickly. */
private const val BLOCK_LINES = 200

/** Lines added and removed, in the colours diffs use, read out in words (GitLineCounts). */
@Composable
internal fun GitLineCounts(additions: Int, deletions: Int, style: TextStyle = MaterialTheme.typography.labelMedium) {
    val said = stringResource(R.string.lines_changed, additions, deletions)
    Row(Modifier.clearAndSetSemantics { contentDescription = said }, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Text("+$additions", color = DiffGreen, style = style)
        Text("−$deletions", color = MaterialTheme.colorScheme.error, style = style)
    }
}

/**
 * The thread header's way to its changes: a branch glyph, with a dot when something is not committed. Nothing when
 * the folder is not a git repository (GitStatusBadge.swift, as a phone draws it).
 */
@Composable
internal fun GitStatusBadge(status: Host.GitStatus?, onOpen: () -> Unit) {
    if (status == null || !status.repository) return
    val said = if (status.filesCount == 0) stringResource(R.string.branch_no_changes, status.branch) else stringResource(R.string.branch_lines_changed, status.branch, status.additions, status.deletions)
    IconButton(onClick = onOpen, modifier = Modifier.semantics { stateDescription = said }) {
        BadgedBox(badge = { if (status.filesCount > 0) Badge() }) { Icon(Icons.AutoMirrored.Outlined.CallSplit, stringResource(R.string.changes)) }
    }
}

/** Commits ahead of and behind the upstream, as arrows (GitAheadBehind). */
@Composable
private fun GitAheadBehind(status: Host.GitStatus) {
    if (status.upstream.isEmpty() || (status.ahead == 0 && status.behind == 0)) return
    val said = stringResource(R.string.ahead_behind, status.ahead, status.behind, status.upstream)
    val color = MaterialTheme.colorScheme.onSurfaceVariant
    Row(Modifier.clearAndSetSemantics { contentDescription = said }, verticalAlignment = Alignment.CenterVertically) {
        if (status.ahead > 0) {
            Icon(Icons.Outlined.ArrowUpward, null, Modifier.size(14.dp), tint = color)
            Text("${status.ahead}", style = MaterialTheme.typography.labelMedium, color = color)
        }
        if (status.behind > 0) {
            Icon(Icons.Outlined.ArrowDownward, null, Modifier.padding(start = 4.dp).size(14.dp), tint = color)
            Text("${status.behind}", style = MaterialTheme.typography.labelMedium, color = color)
        }
    }
}

/**
 * The changes of the open thread's folder: what is not committed, or one turn's (from and to, a turn's before and
 * after snapshots). Every changed file in one scroll, each folding on its own, over the conversation as the iPhone's
 * panel is (ChangesView.swift), with committing, branches and the remote in the top bar (ui/GitScreen.kt).
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class, ExperimentalFoundationApi::class)
@Composable
internal fun ChangesScreen(app: YokeApp, vm: Conversation, from: String, to: String, onClose: () -> Unit) {
    // Kept with the thread's screen, so a rotation loses neither a restore under way nor the way to undo it.
    val repo = viewModel(key = "git") { GitRepo(app.inaba.value!!, vm) }
    val store = app.store
    val coroutines = rememberCoroutineScope()
    // The turn shown, by its after snapshot; empty shows what is not committed, null what was asked for.
    var scope by rememberSaveable { mutableStateOf<String?>(null) }
    var diff by remember { mutableStateOf<Pair<List<DiffFile>, Boolean>?>(null) }
    var diffError by remember { mutableStateOf("") }
    var folded by rememberSaveable { mutableStateOf(emptySet<String>()) }
    // Large files drawn on asking.
    var shownLarge by rememberSaveable { mutableStateOf(emptySet<String>()) }
    var refreshes by remember { mutableIntStateOf(0) }
    var refreshing by remember { mutableStateOf(false) }
    var restoring by remember { mutableStateOf(false) }
    // How diffs are laid out is one's own taste, kept on this device.
    var split by remember { mutableStateOf(store.diffOption("split")) }
    var wrap by remember { mutableStateOf(store.diffOption("wrap")) }
    var hideTests by remember { mutableStateOf(store.diffOption("hideTests")) }
    var ignoreWhitespace by remember { mutableStateOf(store.diffOption("ignoreWhitespace")) }
    // Side by side wants the room of a tablet or an unfolded phone.
    val wide = LocalConfiguration.current.screenWidthDp >= 600
    // Watching a thread someone else drives: its changes are read, not put back.
    val readOnly = vm.watching

    // The thread's turns that changed files, oldest first, and the one asked for even when the log read in does not reach it.
    val items = vm.log.items
    val turns = remember(items, from, to) {
        val all = items.filter { it.kindCase == Host.ThreadLogItem.KindCase.CHANGES }.map { it.changes }
        if (to.isEmpty() || all.any { it.after == to }) all else all + Host.TurnChanges.newBuilder().setBefore(from).setAfter(to).build()
    }
    val shownScope = scope ?: to
    val turn = turns.firstOrNull { shownScope.isNotEmpty() && it.after == shownScope }
    val show = { s: String ->
        if (s != shownScope) {
            scope = s
            diff = null
            diffError = ""
            folded = emptySet()
            shownLarge = emptySet()
        }
    }
    @Composable
    fun turnName(t: Host.TurnChanges): String {
        val n = turns.indexOfFirst { it.after == t.after } + 1
        return when {
            t.files == 0 -> stringResource(R.string.turn_n, n)
            n == turns.size -> stringResource(R.string.turn_latest_files, n, t.files)
            else -> stringResource(R.string.turn_n_files, n, t.files)
        }
    }

    val status = repo.status
    // Read as it opens, and again whenever a turn starts or ends.
    LaunchedEffect(repo, vm.steady?.status, refreshes) { repo.load() }
    val loadDiff: suspend () -> Unit = {
        if (repo.status?.repository == true) {
            try {
                diff = repo.diff(turn?.before.orEmpty(), turn?.after.orEmpty(), ignoreWhitespace)
                diffError = ""
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                diffError = Problem.describe(e)
            }
        }
    }
    // What the status says changed, so a status read again with the same files reads the diff no more.
    val signature = remember(status) { status?.let { s -> listOf(s.branch) + s.filesList.map { "${it.path} ${it.state} ${it.additions} ${it.deletions}" } } }
    // A pull to refresh reads here too, so showing something else meanwhile stops it rather than be overwritten by it.
    // Not in a finally: a read cut short by the next is still being waited for.
    LaunchedEffect(shownScope, ignoreWhitespace, refreshes, signature) {
        loadDiff()
        refreshing = false
    }

    val all = diff?.first.orEmpty()
    val files = remember(all, hideTests) { if (hideTests) all.filterNot { Diff.isTest(it.path) } else all }
    val sideBySide = split && wide
    // A large file's rows wrap, so none is laid out as wide as a line of minified text.
    val bodies = remember(files, wrap, sideBySide) { files.map { body(it, wrap || it.large, sideBySide) } }
    val dark = MaterialTheme.colorScheme.surface.luminance() < 0.5f
    // Each file's lines coloured by its language, as they are done; plain until then.
    val colours = remember(files, dark) { mutableStateMapOf<Int, Coloured>() }
    LaunchedEffect(colours) {
        files.forEachIndexed { i, f -> withContext(Dispatchers.Default) { colour(f, dark) }?.let { colours[i] = it } }
    }
    val list = rememberLazyListState()

    val snackbar = remember { SnackbarHostState() }
    GitNotices(repo, snackbar)
    // Saved, as the message typed in it is: a rotation comes back to the sheet.
    var committing by rememberSaveable { mutableStateOf(false) }

    // The composer under this screen lets go of the keyboard.
    val focus = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) {
        focus.clearFocus()
        keyboard?.hide()
    }
    BackHandler(onBack = onClose)
    Scaffold(
        topBar = {
            TopAppBar(
                title = { BranchTitle(repo, readOnly) },
                navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    if (status?.repository == true) {
                        // In words: no symbol says commit. Only what is not committed can be.
                        if (!readOnly && turn == null && status.filesCount > 0) {
                            TextButton(onClick = { committing = true }, enabled = repo.busy == null) { Text(stringResource(R.string.commit_ellipsis)) }
                        }
                        ViewOptions(
                            shown = shownScope, turns = turns.asReversed().map { it.after to turnName(it) }, onShow = show,
                            split = split.takeIf { wide }, onSplit = { split = it; store.setDiffOption("split", it) },
                            wrap = wrap, onWrap = { wrap = it; store.setDiffOption("wrap", it) },
                            hideTests = hideTests, onHideTests = { hideTests = it; store.setDiffOption("hideTests", it) },
                            ignoreWhitespace = ignoreWhitespace,
                            onIgnoreWhitespace = {
                                ignoreWhitespace = it
                                store.setDiffOption("ignoreWhitespace", it)
                                diff = null
                                diffError = ""
                            },
                            anyFolded = folded.isNotEmpty(),
                            onFoldAll = { folded = if (folded.isEmpty()) files.map { it.path }.toSet() else emptySet() },
                            files = files.map { it.path },
                            onFile = { at ->
                                folded = folded - files[at].path
                                // The summary and the state above the files, then each file's header and, unfolded, its rows.
                                val index = 2 + (0 until at).sumOf { 1 + if (files[it].path in folded) 0 else bodies[it].size }
                                coroutines.launch { list.animateScrollToItem(index) }
                            },
                        )
                        if (!readOnly) GitActionsMenu(repo)
                    }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize(), contentAlignment = Alignment.Center) {
            when {
                status != null && !status.repository ->
                    Unavailable(Icons.AutoMirrored.Outlined.CallSplit, stringResource(R.string.not_a_git_repository), stringResource(R.string.not_a_git_repository_detail))
                status == null && repo.error.isNotEmpty() ->
                    Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_read_changes), repo.error) {
                        Button(onClick = { refreshes++ }) { Text(stringResource(R.string.try_again)) }
                    }
                status == null -> LoadingIndicator()
                else -> BoxWithConstraints(Modifier.fillMaxSize()) {
                    val width = maxWidth
                    val colors = diffColors()
                    PullToRefreshBox(
                        isRefreshing = refreshing,
                        onRefresh = {
                            refreshing = true
                            refreshes++
                        },
                        modifier = Modifier.fillMaxSize(),
                    ) {
                        LazyColumn(Modifier.fillMaxSize(), state = list) {
                            item(key = "summary") {
                                Summary(
                                    title = if (turn != null) turnName(turn) else stringResource(R.string.uncommitted_changes_count, status.filesCount),
                                    counts = when {
                                        turn == null -> status.additions to status.deletions
                                        turn.files > 0 -> turn.additions to turn.deletions
                                        else -> null
                                    },
                                    status = status,
                                    hidden = if (hideTests) all.size - files.size else 0,
                                    onRestore = if (turn != null && repo.restorable && !readOnly) ({ restoring = true }) else null,
                                    restoreEnabled = repo.busy == null,
                                )
                            }
                            item(key = "state") {
                                when {
                                    turn == null && status.filesCount == 0 -> Unavailable(Icons.Outlined.CheckCircle, stringResource(R.string.no_uncommitted_changes))
                                    // The files the status names, while their diff is on its way: on a slow link they are there long before it.
                                    diff == null && diffError.isEmpty() -> Pending(if (turn == null) status.filesList else emptyList())
                                    diffError.isNotEmpty() -> Row(Modifier.padding(16.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                        Icon(Icons.Outlined.WarningAmber, null, Modifier.size(18.dp))
                                        Text(diffError, style = MaterialTheme.typography.bodySmall)
                                    }
                                    files.isEmpty() -> Faint(stringResource(R.string.nothing_to_show))
                                }
                            }
                            files.forEachIndexed { i, file ->
                                val isFolded = file.path in folded
                                stickyHeader(key = "file $i", contentType = "file") {
                                    DiffFileHeader(file, isFolded) { folded = if (isFolded) folded - file.path else folded + file.path }
                                }
                                if (!isFolded && file.large && file.path !in shownLarge) {
                                    item(key = "large $i") {
                                        TextButton(onClick = { shownLarge = shownLarge + file.path }, modifier = Modifier.padding(horizontal = 8.dp)) {
                                            Icon(Icons.Outlined.Visibility, null, Modifier.size(18.dp))
                                            Text(stringResource(R.string.show_large_change), Modifier.padding(start = 8.dp))
                                        }
                                    }
                                } else if (!isFolded) {
                                    val rows = bodies[i]
                                    items(rows.size, contentType = { rows[it]::class }) { DiffRow(rows[it], colours[i], colors, width) }
                                }
                            }
                            if (diff?.second == true) item(key = "truncated") { Faint(stringResource(R.string.diff_truncated)) }
                        }
                    }
                }
            }
        }
    }
    if (committing) CommitSheet(repo) { committing = false }
    if (restoring) {
        AlertDialog(
            onDismissRequest = { restoring = false },
            title = { Text(stringResource(R.string.restore_title)) },
            text = { Text(stringResource(R.string.restore_message)) },
            confirmButton = {
                TextButton(onClick = {
                    restoring = false
                    // Then what is not committed: the folder as it now is.
                    turn?.let { repo.restore(it.before) { show("") } }
                }) { Text(stringResource(R.string.restore_files), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { restoring = false }) { Text(stringResource(R.string.keep)) } },
        )
    }
}

/** What is shown, how much it changed, and where the branch stands against its upstream. */
@Composable
private fun Summary(title: String, counts: Pair<Int, Int>?, status: Host.GitStatus, hidden: Int, onRestore: (() -> Unit)?, restoreEnabled: Boolean) {
    Column(Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 12.dp, bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(title, style = MaterialTheme.typography.titleSmall, modifier = Modifier.weight(1f))
            counts?.let { GitLineCounts(it.first, it.second) }
            GitAheadBehind(status)
        }
        if (hidden > 0) Text(stringResource(R.string.test_files_hidden, hidden), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (onRestore != null) {
            TextButton(onClick = onRestore, enabled = restoreEnabled, colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error)) {
                Icon(Icons.AutoMirrored.Outlined.Undo, null, Modifier.size(18.dp))
                Spacer(Modifier.size(8.dp))
                Text(stringResource(R.string.restore_before_turn))
            }
        }
    }
}

@Composable
private fun Faint(text: String) {
    Text(text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.fillMaxWidth().padding(16.dp))
}

/** The files the status names, each with its git state letters, its path and its counts, under a mark that their diff is being read. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun Pending(files: List<Host.GitStatus.File>) {
    Column(Modifier.fillMaxWidth()) {
        Box(Modifier.fillMaxWidth().padding(16.dp), contentAlignment = Alignment.Center) { LoadingIndicator() }
        for (f in files) {
            Row(Modifier.padding(horizontal = 16.dp, vertical = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(f.state.trim(), style = MaterialTheme.typography.labelMedium, fontFamily = FontFamily.Monospace, color = MaterialTheme.colorScheme.onSurfaceVariant)
                CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
                    Text(f.path, style = DiffStyle, maxLines = 1, overflow = TextOverflow.MiddleEllipsis, modifier = Modifier.weight(1f))
                }
                GitLineCounts(f.additions, f.deletions)
            }
        }
    }
}

/**
 * What is shown and how: the changes looked at, the layout, and a jump to each file (ChangesView.viewOptions). Android's
 * menus do not nest, so the two lists take the menu's place, as the thread's menu does.
 */
@Composable
private fun ViewOptions(
    shown: String, turns: List<Pair<String, String>>, onShow: (String) -> Unit,
    /** Null where the screen is too narrow for side by side, so it is not offered. */
    split: Boolean?, onSplit: (Boolean) -> Unit,
    wrap: Boolean, onWrap: (Boolean) -> Unit,
    hideTests: Boolean, onHideTests: (Boolean) -> Unit,
    ignoreWhitespace: Boolean, onIgnoreWhitespace: (Boolean) -> Unit,
    anyFolded: Boolean, onFoldAll: () -> Unit,
    files: List<String>, onFile: (Int) -> Unit,
) {
    var open by remember { mutableStateOf(false) }
    // 0 the menu, 1 the changes to show, 2 the files to go to; opens at the menu each time.
    var page by remember(open) { mutableIntStateOf(0) }
    val uncommitted = stringResource(R.string.uncommitted_changes)
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.FilterList, stringResource(R.string.view_options)) }
        DropdownMenu(open, { open = false }) {
            when (page) {
                0 -> {
                    if (turns.isNotEmpty()) {
                        DropdownMenuItem(
                            text = {
                                Column {
                                    Text(stringResource(R.string.changes_shown))
                                    Text(turns.firstOrNull { it.first == shown }?.second ?: uncommitted, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                            },
                            onClick = { page = 1 },
                            trailingIcon = { Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null) },
                        )
                        HorizontalDivider()
                    }
                    if (split != null) {
                        Checked(stringResource(R.string.layout_unified), !split) { onSplit(false) }
                        Checked(stringResource(R.string.layout_side_by_side), split) { onSplit(true) }
                        HorizontalDivider()
                    }
                    Checked(stringResource(R.string.wrap_lines), wrap) { onWrap(!wrap) }
                    Checked(stringResource(R.string.hide_test_files), hideTests) { onHideTests(!hideTests) }
                    Checked(stringResource(R.string.ignore_whitespace), ignoreWhitespace) { onIgnoreWhitespace(!ignoreWhitespace) }
                    HorizontalDivider()
                    Item(stringResource(if (anyFolded) R.string.expand_all else R.string.collapse_all), if (anyFolded) Icons.Outlined.UnfoldMore else Icons.Outlined.UnfoldLess) {
                        open = false
                        onFoldAll()
                    }
                    if (files.isNotEmpty()) Item(stringResource(R.string.go_to_file), Icons.AutoMirrored.Outlined.FormatListBulleted, more = true) { page = 2 }
                }
                1 -> {
                    Back(stringResource(R.string.changes_shown)) { page = 0 }
                    for ((after, name) in listOf("" to uncommitted) + turns) {
                        Checked(name, after == shown) {
                            open = false
                            onShow(after)
                        }
                    }
                }
                else -> {
                    Back(stringResource(R.string.go_to_file)) { page = 0 }
                    files.forEachIndexed { i, path ->
                        DropdownMenuItem(
                            text = { Text(path, style = DiffStyle, maxLines = 2, overflow = TextOverflow.Ellipsis) },
                            onClick = {
                                open = false
                                onFile(i)
                            },
                        )
                    }
                }
            }
        }
    }
}

/** A menu's row that is on or off, or the one picked of a few: a tick before it when it is. */
@Composable
internal fun Checked(label: String, checked: Boolean, onClick: () -> Unit) {
    DropdownMenuItem(
        text = { Text(label) },
        onClick = onClick,
        leadingIcon = { if (checked) Icon(Icons.Outlined.Check, null) else Spacer(Modifier.size(24.dp)) },
        modifier = Modifier.semantics { selected = checked },
    )
}

/**
 * One changed file's header: its letter, its path and its counts. Tapping it folds the file; held, it offers its path
 * to copy (DiffFileHeader).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun DiffFileHeader(file: DiffFile, folded: Boolean, toggle: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val copy = rememberCopy()
    val state = stringResource(if (folded) R.string.collapsed else R.string.expanded)
    Surface(color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth()) {
        Row(
            Modifier
                .heightIn(min = 48.dp)
                .combinedClickable(onLongClick = { menu = true }, onClick = toggle)
                .semantics {
                    heading()
                    stateDescription = state
                }
                .padding(horizontal = 12.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, Modifier.size(18.dp).rotate(if (folded) 0f else 90f), tint = MaterialTheme.colorScheme.onSurfaceVariant)
            val letter = stringResource(
                when (file.change) {
                    DiffFile.Change.Modified -> R.string.change_modified
                    DiffFile.Change.Added -> R.string.change_added
                    DiffFile.Change.Deleted -> R.string.change_deleted
                    DiffFile.Change.Renamed -> R.string.change_renamed
                },
            )
            Text(
                file.change.letter, style = DiffStyle, fontWeight = FontWeight.Bold,
                color = when (file.change) {
                    DiffFile.Change.Added -> DiffGreen
                    DiffFile.Change.Deleted -> MaterialTheme.colorScheme.error
                    else -> MaterialTheme.colorScheme.onSurfaceVariant
                },
                modifier = Modifier.semantics { contentDescription = letter },
            )
            // A path reads left to right whatever the language around it.
            CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
                Text(
                    if (file.change == DiffFile.Change.Renamed) "${file.oldPath} → ${file.path}" else file.path,
                    style = DiffStyle, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
                )
            }
            GitLineCounts(file.additions, file.deletions)
            DropdownMenu(menu, { menu = false }) {
                Item(stringResource(R.string.copy_path), Icons.Outlined.ContentCopy) {
                    menu = false
                    copy(file.path)
                }
            }
        }
    }
}

/** What a file's body is made of, one to a row of the list, so a long file is drawn as it is scrolled to. */
private sealed interface BodyRow {
    class Note(val text: Int) : BodyRow
    class HunkHeader(val text: String, val wrap: Boolean) : BodyRow
    class Line(val line: DiffLine, val digits: Int) : BodyRow
    class Sides(val old: DiffLine?, val new: DiffLine?, val digits: Int) : BodyRow

    /** Some of a file's unwrapped lines, under their hunk's header when they are its first, scrolling sideways with the rest. */
    class Lines(val header: String?, val lines: List<DiffLine>, val digits: Int, val sideways: Sideways) : BodyRow
    data object End : BodyRow
}

/**
 * What a file's unwrapped rows share, so that they scroll sideways as one though each is drawn only as it is scrolled
 * to: where they are scrolled to, and the widest of them met so far, which the rest are made as wide as.
 */
private class Sideways {
    val scroll = ScrollState(0)
    var widest by mutableIntStateOf(0)
}

/**
 * A file's rows (DiffBody). Wrapped or side by side, a row a line; unwrapped, a row some lines as one text, the rows
 * scrolling sideways together.
 */
private fun body(file: DiffFile, wrap: Boolean, split: Boolean): List<BodyRow> = buildList {
    // The widest line number's digits, so the numbers stand in columns.
    val digits = (file.hunks.maxOfOrNull { h -> h.lines.maxOfOrNull { maxOf(it.old ?: 0, it.new ?: 0) } ?: 0 } ?: 0).toString().length
    when {
        file.binary -> add(BodyRow.Note(R.string.binary_file))
        file.hunks.isEmpty() -> add(BodyRow.Note(R.string.nothing_for_file))
        split -> for (hunk in file.hunks) {
            add(BodyRow.HunkHeader(hunk.header, true))
            hunk.sideBySide.mapTo(this) { BodyRow.Sides(it.first, it.second, digits) }
        }
        wrap -> for (hunk in file.hunks) {
            add(BodyRow.HunkHeader(hunk.header, true))
            hunk.lines.mapTo(this) { BodyRow.Line(it, digits) }
        }
        else -> {
            val sideways = Sideways()
            for (hunk in file.hunks) {
                hunk.lines.chunked(BLOCK_LINES).ifEmpty { listOf(emptyList()) }.forEachIndexed { i, lines ->
                    add(BodyRow.Lines(hunk.header.takeIf { i == 0 }, lines, digits, sideways))
                }
            }
        }
    }
    add(BodyRow.End)
}

@Composable
private fun DiffRow(row: BodyRow, coloured: Coloured?, colors: DiffColors, width: Dp) {
    // Code reads left to right whatever the language around it.
    CompositionLocalProvider(LocalLayoutDirection provides LayoutDirection.Ltr) {
        when (row) {
            is BodyRow.Note -> Faint(stringResource(row.text))
            is BodyRow.HunkHeader -> HunkHeader(row.text, row.wrap, colors)
            is BodyRow.Line -> DiffLineRow(row.line, coloured, Side.Both, row.digits, colors, Modifier.fillMaxWidth())
            is BodyRow.Sides -> Row(Modifier.fillMaxWidth().height(IntrinsicSize.Min)) {
                DiffLineRow(row.old, coloured, Side.Old, row.digits, colors, Modifier.weight(1f).fillMaxHeight())
                VerticalDivider()
                DiffLineRow(row.new, coloured, Side.New, row.digits, colors, Modifier.weight(1f).fillMaxHeight())
            }
            is BodyRow.Lines -> {
                val sideways = row.sideways
                val widest = with(LocalDensity.current) { sideways.widest.toDp() }
                Column(
                    Modifier.horizontalScroll(sideways.scroll).widthIn(min = maxOf(width, widest)).width(IntrinsicSize.Max)
                        .onSizeChanged { if (it.width > sideways.widest) sideways.widest = it.width },
                ) {
                    row.header?.let { HunkHeader(it, false, colors) }
                    if (row.lines.isNotEmpty()) DiffLines(row.lines, coloured, row.digits, colors)
                }
            }
            BodyRow.End -> HorizontalDivider()
        }
    }
}

/** The @@ line that begins a hunk; on one line unless wrapping. */
@Composable
private fun HunkHeader(text: String, wrap: Boolean, colors: DiffColors) {
    Text(
        text, style = DiffStyle, color = colors.faint, maxLines = if (wrap) Int.MAX_VALUE else 1, softWrap = wrap,
        modifier = Modifier.fillMaxWidth().background(colors.hunk).padding(horizontal = 8.dp, vertical = 4.dp),
    )
}

/** The colours a diff is drawn in: translucent behind the lines, so the same tint reads on a light and a dark background. */
private data class DiffColors(val added: Color, val removed: Color, val number: Color, val faint: Color, val hunk: Color, val blank: Color) {
    fun sign(kind: DiffLine.Kind?) = when (kind) {
        DiffLine.Kind.Added -> added
        DiffLine.Kind.Removed -> removed
        else -> faint
    }

    fun behind(kind: DiffLine.Kind?) = when (kind) {
        DiffLine.Kind.Added -> added.copy(alpha = 0.16f)
        DiffLine.Kind.Removed -> removed.copy(alpha = 0.16f)
        null -> blank
        else -> Color.Unspecified
    }
}

@Composable
private fun diffColors(): DiffColors {
    val scheme = MaterialTheme.colorScheme
    return DiffColors(DiffGreen, scheme.error, scheme.outline, scheme.onSurfaceVariant, scheme.primary.copy(alpha = 0.1f), scheme.onSurface.copy(alpha = 0.08f))
}

private fun sign(kind: DiffLine.Kind?) = when (kind) {
    DiffLine.Kind.Added -> "+"
    DiffLine.Kind.Removed -> "−"
    else -> " "
}

private val breaks = Regex("[\r\u000B\u000C\u0085  ]")

/** A line's text as drawn: a tab as four spaces, and nothing in it that would break the line in two. */
private fun shown(text: String) = text.replace("\t", "    ").replace(breaks, " ")

/** Each side's lines of a file coloured by its language, by line number. */
private class Coloured(val old: Map<Int, AnnotatedString>, val new: Map<Int, AnnotatedString>) {
    fun of(line: DiffLine): AnnotatedString? = if (line.kind == DiffLine.Kind.Removed) old[line.old] else new[line.new]
}

/**
 * A file's lines coloured by its language (DiffBody.colour). Each side is coloured as one text, so a line keeps the
 * comment or string a line above it on that side opened; null when neither side could be coloured.
 * shortcut: a side longer than 200,000 characters, or in a language Highlight does not read, shows plain.
 */
private fun colour(file: DiffFile, dark: Boolean): Coloured? {
    // A large file stays plain: colouring it all is what it is too big for.
    if (file.large) return null
    val language = file.path.substringAfterLast('/').substringAfterLast('.', "")
    if (language.isEmpty()) return null
    val lines = file.hunks.flatMap { it.lines }.filter { it.kind != DiffLine.Kind.Note }
    fun side(numbered: List<Pair<Int, String>>): Map<Int, AnnotatedString> {
        // As far as the iPhone colours a side (Highlighting.swift), as this runs off the main thread.
        val all = coloured(numbered.joinToString("\n") { it.second }, language, dark, limit = 200_000)
        if (all.spanStyles.isEmpty()) return emptyMap()
        var at = 0
        return buildMap {
            for ((n, text) in numbered) {
                if (n !in this) put(n, all.subSequence(at, at + text.length))
                at += text.length + 1
            }
        }
    }
    val old = side(lines.mapNotNull { l -> l.old?.let { it to shown(l.text) } })
    val new = side(lines.mapNotNull { l -> l.new?.let { it to shown(l.text) } })
    return if (old.isEmpty() && new.isEmpty()) null else Coloured(old, new)
}

/** A line's text as drawn, coloured when its file has been. */
private fun text(line: DiffLine, coloured: Coloured?): AnnotatedString = coloured?.of(line) ?: AnnotatedString(shown(line.text))

/**
 * Lines that scroll sideways together, as one text: both line numbers, the sign, the line, each on a row tinted by
 * what the line did. One text and not a row a line, as they are laid out together for the widest of them.
 */
@Composable
private fun DiffLines(lines: List<DiffLine>, coloured: Coloured?, digits: Int, colors: DiffColors) {
    val all = remember(lines, coloured, digits, colors) {
        buildAnnotatedString {
            lines.forEachIndexed { i, line ->
                if (i > 0) append('\n')
                withStyle(SpanStyle(color = colors.number)) {
                    append(" ${(line.old?.toString() ?: "").padStart(digits)} ${(line.new?.toString() ?: "").padStart(digits)} ")
                }
                withStyle(SpanStyle(color = colors.sign(line.kind))) { append(sign(line.kind)) }
                append(' ')
                if (line.kind == DiffLine.Kind.Note) {
                    withStyle(SpanStyle(color = colors.faint, fontStyle = FontStyle.Italic)) { append(shown(line.text)) }
                } else {
                    append(text(line, coloured))
                }
                append(' ')
            }
        }
    }
    var layout by remember { mutableStateOf<TextLayoutResult?>(null) }
    Text(
        all, style = DiffStyle, softWrap = false, onTextLayout = { layout = it },
        modifier = Modifier.fillMaxWidth().drawBehind {
            val l = layout ?: return@drawBehind
            lines.forEachIndexed { i, line ->
                val color = colors.behind(line.kind)
                if (color != Color.Unspecified && i < l.lineCount) drawRect(color, Offset(0f, l.getLineTop(i)), Size(size.width, l.getLineBottom(i) - l.getLineTop(i)))
            }
        },
    )
}

private enum class Side { Old, New, Both }

/** One line of a diff, wrapping; in a side-by-side half, null is the blank beside a line the other side has alone (DiffLineRow). */
@Composable
private fun DiffLineRow(line: DiffLine?, coloured: Coloured?, side: Side, digits: Int, colors: DiffColors, modifier: Modifier) {
    val said = when (line?.kind) {
        null -> stringResource(R.string.no_line)
        DiffLine.Kind.Added -> stringResource(R.string.line_added, line.new ?: 0, line.text)
        DiffLine.Kind.Removed -> stringResource(R.string.line_removed, line.old ?: 0, line.text)
        DiffLine.Kind.Context -> stringResource(R.string.line_context, line.new ?: 0, line.text)
        DiffLine.Kind.Note -> line.text
    }
    val behind = colors.behind(line?.kind)
    Row(modifier.then(if (behind != Color.Unspecified) Modifier.background(behind) else Modifier).clearAndSetSemantics { contentDescription = said }) {
        val number = @Composable { n: Int? -> Text((n?.toString() ?: "").padStart(digits), style = DiffStyle, color = colors.number, modifier = Modifier.padding(start = 6.dp)) }
        if (side != Side.New) number(line?.old)
        if (side != Side.Old) number(line?.new)
        Text(sign(line?.kind), style = DiffStyle, color = colors.sign(line?.kind), modifier = Modifier.padding(horizontal = 4.dp))
        if (line != null) {
            val note = line.kind == DiffLine.Kind.Note
            Text(
                text(line, coloured), style = DiffStyle, fontStyle = if (note) FontStyle.Italic else null,
                color = if (note) colors.faint else Color.Unspecified, modifier = Modifier.weight(1f),
            )
        }
    }
}
