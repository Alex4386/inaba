package me.alex4386.inaba.yoke.thread

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.view.KeyEvent
import android.view.PointerIcon
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.connectrpc.getOrThrow
import inaba.v1.Desktop
import inaba.v1.DesktopServiceClient
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.Libinaba
import me.alex4386.inaba.yoke.Problem
import org.json.JSONArray
import org.json.JSONObject

/** The rules of the desktop panel that need no screen to say: the web's DesktopPanel.tsx's, which libinaba has no routine for. */
object DesktopRules {
    /** Where a point of the view falls on the display, along one side, in its pixels: clamped to it (DesktopPanel's at). */
    fun pixel(at: Float, start: Float, length: Float, size: Int): Double =
        if (length <= 0f) 0.0 else ((at - start) / length * size).toDouble().coerceIn(0.0, size.toDouble())

    /** Keys by the name DesktopKey takes, for those a keyboard does not type (DesktopPanel's namedKeys). */
    private val named = mapOf(
        KeyEvent.KEYCODE_ENTER to "Enter", KeyEvent.KEYCODE_NUMPAD_ENTER to "Enter", KeyEvent.KEYCODE_TAB to "Tab", KeyEvent.KEYCODE_ESCAPE to "Escape",
        KeyEvent.KEYCODE_DEL to "Backspace", KeyEvent.KEYCODE_FORWARD_DEL to "Delete", KeyEvent.KEYCODE_DPAD_UP to "ArrowUp",
        KeyEvent.KEYCODE_DPAD_DOWN to "ArrowDown", KeyEvent.KEYCODE_DPAD_LEFT to "ArrowLeft", KeyEvent.KEYCODE_DPAD_RIGHT to "ArrowRight",
        KeyEvent.KEYCODE_MOVE_HOME to "Home", KeyEvent.KEYCODE_MOVE_END to "End", KeyEvent.KEYCODE_PAGE_UP to "PageUp", KeyEvent.KEYCODE_PAGE_DOWN to "PageDown",
    ) + (0 until 12).associate { KeyEvent.KEYCODE_F1 + it to "F${it + 1}" }

    /** The modifiers held, by the names DesktopKey takes, in the web's order. */
    fun modifiers(shift: Boolean, ctrl: Boolean, alt: Boolean, meta: Boolean) =
        listOfNotNull("Shift".takeIf { shift }, "Control".takeIf { ctrl }, "Alt".takeIf { alt }, "Meta".takeIf { meta })

    /**
     * A key of a keyboard as the DesktopKey it is: a named key with what is held, or a letter, digit or space held with
     * Control, Alt or Meta; null for one that types, which goes as text (DesktopPanel's onKeyDown). keyCode is Android's.
     */
    fun key(keyCode: Int, shift: Boolean, ctrl: Boolean, alt: Boolean, meta: Boolean): Desktop.DesktopKey? {
        val name = named[keyCode] ?: when {
            !(ctrl || alt || meta) -> null
            keyCode in KeyEvent.KEYCODE_A..KeyEvent.KEYCODE_Z -> ('a' + (keyCode - KeyEvent.KEYCODE_A)).toString()
            keyCode in KeyEvent.KEYCODE_0..KeyEvent.KEYCODE_9 -> ('0' + (keyCode - KeyEvent.KEYCODE_0)).toString()
            keyCode == KeyEvent.KEYCODE_SPACE -> "Space"
            else -> null
        } ?: return null
        return Desktop.DesktopKey.newBuilder().setKey(name).addAllModifiers(modifiers(shift, ctrl, alt, meta)).build()
    }

    /**
     * What is typed while modifiers are held from the key row: one character goes as that key held with them, Shift
     * added for a capital; anything else as text, the modifiers dropped (the terminal's Ctrl for the next key).
     */
    fun typed(text: String, held: List<String>): Desktop.DesktopInput.Builder {
        val input = Desktop.DesktopInput.newBuilder()
        if (held.isEmpty() || text.codePointCount(0, text.length) != 1) return input.setType(Desktop.DesktopType.newBuilder().setText(text))
        val key = if (text == " ") "Space" else text.lowercase()
        val shift = text != text.lowercase() && "Shift" !in held
        return input.setKey(Desktop.DesktopKey.newBuilder().setKey(key).addAllModifiers(if (shift) listOf("Shift") + held else held))
    }

    /** The agent's acts that press nothing where the pointer is, so it does not ping for them ("move" is an older host's mouse_move). */
    val still = setOf("move", "mouse_move", "screenshot", "zoom", "cursor_position", "type", "key", "hold_key", "wait")

    /**
     * How much a remote pointer's image, long pixels along its longer side, is scaled over a picture drawn at scale view
     * pixels to a display pixel: the size it is on the picture, but no smaller than minimum (web/src/lib/cursor.ts's cursorPlan).
     */
    fun pointerScale(long: Int, scale: Float, minimum: Float): Float = maxOf(scale, minimum / maxOf(long, 1))

    /** The system's pointer of a CSS cursor keyword, for a mouse over the picture; null for one Android has none of. */
    fun pointerType(css: String): Int? = when (css) {
        "default" -> PointerIcon.TYPE_ARROW
        "none" -> PointerIcon.TYPE_NULL
        "context-menu" -> PointerIcon.TYPE_CONTEXT_MENU
        "help" -> PointerIcon.TYPE_HELP
        "pointer" -> PointerIcon.TYPE_HAND
        "progress", "wait" -> PointerIcon.TYPE_WAIT
        "cell" -> PointerIcon.TYPE_CELL
        "crosshair" -> PointerIcon.TYPE_CROSSHAIR
        "text" -> PointerIcon.TYPE_TEXT
        "vertical-text" -> PointerIcon.TYPE_VERTICAL_TEXT
        "alias" -> PointerIcon.TYPE_ALIAS
        "copy" -> PointerIcon.TYPE_COPY
        "no-drop", "not-allowed" -> PointerIcon.TYPE_NO_DROP
        "move", "all-scroll" -> PointerIcon.TYPE_ALL_SCROLL
        "grab" -> PointerIcon.TYPE_GRAB
        "grabbing" -> PointerIcon.TYPE_GRABBING
        "ew-resize", "e-resize", "w-resize", "col-resize" -> PointerIcon.TYPE_HORIZONTAL_DOUBLE_ARROW
        "ns-resize", "n-resize", "s-resize", "row-resize" -> PointerIcon.TYPE_VERTICAL_DOUBLE_ARROW
        "nwse-resize", "nw-resize", "se-resize" -> PointerIcon.TYPE_TOP_LEFT_DIAGONAL_DOUBLE_ARROW
        "nesw-resize", "ne-resize", "sw-resize" -> PointerIcon.TYPE_TOP_RIGHT_DIAGONAL_DOUBLE_ARROW
        "zoom-in" -> PointerIcon.TYPE_ZOOM_IN
        "zoom-out" -> PointerIcon.TYPE_ZOOM_OUT
        else -> null
    }

    /** The words of an act's detail, as its label fills them in (DesktopPanel's actLabel). */
    data class Act(val direction: String, val amount: String, val keys: String, val seconds: String)

    fun act(action: String, detail: String): Act {
        val words = detail.split(" ")
        // The detail's last word is the seconds for hold_key: the keys before it may hold spaces.
        val cut = detail.lastIndexOf(' ')
        val hold = action == "hold_key" && cut >= 0
        return Act(words[0], words.getOrElse(1) { "" }, if (hold) detail.substring(0, cut) else detail, if (hold) detail.substring(cut + 1) else detail)
    }
}

/**
 * A touch screen used as a trackpad over the desktop's picture, and every scroll over it as wheel lines: read by
 * libinaba (internal/rules.Trackpad), which says what to send. One for each picture; given back with close.
 */
class Trackpad : AutoCloseable {
    private val pad = Libinaba.trackpadNew()

    override fun close() = Libinaba.trackpadFree(pad)

    /**
     * What the screen felt, as rules.TouchEvent (down, move, up, cancel or wheel; the fingers on it after; where they
     * are, between them, in dp, or for wheel how far it scrolled; seconds; the display's pixels to a dp of the picture,
     * and its size; where its pointer is), and the inputs libinaba makes of it.
     */
    fun feed(
        kind: String, fingers: Int, x: Float, y: Float, t: Double = 0.0, scale: Double = 1.0, width: Int = 0, height: Int = 0, cursor: Desktop.DesktopCursor? = null,
    ): List<Desktop.DesktopInput.Builder> {
        val e = JSONObject().put("kind", kind).put("fingers", fingers).put("x", x.toDouble()).put("y", y.toDouble()).put("t", t)
            .put("scale", scale).put("width", width).put("height", height)
        cursor?.let { e.put("cursor", JSONObject().put("x", it.x).put("y", it.y)) }
        val acts = JSONArray(Libinaba.trackpadFeed(pad, e.toString()))
        return (0 until acts.length()).mapNotNull { input(acts.getJSONObject(it)) }
    }

    private fun input(a: JSONObject): Desktop.DesktopInput.Builder? {
        val (x, y) = a.getDouble("x") to a.getDouble("y")
        val left = Desktop.DesktopButton.DESKTOP_BUTTON_LEFT
        val click = Desktop.DesktopClick.newBuilder().setX(x).setY(y).setCount(1).setButton(left)
        val b = Desktop.DesktopInput.newBuilder()
        return when (val act = a.getString("act")) {
            "move" -> b.setMove(Desktop.DesktopMove.newBuilder().setX(x).setY(y))
            "click" -> b.setClick(click.setCount(a.optInt("count", 1)).setButton(if (a.optString("button") == "right") Desktop.DesktopButton.DESKTOP_BUTTON_RIGHT else left))
            "down", "up" -> b.setClick(click.setAction(if (act == "down") Desktop.DesktopKey.Action.ACTION_DOWN else Desktop.DesktopKey.Action.ACTION_UP))
            "scroll" -> b.setScroll(Desktop.DesktopScroll.newBuilder().setX(x).setY(y).setDx(a.optInt("dx").toDouble()).setDy(a.optInt("dy").toDouble()))
            else -> null
        }
    }
}

/**
 * A look at the thread's desktop on the host: its displays and who has it, the picture of the one shown, and the
 * person's input to it. The web's DesktopPanel.tsx. thread_id goes with every call: with a headless desktop per project
 * or per thread, it says whose.
 */
class DesktopSession(
    private val desktop: DesktopServiceClient,
    private val threadId: String,
    private val scope: CoroutineScope,
    private val report: (String) -> Unit,
) {
    var state by mutableStateOf<Desktop.DesktopState?>(null)
        private set

    /** The module's settings, for keeping the screen awake from here; null where they cannot be read. */
    var settings by mutableStateOf<Desktop.DesktopSettings?>(null)
        private set

    /** The display picked, when there are several. */
    var picked by mutableStateOf<Int?>(null)
    var image by mutableStateOf<Bitmap?>(null)
        private set

    /**
     * The desktop's pointer, sent apart from the picture so it is drawn in its own shape, and its image, decoded once a
     * serial; null from a host or desktop that draws it into the picture.
     */
    var pointer by mutableStateOf<Desktop.DesktopCursor?>(null)
        private set
    var pointerImage by mutableStateOf<Pair<Long, Bitmap>?>(null)
        private set

    /** The picture's stream broke, and is being made again. */
    var dropped by mutableStateOf(false)
        private set
    var handing by mutableStateOf(false)
        private set

    /** This app holds the thread's driver seat; others watch. */
    var driving by mutableStateOf(false)

    val shown: Desktop.DesktopDisplay?
        get() = state?.displaysList?.let { all -> all.find { it.id == picked } ?: all.find { it.primary } ?: all.firstOrNull() }
    val mine get() = state?.control == Desktop.DesktopControl.DESKTOP_CONTROL_USER
    val agentHas get() = state?.control == Desktop.DesktopControl.DESKTOP_CONTROL_AGENT

    /** Input goes only while it is ours: given back, the desktop is the agents', and the host refuses the rest. */
    val acts get() = driving && mine

    /** Follows who has the desktop and its displays, coming back two seconds after the stream breaks. */
    suspend fun follow() {
        runCatching { desktop.getDesktopSettings(Desktop.GetDesktopSettingsRequest.getDefaultInstance()).getOrThrow() }.onSuccess { settings = it }
            .onFailure { if (it is CancellationException) throw it }
        val req = Desktop.WatchDesktopStateRequest.newBuilder().setThreadId(threadId).build()
        while (true) {
            val stream = desktop.watchDesktopState(emptyMap())
            try {
                stream.sendAndClose(req)
                for (s in stream.responseChannel()) state = s
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // Again below.
            } finally {
                stream.receiveClose()
            }
            delay(2000)
        }
    }

    /**
     * Follows a display's picture, coming back after the stream breaks or goes quiet: the host sends a frame without a
     * picture every few seconds when nothing changes, so a quarter of a minute without one is a dead connection.
     */
    suspend fun watch(displayId: Int) {
        var wait = 1000L
        val req = Desktop.DesktopCaptureStart.newBuilder().setDisplayId(displayId).setThreadId(threadId).setCursorApart(true).build()
        try {
            while (true) {
                val stream = desktop.watchDisplay(emptyMap())
                try {
                    stream.sendAndClose(req)
                    val frames = stream.responseChannel()
                    while (true) {
                        val frame = withTimeoutOrNull(15_000) { frames.receiveCatching() }?.getOrNull() ?: break
                        dropped = false
                        wait = 1000
                        if (frame.hasCursor()) {
                            val c = frame.cursor
                            pointer = c
                            if (!c.image.isEmpty) {
                                withContext(Dispatchers.Default) { c.image.toByteArray().let { BitmapFactory.decodeByteArray(it, 0, it.size) } }?.let { pointerImage = c.serial to it }
                            }
                        }
                        // One without a picture only says the stream is alive.
                        if (frame.data.isEmpty) continue
                        withContext(Dispatchers.Default) { frame.data.toByteArray().let { BitmapFactory.decodeByteArray(it, 0, it.size) } }?.let { image = it }
                    }
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    // Made again below, as a stream that ended is.
                } finally {
                    stream.receiveClose()
                }
                dropped = true
                delay(wait)
                wait = minOf(wait * 2, 30_000)
            }
        } finally {
            dropped = false
            image = null
            pointer = null
            pointerImage = null
        }
    }

    /** Takes the desktop for the person, or gives it back (to no one, for the agent to take by using it). */
    fun hand(to: Desktop.DesktopControl) {
        handing = true
        scope.launch {
            try {
                state = desktop.setDesktopControl(Desktop.SetDesktopControlRequest.newBuilder().setControl(to).setThreadId(threadId).build()).getOrThrow()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                report(Problem.describe(e))
            } finally {
                handing = false
            }
        }
    }

    fun toggleAwake() {
        val s = settings ?: return
        scope.launch {
            try {
                settings = desktop.saveDesktopSettings(s.toBuilder().setKeepAwake(!s.keepAwake).build()).getOrThrow()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                report(Problem.describe(e))
            }
        }
    }

    /** What waits to go: inputs are separate calls, sent one at a time so they reach the desktop in order. */
    private val queued = ArrayDeque<Desktop.DesktopInput>()
    private var sending = false

    /** Sends an input, given with its event alone, to the display shown. */
    fun send(input: Desktop.DesktopInput.Builder) {
        val display = shown ?: return
        if (!acts) return
        val next = input.setDisplayId(display.id).build()
        // A move takes the place of one still waiting, as a trackpad's come many a second.
        if (next.hasMove() && queued.lastOrNull()?.hasMove() == true) queued.removeLast()
        queued += next
        if (sending) return
        sending = true
        scope.launch {
            try {
                while (queued.isNotEmpty()) {
                    val req = Desktop.SendDesktopInputRequest.newBuilder().setInput(queued.removeFirst()).setThreadId(threadId).build()
                    try {
                        desktop.sendDesktopInput(req).getOrThrow()
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        report(Problem.describe(e))
                        queued.clear()
                    }
                }
            } finally {
                sending = false
            }
        }
    }

    fun click(x: Double, y: Double, button: Desktop.DesktopButton) =
        send(Desktop.DesktopInput.newBuilder().setClick(Desktop.DesktopClick.newBuilder().setX(x).setY(y).setButton(button).setCount(1)))

    fun drag(fromX: Double, fromY: Double, toX: Double, toY: Double) = send(
        Desktop.DesktopInput.newBuilder()
            .setDrag(Desktop.DesktopDrag.newBuilder().setFromX(fromX).setFromY(fromY).setToX(toX).setToY(toY).setButton(Desktop.DesktopButton.DESKTOP_BUTTON_LEFT)),
    )

    fun scroll(x: Double, y: Double, dx: Int, dy: Int) =
        send(Desktop.DesktopInput.newBuilder().setScroll(Desktop.DesktopScroll.newBuilder().setX(x).setY(y).setDx(dx.toDouble()).setDy(dy.toDouble())))

    fun move(x: Double, y: Double) = send(Desktop.DesktopInput.newBuilder().setMove(Desktop.DesktopMove.newBuilder().setX(x).setY(y)))

    fun key(key: Desktop.DesktopKey) = send(Desktop.DesktopInput.newBuilder().setKey(key))

    fun key(name: String, modifiers: List<String> = emptyList()) = key(Desktop.DesktopKey.newBuilder().setKey(name).addAllModifiers(modifiers).build())
}
