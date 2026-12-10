package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import inaba.v1.Host
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.connectbot.terminal.TerminalEmulatorFactory

/**
 * The terminals a screen's model keeps, by a key of its own, and the scope they run in: one opened stays, with what it
 * has drawn, through a rotation and a visit to another screen, until it is closed or the model goes.
 */
class TerminalSessions<T : AutoCloseable>(val scope: CoroutineScope) : AutoCloseable {
    private val open = HashMap<String, T>()

    /** Counts restarts, so a screen showing one that is to start again makes the next. */
    var runs by mutableIntStateOf(0)
        private set

    fun session(key: String, make: () -> T): T = open.getOrPut(key, make)

    /** Lets go of a terminal that ended for good, or whose screen is leaving: a screen still showing it keeps it until it goes. */
    fun close(key: String) {
        open.remove(key)?.close()
    }

    /** Lets go of a terminal that is to be attached anew, which the screen showing it then does. */
    fun restart(key: String) {
        close(key)
        runs++
    }

    override fun close() {
        open.values.forEach { it.close() }
        open.clear()
    }
}

/**
 * One attachment to a terminal and its screen: attaches, follows the output, attaches again after a break, and sends
 * keys and sizes in the order made (TerminalSession in TerminalPane.swift). The screen is ConnectBot's terminal
 * emulator (termlib, over libvterm), which needs no view: ui/TerminalPane.kt draws it. All of it on the main thread.
 */
class TerminalSession(
    private val io: TerminalIO,
    private val scope: CoroutineScope,
    private val exitedText: String,
    private val notSentText: String,
    onCopy: (String) -> Unit,
) : AutoCloseable {
    /** The Ctrl of the row of keys. */
    val modifiers = TerminalModifiers()

    // What the emulator gives back comes on the main thread: keys and a program's answers, the size its view laid it
    // out at, and what a program copies (OSC 52), as a terminal app on a computer would take it.
    val emulator = TerminalEmulatorFactory.create(onKeyboardInput = ::send, onResize = { onSize() }, onClipboardCopy = onCopy, autoDetectUrls = true)

    var attached by mutableStateOf(false)
        private set

    /** The process is gone: what is typed after has nowhere to go. */
    var exited by mutableStateOf(false)
        private set

    /**
     * Whether it is shared with a thread's agent, and who has it, as the stream last said: one naming no thread is not
     * shared; null is a host from before sharing, or a terminal that cannot be shared.
     */
    var share by mutableStateOf<Host.TerminalShare?>(null)
        private set

    /** Watching, the driver's rows and columns as the output last said them, which the screen is drawn at. */
    var driver by mutableStateOf<Pair<Int, Int>?>(null)
        private set

    /** Someone else drives: nothing goes to the process. Taking over gives the process this screen's size. */
    var watching = true
        set(v) {
            if (field == v) return
            field = v
            if (v) return queue.clear()
            driver = null
            // Its view lays it out at its own size again and says so; the size goes now too, as one that fits already is not said.
            if (attached && !exited) resize()
        }

    /** Its view has laid it out once: before that there is no size to attach at. */
    private val laid = CompletableDeferred<Unit>()

    /** The size the process was last given, as columns and rows. */
    private var sent: Pair<Int, Int>? = null
    private val queue = TerminalQueue()
    private var sending = false

    /** When input last failed, so a burst of lost keys leaves one marker rather than one each. */
    private var failed = 0L
    private var closed = false
    private var views = 0
    private var following: Job? = null
    private var leaving: Job? = null

    private val size get() = emulator.dimensions.let { it.columns to it.rows }

    /** Its screen is in front: follows the terminal, unless it already does. */
    fun shown() {
        leaving?.cancel()
        // After the exit, attaching again would start a shell over unasked.
        if (following?.isActive != true && !exited && !closed) following = scope.launch { follow() }
    }

    /**
     * Its screen went: the stream stops, but not at once, so a rotation does not break it. Back in front later it
     * attaches again, which replays the recent output.
     */
    fun hidden() {
        leaving?.cancel()
        if (closed) return
        leaving = scope.launch {
            delay(LINGER)
            following?.cancel()
        }
    }

    /** Stops following. The emulator goes once no view draws it, as it may not be closed under one. */
    override fun close() {
        closed = true
        leaving?.cancel()
        following?.cancel()
        if (views == 0) emulator.close()
    }

    /** A view draws the emulator, from now until the action returned is run. */
    fun drawn(): () -> Unit {
        views++
        return {
            views--
            if (closed && views == 0) emulator.close()
        }
    }

    fun paint(palette: TerminalTheme.Palette) {
        if (!closed) emulator.applyColorScheme(palette.ansi, palette.foreground, palette.background)
    }

    /** A key of the row over the keyboard, by libvterm's number for it; the emulator sends a cursor key as the program asked for them. */
    fun key(key: Int) {
        if (!closed) emulator.dispatchKey(modifiers.take(), key)
    }

    fun type(char: Char) {
        if (!closed) emulator.dispatchCharacter(modifiers.take(), char.code)
    }

    /** Typed in as a paste: bracketed where the program asked for that. */
    fun paste(text: String) {
        if (!closed && text.isNotEmpty()) emulator.pasteText(text)
    }

    private fun write(bytes: ByteArray) {
        if (!closed && bytes.isNotEmpty()) emulator.writeInput(bytes)
    }

    private fun note(text: String) = write("\r\n\u001b[2m[$text]\u001b[0m\r\n".toByteArray())

    private fun onSize() {
        laid.complete(Unit)
        // While attaching the size goes once output flows; after the exit, nowhere; a watcher's is the driver's, not its own.
        // The emulator says its size again when only its pixels changed, as on each frame of the keyboard's way up: the process hears of columns and rows alone.
        if (attached && !exited && !watching && size != sent) resize()
    }

    private fun resize() {
        val now = size
        sent = now
        enqueue(TerminalQueue.Size(now.first, now.second))
    }

    private fun send(bytes: ByteArray) {
        if (!exited) enqueue(TerminalQueue.Data(ctrlKey(bytes)))
    }

    private fun enqueue(call: TerminalQueue.Call) {
        if (watching || closed) return
        queue.add(call)
        if (sending) return
        sending = true
        scope.launch {
            try {
                while (true) {
                    // Only keys that were lost are said: a size refused is no input.
                    val ok = when (val next = queue.next() ?: break) {
                        is TerminalQueue.Data -> io.write(next.bytes) == TerminalIO.Sent.OK
                        is TerminalQueue.Size -> {
                            io.resize(next.cols, next.rows)
                            true
                        }
                    }
                    val now = System.currentTimeMillis()
                    if (!ok && now - failed > 2000) {
                        failed = now
                        note(notSentText)
                    }
                }
            } finally {
                sending = false
            }
        }
    }

    /** Follows the terminal until the process exits or the screen goes, attaching again after each break. */
    private suspend fun follow() {
        var wait = 1000L
        // A screen not laid out has no size to give: the program starts at the width it is seen at.
        laid.await()
        while (true) {
            attached = false
            var first = true
            val now = size
            // A watcher gives no size (0 by 0), so the process keeps the driver's; one that takes over before output flows still gives its own.
            sent = if (watching) null else now
            var ended = io.attach(if (watching) 0 else now.first, if (watching) 0 else now.second) { out ->
                // A chunk already read may still come after the close.
                if (closed) return@attach
                if (out.hasShare()) share = out.share
                // Each attach replays the recent output, which takes the place of what was drawn; that stays until it comes.
                if (first) write(RESET)
                first = false
                // A watcher draws at the driver's size, as each chunk says it, as the web's does: before the chunk, which was written for it.
                if (watching && out.cols > 0 && out.rows > 0 && driver != out.rows to out.cols) {
                    driver = out.rows to out.cols
                    emulator.resize(out.rows, out.cols)
                }
                write(out.data.toByteArray())
                // Laid out again while attaching: the process takes the size as it is now.
                if (!attached && !watching && size != sent) resize()
                attached = true
                wait = 1000
            }
            // A stream can also end cleanly when only the connection went; the process is gone only if the host says
            // so of it. Asking sizes the terminal, which a watcher does not do: to it, as to the web's, a clean end is the exit.
            if (ended && !watching) ended = size.let { io.resize(it.first, it.second) } == TerminalIO.Sent.GONE
            if (ended) {
                attached = true
                exited = true
                // Its share ends with it, though the stream may close before saying so.
                if (share != null) share = Host.TerminalShare.getDefaultInstance()
                note(exitedText)
                return
            }
            delay(wait)
            wait = minOf(wait * 2, 30_000)
        }
    }

    private companion object {
        /** A full reset, and the scrollback with it (RIS, then ED 3). */
        val RESET = "\u001bc\u001b[3J".toByteArray()

        /** How long the stream outlives its screen: longer than a rotation takes. */
        const val LINGER = 3_000L
    }
}
