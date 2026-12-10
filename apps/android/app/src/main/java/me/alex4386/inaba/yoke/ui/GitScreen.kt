package me.alex4386.inaba.yoke.ui

import android.os.SystemClock
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.CallMerge
import androidx.compose.material.icons.automirrored.outlined.CallSplit
import androidx.compose.material.icons.filled.ArrowDropDown
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.ArrowCircleDown
import androidx.compose.material.icons.outlined.ArrowCircleUp
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.Sync
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItemShapes
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SegmentedListItem
import androidx.compose.material3.SnackbarDuration
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.SnackbarResult
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.viewmodel.compose.viewModel
import inaba.v1.Host
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.GitRepo
import me.alex4386.inaba.yoke.thread.validBranchName

// Acting on a thread's git: its branch, its remote, committing and pull requests. Inaba Yoke's Git/GitActions.swift and
// the GitView of Git/ChangesView.swift; sheets and alerts there, bottom sheets and dialogs here.

@Composable
private fun GitRepo.Notice.said(): String = if (text != 0) stringResource(text, *args.toTypedArray()) else message

/**
 * What a git action did, at the foot for a few seconds: 15 with something to do about it (Undo, or View for a pull
 * request), 4 without, as the iPhone's banner (GitNoticeBanner). TalkBack reads a snackbar out as it comes. It goes
 * with the screen that showed it, as the iPhone's does with its view: the repo outlives the screen here, and an Undo
 * met again later would put back files that have moved on since. A rotation keeps it, for what is left of its time.
 */
@Composable
internal fun GitNotices(repo: GitRepo, snackbar: SnackbarHostState) {
    val context = LocalContext.current
    val notice = repo.notice
    val text = notice?.said()
    val action = when {
        notice == null -> null
        notice.undo.isNotEmpty() -> stringResource(R.string.undo)
        notice.url.isNotEmpty() -> stringResource(R.string.view)
        else -> null
    }
    val activity = LocalActivity.current
    DisposableEffect(repo) { onDispose { if (activity?.isChangingConfigurations != true) repo.notice = null } }
    LaunchedEffect(notice) {
        if (notice == null || text == null) return@LaunchedEffect
        val result = withTimeoutOrNull(notice.at + notice.span - SystemClock.elapsedRealtime()) {
            snackbar.showSnackbar(text, actionLabel = action, duration = SnackbarDuration.Indefinite)
        }
        if (repo.notice === notice) repo.notice = null
        if (result != SnackbarResult.ActionPerformed) return@LaunchedEffect
        if (notice.undo.isNotEmpty()) repo.restore(notice.undo, undoing = true)
        else runCatching { CustomTabsIntent.Builder().build().launchUrl(context, notice.url.toUri()) }
    }
}

/** A mark that this control's own action is the one running. */
@Composable
private fun Spinner() = CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)

/**
 * The changes screen's title, the branch: tapped by the thread's driver, the branches to switch to, and a new one from
 * a name (BranchMenu, the iPhone's title menu). Plain text to someone watching, and outside a repository.
 */
@Composable
internal fun BranchTitle(repo: GitRepo, readOnly: Boolean) {
    val status = repo.status
    val title = status?.branch?.ifEmpty { null } ?: stringResource(R.string.changes)
    if (readOnly || status?.repository != true) {
        Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis)
        return
    }
    var open by remember { mutableStateOf(false) }
    var naming by rememberSaveable { mutableStateOf(false) }
    Box {
        Row(
            Modifier.heightIn(min = 48.dp).clickable(enabled = repo.busy == null, role = Role.DropdownList) { open = true },
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(title, Modifier.weight(1f, fill = false), maxLines = 1, overflow = TextOverflow.Ellipsis)
            Icon(Icons.Filled.ArrowDropDown, stringResource(R.string.branch))
        }
        DropdownMenu(open, { open = false }) {
            // A commit checked out by itself is none of them: only a new branch is offered.
            if (repo.onBranch) {
                for (b in repo.branches) {
                    Checked(b, b == status.branch) {
                        open = false
                        repo.checkout(b)
                    }
                }
                HorizontalDivider()
            }
            Item(stringResource(R.string.new_branch_ellipsis), Icons.Outlined.Add) {
                open = false
                naming = true
            }
        }
    }
    if (naming) NewBranchDialog(repo) { naming = false }
}

/** Asks for a branch name, then creates the branch from the current commit and switches to it (newBranchAlert). */
@Composable
internal fun NewBranchDialog(repo: GitRepo, onDismiss: () -> Unit) {
    var name by rememberSaveable { mutableStateOf("") }
    val branch = name.trim()
    // New Thread's rule for its branch: a typo shows here rather than as git's refusal.
    val invalid = branch.isNotEmpty() && !validBranchName(branch)
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.new_branch)) },
        text = {
            OutlinedTextField(
                name, { name = it }, Modifier.fillMaxWidth(), singleLine = true, isError = invalid,
                label = { Text(stringResource(R.string.branch_name)) },
                supportingText = { Text(stringResource(if (invalid) R.string.branch_invalid else R.string.new_branch_detail)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false),
            )
        },
        confirmButton = {
            TextButton(enabled = branch.isNotEmpty() && !invalid, onClick = {
                onDismiss()
                repo.checkout(branch, create = true)
            }) { Text(stringResource(R.string.create)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

/** Fetch, pull and push, opening a pull request and a new branch: the remote, in one menu (GitActionsMenu). */
@Composable
internal fun GitActionsMenu(repo: GitRepo) {
    val status = repo.status ?: return
    var open by remember { mutableStateOf(false) }
    // Saved, as what is typed in them is: a rotation comes back to the sheet and its text.
    var openingPR by rememberSaveable { mutableStateOf(false) }
    var naming by rememberSaveable { mutableStateOf(false) }
    val git = stringResource(R.string.git)
    Box {
        // The menu waits while an action runs, and says so.
        IconButton(onClick = { open = true }, enabled = repo.busy == null) {
            if (repo.busy != null) Box(Modifier.semantics { contentDescription = git }) { Spinner() } else Icon(Icons.Outlined.MoreVert, git)
        }
        DropdownMenu(open, { open = false }) {
            val then = { action: () -> Unit -> { open = false; action() } }
            Item(stringResource(R.string.fetch), Icons.Outlined.Sync, onClick = then(repo::fetch))
            // Fast-forward only on the host, so nothing is merged and no confirm is needed.
            if (status.upstream.isNotEmpty()) {
                Item(stringResource(R.string.pull), Icons.Outlined.ArrowCircleDown, enabled = !repo.running && status.behind > 0, onClick = then(repo::pull))
            }
            // Commits the remote does not have yet, or a branch it has never seen.
            if (status.ahead > 0 || status.upstream.isEmpty()) Item(stringResource(R.string.push), Icons.Outlined.ArrowCircleUp, onClick = then(repo::push))
            HorizontalDivider()
            if (repo.onBranch) Item(stringResource(R.string.open_pull_request_ellipsis), Icons.AutoMirrored.Outlined.CallMerge, onClick = then { openingPR = true })
            Item(stringResource(R.string.new_branch_ellipsis), Icons.Outlined.Add, onClick = then { naming = true })
        }
    }
    if (openingPR) PullRequestSheet(repo) { openingPR = false }
    if (naming) NewBranchDialog(repo) { naming = false }
}

/**
 * A sheet one git action is asked for in. It stays while its action runs, as the answer comes back to it; and it says
 * a failure itself, as it covers the screen whose snackbar says it.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun GitSheet(title: String, repo: GitRepo, onDismiss: () -> Unit, content: @Composable ColumnScope.() -> Unit) {
    // Opened whole: the keyboard is up under it from the start.
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true, confirmValueChange = { repo.busy == null })
    // Why this sheet's action did not go through, until it is tried again: the notice it came as is gone in seconds, and
    // one that was up before the sheet opened is not its own.
    val before = remember { repo.notice }
    var failure by rememberSaveable { mutableStateOf("") }
    val notice = repo.notice
    val busy = repo.busy != null
    LaunchedEffect(busy) { if (busy) failure = "" }
    LaunchedEffect(notice) { if (notice != null && notice !== before && notice.text == 0) failure = notice.message }
    ModalBottomSheet(onDismissRequest = { if (repo.busy == null) onDismiss() }, sheetState = state, containerColor = MaterialTheme.colorScheme.surfaceContainer) {
        Column(Modifier.verticalScroll(rememberScrollState()).navigationBarsPadding().padding(start = 16.dp, end = 16.dp, bottom = 24.dp)) {
            Text(title, Modifier.padding(horizontal = 8.dp), style = MaterialTheme.typography.titleLarge)
            content()
            // The host's own words are a failure's; what went well closes the sheet.
            if (failure.isNotEmpty()) {
                Row(Modifier.padding(horizontal = 8.dp, vertical = 12.dp).semantics { liveRegion = LiveRegionMode.Polite }, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Icon(Icons.Outlined.WarningAmber, null, Modifier.size(18.dp), tint = MaterialTheme.colorScheme.error)
                    Text(failure, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.error)
                }
            }
        }
    }
}

/** A message, then Commit or Commit & Push: every uncommitted change goes in, as the web UI commits (CommitSheet). */
@Composable
internal fun CommitSheet(repo: GitRepo, onDismiss: () -> Unit) {
    var message by rememberSaveable { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    val ready = message.isNotBlank() && repo.busy == null
    GitSheet(stringResource(R.string.commit), repo, onDismiss) {
        OutlinedTextField(
            message, { message = it },
            // Ctrl-Return commits and Ctrl-Shift-Return commits and pushes, where the iPhone has Command.
            Modifier.fillMaxWidth().padding(top = 16.dp).focusRequester(focus).onPreviewKeyEvent { e ->
                val push = e.isShortcut(Key.Enter, shift = true) || e.isShortcut(Key.NumPadEnter, shift = true)
                if (!push && !e.isShortcut(Key.Enter) && !e.isShortcut(Key.NumPadEnter)) return@onPreviewKeyEvent false
                if (ready) repo.commit(message, push = push, done = onDismiss)
                true
            },
            label = { Text(stringResource(R.string.commit_message)) }, minLines = 3, maxLines = 10,
        )
        LaunchedEffect(Unit) { focus.requestFocus() }
        repo.status?.let { Footer(stringResource(R.string.commits_all_files, it.filesCount)) }
        Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End), verticalAlignment = Alignment.CenterVertically) {
            FilledTonalButton(onClick = { repo.commit(message, push = true, done = onDismiss) }, enabled = ready) {
                if (repo.busy == GitRepo.Action.CommitPush) Spinner() else Text(stringResource(R.string.commit_and_push))
            }
            Button(onClick = { repo.commit(message, push = false, done = onDismiss) }, enabled = ready) {
                if (repo.busy == GitRepo.Action.Commit) Spinner() else Text(stringResource(R.string.commit))
            }
        }
    }
}

/** Opens a pull request for the current branch with gh on the host, which pushes the branch first when needed (PullRequestSheet). */
@Composable
internal fun PullRequestSheet(repo: GitRepo, onDismiss: () -> Unit) {
    var title by rememberSaveable { mutableStateOf("") }
    var text by rememberSaveable { mutableStateOf("") }
    // Empty for the repository's default branch.
    var base by rememberSaveable { mutableStateOf("") }
    var draft by rememberSaveable { mutableStateOf(false) }
    val branch = repo.status?.branch.orEmpty()
    GitSheet(stringResource(R.string.pull_request), repo, onDismiss) {
        OutlinedTextField(title, { title = it }, Modifier.fillMaxWidth().padding(top = 16.dp), label = { Text(stringResource(R.string.title)) }, singleLine = true)
        OutlinedTextField(
            text, { text = it }, Modifier.fillMaxWidth().padding(top = 8.dp),
            label = { Text(stringResource(R.string.description)) }, minLines = 4, maxLines = 12,
        )
        Footer(stringResource(R.string.pull_request_title_detail))
        Spacer(Modifier.size(8.dp))
        Group(listOf(
            { shapes ->
                val picks = listOf(Pick("", stringResource(R.string.repository_default))) + repo.branches.filter { it != branch }.map { Pick(it, it) }
                PickerRow(stringResource(R.string.base_branch), base, picks, shapes) { base = it }
            },
            { shapes -> SwitchRow(stringResource(R.string.open_as_draft), draft, shapes) { draft = it } },
        ))
        Footer(stringResource(R.string.pull_request_detail, branch))
        val uncommitted = repo.status?.filesCount ?: 0
        if (uncommitted > 0) Footer(stringResource(R.string.pull_request_uncommitted, uncommitted), Orange)
        Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.End) {
            Button(onClick = { repo.pullRequest(title, text, base, draft, onDismiss) }, enabled = repo.busy == null) {
                if (repo.busy == GitRepo.Action.PullRequest) Spinner() else Text(stringResource(R.string.open))
            }
        }
    }
}

/**
 * Branches, fetch, pull, push, commit and pull requests for the open thread's folder: More › Git, over the conversation
 * as the changes are (GitView and GitForm). Someone watching reads it; what changes the folder is its driver's.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun GitScreen(app: YokeApp, vm: Conversation, covered: Boolean, onChanges: () -> Unit, onClose: () -> Unit) {
    // The changes screen's own, so what one did the other shows.
    val repo = viewModel(key = "git") { GitRepo(app.inaba.value!!, vm) }
    val coroutines = rememberCoroutineScope()
    var refreshing by remember { mutableStateOf(false) }
    val status = repo.status
    // Read as it opens, and again whenever a turn starts or ends.
    LaunchedEffect(repo, vm.steady?.status) { repo.load() }
    val snackbar = remember { SnackbarHostState() }
    GitNotices(repo, snackbar)
    BackHandler(onBack = onClose)
    Scaffold(
        // Under the changes it leads to, unseen by TalkBack too.
        modifier = if (covered) Modifier.clearAndSetSemantics {} else Modifier,
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.git)) },
                navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
            )
        },
        snackbarHost = { SnackbarHost(snackbar) },
    ) { padding ->
        Box(Modifier.padding(padding).fillMaxSize(), contentAlignment = Alignment.Center) {
            when {
                status?.repository == true -> PullToRefreshBox(
                    isRefreshing = refreshing,
                    onRefresh = {
                        coroutines.launch {
                            refreshing = true
                            try {
                                repo.load()
                            } finally {
                                refreshing = false
                            }
                        }
                    },
                    modifier = Modifier.fillMaxSize(),
                ) { GitForm(repo, status, vm.watching, onChanges) }
                status != null ->
                    Unavailable(Icons.AutoMirrored.Outlined.CallSplit, stringResource(R.string.not_a_git_repository), stringResource(R.string.not_a_git_repository_detail))
                repo.error.isNotEmpty() ->
                    Unavailable(Icons.Outlined.WarningAmber, stringResource(R.string.cant_read_git_status), repo.error) {
                        Button(onClick = { coroutines.launch { repo.load() } }) { Text(stringResource(R.string.try_again)) }
                    }
                else -> LoadingIndicator()
            }
        }
    }
}

/** The folder's git, as a form: its branch, its remote, its changes and pull requests (GitForm). */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun GitForm(repo: GitRepo, status: Host.GitStatus, readOnly: Boolean, onChanges: () -> Unit) {
    var naming by rememberSaveable { mutableStateOf(false) }
    var committing by rememberSaveable { mutableStateOf(false) }
    var openingPR by rememberSaveable { mutableStateOf(false) }
    val busy = repo.busy
    // The branch and the remote are the driver's, one action at a time.
    val free = !readOnly && busy == null
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(start = 16.dp, end = 16.dp, bottom = 24.dp)) {
        Header(stringResource(R.string.branch))
        Group(listOf(
            { shapes ->
                if (repo.onBranch) {
                    PickerRow(stringResource(R.string.branch), status.branch, repo.branches.map { Pick(it, it) }, shapes, enabled = free) { repo.checkout(it) }
                } else {
                    ValueRow(stringResource(R.string.detached_head), shapes) { Text(status.branch, style = MaterialTheme.typography.bodyLarge, fontFamily = FontFamily.Monospace) }
                }
            },
            { shapes -> GitAction(stringResource(R.string.new_branch_ellipsis), shapes, free, icon = Icons.Outlined.Add, spinning = busy == GitRepo.Action.Checkout) { naming = true } },
        ))
        Header(stringResource(R.string.remote))
        val tracked = status.upstream.isNotEmpty()
        Group(buildList<SheetRow> {
            add { shapes -> ValueRow(stringResource(R.string.upstream), shapes) { Plain(status.upstream.ifEmpty { stringResource(R.string.none) }) } }
            if (tracked) {
                add { shapes -> ValueRow(stringResource(R.string.ahead), shapes) { Plain("${status.ahead}") } }
                add { shapes -> ValueRow(stringResource(R.string.behind), shapes) { Plain("${status.behind}") } }
            }
            add { shapes -> GitAction(stringResource(R.string.fetch), shapes, free, spinning = busy == GitRepo.Action.Fetch, onClick = repo::fetch) }
            // Not under a turn, whose files it would move; and only with something to take.
            if (tracked) add { shapes -> GitAction(stringResource(R.string.pull), shapes, free && !repo.running && status.behind > 0, spinning = busy == GitRepo.Action.Pull, onClick = repo::pull) }
            if (status.ahead > 0 || !tracked) add { shapes -> GitAction(stringResource(R.string.push), shapes, free, spinning = busy == GitRepo.Action.Push, onClick = repo::push) }
        })
        Footer(stringResource(R.string.pull_detail))
        Header(stringResource(R.string.changes))
        Group(buildList<SheetRow> {
            // Read by someone watching too.
            add { shapes ->
                SegmentedListItem(onClick = onChanges, shapes = shapes, trailingContent = { GitLineCounts(status.additions, status.deletions, MaterialTheme.typography.bodyLarge) }) {
                    Text(stringResource(R.string.uncommitted_changes_count, status.filesCount))
                }
            }
            if (!readOnly && status.filesCount > 0) add { shapes -> GitAction(stringResource(R.string.commit_ellipsis), shapes, busy == null, icon = Icons.Outlined.CheckCircle) { committing = true } }
            if (!readOnly && repo.onBranch) {
                add { shapes -> GitAction(stringResource(R.string.open_pull_request_ellipsis), shapes, busy == null, icon = Icons.AutoMirrored.Outlined.CallMerge) { openingPR = true } }
            }
        })
    }
    if (naming) NewBranchDialog(repo) { naming = false }
    if (committing) CommitSheet(repo) { committing = false }
    if (openingPR) PullRequestSheet(repo) { openingPR = false }
}

/** A row that does something, with a spinner while it is the one running. */
@OptIn(ExperimentalMaterial3ExpressiveApi::class)
@Composable
private fun GitAction(label: String, shapes: ListItemShapes, enabled: Boolean, icon: ImageVector? = null, spinning: Boolean = false, onClick: () -> Unit) {
    SegmentedListItem(
        onClick = onClick, shapes = shapes, enabled = enabled,
        leadingContent = icon?.let { { Icon(it, null) } },
        trailingContent = if (spinning) ({ Spinner() }) else null,
    ) { Text(label, color = if (enabled) MaterialTheme.colorScheme.primary else androidx.compose.ui.graphics.Color.Unspecified) }
}
