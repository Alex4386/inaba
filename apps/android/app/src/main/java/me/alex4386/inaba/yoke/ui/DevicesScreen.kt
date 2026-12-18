package me.alex4386.inaba.yoke.ui

import android.graphics.SurfaceTexture
import android.view.KeyEvent
import android.view.Surface
import android.view.TextureView
import androidx.activity.compose.BackHandler
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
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
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.CropSquare
import androidx.compose.material.icons.outlined.Home
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.MoreVert
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.ScreenRotation
import androidx.compose.material.icons.outlined.Smartphone
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ExperimentalMaterial3ExpressiveApi
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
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
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import inaba.v1.Devices
import me.alex4386.inaba.yoke.R
import me.alex4386.inaba.yoke.thread.Conversation
import me.alex4386.inaba.yoke.thread.DeviceRules
import me.alex4386.inaba.yoke.thread.DeviceStream
import me.alex4386.inaba.yoke.thread.DevicesSession
import kotlinx.coroutines.launch

/**
 * The host's simulators and emulators, over the conversation as its browser is: the list to open one from, and the open
 * device's screen, watched, and used while no agent has it. The web's DevicesPanel.tsx, one device at a time.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalMaterial3ExpressiveApi::class)
@Composable
internal fun DevicesScreen(vm: Conversation, onClose: () -> Unit) {
    val session = vm.devices
    val driving = vm.seat?.mine == true
    LaunchedEffect(driving) { session.driving = driving }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(session) { lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { session.follow() } }
    val focus = LocalFocusManager.current
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(Unit) {
        focus.clearFocus()
        keyboard?.hide()
    }
    val state = session.state
    val shown = session.shown
    val control = session.control
    val agentHas = control == Devices.DeviceControl.DEVICE_CONTROL_AGENT
    val mine = control == Devices.DeviceControl.DEVICE_CONTROL_USER
    BackHandler(onBack = onClose)
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(shown?.name ?: stringResource(R.string.devices)) },
                navigationIcon = { IconButton(onClick = onClose) { Icon(Icons.AutoMirrored.Filled.ArrowBack, stringResource(R.string.back)) } },
                actions = {
                    if (shown == null) {
                        if (state?.status == Devices.DeviceHubStatus.DEVICE_HUB_STATUS_READY) {
                            IconButton(enabled = !session.busy, onClick = { session.refresh() }) { Icon(Icons.Outlined.Refresh, stringResource(R.string.refresh)) }
                        }
                    } else {
                        if (agentHas || mine) {
                            TextButton(enabled = driving && !session.busy, onClick = {
                                session.hand(shown, if (mine) Devices.DeviceControl.DEVICE_CONTROL_UNSPECIFIED else Devices.DeviceControl.DEVICE_CONTROL_USER)
                            }) { Text(stringResource(if (mine) R.string.give_control_back else R.string.take_control)) }
                        }
                        DeviceMenu(session, shown, driving)
                    }
                },
            )
        },
    ) { padding ->
        Column(Modifier.padding(padding).consumeWindowInsets(padding).fillMaxSize()) {
            vm.seat?.takeIf { !it.mine }?.let { WatchingBanner(vm, it) }
            if (state != null) HubStatus(session, state)
            when {
                state == null -> Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) { LoadingIndicator() }
                shown != null -> {
                    if (agentHas) Banner(Icons.Outlined.AutoAwesome, stringResource(R.string.devices_agent_using)) {}
                    key(shown.id) { DeviceScreen(session, shown, using = driving && !agentHas, Modifier.weight(1f)) }
                }
                state.status == Devices.DeviceHubStatus.DEVICE_HUB_STATUS_READY -> if (state.devicesCount == 0) {
                    Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) {
                        Text(stringResource(R.string.devices_none), color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center, modifier = Modifier.padding(40.dp))
                    }
                } else {
                    LazyColumn(Modifier.weight(1f)) {
                        items(state.devicesList, key = { it.id }) { d ->
                            ListItem(
                                headlineContent = { Text(d.name) },
                                supportingContent = {
                                    val on = stringResource(if (d.physical) R.string.devices_physical else if (d.booted) R.string.devices_running else R.string.devices_off)
                                    Text(listOf(d.version, on).filter { it.isNotEmpty() }.joinToString(" · "))
                                },
                                leadingContent = { Icon(Icons.Outlined.Smartphone, null) },
                                trailingContent = { FilledTonalButton(enabled = driving && !session.busy, onClick = { session.open(d) }) { Text(stringResource(R.string.open)) } },
                            )
                        }
                    }
                }
                state.status != Devices.DeviceHubStatus.DEVICE_HUB_STATUS_FAILED -> Box(Modifier.weight(1f).fillMaxWidth(), contentAlignment = Alignment.Center) { LoadingIndicator() }
            }
        }
    }
}

/** Closing the device here, or turning it off for everyone. */
@Composable
private fun DeviceMenu(session: DevicesSession, device: Devices.Device, driving: Boolean) {
    var open by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { open = true }) { Icon(Icons.Outlined.MoreVert, stringResource(R.string.more)) }
        DropdownMenu(open, { open = false }) {
            Item(stringResource(R.string.devices_shutdown), Icons.Outlined.PowerSettingsNew, enabled = driving && !session.busy) {
                open = false
                session.shutdown(device)
            }
            Item(stringResource(R.string.close), Icons.Outlined.Close, enabled = driving && !session.busy) {
                open = false
                session.close(device)
            }
        }
    }
}

/** What the host's device hub is doing while it is not ready, and a way to try again when it failed. */
@Composable
private fun HubStatus(session: DevicesSession, state: Devices.DeviceState) {
    val text = when (state.status) {
        Devices.DeviceHubStatus.DEVICE_HUB_STATUS_INSTALLING -> R.string.devices_installing
        Devices.DeviceHubStatus.DEVICE_HUB_STATUS_STARTING -> R.string.devices_starting
        Devices.DeviceHubStatus.DEVICE_HUB_STATUS_FAILED -> R.string.devices_failed
        else -> return
    }
    val failed = state.status == Devices.DeviceHubStatus.DEVICE_HUB_STATUS_FAILED
    Surface(color = if (failed) MaterialTheme.colorScheme.errorContainer else MaterialTheme.colorScheme.secondaryContainer, modifier = Modifier.fillMaxWidth()) {
        Row(Modifier.padding(horizontal = 16.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            if (!failed) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
            Column(Modifier.weight(1f)) {
                Text(stringResource(text), style = MaterialTheme.typography.bodyMedium)
                if (state.detail.isNotEmpty()) Text(state.detail, style = MaterialTheme.typography.bodySmall)
            }
            if (failed) TextButton(enabled = !session.busy, onClick = { session.refresh(retry = true) }) { Text(stringResource(R.string.try_again)) }
        }
    }
}

/**
 * One open device's screen, streamed while it is on screen, where a finger touches the device; with its buttons under
 * it and a keyboard. using: this app drives the thread and no agent has the device.
 */
@OptIn(ExperimentalMaterial3ExpressiveApi::class, ExperimentalLayoutApi::class)
@Composable
private fun DeviceScreen(session: DevicesSession, device: Devices.Device, using: Boolean, modifier: Modifier) {
    val ios = device.platform == "ios"
    // Reconnect makes a new stream.
    var run by remember { mutableIntStateOf(0) }
    val stream = remember(run) { session.stream(device) }
    var surface by remember { mutableStateOf<Surface?>(null) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // Only while it is seen: in the background the stream, the costly part, stops.
    LaunchedEffect(stream, surface) { surface?.let { s -> lifecycle.repeatOnLifecycle(Lifecycle.State.STARTED) { stream.run(s) } } }
    val context = LocalContext.current
    val catcher = remember { KeyCatcher(context, R.string.typing_into_device) }
    LaunchedEffect(stream) { catcher.sink = DeviceTyping(stream) }
    val canUse = using && stream.input
    LaunchedEffect(canUse) { if (!canUse) catcher.lower() }
    DisposableEffect(Unit) { onDispose { catcher.lower() } }
    val haptic = LocalHapticFeedback.current
    val screen = stream.screen
    val agentTouch = session.agent?.takeIf { it.hasTouch() }?.touch
    val touchAt = agentTouch?.let { DeviceRules.touchPoint(it, ios, screen) }
    val ping = remember { Animatable(1f) }
    // The dot, shown a moment each time the agent touches, as a finger lifts; not for a touch from before it was opened.
    val shown = remember { Animatable(0f) }
    val firstSeq = remember { agentTouch?.seq }
    LaunchedEffect(agentTouch?.seq) {
        if (agentTouch != null && agentTouch.seq != firstSeq) {
            launch { ping.snapTo(0f); ping.animateTo(1f, tween(900)) }
            shown.snapTo(1f)
            shown.animateTo(0f, tween(300, delayMillis = 700))
        }
    }
    val label = stringResource(R.string.devices_screen, device.name)
    Column(modifier.fillMaxWidth()) {
        BoxWithConstraints(Modifier.weight(1f).fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainerLow).padding(8.dp), contentAlignment = Alignment.Center) {
            // The largest frame of the screen's shape that fits.
            val aspect = DeviceRules.aspect(ios, screen)
            val (w, h) = if (maxHeight * aspect <= maxWidth) maxHeight * aspect to maxHeight else maxWidth to maxWidth / aspect
            val rotation = DeviceRules.rotation(ios, screen)
            val sideways = rotation == 90f || rotation == -90f
            Box(
                Modifier.size(w, h).semantics { contentDescription = label }.pointerInput(canUse, stream) {
                    awaitEachGesture {
                        val down = awaitFirstDown()
                        if (!canUse) {
                            if (waitForUpOrCancellation() != null) haptic.performHapticFeedback(HapticFeedbackType.Reject)
                            return@awaitEachGesture
                        }
                        val part = { p: Offset -> (p.x / size.width).toDouble().coerceIn(0.0, 1.0) to (p.y / size.height).toDouble().coerceIn(0.0, 1.0) }
                        var last = part(down.position)
                        stream.touch("begin", last.first, last.second)
                        drag(down.id) { c ->
                            last = part(c.position)
                            stream.touch("move", last.first, last.second)
                            c.consume()
                        }
                        stream.touch("end", last.first, last.second)
                        // A keyboard's keys typed after a touch go to the device, as on the desktop.
                        catcher.requestFocus()
                    }
                },
            ) {
                AndroidView(
                    factory = { ctx ->
                        TextureView(ctx).apply {
                            surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                                override fun onSurfaceTextureAvailable(texture: SurfaceTexture, width: Int, height: Int) {
                                    surface = Surface(texture)
                                }

                                override fun onSurfaceTextureDestroyed(texture: SurfaceTexture): Boolean {
                                    surface?.release()
                                    surface = null
                                    return true
                                }

                                override fun onSurfaceTextureSizeChanged(texture: SurfaceTexture, width: Int, height: Int) {}
                                override fun onSurfaceTextureUpdated(texture: SurfaceTexture) {}
                            }
                        }
                    },
                    // serve-sim's picture of a turned simulator is its portrait framebuffer, turned upright here.
                    modifier = Modifier.align(Alignment.Center).requiredSize(if (sideways) h else w, if (sideways) w else h).rotate(rotation),
                )
                // Where the agent touched: a dot and a ring each time it touches, gone a moment later.
                touchAt?.let { p ->
                    val tint = MaterialTheme.colorScheme.primary
                    val ring = MaterialTheme.colorScheme.surface
                    Canvas(Modifier.fillMaxSize()) {
                        val at = Offset((p.x * size.width).toFloat(), (p.y * size.height).toFloat())
                        if (ping.value < 1f) drawCircle(tint.copy(alpha = 0.4f * (1 - ping.value)), 16.dp.toPx() * (0.5f + ping.value), at)
                        drawCircle(ring.copy(alpha = shown.value), 8.dp.toPx(), at)
                        drawCircle(tint.copy(alpha = shown.value), 6.dp.toPx(), at)
                    }
                }
            }
            if (stream.status == DeviceStream.Status.Streaming && !stream.input) {
                Surface(shape = RoundedCornerShape(8.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest, modifier = Modifier.align(Alignment.BottomCenter)) {
                    Text(stringResource(R.string.devices_input_lost), style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 8.dp, vertical = 4.dp))
                }
            }
            if (stream.status != DeviceStream.Status.Streaming) {
                Column(Modifier.align(Alignment.Center).padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    if (stream.status == DeviceStream.Status.Error) {
                        Text(stringResource(stream.detail ?: R.string.devices_no_video), color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center)
                        Button(onClick = { run++ }) { Text(stringResource(R.string.devices_reconnect)) }
                    } else {
                        LoadingIndicator()
                        Text(stringResource(stream.detail ?: R.string.devices_connecting), color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center)
                    }
                }
            }
            AndroidView({ catcher }, Modifier.size(1.dp))
        }
        // The device's own buttons, under it as a phone's are.
        Surface(color = MaterialTheme.colorScheme.surfaceContainer) {
            Row(Modifier.fillMaxWidth().padding(4.dp).then(if (catcher.focused && WindowInsets.isImeVisible) Modifier.imePadding() else Modifier), horizontalArrangement = Arrangement.SpaceEvenly) {
                if (!ios) IconButton(enabled = canUse, onClick = { stream.press("back") }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, stringResource(R.string.back)) }
                IconButton(enabled = canUse, onClick = { stream.press("home") }) { Icon(Icons.Outlined.Home, stringResource(R.string.devices_home)) }
                if (!ios) IconButton(enabled = canUse, onClick = { stream.press("recents") }) { Icon(Icons.Outlined.CropSquare, stringResource(R.string.devices_recents)) }
                if (ios) IconButton(enabled = canUse, onClick = stream::rotate) { Icon(Icons.Outlined.ScreenRotation, stringResource(R.string.devices_rotate)) }
                IconButton(enabled = canUse, onClick = { catcher.postDelayed({ catcher.raise() }, 100) }) { Icon(Icons.Outlined.Keyboard, stringResource(R.string.show_keyboard)) }
            }
        }
    }
}

/** Typing into a device: text as the hub takes it (a paste on iOS, text on Android), keys as the device's own. */
private class DeviceTyping(private val stream: DeviceStream) : Typing {
    override fun text(text: String) = stream.text(text)
    private fun stroke(keyCode: Int) {
        stream.key(keyCode, down = true)
        stream.key(keyCode, down = false)
    }

    override fun backspace() = stroke(KeyEvent.KEYCODE_DEL)
    override fun enter() = stroke(KeyEvent.KEYCODE_ENTER)
    override fun key(keyCode: Int, event: KeyEvent, down: Boolean) = stream.key(
        keyCode, down, event.isShiftPressed, event.isAltPressed, event.isCtrlPressed, event.isMetaPressed,
        event.unicodeChar.takeIf { it > 0 }?.let { String(Character.toChars(it)) },
    )
}
