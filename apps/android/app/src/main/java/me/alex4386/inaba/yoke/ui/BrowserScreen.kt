package me.alex4386.inaba.yoke.ui

import android.content.ClipboardManager
import android.content.Context
import android.content.res.Configuration
import android.graphics.Color as AndroidColor
import android.graphics.Rect as AndroidRect
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.view.KeyEvent
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputConnectionWrapper
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.animateOffsetAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.ArrowForward
import androidx.compose.material.icons.automirrored.outlined.HelpOutline
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Add
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.Autorenew
import androidx.compose.material.icons.outlined.BackHand
import androidx.compose.material.icons.outlined.Block
import androidx.compose.material.icons.outlined.Build
import androidx.compose.material.icons.outlined.Cancel
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.FilterNone
import androidx.compose.material.icons.outlined.GpsFixed
import androidx.compose.material.icons.outlined.HourglassEmpty
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Link
import androidx.compose.material.icons.outlined.Menu
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.OpenInFull
import androidx.compose.material.icons.outlined.OpenWith
import androidx.compose.material.icons.outlined.PanTool
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.SwapVert
import androidx.compose.material.icons.outlined.TextFields
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material.icons.outlined.ZoomIn
import androidx.compose.material.icons.outlined.ZoomOut
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.rememberVectorPainter
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerIcon
import androidx.compose.ui.input.pointer.pointerHoverIcon
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.view.ViewCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import inaba.v1.Browser
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlinx.coroutines.delay
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.BrowserRules
import me.alex4386.inaba.yoke.thread.BrowserSession
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.DesktopRules

/**
 * The thread's browser on the host, over the conversation: its pages as tabs, the page shown live, and touches, keys
 * and text sent to it. BrowserPane.swift, laid out as Chrome on a phone is: the address on top, between the way out
 * and the tabs and the page's menu, which has back and forward. The browser runs on the host, so an address on
 * localhost is the host's own.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class, ExperimentalLayoutApi::class)
@Composable
internal fun BrowserScreen(app: YokeApp, vm: Conversation, onClose: () -> Unit) {
    val session = vm.browser
    // Until presence says who drives, it watches, as the terminal does.
    val driving = vm.seat?.mine == true
    // The window of a desktop, for pages that will not fit the phone, as the web's View as Desktop.
    var desktop by remember { mutableStateOf(app.store.browserDesktop) }
    // The room the picture has, in pixels.
    var area by remember { mutableStateOf(IntSize.Zero) }
    // An address is being typed, in the top bar.
    var typing by remember { mutableStateOf(false) }
    val context = LocalContext.current
    val catcher = remember { KeyCatcher(context, R.string.typing_into_page).apply { sink = PageTyping(session) { follow(it, null) } } }
    // The composer under this screen lets go of the keyboard.
    val focus = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) {
        focus.clearFocus()
        keyboard?.hide()
    }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val density = LocalDensity.current.density
    LaunchedEffect(driving) { session.driving = driving }
    // Neither the look at its pages nor the picture goes on in the background.
    LaunchedEffect(session) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { session.follow() } }
    // What the picture is asked for with: a new one of these starts the stream again. Settled first: a resize
    // mid-rotation would restart the picture each step.
    LaunchedEffect(session.pageId, area, desktop, session.acts, session.sound) {
        delay(300)
        lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { session.watch(area.width, area.height, density, desktop) }
    }
    LaunchedEffect(session.acts) { if (!session.acts) catcher.lower() }
    LaunchedEffect(typing) {
        session.editing = typing
        if (!typing) session.address = session.page?.url ?: session.address
    }
    DisposableEffect(Unit) {
        onDispose {
            catcher.lower()
            session.editing = false
            // The page is not heard once its picture is gone.
            session.sound(false)
        }
    }
    BackHandler { if (typing) typing = false else onClose() }
    Scaffold(
        topBar = {
            if (typing) {
                AddressBar(session) { typing = false }
            } else {
                TopAppBar(
                    title = { AddressPill(session) { typing = true } },
                    navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                    actions = {
                        TabsMenu(session)
                        PageMenu(session, catcher, driving, desktop) {
                            desktop = it
                            app.store.browserDesktop = it
                        }
                    },
                )
            }
        },
    ) { padding ->
        Column(Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize()) {
            // Whose the thread is, over the page as over the conversation: without it nothing said why taps did nothing.
            vm.seat?.takeIf { !it.mine }?.let { WatchingBanner(vm, it) }
            // The agent has the browser: said over the page, as the thread's own seat is, with the way to take it back.
            if (driving && session.agentHas) {
                Banner(Icons.Outlined.AutoAwesome, stringResource(R.string.agent_uses_browser)) {
                    TextButton(enabled = !session.handing, onClick = { session.hand(Browser.BrowserControl.BROWSER_CONTROL_USER) }) {
                        if (session.handing) {
                            CircularProgressIndicator(Modifier.size(16.dp), strokeWidth = 2.dp)
                            Spacer(Modifier.size(8.dp))
                        }
                        Text(stringResource(R.string.take_control))
                    }
                }
            }
            // Under the keyboard rather than shrunk above it: a smaller picture would ask the page for a smaller window.
            // The page is lifted instead, so the field tapped shows over the keyboard. The keyboard's inset is the
            // window's; this room ends over the navigation bar.
            val px = LocalDensity.current
            val over = WindowInsets.ime.getBottom(px) - WindowInsets.navigationBars.getBottom(px)
            val lift by animateFloatAsState(
                if (catcher.focused) BrowserRules.lift(catcher.tappedY, if (over > 0) area.height - over.toFloat() else null, 24 * density) else 0f,
                label = "lift",
            )
            Box(Modifier.weight(1f).fillMaxWidth().onSizeChanged { area = it }) {
                Page(session, catcher, lift)
                AndroidView({ catcher }, Modifier.size(1.dp))
                val error = session.error
                if (error != null) {
                    Text(error, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center, modifier = Modifier.align(Alignment.Center).padding(40.dp))
                } else if (session.image == null || session.dropped) {
                    LoadingIndicator(Modifier.align(Alignment.Center))
                }
                if (catcher.focused && WindowInsets.isImeVisible) TypingBar(catcher, Modifier.align(Alignment.BottomCenter).imePadding())
            }
        }
    }
    // The page's own dialog, which a headless browser cannot show, with the buttons the browser would give it.
    session.dialog?.takeIf { session.acts }?.let { dialog ->
        var prompt by remember(dialog) { mutableStateOf(dialog.defaultPrompt) }
        val button = @Composable { label: Int, accept: Boolean, text: String -> TextButton(onClick = { session.answer(accept, text) }) { Text(stringResource(label)) } }
        AlertDialog(
            // Answered, not put away: the page waits on it.
            onDismissRequest = {},
            title = { Text(stringResource(R.string.page_asks)) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(if (dialog.type == "passkey") stringResource(R.string.page_asks_passkey) else dialog.message)
                    if (dialog.type == "prompt") OutlinedTextField(prompt, { prompt = it }, singleLine = true, modifier = Modifier.fillMaxWidth())
                }
            },
            confirmButton = {
                when (dialog.type) {
                    "alert" -> button(R.string.ok, true, "")
                    // The one way out of a passkey request nothing can show headless is to cancel it.
                    "passkey" -> button(R.string.cancel, false, "")
                    "beforeunload" -> button(R.string.leave_page, true, "")
                    else -> button(R.string.ok, true, prompt)
                }
            },
            dismissButton = {
                when (dialog.type) {
                    "alert", "passkey" -> {}
                    "beforeunload" -> button(R.string.stay_on_page, false, "")
                    else -> button(R.string.cancel, false, "")
                }
            },
        )
    }
}

/** Where the picture is drawn in its room: fitted, and at the top, as the web's. */
internal fun fitted(image: android.graphics.Bitmap?, room: IntSize): Rect? {
    if (image == null || image.width < 1 || image.height < 1 || room.width < 1 || room.height < 1) return null
    val s = minOf(room.width.toFloat() / image.width, room.height.toFloat() / image.height)
    return Rect(Offset((room.width - image.width * s) / 2, 0f), androidx.compose.ui.geometry.Size(image.width * s, image.height * s))
}

/** The page's picture, where touches click, drag and scroll, with the agent's mouse over it. PageScreenView in BrowserPane.swift. */
@Composable
private fun Page(session: BrowserSession, catcher: KeyCatcher, lift: Float) {
    val picture = session.image
    val image = remember(picture) { picture?.asImageBitmap() }
    val haptic = LocalHapticFeedback.current
    val label = stringResource(R.string.page_picture)
    val tint = MaterialTheme.colorScheme.primary
    // The agent's mouse, where it last put it on the page, for the watcher to see it act.
    val cursor = session.agentCursor.takeIf { session.agentHas && session.viewportWidth > 0 }
    val at by animateOffsetAsState(cursor?.let { Offset(it.x.toFloat(), it.y.toFloat()) } ?: Offset.Zero, tween(150), label = "cursor")
    // The agent's mouse in the shape the page gives the pointer there, and a mouse's pointer given it while the person drives.
    val shape = agentShape(session.shape)?.let { rememberVectorPainter(it) }
    val hoverType = DesktopRules.pointerType(session.shape)?.takeIf { session.acts }
    Canvas(
        // Lifted before the pointer's handlers, which then read touches where the page is drawn, unlifted.
        Modifier.fillMaxSize().clipToBounds().graphicsLayer { translationY = -lift }.semantics { contentDescription = label }
            .then(hoverType?.let { Modifier.pointerHoverIcon(PointerIcon(it)) } ?: Modifier)
            .pointerInput(session) {
                awaitEachGesture {
                    val down = awaitFirstDown()
                    if (!session.acts) {
                        // Felt, with the banner over the page saying who has it: the tap went nowhere.
                        if (waitForUpOrCancellation() != null) haptic.performHapticFeedback(HapticFeedbackType.Reject)
                        return@awaitEachGesture
                    }
                    val f = fitted(session.image, size) ?: return@awaitEachGesture
                    // A point of the view, in the page's CSS pixels.
                    val x = { p: Offset -> (p.x - f.left) / f.width * session.viewportWidth }
                    val y = { p: Offset -> (p.y - f.top) / f.height * session.viewportHeight }
                    // What the finger means is what it does first: lifts (0), moves off (1), goes (2), or stays a moment (null).
                    val first = withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
                        var what = -1
                        while (what < 0) {
                            val c = awaitPointerEvent().changes.firstOrNull { it.id == down.id }
                            what = when {
                                c == null -> 2
                                !c.pressed -> 0
                                (c.position - down.position).getDistance() > viewConfiguration.touchSlop -> 1
                                else -> -1
                            }
                        }
                        what
                    }
                    var last = down.position
                    when (first) {
                        // The keyboard comes up only for a tap that leaves a text field focused, as the host says after the release.
                        0 -> {
                            val at = last.y
                            session.mouse("pressed", x(last), y(last), buttons = 1)
                            session.mouse("released", x(last), y(last)) { catcher.follow(it, at) }
                        }
                        // A finger that moves scrolls the page, which moves with it, in the page's own pixels.
                        1 -> {
                            val scale = session.viewportWidth / f.width
                            drag(down.id) { c ->
                                val moved = c.position - last
                                last = c.position
                                session.mouse("wheel", x(last), y(last), deltaX = -moved.x * scale, deltaY = -moved.y * scale)
                                c.consume()
                            }
                        }
                        // A finger held still a moment drags, as a held mouse button does: to select text, or move what a page lets move.
                        // shortcut: a mouse's click-and-drag scrolls, as a finger does, rather than selecting; hold to select.
                        null -> {
                            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                            session.mouse("pressed", x(last), y(last), buttons = 1)
                            drag(down.id) { c ->
                                last = c.position
                                session.mouse("moved", x(last), y(last), buttons = 1)
                                c.consume()
                            }
                            session.mouse("released", x(last), y(last))
                        }
                    }
                }
            }
            // A mouse's wheel scrolls as a finger does, and a pointer over the page hovers, a few times a second, which
            // is enough for menus that open on hover.
            .pointerInput(session) {
                var hovered = 0L
                awaitPointerEventScope {
                    while (true) {
                        val event = awaitPointerEvent()
                        val c = event.changes.firstOrNull() ?: continue
                        val f = fitted(session.image, size) ?: continue
                        val x = (c.position.x - f.left) / f.width * session.viewportWidth
                        val y = (c.position.y - f.top) / f.height * session.viewportHeight
                        if (event.type == PointerEventType.Scroll) {
                            // A notch of the wheel is 64 pixels of the page, about what a desktop browser gives it.
                            session.mouse("wheel", x, y, deltaX = c.scrollDelta.x * 64.0, deltaY = c.scrollDelta.y * 64.0)
                        } else if (event.type == PointerEventType.Move && !c.pressed && c.uptimeMillis - hovered > 100) {
                            hovered = c.uptimeMillis
                            session.mouse("moved", x, y)
                        }
                    }
                }
            },
    ) {
        val f = fitted(picture, IntSize(size.width.toInt(), size.height.toInt()))
        if (image == null || f == null) return@Canvas
        drawImage(image, dstOffset = IntOffset(f.left.roundToInt(), 0), dstSize = IntSize(f.width.roundToInt(), f.height.roundToInt()))
        if (cursor != null && session.shape != "none") {
            val tip = Offset(f.left + at.x / session.viewportWidth.toFloat() * f.width, at.y / session.viewportHeight.toFloat() * f.height)
            if (shape == null) {
                agentArrow(tip, tint)
            } else {
                // The hand points with its finger; the rest with their middle.
                val s = 22.dp.toPx()
                val (ax, ay) = if (session.shape == "pointer") 0.45f to 0.1f else 0.5f to 0.5f
                translate(tip.x - s * ax, tip.y - s * ay) { with(shape) { draw(Size(s, s), colorFilter = ColorFilter.tint(tint)) } }
            }
        }
    }
}

/** The icon the agent's mouse is drawn as for a page's pointer of a CSS keyword: BrowserPanel.tsx's SHAPES. Null for the arrow. */
private fun agentShape(css: String): ImageVector? = when (css) {
    "pointer" -> Icons.Outlined.TouchApp
    "help" -> Icons.AutoMirrored.Outlined.HelpOutline
    "progress" -> Icons.Outlined.Autorenew
    "wait" -> Icons.Outlined.HourglassEmpty
    "text", "vertical-text" -> Icons.Outlined.TextFields
    "crosshair" -> Icons.Outlined.GpsFixed
    "cell" -> Icons.Outlined.Add
    "move", "all-scroll" -> Icons.Outlined.OpenWith
    "grab" -> Icons.Outlined.BackHand
    "grabbing" -> Icons.Outlined.PanTool
    "not-allowed", "no-drop" -> Icons.Outlined.Block
    "copy" -> Icons.Outlined.ContentCopy
    "alias" -> Icons.Outlined.Link
    "context-menu" -> Icons.Outlined.Menu
    "zoom-in" -> Icons.Outlined.ZoomIn
    "zoom-out" -> Icons.Outlined.ZoomOut
    "ew-resize", "e-resize", "w-resize", "col-resize" -> Icons.Outlined.SwapHoriz
    "ns-resize", "n-resize", "s-resize", "row-resize" -> Icons.Outlined.SwapVert
    "nwse-resize", "nw-resize", "se-resize", "nesw-resize", "ne-resize", "sw-resize" -> Icons.Outlined.OpenInFull
    else -> null
}

/** The agent's mouse: an arrow with its tip at a point, the browser's and the desktop's. */
internal fun DrawScope.agentArrow(tip: Offset, tint: Color) {
    val u = 1.dp.toPx()
    val arrow = Path().apply {
        moveTo(0f, 0f)
        lineTo(0f, 17 * u)
        lineTo(4.5f * u, 13 * u)
        lineTo(7.5f * u, 20 * u)
        lineTo(10.5f * u, 18.7f * u)
        lineTo(7.6f * u, 12 * u)
        lineTo(13 * u, 12 * u)
        close()
    }
    translate(tip.x, tip.y) {
        drawPath(arrow, tint)
        drawPath(arrow, Color.White, style = Stroke(u))
    }
}

/** The address: the page's, with reload in it; tapped, it is typed in the bar's place; slid sideways, as Chrome's, it goes to the next tab or the one before. */
@Composable
private fun AddressPill(session: BrowserSession, onType: () -> Unit) {
    val far = with(LocalDensity.current) { 60.dp.toPx() }
    // How far a finger has slid the address toward the next tab or the one before.
    var slide by remember { mutableFloatStateOf(0f) }
    val shown by animateFloatAsState(slide, label = "slide")
    Surface(
        shape = CircleShape, color = MaterialTheme.colorScheme.surfaceContainerHigh,
        modifier = Modifier.fillMaxWidth().padding(end = 4.dp).offset { IntOffset(shown.roundToInt(), 0) }.pointerInput(session) {
            detectHorizontalDragGestures(
                onDragEnd = {
                    val i = session.pages.indexOfFirst { it.id == session.pageId }
                    if (abs(slide) > far && i >= 0) session.pages.getOrNull(i + if (slide < 0) 1 else -1)?.let { session.select(it.id) }
                    slide = 0f
                },
                onDragCancel = { slide = 0f },
            ) { _, by -> if (session.pages.size > 1) slide += by }
        },
    ) {
        Row(Modifier.clickable(enabled = session.acts, onClick = onType).padding(start = 16.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(
                session.address.ifEmpty { stringResource(R.string.address) }, maxLines = 1, overflow = TextOverflow.Ellipsis,
                style = MaterialTheme.typography.bodyLarge, color = if (session.address.isEmpty()) MaterialTheme.colorScheme.onSurfaceVariant else Color.Unspecified,
                modifier = Modifier.weight(1f),
            )
            if (session.navigating) {
                Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) }
            } else {
                // A watcher hears the page too.
                IconButton(onClick = { session.sound(!session.sound) }) {
                    if (session.sound) Icon(Icons.AutoMirrored.Outlined.VolumeUp, stringResource(R.string.browser_mute)) else Icon(Icons.AutoMirrored.Outlined.VolumeOff, stringResource(R.string.browser_unmute))
                }
                IconButton(enabled = session.acts, onClick = { session.go(action = "reload") }) { Icon(Icons.Outlined.Refresh, stringResource(R.string.reload)) }
            }
        }
    }
}

/** Typing an address: the field in the top bar's place, all of it selected to type over, and a button that puts the page's back. */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
private fun AddressBar(session: BrowserSession, onDone: () -> Unit) {
    var field by remember { mutableStateOf(TextFieldValue(session.address, TextRange(0, session.address.length))) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { focus.requestFocus() }
    // The keyboard put away ends the typing, as Chrome's.
    val up = WindowInsets.isImeVisible
    var wasUp by remember { mutableStateOf(false) }
    LaunchedEffect(up) { if (up) wasUp = true else if (wasUp) onDone() }
    val set = { value: TextFieldValue ->
        field = value
        session.address = value.text
    }
    TopAppBar(
        title = {
            TextField(
                value = field, onValueChange = set, singleLine = true,
                placeholder = { Text(stringResource(R.string.address), maxLines = 1) },
                textStyle = MaterialTheme.typography.bodyLarge,
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.None, autoCorrectEnabled = false, keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                keyboardActions = KeyboardActions(onGo = {
                    session.submit()
                    onDone()
                }),
                colors = TextFieldDefaults.colors(
                    focusedContainerColor = Color.Transparent, unfocusedContainerColor = Color.Transparent,
                    focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
                ),
                modifier = Modifier.fillMaxWidth().focusRequester(focus),
            )
        },
        navigationIcon = { IconButton(onClick = onDone) { Icon(Icons.Outlined.Close, stringResource(R.string.cancel)) } },
        actions = {
            if (field.text.isNotEmpty()) IconButton(onClick = { set(TextFieldValue("")) }) { Icon(Icons.Outlined.Cancel, stringResource(R.string.clear)) }
        },
    )
}

/** The browser's pages, those the agent opened too: picked, opened and closed. */
@Composable
private fun TabsMenu(session: BrowserSession) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.FilterNone, stringResource(R.string.tabs)) }
        DropdownMenu(open, { open = false }) {
            session.pages.forEach { page ->
                val shown = page.id == session.pageId
                DropdownMenuItem(
                    text = { Text(BrowserRules.title(page) ?: stringResource(R.string.untitled), maxLines = 1, overflow = TextOverflow.Ellipsis) },
                    onClick = {
                        open = false
                        session.select(page.id)
                    },
                    leadingIcon = { if (shown) Icon(Icons.Outlined.Check, null) else Spacer(Modifier.size(24.dp)) },
                    modifier = Modifier.semantics { selected = shown },
                )
            }
            HorizontalDivider()
            Item(stringResource(R.string.new_tab), Icons.Outlined.Add, enabled = session.acts) {
                open = false
                session.go(url = "about:blank", newPage = true)
            }
            Item(stringResource(R.string.close_tab), Icons.Outlined.Close, enabled = session.pageId.isNotEmpty() && session.acts, danger = true) {
                open = false
                session.go(action = "close")
            }
        }
    }
}

/** What is done to the page: back and forward, its desktop view, the keyboard, its developer tools, and who has it. */
@Composable
private fun PageMenu(session: BrowserSession, catcher: KeyCatcher, driving: Boolean, desktop: Boolean, onDesktop: (Boolean) -> Unit) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.page_menu)) }
        DropdownMenu(open, { open = false }) {
            // A row of icons over the rest, as Chrome's menu has its forward.
            Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp), horizontalArrangement = Arrangement.SpaceEvenly) {
                Control(stringResource(R.string.back), Icons.AutoMirrored.Outlined.ArrowBack, enabled = session.acts && session.canGoBack != false) {
                    open = false
                    session.go(action = "back")
                }
                // Once there is somewhere to go forward to; always, from a host that does not say.
                if (session.canGoForward != false) {
                    Control(stringResource(R.string.forward), Icons.AutoMirrored.Outlined.ArrowForward, enabled = session.acts) {
                        open = false
                        session.go(action = "forward")
                    }
                }
            }
            HorizontalDivider()
            DropdownMenuItem(
                text = { Text(stringResource(R.string.view_as_desktop)) },
                onClick = {
                    open = false
                    onDesktop(!desktop)
                },
                leadingIcon = { Icon(Icons.Outlined.DesktopWindows, null) },
                trailingIcon = { Checkbox(desktop, null) },
            )
            // For typing into a field the page focused by itself, or after the keyboard was put away. Raised by hand, it
            // stays up until put away: a tap outside a field does not take it down.
            Item(stringResource(R.string.show_keyboard), Icons.Outlined.Keyboard, enabled = session.acts) {
                open = false
                catcher.auto = false
                catcher.tappedY = null
                // Once the menu's window is gone, or the keyboard has no window to come up for.
                catcher.postDelayed({ catcher.raise() }, 200)
            }
            // Chrome's own, for the page shown, in a tab of their own: opened while the agent has the browser too.
            Item(stringResource(R.string.open_developer_tools), Icons.Outlined.Build, enabled = driving && session.pageId.isNotEmpty()) {
                open = false
                session.go(action = "devtools")
            }
            if (driving) {
                val agent = session.agentHas
                Item(stringResource(if (agent) R.string.take_control else R.string.give_control_back), if (agent) Icons.Outlined.BackHand else Icons.Outlined.AutoAwesome, enabled = !session.handing) {
                    open = false
                    session.hand(if (agent) Browser.BrowserControl.BROWSER_CONTROL_USER else Browser.BrowserControl.BROWSER_CONTROL_UNSPECIFIED)
                }
            }
        }
    }
}

/** Over the keyboard while it types into the page: this device's clipboard, as the typing field shows no menu for it, and the keyboard put away. */
@Composable
internal fun TypingBar(catcher: KeyCatcher, modifier: Modifier) {
    Surface(color = MaterialTheme.colorScheme.surfaceContainer, modifier = modifier.fillMaxWidth()) {
        Row(horizontalArrangement = Arrangement.End) {
            IconButton(onClick = catcher::paste) { Icon(Icons.Outlined.ContentPaste, stringResource(R.string.paste)) }
            IconButton(onClick = catcher::lower) { Icon(Icons.Outlined.KeyboardHide, stringResource(R.string.hide_keyboard)) }
        }
    }
}

/** Where a KeyCatcher's typing goes: the browser's page, the desktop, or a device. */
internal interface Typing {
    fun text(text: String)

    /** What an input method is composing, for a place that shows it; "" ends it. */
    fun composition(text: String) {}
    fun backspace()
    fun enter()

    /** A keyboard's key that acts rather than types, pressed or let go: whether it was taken. */
    fun key(keyCode: Int, event: KeyEvent, down: Boolean): Boolean = false
}

/** Typing into the page: text, the composition it shows, and keys as CDP takes them. */
private class PageTyping(private val session: BrowserSession, private val keyUp: (Boolean?) -> Unit) : Typing {
    /** Keys sent down, so a key's release goes only where its press did. */
    private val held = HashSet<String>()

    override fun text(text: String) = session.text(text)
    override fun composition(text: String) = session.send(Browser.BrowserInputRequest.newBuilder().setComposition(text).build())
    override fun backspace() = BrowserRules.stroke("Backspace", 8).forEach(session::send)
    // Enter sending a form leaves no field focused, and the keyboard goes.
    override fun enter() = BrowserRules.stroke("Enter", 13, "\r").forEach { session.send(it, if (it.key.type == "up") keyUp else null) }
    override fun key(keyCode: Int, event: KeyEvent, down: Boolean): Boolean {
        val key = BrowserRules.pageKey(keyCode, event.isAltPressed, event.isCtrlPressed, event.isMetaPressed, event.isShiftPressed, down) ?: return false
        if (down) held += key.code else if (!held.remove(key.code)) return false
        session.send(Browser.BrowserInputRequest.newBuilder().setKey(key).build(), keyUp.takeIf { !down })
        return true
    }
}

/**
 * Where the keyboard types, as KeyCatcher in BrowserPane.swift and the web's catcher (web/src/modules/browser/ime.ts):
 * typing reaches the page as text, not keys, so an input method composes here, on this device, and the page shows the
 * composition and takes the result. What the field holds is compared with what the page was given, so a keyboard that
 * edits what it typed (a correction, or a word taken back into composition) reaches the page as Backspaces and the
 * new text. A view, as Compose's text fields do not say what is being composed.
 */
internal class KeyCatcher(context: Context, description: Int) : EditText(context) {
    var sink: Typing = object : Typing {
        override fun text(text: String) {}
        override fun backspace() {}
        override fun enter() {}
    }

    /** It has the keyboard. */
    var focused by mutableStateOf(false)
        private set

    /** It came up by itself, for a text field tapped, so it goes down by itself once focus leaves one; raised from the page's menu, it stays. */
    var auto = false

    /** Where the page was last tapped, in the page view's pixels, for the page to be lifted that far over the keyboard. */
    var tappedY by mutableStateOf<Float?>(null)

    /**
     * After a tap (at, in the page view's pixels) or a key's release (null), the keyboard follows whether the host says a
     * text field on the page has focus (BrowserRules.keyboard).
     */
    fun follow(editing: Boolean?, at: Float?) {
        val hardware = resources.configuration.hardKeyboardHidden == Configuration.HARDKEYBOARDHIDDEN_NO
        when (BrowserRules.keyboard(editing, auto && focused, tap = at != null, hardware)) {
            BrowserRules.Keyboard.RAISE -> {
                // Back puts the keyboard away but leaves this focused: it is down then, and comes up now by itself.
                val shown = ViewCompat.getRootWindowInsets(this)?.isVisible(WindowInsetsCompat.Type.ime()) == true
                if (!focused || !shown) auto = editing != null
                tappedY = at
                raise()
            }
            BrowserRules.Keyboard.LOWER -> {
                auto = false
                lower()
            }
            BrowserRules.Keyboard.KEEP -> {}
        }
    }

    /** The text the page was given from the field, and the composition it shows. */
    private var given = ""
    private var composing = ""

    /** The field is being emptied, which is not typing. */
    private var quiet = false
    private val keyboard = context.getSystemService(InputMethodManager::class.java)

    init {
        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
        imeOptions = EditorInfo.IME_ACTION_GO or EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_FULLSCREEN
        background = null
        setTextColor(AndroidColor.TRANSPARENT)
        highlightColor = AndroidColor.TRANSPARENT
        isCursorVisible = false
        isLongClickable = false
        setPadding(0, 0, 0, 0)
        contentDescription = context.getString(description)
        addTextChangedListener(object : TextWatcher {
            override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
            override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {}
            override fun afterTextChanged(s: Editable?) = changed()
        })
        // Enter is the one acting key that also types, which is what submits a form. The field starts over after it.
        setOnEditorActionListener { _, _, event ->
            if (event == null || event.action == KeyEvent.ACTION_DOWN) {
                sink.enter()
                empty()
            }
            true
        }
    }

    /**
     * Brings up the keyboard for the page. A new focus on the page, maybe another field: what this one was composing
     * ends, and the field starts over, so text typed for one never carries into the next.
     */
    fun raise() {
        if (composing.isNotEmpty()) sink.composition("")
        empty()
        requestFocus()
        keyboard.showSoftInput(this, 0)
    }

    fun lower() {
        keyboard.hideSoftInputFromWindow(windowToken, 0)
        clearFocus()
    }

    /** This device's clipboard, as text, as the web's paste. */
    fun paste() {
        val text = context.getSystemService(ClipboardManager::class.java).primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(context)?.toString()
        if (!text.isNullOrEmpty()) sink.text(text)
    }

    private fun empty() {
        quiet = true
        text.clear()
        quiet = false
        given = ""
        composing = ""
        // The keyboard forgets what it was composing too.
        keyboard.restartInput(this)
    }

    private fun backspace() = sink.backspace()

    private fun changed() {
        if (quiet) return
        val all = text.toString()
        val (a, b) = BaseInputConnection.getComposingSpanStart(text) to BaseInputConnection.getComposingSpanEnd(text)
        val (start, end) = minOf(a, b) to maxOf(a, b)
        val marked = if (start >= 0 && end > start) all.substring(start, end) else ""
        val committed = if (marked.isEmpty()) all else all.removeRange(start, end)
        val (removed, added) = BrowserRules.typed(given, committed)
        if (removed > 0) {
            if (composing.isNotEmpty()) {
                sink.composition("")
                composing = ""
            }
            repeat(removed) { backspace() }
        }
        // Text also ends the composition the page shows.
        if (added.isNotEmpty()) {
            sink.text(added)
            composing = ""
        }
        if (marked != composing) {
            sink.composition(marked)
            composing = marked
        }
        given = committed
    }

    override fun onCreateInputConnection(outAttrs: EditorInfo): InputConnection? {
        val base = super.onCreateInputConnection(outAttrs) ?: return null
        return object : InputConnectionWrapper(base, true) {
            // With nothing left in the field, Backspace goes on to the page's own text.
            override fun deleteSurroundingText(beforeLength: Int, afterLength: Int): Boolean {
                if (text.isEmpty() && beforeLength > 0) {
                    backspace()
                    return true
                }
                return super.deleteSurroundingText(beforeLength, afterLength)
            }

            override fun deleteSurroundingTextInCodePoints(beforeLength: Int, afterLength: Int): Boolean {
                if (text.isEmpty() && beforeLength > 0) {
                    backspace()
                    return true
                }
                return super.deleteSurroundingTextInCodePoints(beforeLength, afterLength)
            }

            // What is composed changes without the text changing, which no watcher of the text hears.
            override fun finishComposingText() = super.finishComposingText().also { changed() }
            override fun setComposingRegion(start: Int, end: Int) = super.setComposingRegion(start, end).also { changed() }
            override fun endBatchEdit() = super.endBatchEdit().also { changed() }
        }
    }

    private fun composes() = BaseInputConnection.getComposingSpanStart(text) != BaseInputConnection.getComposingSpanEnd(text)

    /** A keyboard's acting keys and shortcuts are the page's rather than the field's; not while an input method composes, whose keys are its own. */
    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean {
        if (keyCode == KeyEvent.KEYCODE_DEL && text.isEmpty()) {
            backspace()
            return true
        }
        if (!composes()) {
            if (keyCode == KeyEvent.KEYCODE_V && (event.isCtrlPressed || event.isMetaPressed)) {
                paste()
                return true
            }
            if (sink.key(keyCode, event, down = true)) return true
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onKeyUp(keyCode: Int, event: KeyEvent): Boolean {
        if (sink.key(keyCode, event, down = false)) return true
        return super.onKeyUp(keyCode, event)
    }

    override fun onTextContextMenuItem(id: Int): Boolean {
        if (id == android.R.id.paste || id == android.R.id.pasteAsPlainText) {
            paste()
            return true
        }
        return super.onTextContextMenuItem(id)
    }

    override fun onFocusChanged(gainFocus: Boolean, direction: Int, previouslyFocusedRect: AndroidRect?) {
        super.onFocusChanged(gainFocus, direction, previouslyFocusedRect)
        focused = gainFocus
    }
}
