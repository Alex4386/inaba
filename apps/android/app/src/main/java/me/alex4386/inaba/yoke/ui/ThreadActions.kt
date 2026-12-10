package me.alex4386.inaba.yoke.ui

import android.text.format.DateUtils
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.AnchoredDraggableState
import androidx.compose.foundation.gestures.DraggableAnchors
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.anchoredDraggable
import androidx.compose.foundation.gestures.animateTo
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.material.icons.automirrored.outlined.OpenInNew
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.CallSplit
import androidx.compose.material.icons.automirrored.outlined.List
import androidx.compose.material.icons.filled.NotificationsOff
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.AddComment
import androidx.compose.material.icons.outlined.Archive
import androidx.compose.material.icons.outlined.BackHand
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.Group
import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.MarkEmailRead
import androidx.compose.material.icons.outlined.MarkEmailUnread
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.NotificationsOff
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.Textsms
import androidx.compose.material.icons.outlined.Unarchive
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Shape
import androidx.compose.ui.graphics.RectangleShape
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.LayoutDirection
import androidx.compose.ui.unit.dp
import inaba.v1.Host
import inaba.v1.Server
import kotlin.math.roundToInt
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import me.alex4386.inaba.yoke.PaneActivity
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.BrowserRules
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.HostWorkspace
import me.alex4386.inaba.yoke.thread.Muted
import me.alex4386.inaba.yoke.thread.SnoozePreset
import me.alex4386.inaba.yoke.thread.isArchived
import me.alex4386.inaba.yoke.thread.isPinned
import me.alex4386.inaba.yoke.thread.isUnread
import me.alex4386.inaba.yoke.thread.isWorking

// What can be done to a thread from a list, the same wherever it is listed: swiping, and its long-press menu.
// And a project's menu. Inaba Yoke's Workspace/Actions.swift (ThreadActions, ThreadMenu, SnoozeMenu, ProjectMenu,
// ThreadDialogs, WorkspaceDialogs).

private enum class Swiped { Closed, Leading, Trailing, LeadingFull, TrailingFull }

internal class SwipeAction(val label: Int, val icon: ImageVector, val color: Color, val onColor: Color, val run: () -> Unit)

/** The menu's pages: Android's menus do not nest, so a submenu takes the menu's place, with the way back on top. */
internal enum class MenuPage { Main, Mute, Project, Thread, Copy, Give, Terminal, Browser, Window }

/**
 * A thread's row with its actions: swiped from the start, Read or Unread and Pin; from the end, Archive and End (which
 * asks first); swiped all the way, the first of them; held down, its menu. row draws the thread, and calls its argument when held.
 */
@Composable
internal fun ThreadActions(
    workspace: HostWorkspace,
    thread: Host.Thread,
    /** Goes to a thread, as to a fork once made. */
    onOpen: (Host.Thread) -> Unit,
    /** Starts another thread in a project. */
    onNewThread: ((String) -> Unit)? = null,
    /** Opens the settings of the thread's project; absent where the account may not change them. */
    onProjectSettings: ((Host.Project) -> Unit)? = null,
    row: @Composable (onMenu: () -> Unit) -> Unit,
) {
    val unread = thread.isUnread(workspace.marks)
    val colors = MaterialTheme.colorScheme
    var menu by remember { mutableStateOf(false) }
    var page by remember { mutableStateOf(MenuPage.Main) }
    val leading = buildList {
        if (unread) {
            add(SwipeAction(R.string.read, Icons.Outlined.MarkEmailRead, colors.primary, colors.onPrimary) { workspace.markSeen(thread) })
        } else if (thread.activitySeq > 0) {
            add(SwipeAction(R.string.unread, Icons.Outlined.MarkEmailUnread, colors.primary, colors.onPrimary) { workspace.markUnread(thread) })
        }
        add(SwipeAction(if (thread.isPinned) R.string.unpin else R.string.pin, Icons.Outlined.PushPin, colors.tertiary, colors.onTertiary) {
            workspace.setPinned(thread, !thread.isPinned)
        })
    }
    val trailing = listOf(
        SwipeAction(if (thread.isArchived) R.string.unarchive else R.string.archive, if (thread.isArchived) Icons.Outlined.Unarchive else Icons.Outlined.Archive, colors.secondary, colors.onSecondary) {
            workspace.setArchived(thread, !thread.isArchived)
        },
        SwipeAction(R.string.end, Icons.Outlined.Delete, colors.error, colors.onError) { workspace.ending = thread },
    )
    SwipeActions(leading, trailing) {
        Box {
            row {
                page = MenuPage.Main
                menu = true
            }
            DropdownMenu(menu, { menu = false }) {
                ThreadMenu(workspace, thread, unread, page, { page = it }, { menu = false }, onOpen, onNewThread, onProjectSettings)
            }
        }
    }
}

/**
 * A row that slides aside to show its actions, as a Mail row does on iOS: Material 3 has a swipe that dismisses with
 * one action a side (SwipeToDismissBox) and none that shows two. Swiped on past them, most of the way across, it does
 * the action at its edge, the first from the start and the last from the end, as a full swipe does on iOS. Everything
 * here is in the row's menu too, for those who do not swipe.
 */
@Composable
internal fun SwipeActions(leading: List<SwipeAction>, trailing: List<SwipeAction>, shape: Shape = RectangleShape, content: @Composable () -> Unit) {
    val width = with(LocalDensity.current) { 72.dp.toPx() }
    val state = remember { AnchoredDraggableState(Swiped.Closed) }
    var across by remember { mutableIntStateOf(0) }
    val anchors = remember(leading.size, trailing.size, width, across) {
        DraggableAnchors {
            Swiped.Closed at 0f
            if (leading.isNotEmpty()) Swiped.Leading at width * leading.size
            if (trailing.isNotEmpty()) Swiped.Trailing at -width * trailing.size
            // Only in a row wide enough to tell the two swipes apart.
            if (leading.isNotEmpty() && across > width * (leading.size + 1)) Swiped.LeadingFull at across.toFloat()
            if (trailing.isNotEmpty() && across > width * (trailing.size + 1)) Swiped.TrailingFull at -across.toFloat()
        }
    }
    SideEffect { state.updateAnchors(anchors) }
    val scope = rememberCoroutineScope()
    val offset = { state.offset.takeUnless { it.isNaN() } ?: 0f }
    // The actions are drawn only while the row is aside: under it they would be read out, and reached by keyboard.
    val aside by remember { derivedStateOf { offset() != 0f } }
    // Let go now, the row would go all the way: the action at its edge takes the others' place, to say so.
    val full by remember { derivedStateOf { state.targetValue.takeIf { it == Swiped.LeadingFull || it == Swiped.TrailingFull } } }
    val first by rememberUpdatedState(leading.firstOrNull())
    val last by rememberUpdatedState(trailing.lastOrNull())
    val haptics = LocalHapticFeedback.current
    LaunchedEffect(full) { if (full != null) haptics.performHapticFeedback(HapticFeedbackType.GestureThresholdActivate) }
    LaunchedEffect(state.settledValue) {
        val edge = when (state.settledValue) {
            Swiped.LeadingFull -> first
            Swiped.TrailingFull -> last
            else -> return@LaunchedEffect
        }
        edge?.run?.invoke()
        state.animateTo(Swiped.Closed)
    }
    // In the row's own shape, so a rounded row has no square backing at its corners, and its actions are cut to it.
    Box(Modifier.clip(shape).onSizeChanged { across = it.width }) {
        val button = @Composable { a: SwipeAction, modifier: Modifier ->
            Column(
                modifier.width(72.dp).fillMaxHeight().background(a.color).clickable(role = Role.Button) {
                    scope.launch { state.animateTo(Swiped.Closed) }
                    a.run()
                },
                verticalArrangement = Arrangement.Center, horizontalAlignment = Alignment.CenterHorizontally,
            ) {
                Icon(a.icon, null, tint = a.onColor)
                Text(stringResource(a.label), color = a.onColor, style = MaterialTheme.typography.labelSmall, maxLines = 1)
            }
        }
        val edge = if (full == Swiped.LeadingFull) first else if (full == Swiped.TrailingFull) last else null
        if (edge != null) {
            // Alone over all that shows, beside the row as it goes.
            Box(Modifier.matchParentSize().background(edge.color)) {
                val start = full == Swiped.LeadingFull
                button(edge, Modifier.align(if (start) Alignment.TopStart else Alignment.TopEnd).offset { IntOffset((offset() + if (start) -width else width).roundToInt(), 0) })
            }
        } else if (aside) {
            Row(Modifier.matchParentSize()) {
                for (a in leading) button(a, Modifier)
                Spacer(Modifier.weight(1f))
                for (a in trailing) button(a, Modifier)
            }
        }
        Box(
            Modifier.offset { IntOffset(offset().roundToInt(), 0) }
                .anchoredDraggable(state, reverseDirection = LocalLayoutDirection.current == LayoutDirection.Rtl, orientation = Orientation.Horizontal)
                .background(MaterialTheme.colorScheme.surface, shape),
        ) { content() }
    }
}

/**
 * A thread's menu, the same over the lists (a row held down) and the open thread (its More menu): pinning, archiving,
 * renaming, muting, forking, copying its ids and ending it, through the host's workspace. What only the open thread has
 * (its Info and settings, its driver seat) comes with conversation (ThreadMenu).
 */
@Composable
internal fun ThreadMenu(
    workspace: HostWorkspace,
    thread: Host.Thread,
    unread: Boolean,
    page: MenuPage,
    onPage: (MenuPage) -> Unit,
    onDismiss: () -> Unit,
    onOpen: (Host.Thread) -> Unit,
    onNewThread: ((String) -> Unit)?,
    onProjectSettings: ((Host.Project) -> Unit)?,
    /** Ask for a new title, and whether to end it, in the asker's own dialogs. */
    rename: () -> Unit = { workspace.renaming = thread },
    end: () -> Unit = { workspace.ending = thread },
    /** The open thread: read again after a change, and a row's menu leaves out what cannot be done now where its More menu dims it, so it can be found. */
    conversation: Conversation? = null,
    onInfo: (() -> Unit)? = null,
    onGit: (() -> Unit)? = null,
    /** Given only while the host's files module is on. */
    onFiles: (() -> Unit)? = null,
    /** Opens the thread's browser at a tab, or at a new one for "new". Given only while the host's browser module is on. */
    onBrowser: ((String) -> Unit)? = null,
    onSettings: (() -> Unit)? = null,
    /** Open the thread's desktop, and the host's devices; given only while the host's module for each is on. */
    onDesktop: (() -> Unit)? = null,
    onDevices: (() -> Unit)? = null,
) {
    val copy = rememberCopy()
    val project = workspace.project(thread.projectId)
    // Someone else drives the open thread: what changes its work is off; renaming, pinning and archiving are anyone's.
    val watching = conversation?.watching == true
    // Does it and closes the menu.
    val then = { action: () -> Unit -> { onDismiss(); action() } }
    // A change made through the workspace, after which the open thread is read again.
    val change: (Job) -> Unit = { job -> onDismiss(); conversation?.after(job) }
    // What the driver has in a window of their own on the web stays here to open, and says so.
    val popped = conversation?.poppedOut.orEmpty()
    val inWindow = stringResource(R.string.in_owner_window)
    fun shownIn(surface: String, target: String? = null) = inWindow.takeIf { popped.any { it.surface == surface && (target == null || it.target == target) } }
    // A window wide enough for another beside it: the panes open in windows of their own (PaneActivity).
    val context = LocalContext.current
    val wide = LocalConfiguration.current.screenWidthDp >= 600
    when (page) {
        MenuPage.Main -> {
            val pin = stringResource(if (thread.isPinned) R.string.unpin else R.string.pin_to_top)
            val archive = stringResource(if (thread.isArchived) R.string.unarchive else R.string.archive)
            val archiveIcon = if (thread.isArchived) Icons.Outlined.Unarchive else Icons.Outlined.Archive
            // The commonest, as a row of icons over the rest, as Chrome's menu has and the iPhone's.
            Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                Control(pin, Icons.Outlined.PushPin) { change(workspace.setPinned(thread, !thread.isPinned)) }
                Control(archive, archiveIcon) { change(workspace.setArchived(thread, !thread.isArchived)) }
                Control(stringResource(R.string.rename_ellipsis), Icons.Outlined.Edit, onClick = then(rename))
            }
            HorizontalDivider()
            if (conversation != null) {
                if (onInfo != null) Item(stringResource(R.string.info), Icons.Outlined.Info, onClick = then(onInfo))
                // Only in a repository, as the header's badge.
                if (onGit != null && conversation.git?.repository == true) Item(stringResource(R.string.git), Icons.AutoMirrored.Outlined.CallSplit, supporting = shownIn("changes"), onClick = then(onGit))
                if (onFiles != null) Item(stringResource(R.string.files), Icons.Outlined.Folder, supporting = shownIn("files"), onClick = then(onFiles))
                if (conversation.shellModule) Item(stringResource(R.string.terminal), Icons.Outlined.Terminal, more = true) { onPage(MenuPage.Terminal) }
                if (onBrowser != null) Item(stringResource(R.string.browser), Icons.Outlined.Language, more = true) { onPage(MenuPage.Browser) }
                if (onDesktop != null) Item(stringResource(R.string.icon_desktop), Icons.Outlined.DesktopWindows, onClick = then(onDesktop))
                if (onDevices != null) Item(stringResource(R.string.devices), Icons.Outlined.Smartphone, onClick = then(onDevices))
                if (wide && (onGit != null || onFiles != null || onBrowser != null)) {
                    Item(stringResource(R.string.open_in_new_window), Icons.AutoMirrored.Outlined.OpenInNew, more = true) { onPage(MenuPage.Window) }
                }
                conversation.seat?.let { seat ->
                    // The driver hands it back for someone watching to take.
                    if (seat.mine && seat.watched) {
                        Item(stringResource(R.string.hand_back_control), Icons.Outlined.BackHand, onClick = then { conversation.handBack() })
                    }
                    // Or admin: a server older than takes_seats leaves it false, yet still lets administrators.
                    if ((conversation.host?.takesSeats == true || conversation.me?.admin == true) && conversation.people.isNotEmpty()) {
                        Item(stringResource(R.string.give_control_to), Icons.Outlined.Group, more = true) { onPage(MenuPage.Give) }
                    }
                }
                HorizontalDivider()
            }
            val own = workspace.snoozes.thread(thread.id)
            val byProject = thread.projectId.isNotEmpty() && workspace.snoozes.project(thread.projectId) != null
            // The open thread is on screen: it reads as read, and marking it unread would not last. Read is the swipe's alone.
            val markUnread = conversation == null && !unread && thread.activitySeq > 0
            when {
                own != null -> Item(
                    own.until?.let { stringResource(R.string.unmute_until, wakeTime(it)) } ?: stringResource(R.string.unmute), Icons.Outlined.Notifications,
                    onClick = { change(workspace.unsnooze(Server.SnoozeKind.SNOOZE_KIND_THREAD, thread.id)) },
                )
                // Dimmed in the open thread's menu, where it says why there is no Mute; a row's leaves out what cannot be pressed.
                byProject -> if (conversation != null) Item(stringResource(R.string.muted_by_project), Icons.Outlined.NotificationsOff, enabled = false) {}
                else -> Item(stringResource(R.string.mute), Icons.Outlined.NotificationsOff, more = true) { onPage(MenuPage.Mute) }
            }
            // A row's Read is in its menu as well as its swipe, for those who do not swipe (TalkBack, a keyboard).
            if (conversation == null && unread) Item(stringResource(R.string.mark_read), Icons.Outlined.MarkEmailRead, onClick = then { workspace.markSeen(thread) })
            if (markUnread) Item(stringResource(R.string.mark_unread), Icons.Outlined.MarkEmailUnread, onClick = then { workspace.markUnread(thread) })
            // Not a second line under the first, in a row's menu with neither.
            if (own != null || !byProject || conversation != null || markUnread || unread) HorizontalDivider()
            if (project != null && (onNewThread != null || onProjectSettings != null)) {
                Item(stringResource(R.string.project), Icons.Outlined.Folder, more = true) { onPage(MenuPage.Project) }
            }
            // What is changed or done now and then, out of the way.
            Item(stringResource(R.string.thread), Icons.Outlined.Textsms, more = true) { onPage(MenuPage.Thread) }
            HorizontalDivider()
            Item(stringResource(R.string.end_thread_ellipsis), Icons.Outlined.Delete, enabled = !watching, danger = true, onClick = then(end))
        }
        MenuPage.Mute -> MutePage({ onPage(MenuPage.Main) }) { change(workspace.snooze(Server.SnoozeKind.SNOOZE_KIND_THREAD, thread.id, it)) }
        MenuPage.Project -> {
            Back(stringResource(R.string.project)) { onPage(MenuPage.Main) }
            if (onNewThread != null) Item(stringResource(R.string.new_thread), Icons.Outlined.AddComment, onClick = then { onNewThread(thread.projectId) })
            if (onProjectSettings != null && project != null) {
                Item(stringResource(R.string.project_settings_ellipsis), Icons.Outlined.Settings, onClick = then { onProjectSettings(project) })
            }
        }
        MenuPage.Thread -> {
            Back(stringResource(R.string.thread)) { onPage(MenuPage.Main) }
            if (onSettings != null) Item(stringResource(R.string.thread_settings_ellipsis), Icons.Outlined.Settings, onClick = then(onSettings))
            val busy = thread.isWorking || workspace.forking
            if (conversation != null || !busy) {
                Item(stringResource(R.string.fork_thread), Icons.AutoMirrored.Outlined.CallSplit, enabled = !busy, onClick = then {
                    // The open thread is given without where it is in its events (Conversation.steady): the fork is of all of it.
                    workspace.fork(conversation?.thread ?: thread, made = onOpen)
                })
            }
            if (thread.mode == Host.ThreadMode.THREAD_MODE_STRUCTURED && thread.nativeSessionId.isNotEmpty() && (conversation != null || !thread.isWorking)) {
                Item(stringResource(R.string.bring_in), Icons.Outlined.History, enabled = !thread.isWorking && !watching) { change(workspace.catchUp(thread)) }
            }
            if (conversation != null && conversation.canSwitchMode(thread.provider)) {
                val can = thread.status == Host.ThreadStatus.THREAD_STATUS_IDLE && !conversation.switching && !watching
                if (thread.mode == Host.ThreadMode.THREAD_MODE_TERMINAL) {
                    Item(stringResource(R.string.back_to_chat), Icons.Outlined.Forum, enabled = can, onClick = then { conversation.setMode(Host.ThreadMode.THREAD_MODE_STRUCTURED) })
                } else {
                    // Asks first: the agent restarts in its terminal.
                    Item(stringResource(R.string.open_in_terminal), Icons.Outlined.Terminal, enabled = can, onClick = then { conversation.confirmingTerminal = true })
                }
            }
            Item(stringResource(R.string.copy), Icons.Outlined.ContentCopy, more = true) { onPage(MenuPage.Copy) }
        }
        MenuPage.Copy -> {
            Back(stringResource(R.string.copy)) { onPage(MenuPage.Thread) }
            Item(stringResource(R.string.thread_id), null, onClick = then { copy(thread.id) })
            Item(stringResource(R.string.folder_path), null, onClick = then { copy(thread.cwd) })
            if (thread.nativeSessionId.isNotEmpty()) Item(stringResource(R.string.session_id), null, onClick = then { copy(thread.nativeSessionId) })
        }
        MenuPage.Terminal -> {
            Back(stringResource(R.string.terminal)) { onPage(MenuPage.Main) }
            conversation?.shellIds?.forEachIndexed { i, id ->
                Item(stringResource(R.string.terminal_n, i + 1), null, supporting = shownIn("shell", id), onClick = then { conversation.shownShell = id })
            }
            HorizontalDivider()
            Item(stringResource(R.string.new_terminal), Icons.Outlined.Add, onClick = then { conversation?.newShell() })
        }
        MenuPage.Browser -> {
            Back(stringResource(R.string.browser)) { onPage(MenuPage.Main) }
            // Its tabs as the host tells them, those the agent opens too, as it opens them.
            conversation?.browser?.pages?.forEach { page ->
                Item(BrowserRules.title(page) ?: stringResource(R.string.untitled), Icons.Outlined.Language, supporting = shownIn("browser", page.id), onClick = then { onBrowser?.invoke(page.id) })
            }
            HorizontalDivider()
            Item(stringResource(R.string.new_browser), Icons.Outlined.Add, onClick = then { onBrowser?.invoke("new") })
        }
        MenuPage.Window -> {
            Back(stringResource(R.string.open_in_new_window)) { onPage(MenuPage.Main) }
            val window = { pane: String -> then { PaneActivity.open(context, workspace.hostId, thread.id, pane) } }
            if (onGit != null && conversation?.git?.repository == true) Item(stringResource(R.string.git), Icons.AutoMirrored.Outlined.CallSplit, onClick = window("changes"))
            if (onFiles != null) Item(stringResource(R.string.files), Icons.Outlined.Folder, onClick = window("files"))
            if (onBrowser != null) Item(stringResource(R.string.browser), Icons.Outlined.Language, onClick = window("browser"))
        }
        MenuPage.Give -> {
            Back(stringResource(R.string.give_control_to)) { onPage(MenuPage.Main) }
            val driver = conversation?.seat?.driver
            // One row a person, however many tabs they have the thread in.
            for (p in conversation?.people.orEmpty().distinctBy { it.userId }) {
                Item(p.name, null, enabled = driver !in p.clientsList, onClick = then { conversation?.giveControl(p.getClients(0)) })
            }
        }
    }
}

/** One of the menu's commonest actions, in the row of icons on top: its symbol over its word. */
@Composable
internal fun Control(label: String, icon: ImageVector, enabled: Boolean = true, onClick: () -> Unit) {
    Column(
        Modifier.clip(MaterialTheme.shapes.medium).clickable(enabled = enabled, role = Role.Button, onClick = onClick).padding(horizontal = 8.dp, vertical = 10.dp).alpha(if (enabled) 1f else 0.38f),
        verticalArrangement = Arrangement.spacedBy(4.dp), horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Icon(icon, null)
        Text(label, style = MaterialTheme.typography.labelSmall, maxLines = 1)
    }
}

@Composable
internal fun Item(label: String, icon: ImageVector?, enabled: Boolean = true, danger: Boolean = false, more: Boolean = false, supporting: String? = null, onClick: () -> Unit) {
    val red = danger && enabled
    DropdownMenuItem(
        text = {
            Column {
                Text(label, color = if (red) MaterialTheme.colorScheme.error else Color.Unspecified)
                if (supporting != null) Text(supporting, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        onClick = onClick,
        enabled = enabled,
        leadingIcon = icon?.let { { if (red) Icon(it, null, tint = MaterialTheme.colorScheme.error) else Icon(it, null) } },
        trailingIcon = if (more) { { Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null) } } else null,
    )
}

/** A submenu's first row: what it is, and the way back to the menu. */
@Composable
internal fun Back(label: String, onBack: () -> Unit) {
    DropdownMenuItem(
        text = { Text(label, style = MaterialTheme.typography.titleSmall) },
        onClick = onBack,
        leadingIcon = { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) },
    )
    HorizontalDivider()
}

/** The Mute submenu: how long to stay quiet, for a thread or a project (SnoozeMenu). */
@Composable
private fun MutePage(onBack: () -> Unit, onPick: (SnoozePreset) -> Unit) {
    Back(stringResource(R.string.mute), onBack)
    for ((preset, label) in listOf(
        SnoozePreset.HOUR to R.string.mute_hour, SnoozePreset.TOMORROW to R.string.mute_tomorrow,
        SnoozePreset.WEEK to R.string.mute_week, SnoozePreset.FOREVER to R.string.mute_forever,
    )) {
        Item(stringResource(label), null) { onPick(preset) }
    }
}

/**
 * A project's menu, the same on its heading, in the list of all projects and over its own threads: starting a thread,
 * its threads, muting it, and for those who may manage projects its settings, pinning, archiving and removing it,
 * which asks first (ProjectMenu).
 */
@Composable
internal fun ProjectMenu(
    workspace: HostWorkspace,
    project: Host.Project,
    expanded: Boolean,
    onDismiss: () -> Unit,
    onNewThread: () -> Unit,
    /** Lists all its threads; absent on that list. */
    onThreads: (() -> Unit)? = null,
    onSettings: (() -> Unit)? = null,
) {
    // Opens at its first page each time.
    var muting by remember(expanded) { mutableStateOf(false) }
    val then = { action: () -> Unit -> { onDismiss(); action() } }
    DropdownMenu(expanded, onDismiss) {
        if (muting) {
            MutePage({ muting = false }) { then { workspace.snooze(Server.SnoozeKind.SNOOZE_KIND_PROJECT, project.id, it) }() }
            return@DropdownMenu
        }
        Item(stringResource(R.string.new_thread), Icons.Outlined.AddComment, onClick = then(onNewThread))
        if (onThreads != null) Item(stringResource(R.string.all_threads), Icons.AutoMirrored.Outlined.List, onClick = then(onThreads))
        val own = workspace.snoozes.project(project.id)
        if (own != null) {
            Item(
                own.until?.let { stringResource(R.string.unmute_until, wakeTime(it)) } ?: stringResource(R.string.unmute), Icons.Outlined.Notifications,
                onClick = then { workspace.unsnooze(Server.SnoozeKind.SNOOZE_KIND_PROJECT, project.id) },
            )
        } else {
            Item(stringResource(R.string.mute), Icons.Outlined.NotificationsOff, more = true) { muting = true }
        }
        if (!workspace.may(Server.Permission.PERMISSION_MANAGE_PROJECTS)) return@DropdownMenu
        if (onSettings != null) Item(stringResource(R.string.project_settings_ellipsis), Icons.Outlined.Settings, onClick = then(onSettings))
        Item(stringResource(if (project.pinned) R.string.unpin else R.string.pin_to_top), Icons.Outlined.PushPin, onClick = then { workspace.setPinned(project, !project.pinned) })
        Item(
            stringResource(if (project.archived) R.string.unarchive_project else R.string.archive_project), if (project.archived) Icons.Outlined.Unarchive else Icons.Outlined.Archive,
            onClick = then { workspace.setArchived(project, !project.archived) },
        )
        HorizontalDivider()
        Item(stringResource(R.string.remove_project_ellipsis), Icons.Outlined.Delete, danger = true, onClick = then { workspace.removing = project })
    }
}

/** A struck bell after a muted name, saying until when to the screen reader (MutedMark). */
@Composable
internal fun MutedMark(muted: Muted) {
    val label = muted.until?.let { stringResource(R.string.muted_until, wakeTime(it)) } ?: stringResource(R.string.muted)
    Icon(Icons.Filled.NotificationsOff, label, Modifier.size(14.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
}

/** When a snooze wakes: a weekday and time, and the date once it is more than a day away (wakeTime in ThreadsList.swift). */
@Composable
internal fun wakeTime(at: Long): String {
    val far = at - System.currentTimeMillis() > DateUtils.DAY_IN_MILLIS
    return DateUtils.formatDateTime(
        LocalContext.current, at,
        DateUtils.FORMAT_SHOW_WEEKDAY or DateUtils.FORMAT_ABBREV_ALL or DateUtils.FORMAT_SHOW_TIME or if (far) DateUtils.FORMAT_SHOW_DATE else 0,
    )
}

/** Asks for a thread's new title: the same over the lists and the open thread (ThreadDialogs). */
@Composable
internal fun RenameThreadDialog(thread: Host.Thread, onDismiss: () -> Unit, onRename: (String) -> Unit) {
    var title by rememberSaveable(thread.id) { mutableStateOf(thread.title) }
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.rename_thread)) },
        text = { OutlinedTextField(title, { title = it }, label = { Text(stringResource(R.string.title)) }, singleLine = true, modifier = Modifier.fillMaxWidth()) },
        confirmButton = {
            TextButton(onClick = {
                onDismiss()
                onRename(title.trim())
            }) { Text(stringResource(R.string.rename)) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.cancel)) } },
    )
}

/** Asks whether to end a thread, saying what ending does: the same over the lists and the open thread (ThreadDialogs). */
@Composable
internal fun EndThreadDialog(thread: Host.Thread, onDismiss: () -> Unit, onEnd: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.end_title, thread.title.ifEmpty { thread.provider })) },
        text = { Text(stringResource(R.string.end_message)) },
        confirmButton = {
            TextButton(onClick = {
                onDismiss()
                onEnd()
            }) { Text(stringResource(R.string.end_thread), color = MaterialTheme.colorScheme.error) }
        },
        dismissButton = { TextButton(onClick = onDismiss) { Text(stringResource(R.string.keep_it)) } },
    )
}

/** Renaming and ending threads, removing projects, and what went wrong, asked over a host's lists (WorkspaceDialogs). */
@Composable
internal fun WorkspaceDialogs(workspace: HostWorkspace) {
    workspace.renaming?.let { t -> RenameThreadDialog(t, { workspace.renaming = null }) { workspace.rename(t, it) } }
    workspace.ending?.let { t -> EndThreadDialog(t, { workspace.ending = null }) { workspace.end(t) } }
    workspace.removing?.let { p ->
        AlertDialog(
            onDismissRequest = { workspace.removing = null },
            title = { Text(stringResource(R.string.remove_title, p.name)) },
            text = { Text(stringResource(R.string.remove_message)) },
            confirmButton = {
                TextButton(onClick = {
                    workspace.removing = null
                    workspace.remove(p)
                }) { Text(stringResource(R.string.remove_project), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { workspace.removing = null }) { Text(stringResource(R.string.keep_it)) } },
        )
    }
    workspace.problem?.let {
        AlertDialog(
            onDismissRequest = { workspace.problem = null },
            title = { Text(stringResource(R.string.something_went_wrong)) },
            text = { Text(it) },
            confirmButton = { TextButton(onClick = { workspace.problem = null }) { Text(stringResource(R.string.ok)) } },
        )
    }
}
