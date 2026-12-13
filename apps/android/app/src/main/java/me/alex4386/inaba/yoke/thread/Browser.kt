package me.alex4386.inaba.yoke.thread

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.view.KeyEvent
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.connectrpc.getOrThrow
import inaba.v1.Browser
import inaba.v1.BrowserServiceClient
import java.util.IdentityHashMap
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import me.alex4386.inaba.yoke.Problem

/**
 * The rules of the thread's browser that need no browser to say: BrowserPane.swift's and Conversation.swift's, which
 * libinaba has no routine for.
 */
object BrowserRules {
    private val tool = Regex("(^|[^a-z])browser_[a-z]", RegexOption.IGNORE_CASE)
    private val signIn = Regex("(^|[^a-z])sign_in_mcp_server($|[^a-z_])", RegexOption.IGNORE_CASE)
    private val local = Regex("""^(localhost|\[[0-9a-f:]+\]|\d{1,3}(\.\d{1,3}){3})(:\d+)?(/|$)""", RegexOption.IGNORE_CASE)
    private val scheme = Regex("^[a-z][a-z0-9+.-]*://", RegexOption.IGNORE_CASE)

    /**
     * Whether a tool call's title names one of the browser's tools, or an MCP sign-in, however a provider titles it
     * (Conversation.isBrowserTool in Conversation.swift, the web's isBrowserTool).
     */
    fun isBrowserTool(title: String) = tool.containsMatchIn(title) || signIn.containsMatchIn(title)

    /**
     * The address as typed, to go to: a bare one is https, except on the host itself or a local network, where dev
     * servers speak plain http; null for nothing typed (BrowserSession.submit).
     */
    fun address(typed: String): String? {
        val t = typed.trim(' ')
        if (t.isEmpty()) return null
        if (scheme.containsMatchIn(t) || t.startsWith("about:")) return t
        return (if (local.containsMatchIn(t)) "http" else "https") + "://" + t
    }

    /** A tab's name: the page's title, else its address, else Untitled (null), for a page with neither. */
    fun title(page: Browser.BrowserPage): String? = page.title.ifEmpty { page.url.takeUnless { it.isEmpty() || it == "about:blank" } }

    /**
     * Puts an input with those waiting to go: a move takes the place of a move still waiting, and a scroll adds to one,
     * rather than queue behind it (BrowserSession.send).
     */
    fun queue(queued: MutableList<Browser.BrowserInputRequest>, next: Browser.BrowserInputRequest) {
        val waiting = queued.lastOrNull()
        if (next.hasMouse() && waiting?.hasMouse() == true && next.mouse.type == waiting.mouse.type) {
            if (next.mouse.type == "moved") {
                queued[queued.lastIndex] = next
                return
            }
            if (next.mouse.type == "wheel") {
                val sum = next.mouse.toBuilder().setDeltaX(waiting.mouse.deltaX + next.mouse.deltaX).setDeltaY(waiting.mouse.deltaY + next.mouse.deltaY)
                queued[queued.lastIndex] = next.toBuilder().setMouse(sum).build()
                return
            }
        }
        queued += next
    }

    /**
     * What the page is to be given for the typing field to read committed where the page was given given: how many
     * characters to take off its end with Backspace, and the text to type then (KeyCatcher.changed). A character
     * outside the basic plane is one, as it is to Backspace.
     */
    fun typed(given: String, committed: String): Pair<Int, String> {
        var same = given.commonPrefixWith(committed).length
        if (same > 0 && given[same - 1].isHighSurrogate()) same--
        return given.codePointCount(same, given.length) to committed.substring(same)
    }

    /** Keys that act without typing, by the name and Windows key code CDP needs to act on them (KeyCatcher.acting). */
    private val acting = mapOf(
        KeyEvent.KEYCODE_TAB to ("Tab" to 9), KeyEvent.KEYCODE_ESCAPE to ("Escape" to 27), KeyEvent.KEYCODE_PAGE_UP to ("PageUp" to 33),
        KeyEvent.KEYCODE_PAGE_DOWN to ("PageDown" to 34), KeyEvent.KEYCODE_MOVE_END to ("End" to 35), KeyEvent.KEYCODE_MOVE_HOME to ("Home" to 36),
        KeyEvent.KEYCODE_DPAD_LEFT to ("ArrowLeft" to 37), KeyEvent.KEYCODE_DPAD_UP to ("ArrowUp" to 38), KeyEvent.KEYCODE_DPAD_RIGHT to ("ArrowRight" to 39),
        KeyEvent.KEYCODE_DPAD_DOWN to ("ArrowDown" to 40), KeyEvent.KEYCODE_FORWARD_DEL to ("Delete" to 46),
    )

    /** Shortcuts headless Chrome only follows as editing commands (KeyCatcher.shortcuts). Paste is not here: it brings this device's clipboard. */
    private val shortcuts = mapOf('a' to "selectAll", 'c' to "copy", 'x' to "cut", 'z' to "undo", 'y' to "redo")

    /**
     * A keyboard's acting key or shortcut, for the page rather than the typing field; null for a key that types
     * (KeyCatcher.pageKey). keyCode is Android's.
     */
    fun pageKey(keyCode: Int, alt: Boolean, ctrl: Boolean, meta: Boolean, shift: Boolean, down: Boolean): Browser.KeyInput? {
        val input = Browser.KeyInput.newBuilder().setType(if (down) "down" else "up")
            .setModifiers((if (alt) 1 else 0) or (if (ctrl) 2 else 0) or (if (meta) 4 else 0) or (if (shift) 8 else 0))
        acting[keyCode]?.let { (key, code) -> return input.setKey(key).setCode(key).setKeyCode(code).build() }
        if (!(ctrl || meta) || keyCode !in KeyEvent.KEYCODE_A..KeyEvent.KEYCODE_Z) return null
        val letter = 'a' + (keyCode - KeyEvent.KEYCODE_A)
        val command = shortcuts[letter] ?: return null
        input.setKey(letter.toString()).setCode("Key${letter.uppercaseChar()}").setKeyCode(letter.uppercaseChar().code)
        if (down) input.addCommands(if (command == "undo" && shift) "redo" else command)
        return input.build()
    }

    /**
     * Whether the host's word on a thread's browser says that thread's agent has just taken it: it has it now, and had
     * not in the word before; the first word heard counts, for someone who arrives while the agent browses (the web's
     * agentTookBrowser, Conversation.followBrowser in Conversation.swift).
     */
    fun agentTook(prev: Browser.BrowserState?, next: Browser.BrowserState, threadId: String): Boolean {
        val has = { s: Browser.BrowserState? -> s?.control == Browser.BrowserControl.BROWSER_CONTROL_AGENT && s?.agentThread == threadId }
        return has(next) && !has(prev)
    }

    enum class Keyboard { RAISE, LOWER, KEEP }

    /**
     * What the keyboard does after a tap or a key's release, by whether the host says a text field on the page then has
     * focus (null from a host that does not say): up for a tap that focused one, or any tap for such a host, as before
     * it could say; down once none has focus if it came up by itself (auto), not if raised from the page's menu
     * (PageScreenView.keyboardFollows in BrowserPane.swift). Never down with a hardware keyboard attached: the catcher
     * that goes with it is what takes that keyboard's keys, Tab to a button and Enter on it included.
     */
    fun keyboard(editing: Boolean?, auto: Boolean, tap: Boolean, hardware: Boolean = false): Keyboard = when {
        tap && editing != false -> Keyboard.RAISE
        editing == false && auto && !hardware -> Keyboard.LOWER
        else -> Keyboard.KEEP
    }

    /**
     * How far the page is lifted for the keyboard, in the page view's pixels: enough for the place tapped and a margin
     * under it to show over the keyboard's top; none without a keyboard or a tap (BrowserKeyboard.lift in BrowserPane.swift).
     */
    fun lift(tapped: Float?, keyboardTop: Float?, margin: Float): Float =
        if (tapped == null || keyboardTop == null) 0f else maxOf(0f, tapped + margin - keyboardTop)

    /** A key pressed and let go, as the two inputs it is (KeyCatcher.key); text is what the press types. */
    fun stroke(key: String, keyCode: Int, text: String = ""): List<Browser.BrowserInputRequest> = listOf("down", "up").map { type ->
        Browser.BrowserInputRequest.newBuilder()
            .setKey(Browser.KeyInput.newBuilder().setType(type).setKey(key).setCode(key).setKeyCode(keyCode).setText(if (type == "down") text else "")).build()
    }
}

/**
 * One look at a thread's browser on the host: its pages, the page shown and its picture, who has it, and what goes to
 * it. BrowserSession in BrowserPane.swift. It lives with the thread's screen, so the tab shown outlasts a rotation
 * and the panel being closed; what follows the browser (follow, watch) runs only while the panel is on screen.
 */
class BrowserSession(
    private val browser: BrowserServiceClient,
    private val threadId: String,
    private val scope: CoroutineScope,
    private val report: (String) -> Unit,
) {
    var pages by mutableStateOf(emptyList<Browser.BrowserPage>())
        private set

    /** A tab asked for from the thread's menu, or "new": taken up at the next look at the browser. */
    private var wanted: String? = null
    var pageId by mutableStateOf("")
        private set
    var image by mutableStateOf<Bitmap?>(null)
        private set

    /** The page's viewport in CSS pixels, which input is aimed in. */
    var viewportWidth by mutableStateOf(0.0)
        private set
    var viewportHeight by mutableStateOf(0.0)
        private set
    var address by mutableStateOf("")

    /** The address is being typed: frames leave it alone. */
    var editing = false
    var control by mutableStateOf(Browser.BrowserControl.BROWSER_CONTROL_UNSPECIFIED)
        private set
    var agentCursor by mutableStateOf<Browser.AgentCursor?>(null)
        private set

    /** The pointer's shape where the mouse last went on the page, as a CSS keyword; empty from a host before it. */
    var shape by mutableStateOf("")
        private set
    var dialog by mutableStateOf<Browser.PageDialog?>(null)
        private set
    var error by mutableStateOf<String?>(null)
        private set

    /** The picture's stream broke, and is being made again. */
    var dropped by mutableStateOf(false)
        private set
    var navigating by mutableStateOf(false)
        private set

    /** Where the page can go in its history; null from a host that does not say. */
    var canGoBack by mutableStateOf<Boolean?>(null)
        private set
    var canGoForward by mutableStateOf<Boolean?>(null)
        private set
    var handing by mutableStateOf(false)
        private set

    /** The page's sound is played: off until turned on, for watchers as well as the driver. */
    var sound by mutableStateOf(false)
        private set
    private var player: PcmPlayer? = null

    /** Turns the page's sound on or off; the picture's stream starts again, asking for it or not. */
    fun sound(on: Boolean) {
        if (on == sound) return
        player?.close()
        player = if (on) PcmPlayer(scope) else null
        sound = on
    }

    /** This app holds the thread's driver seat: the window takes its size, and its hands are on the page. Others watch. */
    var driving by mutableStateOf(false)

    val page get() = pages.find { it.id == pageId }
    val agentHas get() = control == Browser.BrowserControl.BROWSER_CONTROL_AGENT

    /**
     * Clicks, keys, navigation and the window's size go to the page: while the agent has it, it would refuse them, but
     * for a page's developer tools, which stay the person's.
     */
    val acts get() = driving && (!agentHas || page?.devtools == true)

    /** Pokes follow to look at once, as the host tells of a change (listed). */
    private val poke = Channel<Unit>(Channel.CONFLATED)

    /**
     * Looks at the browser's pages whenever the host tells of a change, and every few seconds, as the agent opens and
     * closes them on its own (an older host tells nothing).
     */
    suspend fun follow() {
        while (true) {
            refresh()
            withTimeoutOrNull(3000) { poke.receive() }
        }
    }

    /**
     * The browser's pages and who has it, as the host told them (Conversation.followBrowser): the menu lists them at
     * once, whether the browser is on screen or not, and a browser on screen looks again, to keep its page one that is
     * there. Not while a page is being opened or closed here, whose answer the list may not have caught up with.
     */
    fun listed(state: Browser.BrowserState) {
        if (!navigating) {
            pages = state.pagesList
            control = state.control
        }
        poke.trySend(Unit)
    }

    /** Shows a tab the thread's menu picked, or a new one for "new", once the browser is looked at. */
    fun want(tab: String) {
        wanted = tab
        scope.launch { refresh() }
    }

    private var claiming = false

    /**
     * Starts the browser if it is not running, and keeps the page shown one that is there: the newest when none is, or,
     * for the driver, a blank one opened for it.
     */
    suspend fun refresh() {
        try {
            val state = browser.openBrowser(Browser.OpenBrowserRequest.newBuilder().setThreadId(threadId).build()).getOrThrow()
            error = null
            pages = state.pagesList
            control = state.control
            wanted?.let { w ->
                wanted = null
                if (w == "new") {
                    claiming = true
                    return go(url = "about:blank", newPage = true)
                }
                if (pages.any { it.id == w }) select(w)
            }
            if (page == null) select(pages.lastOrNull()?.id.orEmpty())
            // Only the driver opens one, so watchers do not each open one.
            if (pageId.isEmpty() && driving && !claiming) {
                claiming = true
                go(url = "about:blank", newPage = true)
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = Problem.describe(e)
        }
    }

    fun select(id: String) {
        if (id == pageId) return
        pageId = id
        image = null
        dialog = null
        agentCursor = null
    }

    /**
     * Follows the page shown, coming back after the stream breaks or goes quiet: the host sends a frame without a
     * picture every few seconds when nothing changes, so a quarter of a minute without one is a dead connection.
     * width and height are the room the picture has, in pixels; density is how many of them a CSS pixel takes.
     */
    suspend fun watch(width: Int, height: Int, density: Float, desktop: Boolean) {
        if (pageId.isEmpty() || width < 1 || height < 1) return
        val page = pageId
        var wait = 1000L
        try {
            while (true) {
                val req = Browser.WatchPageRequest.newBuilder().setThreadId(threadId).setPageId(page).setMaxWidth(width).setAudio(sound).apply {
                    // A watcher leaves the window at the driver's size, and everyone leaves it at the agent's while it works.
                    if (acts) {
                        if (desktop) setWindowWidth(1280).setWindowHeight(800) else setWindowWidth((width / density).toInt()).setWindowHeight((height / density).toInt())
                    }
                }.build()
                val stream = browser.watchPage(emptyMap())
                try {
                    stream.sendAndClose(req)
                    val frames = stream.responseChannel()
                    while (true) {
                        val frame = withTimeoutOrNull(15_000) { frames.receiveCatching() }?.getOrNull() ?: break
                        dropped = false
                        wait = 1000
                        // Sound comes many times a second, and says nothing new of the rest.
                        if (frame.hasAudio()) player?.play(frame.audio) else take(frame)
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
                refresh()
                if (pageId != page) return
            }
        } finally {
            dropped = false
        }
    }

    private suspend fun take(frame: Browser.PageFrame) {
        control = frame.control
        agentCursor = if (frame.hasAgentCursor()) frame.agentCursor else null
        shape = frame.cursor
        dialog = if (frame.hasDialog()) frame.dialog else null
        // One without a picture only says who has the browser now.
        if (frame.jpeg.isEmpty) return
        val picture = withContext(Dispatchers.Default) { frame.jpeg.toByteArray().let { BitmapFactory.decodeByteArray(it, 0, it.size) } } ?: return
        image = picture
        viewportWidth = frame.viewportWidth
        viewportHeight = frame.viewportHeight
        if (!editing) address = frame.url
        canGoBack = if (frame.hasCanGoBack()) frame.canGoBack else null
        canGoForward = if (frame.hasCanGoForward()) frame.canGoForward else null
        // The tab's name follows the page between looks.
        pages = pages.map { if (it.id == frame.pageId) it.toBuilder().setUrl(frame.url).setTitle(frame.title).build() else it }
    }

    // What the person does

    /**
     * Goes to an address, or back, forward, reload or close; or opens a new page, or the page's developer tools, which
     * is then shown.
     */
    fun go(url: String = "", action: String = "", newPage: Boolean = false) {
        navigating = true
        val req = Browser.NavigateRequest.newBuilder().setThreadId(threadId).setPageId(if (newPage) "" else pageId).setUrl(url).setAction(action).setNewPage(newPage).build()
        scope.launch {
            try {
                val state = browser.navigate(req).getOrThrow()
                pages = state.pagesList
                if (newPage || action == "devtools") select(state.opened.ifEmpty { pages.lastOrNull()?.id.orEmpty() })
                if (page == null) select(pages.lastOrNull()?.id.orEmpty())
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                report(Problem.describe(e))
            } finally {
                navigating = false
                claiming = false
            }
        }
    }

    /** Goes to the address as typed. */
    fun submit() {
        BrowserRules.address(address)?.let { go(url = it) }
    }

    /** Takes the browser from the agent, or gives it back (to no one, for the agent to take by using it). */
    fun hand(to: Browser.BrowserControl) {
        handing = true
        scope.launch {
            try {
                control = browser.setBrowserControl(Browser.SetBrowserControlRequest.newBuilder().setThreadId(threadId).setControl(to).build()).getOrThrow().control
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                report(Problem.describe(e))
            } finally {
                handing = false
            }
        }
    }

    fun answer(accept: Boolean, text: String) {
        val req = Browser.AnswerDialogRequest.newBuilder().setThreadId(threadId).setPageId(pageId).setAccept(accept).setPromptText(text).build()
        dialog = null
        scope.launch {
            try {
                browser.answerDialog(req).getOrThrow()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                report(Problem.describe(e))
            }
        }
    }

    // Input

    /** What waits to go: inputs are separate calls, sent one at a time so they reach the page in order. */
    private val queued = ArrayList<Browser.BrowserInputRequest>()
    private var sending = false

    /** What to do with the host's answer to an input waiting, by the input itself: a release, which is never joined. */
    private val answers = IdentityHashMap<Browser.BrowserInputRequest, (Boolean?) -> Unit>()

    /**
     * Sends an input, given as a request with its event alone, to the page shown. then hears whether a text field has
     * focus after it, null when the host does not say.
     */
    fun send(event: Browser.BrowserInputRequest, then: ((Boolean?) -> Unit)? = null) {
        if (!acts || pageId.isEmpty()) return
        BrowserRules.queue(queued, event)
        if (then != null) answers[event] = then
        if (sending) return
        sending = true
        scope.launch {
            try {
                while (queued.isNotEmpty()) {
                    val next = queued.removeAt(0)
                    val heard = answers.remove(next)
                    val req = next.toBuilder().setThreadId(threadId).setPageId(pageId).build()
                    val res = runCatching { browser.input(req).getOrThrow() }.onFailure { if (it is CancellationException) throw it }.getOrNull()
                    heard?.invoke(res?.takeIf { it.hasEditing() }?.editing)
                }
            } finally {
                sending = false
            }
        }
    }

    fun text(text: String) = send(Browser.BrowserInputRequest.newBuilder().setText(text).build())

    /**
     * A mouse event at a point of the page, in its CSS pixels. buttons are those held, as MouseEvent.buttons has them.
     * then hears, after a release, whether a text field has focus.
     */
    fun mouse(type: String, x: Double, y: Double, buttons: Int = 0, deltaX: Double = 0.0, deltaY: Double = 0.0, then: ((Boolean?) -> Unit)? = null) {
        val m = Browser.MouseInput.newBuilder().setType(type).setX(x).setY(y).setButtons(buttons).setDeltaX(deltaX).setDeltaY(deltaY)
        when (type) {
            "pressed", "released" -> m.setButton("left").setClicks(1)
            "moved" -> m.setButton(if (buttons and 1 != 0) "left" else "")
        }
        send(Browser.BrowserInputRequest.newBuilder().setMouse(m).build(), then)
    }
}
