package me.alex4386.inaba.yoke.ui

import android.graphics.Bitmap
import android.view.KeyEvent
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateOffsetAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Coffee
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Monitor
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.IconToggleButton
import androidx.compose.material3.LoadingIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshots.SnapshotStateList
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.PathEffect
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerId
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.PointerIcon
import androidx.compose.ui.input.pointer.PointerType
import androidx.compose.ui.input.pointer.isSecondaryPressed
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import inaba.v1.Desktop
import kotlin.math.roundToInt
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.YokeApp
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.DesktopRules
import me.alex4386.inaba.yoke.thread.DesktopSession
import me.alex4386.inaba.yoke.thread.Trackpad

/**
 * The thread's desktop on the host, over the conversation as its browser is: the display's picture, who has it and
 * what the agent is doing, and while the person has it, taps, presses, drags, scrolls and keys sent to it. The web's
 * DesktopPanel.tsx, laid out as BrowserScreen.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class, ExperimentalLayoutApi::class)
@Composable
internal fun DesktopScreen(vm: Conversation, onClose: () -> Unit) {
    val session = vm.desktop
    // Until presence says who drives, it watches, as the browser does.
    val driving = vm.seat?.mine == true
    LaunchedEffect(driving) { session.driving = driving }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // Neither who has it nor the picture goes on in the background.
    LaunchedEffect(session) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { session.follow() } }
    val state = session.state
    val shown = session.shown
    val shownId = shown?.id
    LaunchedEffect(shownId) { if (shownId != null) lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { session.watch(shownId) } }
    // Modifiers held from the key row for the next key, as the terminal's Ctrl.
    val held = remember { mutableStateListOf<String>() }
    val context = LocalContext.current
    val catcher = remember { KeyCatcher(context, R.string.typing_into_desktop).apply { sink = DesktopTyping(session, held) } }
    // Fingers drive the desktop's pointer as on a trackpad, rather than clicking where they touch: this device's choice.
    val store = remember { (context.applicationContext as YokeApp).store }
    var trackpad by remember { mutableStateOf(store.desktopTrackpad) }
    // The composer under this screen lets go of the keyboard.
    val focus = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) {
        focus.clearFocus()
        keyboard?.hide()
    }
    LaunchedEffect(session.acts) { if (!session.acts) catcher.lower() }
    DisposableEffect(Unit) { onDispose { catcher.lower() } }
    BackHandler(onBack = onClose)
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.icon_desktop)) },
                subtitle = { shown?.let { Text("${it.name} (${it.width}×${it.height})", maxLines = 1, overflow = TextOverflow.Ellipsis) } },
                navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    if (state != null && state.displaysCount > 1) DisplayMenu(session)
                    session.settings?.let { s ->
                        IconToggleButton(s.keepAwake, { session.toggleAwake() }, enabled = driving) { Icon(Icons.Outlined.Coffee, stringResource(R.string.keep_awake)) }
                    }
                    // As on iOS and the web: only a touch screen has fingers for the trackpad to read.
                    if (context.packageManager.hasSystemFeature(android.content.pm.PackageManager.FEATURE_TOUCHSCREEN)) IconToggleButton(trackpad, {
                        trackpad = it
                        store.desktopTrackpad = it
                    }) { Icon(Icons.Outlined.Mouse, stringResource(R.string.desktop_trackpad)) }
                    IconButton(enabled = session.acts, onClick = { catcher.postDelayed({ catcher.raise() }, 100) }) { Icon(Icons.Outlined.Keyboard, stringResource(R.string.show_keyboard)) }
                    if (state?.available == true) {
                        TextButton(enabled = driving && !session.handing, onClick = {
                            session.hand(if (session.mine) Desktop.DesktopControl.DESKTOP_CONTROL_UNSPECIFIED else Desktop.DesktopControl.DESKTOP_CONTROL_USER)
                        }) { Text(stringResource(if (session.mine) R.string.give_control_back else R.string.take_control)) }
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize()) {
            vm.seat?.takeIf { !it.mine }?.let { WatchingBanner(vm, it) }
            // The agent has it: said over the picture, with what it is doing now.
            if (session.agentHas) {
                val acting = state?.agentPointer?.takeIf { state.hasAgentPointer() }
                val words = acting?.let { actWords(it) }
                val holding = acting?.held == true && acting.action != "hold_key" && acting.action != "left_mouse_down"
                val text = listOfNotNull(stringResource(R.string.desktop_agent_using), words, stringResource(R.string.desktop_act_holding_button).takeIf { holding }).joinToString(" · ")
                Banner(Icons.Outlined.AutoAwesome, text) {}
            }
            state?.permissions?.hint?.takeIf { it.isNotEmpty() }?.let { Banner(Icons.Outlined.WarningAmber, it) {} }
            Box(Modifier.weight(1f).fillMaxWidth()) {
                when {
                    state == null -> LoadingIndicator(Modifier.align(Alignment.Center))
                    !state.available || shown == null -> Text(
                        state.detail.ifEmpty { stringResource(R.string.desktop_none) }, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center, modifier = Modifier.align(Alignment.Center).padding(40.dp),
                    )
                    else -> {
                        Screen(session, shown, catcher, trackpad)
                        if (session.image == null || session.dropped) LoadingIndicator(Modifier.align(Alignment.Center))
                    }
                }
                AndroidView({ catcher }, Modifier.size(1.dp))
                if (catcher.focused && WindowInsets.isImeVisible && !hardwareKeyboard()) DesktopKeys(held, session, catcher, Modifier.align(Alignment.BottomCenter).imePadding())
            }
        }
    }
}

/** The displays, when there are several, to pick the one shown. */
@Composable
private fun DisplayMenu(session: DesktopSession) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.Monitor, stringResource(R.string.desktop_display)) }
        DropdownMenu(open, { open = false }) {
            session.state?.displaysList?.forEach { d ->
                DropdownMenuItem(
                    text = { Text("${d.name} (${d.width}×${d.height})") },
                    leadingIcon = { if (d.id == session.shown?.id) Icon(Icons.Outlined.Check, null) else Box(Modifier.size(24.dp)) },
                    onClick = {
                        open = false
                        session.picked = d.id
                    },
                )
            }
        }
    }
}

/** What the agent is doing, in words, from its pointer's action and detail; null for an action this app does not know (DesktopPanel's actLabel). */
@Composable
private fun actWords(p: Desktop.DesktopPointer): String? {
    val a = DesktopRules.act(p.action, p.detail)
    val direction = mapOf("up" to R.string.desktop_act_up, "down" to R.string.desktop_act_down, "left" to R.string.desktop_act_left, "right" to R.string.desktop_act_right)[a.direction]
        ?.let { stringResource(it) } ?: a.direction
    val plain = mapOf(
        "screenshot" to R.string.desktop_act_screenshot, "zoom" to R.string.desktop_act_zoom, "left_click" to R.string.desktop_act_left_click,
        "right_click" to R.string.desktop_act_right_click, "middle_click" to R.string.desktop_act_middle_click, "double_click" to R.string.desktop_act_double_click,
        "triple_click" to R.string.desktop_act_triple_click, "left_click_drag" to R.string.desktop_act_left_click_drag, "mouse_move" to R.string.desktop_act_mouse_move,
        "left_mouse_down" to R.string.desktop_act_left_mouse_down, "left_mouse_up" to R.string.desktop_act_left_mouse_up, "cursor_position" to R.string.desktop_act_cursor_position,
    )
    return when (p.action) {
        "scroll" -> stringResource(R.string.desktop_act_scroll, direction, a.amount)
        "type" -> stringResource(R.string.desktop_act_type, p.detail)
        "key" -> stringResource(R.string.desktop_act_key, a.keys)
        "hold_key" -> stringResource(R.string.desktop_act_hold_key, a.keys, a.seconds)
        "wait" -> stringResource(R.string.desktop_act_wait, a.seconds)
        else -> plain[p.action]?.let { stringResource(it) }
    }
}

/**
 * The display's picture, fitted, where a tap clicks, a press held a moment right-clicks, a finger that moves drags and
 * two fingers scroll, in the display's pixels, or, as a trackpad, fingers drive the pointer; with where the agent acted
 * over it, as the web draws it.
 */
@Composable
private fun Screen(session: DesktopSession, display: Desktop.DesktopDisplay, catcher: KeyCatcher, trackpad: Boolean) {
    val pad = remember { Trackpad() }
    DisposableEffect(pad) { onDispose { pad.close() } }
    val picture = session.image
    val image = remember(picture) { picture?.asImageBitmap() }
    val haptic = LocalHapticFeedback.current
    val label = stringResource(R.string.desktop_screen, display.name)
    val tint = MaterialTheme.colorScheme.primary
    val pointer = session.state?.agentPointer?.takeIf { session.agentHas && session.state?.hasAgentPointer() == true && it.displayId == display.id }
    // The desktop's own pointer, in its shape: drawn where it is, or, for a mouse over the picture while the person
    // drives, given to that mouse's pointer.
    val remote = session.pointer
    val shape = session.pointerImage?.takeIf { it.first == remote?.serial }?.second
    val shapeImage = remember(shape) { shape?.asImageBitmap() }
    var mouse by remember { mutableStateOf(false) }
    var viewSize by remember { mutableStateOf(IntSize.Zero) }
    // Pinched closer: how much larger than fitted the picture is drawn, and how far its middle is moved. This view's
    // alone; the desktop is not told.
    var zoom by remember { mutableStateOf(Pinch()) }
    val shown = { image: Bitmap?, room: IntSize -> fitted(image, room)?.let { zoom.on(it, room) } }
    // Two fingers spreading or closing, and moving as they do: the picture follows them.
    val pinch: suspend AwaitPointerEventScope.(List<PointerId>) -> Unit = { ids ->
        pinching(ids) { by, from, to -> fitted(session.image, size)?.let { fit -> zoom = zoom.pinched(fit, size, by, from, to) } }
    }
    val minimum = with(LocalDensity.current) { 16.dp.toPx() }
    val shapeScale = shape?.let { s -> shown(picture, viewSize)?.let { DesktopRules.pointerScale(maxOf(s.width, s.height), it.width / display.width, minimum) } }
    val hoverIcon = remember(remote?.css, shape, remote?.hotX, remote?.hotY, shapeScale) {
        val type = remote?.css?.let(DesktopRules::pointerType)
        when {
            type != null -> PointerIcon(type)
            shape != null && remote != null && shapeScale != null -> {
                val w = (shape.width * shapeScale).roundToInt().coerceAtLeast(1)
                val h = (shape.height * shapeScale).roundToInt().coerceAtLeast(1)
                PointerIcon(android.view.PointerIcon.create(Bitmap.createScaledBitmap(shape, w, h, true), remote.hotX * shapeScale, remote.hotY * shapeScale))
            }
            else -> null
        }
    }
    val at by animateOffsetAsState(pointer?.let { Offset(it.x.toFloat(), it.y.toFloat()) } ?: Offset.Zero, tween(150), label = "pointer")
    // A ring that spreads each time the agent presses something, as the web's ping.
    val ping = remember { Animatable(1f) }
    LaunchedEffect(pointer?.seq) {
        if (pointer != null && pointer.action !in DesktopRules.still) {
            ping.snapTo(0f)
            ping.animateTo(1f, tween(700))
        }
    }
    Canvas(
        Modifier.fillMaxSize().clipToBounds().semantics { contentDescription = label }
            .onSizeChanged { viewSize = it }
            .then(if (session.acts && hoverIcon != null) Modifier.pointerHoverIcon(hoverIcon) else Modifier)
            .pointerInput(session, display, trackpad) {
                awaitEachGesture {
                    val down = awaitFirstDown()
                    if (!session.acts) {
                        // Felt, with the banners saying who has it: the tap went nowhere.
                        if (waitForUpOrCancellation() != null) haptic.performHapticFeedback(HapticFeedbackType.Reject)
                        return@awaitEachGesture
                    }
                    val f = shown(session.image, size) ?: return@awaitEachGesture
                    val x = { p: Offset -> DesktopRules.pixel(p.x, f.left, f.width, display.width) }
                    val y = { p: Offset -> DesktopRules.pixel(p.y, f.top, f.height, display.height) }
                    if (trackpad && down.type == PointerType.Touch) {
                        // libinaba reads the fingers, in dp, between them, as each comes, moves and goes.
                        val scale = display.width / f.width * density.toDouble()
                        val feed = { kind: String, at: List<Offset>, fingers: Int, ms: Long ->
                            val x = at.map { it.x }.average().toFloat() / density
                            val y = at.map { it.y }.average().toFloat() / density
                            pad.feed(kind, fingers, x, y, ms / 1000.0, scale, display.width, display.height, session.pointer).forEach(session::send)
                        }
                        feed("down", listOf(down.position), 1, down.uptimeMillis)
                        var fingers = 1
                        var spread: Float? = null
                        while (true) {
                            val event = awaitPointerEvent()
                            val pressed = event.changes.filter { it.pressed }
                            if (pressed.size == 2) {
                                val now = (pressed[0].position - pressed[1].position).getDistance()
                                val was = spread ?: now.also { spread = it }
                                if (kotlin.math.abs(now - was) > viewConfiguration.touchSlop) {
                                    // No longer the pointer's fingers: libinaba lets them go, so the pointer does not jump.
                                    feed("cancel", pressed.map { it.position }, 0, event.changes.first().uptimeMillis)
                                    pinch(pressed.map { it.id })
                                    return@awaitEachGesture
                                }
                            } else spread = null
                            val kind = when {
                                pressed.size > fingers -> "down"
                                pressed.size < fingers -> "up"
                                else -> "move"
                            }
                            fingers = pressed.size
                            feed(kind, pressed.ifEmpty { event.changes }.map { it.position }, fingers, event.changes.first().uptimeMillis)
                            event.changes.forEach { it.consume() }
                            if (pressed.isEmpty()) break
                        }
                        return@awaitEachGesture
                    }
                    val secondary = currentEvent.buttons.isSecondaryPressed
                    // What the finger means is what it does first: lifts (0), moves off (1), goes (2), a second finger
                    // comes (3), or stays a moment (null).
                    val first = withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
                        var what = -1
                        while (what < 0) {
                            val event = awaitPointerEvent()
                            val c = event.changes.firstOrNull { it.id == down.id }
                            what = when {
                                event.changes.count { it.pressed } > 1 -> 3
                                c == null -> 2
                                !c.pressed -> 0
                                (c.position - down.position).getDistance() > viewConfiguration.touchSlop -> 1
                                else -> -1
                            }
                        }
                        what
                    }
                    val start = down.position
                    when (first) {
                        0 -> session.click(x(start), y(start), if (secondary) Desktop.DesktopButton.DESKTOP_BUTTON_RIGHT else Desktop.DesktopButton.DESKTOP_BUTTON_LEFT)
                        1 -> {
                            var last = start
                            drag(down.id) { c ->
                                last = c.position
                                c.consume()
                            }
                            session.drag(x(start), y(start), x(last), y(last))
                        }
                        // Two fingers scroll the way they go, as a touchpad does, in lines as libinaba counts them.
                        3 -> {
                            var centre: Offset? = null
                            var spread: Float? = null
                            while (true) {
                                val pressed = currentEvent.changes.filter { it.pressed }
                                if (pressed.isEmpty()) break
                                if (pressed.size == 2) {
                                    val now = (pressed[0].position - pressed[1].position).getDistance()
                                    val was = spread ?: now.also { spread = it }
                                    if (kotlin.math.abs(now - was) > viewConfiguration.touchSlop) {
                                        pinch(pressed.map { it.id })
                                        break
                                    }
                                }
                                val now = pressed.fold(Offset.Zero) { s, c -> s + c.position } / pressed.size.toFloat()
                                centre?.let { was ->
                                    val d = (now - was) / density
                                    pad.feed("wheel", 0, d.x, d.y).forEach { session.scroll(x(now), y(now), it.scroll.dx.toInt(), it.scroll.dy.toInt()) }
                                }
                                centre = now
                                pressed.forEach { it.consume() }
                                awaitPointerEvent()
                            }
                        }
                        // Held a moment: the right button, for a menu.
                        null -> {
                            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                            session.click(x(start), y(start), Desktop.DesktopButton.DESKTOP_BUTTON_RIGHT)
                            waitForUpOrCancellation()
                        }
                    }
                    // Keys typed after a tap go where it was.
                    catcher.requestFocus()
                }
            }
            // A mouse's wheel scrolls, and a pointer over it moves the desktop's, a few times a second (DesktopPanel's MOVE_EVERY_MS).
            .pointerInput(session, display) {
                var moved = 0L
                awaitPointerEventScope {
                    while (true) {
                        val event = awaitPointerEvent()
                        val c = event.changes.firstOrNull() ?: continue
                        mouse = c.type == PointerType.Mouse && event.type != PointerEventType.Exit
                        if (!session.acts) continue
                        val f = shown(session.image, size) ?: continue
                        val x = DesktopRules.pixel(c.position.x, f.left, f.width, display.width)
                        val y = DesktopRules.pixel(c.position.y, f.top, f.height, display.height)
                        if (event.type == PointerEventType.Scroll) {
                            session.scroll(x, y, c.scrollDelta.x.roundToInt(), c.scrollDelta.y.roundToInt())
                        } else if (event.type == PointerEventType.Move && !c.pressed && c.uptimeMillis - moved > 50) {
                            moved = c.uptimeMillis
                            session.move(x, y)
                        }
                    }
                }
            },
    ) {
        val f = shown(picture, IntSize(size.width.toInt(), size.height.toInt()))
        if (image == null || f == null) return@Canvas
        drawImage(image, dstOffset = IntOffset(f.left.roundToInt(), f.top.roundToInt()), dstSize = IntSize(f.width.roundToInt(), f.height.roundToInt()))
        val drawn = remote != null && shapeImage != null && remote.visible && !(session.acts && mouse)
        if (drawn) {
            val k = DesktopRules.pointerScale(maxOf(shapeImage!!.width, shapeImage.height), f.width / display.width, minimum)
            val x = f.left + (remote!!.x / display.width * f.width).toFloat() - remote.hotX * k
            val y = f.top + (remote.y / display.height * f.height).toFloat() - remote.hotY * k
            drawImage(shapeImage, dstOffset = IntOffset(x.roundToInt(), y.roundToInt()), dstSize = IntSize((shapeImage.width * k).roundToInt(), (shapeImage.height * k).roundToInt()))
        }
        if (pointer == null) return@Canvas
        // A point of the display, on the picture as it is drawn.
        val on = { px: Double, py: Double -> Offset(f.left + (px / display.width * f.width).toFloat(), f.top + (py / display.height * f.height).toFloat()) }
        val u = 1.dp.toPx()
        if (pointer.hasRegion()) {
            val r = pointer.region
            val from = on(r.x, r.y)
            val to = on(r.x + r.width, r.y + r.height)
            drawRect(tint.copy(alpha = 0.1f), from, Size(to.x - from.x, to.y - from.y))
            drawRect(tint, from, Size(to.x - from.x, to.y - from.y), style = Stroke(2 * u))
        }
        if (pointer.action == "left_click_drag") {
            drawLine(tint, on(pointer.fromX, pointer.fromY), on(pointer.x, pointer.y), 2 * u, pathEffect = PathEffect.dashPathEffect(floatArrayOf(6 * u, 4 * u)))
        }
        val tip = Offset(f.left + at.x / display.width * f.width, f.top + at.y / display.height * f.height)
        if (ping.value < 1f) drawCircle(tint.copy(alpha = 0.3f * (1 - ping.value)), 12 * u * (1 + ping.value), tip)
        // A button or keys held down: a steady ring until let go.
        if (pointer.held) drawCircle(tint, 12 * u, tip, style = Stroke(2 * u))
        // The desktop's own pointer, drawn above, is the agent's in its real shape; without it, an arrow stands for it.
        if (!drawn) agentArrow(tip, tint)
    }
}

/** How the picture is pinched closer: k times larger than fitted, its middle moved by pan. */
internal data class Pinch(val k: Float = 1f, val pan: Offset = Offset.Zero) {
    /** The fitted frame made k times larger about the pan, kept over the room: no gap on a side it overflows, in the middle on one it does not. */
    fun on(fit: Rect, room: IntSize): Rect {
        val w = fit.width * k
        val h = fit.height * k
        fun place(mid: Float, size: Float, span: Int, shift: Float) = if (size <= span) (span - size) / 2 else (mid - size / 2 + shift).coerceIn(span - size, 0f)
        return Rect(Offset(place(fit.center.x, w, room.width, pan.x), place(fit.center.y, h, room.height, pan.y)), Size(w, h))
    }

    /** Spread by `by` about where the fingers were, and moved to where they are: the point under them stays under them. */
    fun pinched(fit: Rect, room: IntSize, by: Float, from: Offset, to: Offset): Pinch {
        val now = on(fit, room)
        val k2 = (k * by).coerceIn(1f, 6f)
        if (k2 < 1.02f) return Pinch()
        val s = k2 / k
        val origin = to - (from - now.topLeft) * s
        val moved = Pinch(k2, origin + Offset(now.width * s / 2, now.height * s / 2) - fit.center)
        // What the clamp takes off the pan is dropped, so moving back the other way starts at once.
        return Pinch(k2, moved.on(fit, room).center - fit.center)
    }
}

/** Follows two fingers until either lifts, telling step how much they spread and where their middle went; then waits for all to lift. */
private suspend fun AwaitPointerEventScope.pinching(ids: List<PointerId>, step: (by: Float, from: Offset, to: Offset) -> Unit) {
    var last: Pair<Float, Offset>? = null
    while (true) {
        val event = currentEvent
        val two = ids.mapNotNull { id -> event.changes.firstOrNull { it.id == id && it.pressed } }
        event.changes.forEach { it.consume() }
        if (two.size < 2) break
        val spread = (two[0].position - two[1].position).getDistance()
        val mid = (two[0].position + two[1].position) / 2f
        last?.let { (s, m) -> if (s > 0) step(spread / s, m, mid) }
        last = spread to mid
        awaitPointerEvent()
    }
    while (currentEvent.changes.any { it.pressed }) {
        currentEvent.changes.forEach { it.consume() }
        awaitPointerEvent()
    }
}

/** Typing into the desktop: text as DesktopType, keys as DesktopKey, with the modifiers held from the key row for the next. */
private class DesktopTyping(private val session: DesktopSession, private val held: SnapshotStateList<String>) : Typing {
    override fun text(text: String) {
        session.send(DesktopRules.typed(text, held.toList()))
        held.clear()
    }

    fun press(name: String) {
        session.key(name, held.toList())
        held.clear()
    }

    override fun backspace() = press("Backspace")
    override fun enter() = press("Enter")
    override fun key(keyCode: Int, event: KeyEvent, down: Boolean): Boolean {
        val key = DesktopRules.key(keyCode, event.isShiftPressed, event.isCtrlPressed, event.isAltPressed, event.isMetaPressed) ?: return false
        if (down) {
            session.key(key.toBuilder().addAllModifiers(held.filter { it !in key.modifiersList }).build())
            held.clear()
        }
        return true
    }
}

/** The keys a phone's keyboard lacks, over it, as the terminal's row: Esc, Tab, the modifiers for the next key, the arrows and the rest, Paste and the way to put the keyboard down. */
@Composable
private fun DesktopKeys(held: SnapshotStateList<String>, session: DesktopSession, catcher: KeyCatcher, modifier: Modifier) {
    val typing = catcher.sink as DesktopTyping
    val toggle = { m: String -> if (m in held) held.remove(m) else held.add(m) }
    Surface(color = MaterialTheme.colorScheme.surfaceContainer, modifier = modifier.fillMaxWidth()) {
        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            Key(stringResource(R.string.key_esc)) { typing.press("Escape") }
            Key(stringResource(R.string.key_tab)) { typing.press("Tab") }
            Key(stringResource(R.string.key_ctrl), on = "Control" in held) { toggle("Control") }
            Key(stringResource(R.string.key_alt), on = "Alt" in held) { toggle("Alt") }
            Key(stringResource(R.string.key_meta), on = "Meta" in held) { toggle("Meta") }
            Key("←", said = stringResource(R.string.key_left)) { typing.press("ArrowLeft") }
            Key("↓", said = stringResource(R.string.key_down)) { typing.press("ArrowDown") }
            Key("↑", said = stringResource(R.string.key_up)) { typing.press("ArrowUp") }
            Key("→", said = stringResource(R.string.key_right)) { typing.press("ArrowRight") }
            Key(stringResource(R.string.key_home)) { typing.press("Home") }
            Key(stringResource(R.string.key_end)) { typing.press("End") }
            Key(stringResource(R.string.key_del)) { typing.press("Delete") }
            for (n in 1..12) Key("F$n") { typing.press("F$n") }
            IconButton(onClick = catcher::paste) { Icon(Icons.Outlined.ContentPaste, stringResource(R.string.paste)) }
            IconButton(onClick = catcher::lower) { Icon(Icons.Outlined.KeyboardHide, stringResource(R.string.hide_keyboard)) }
        }
    }
}
