package me.alex4386.inaba.yoke.thread

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import inaba.v1.Terminal
import org.connectbot.terminal.ModifierManager

/**
 * The terminals' colors, in Settings: as the app is (the default), the system, or always light or dark, as the web's
 * (TerminalTheme in TerminalPane.swift). The key is what iOS and the web keep each by.
 */
enum class TerminalTheme(val key: String) {
    GLOBAL("global"), SYSTEM("system"), LIGHT("light"), DARK("dark");

    /** Whether terminals are dark, given whether the app and the system are. */
    fun dark(app: Boolean, system: Boolean): Boolean = when (this) {
        GLOBAL -> app
        SYSTEM -> system
        LIGHT -> false
        DARK -> true
    }

    /** The background, the text and the 16 ANSI colors of a terminal, each as ARGB, as the terminal's emulator takes them. */
    class Palette(val background: Int, val foreground: Int, val ansi: IntArray)

    companion object {
        // Terminal.app's, which SwiftTerm draws with (darkANSI in TerminalPane.swift).
        private val DARK_ANSI = intArrayOf(
            0x000000, 0xc23621, 0x25bc24, 0xadad27, 0x492ee1, 0xd338d3, 0x33bbc8, 0xcbcccd,
            0x818383, 0xfc391f, 0x31e722, 0xeaec23, 0x5833ff, 0xf935f8, 0x14f0f0, 0xe9ebeb,
        )

        // The web's light terminal's (web/src/Terminal.tsx; lightANSI in TerminalPane.swift): the dark one's yellow, cyan and white are unreadable on white.
        private val LIGHT_ANSI = intArrayOf(
            0x24292f, 0xcf222e, 0x116329, 0x7d4e00, 0x0969da, 0x8250df, 0x1b7c83, 0x6e7781,
            0x57606a, 0xa40e26, 0x1a7f37, 0x633c01, 0x218bff, 0xa475f9, 0x3192aa, 0x8c959f,
        )

        private fun opaque(rgb: Int) = rgb or 0xff000000.toInt()

        /** The web's terminal colors, light or dark, so the two look alike. */
        fun palette(dark: Boolean) = Palette(
            background = opaque(if (dark) 0x0b0b0d else 0xffffff),
            foreground = opaque(if (dark) 0xffffff else 0x1f2328),
            ansi = IntArray(16) { opaque((if (dark) DARK_ANSI else LIGHT_ANSI)[it]) },
        )
    }
}

/** What waits to go to a terminal's process, in the order made (TerminalSession's queued calls in TerminalPane.swift). */
class TerminalQueue {
    sealed interface Call
    class Data(val bytes: ByteArray) : Call
    data class Size(val cols: Int, val rows: Int) : Call

    private val calls = ArrayDeque<Call>()

    /** Keys typed together go as one write, so a slow link costs a round trip per burst; of sizes in a row only the last counts. */
    fun add(call: Call) {
        val last = calls.lastOrNull()
        when {
            last is Data && call is Data -> calls[calls.lastIndex] = Data(last.bytes + call.bytes)
            last is Size && call is Size -> calls[calls.lastIndex] = call
            else -> calls.addLast(call)
        }
    }

    fun next(): Call? = calls.removeFirstOrNull()
    fun clear() = calls.clear()
}

/**
 * The Ctrl of the row of keys over the keyboard: down, it goes with the next key, typed or of the row, and lets go
 * after it. The terminal's emulator makes the control character, and ctrlKey the ones it does not.
 */
class TerminalModifiers : ModifierManager {
    var ctrl by mutableStateOf(false)

    override fun isCtrlActive() = ctrl
    override fun isAltActive() = false
    override fun isShiftActive() = false
    override fun clearTransients() {
        ctrl = false
    }

    /** The modifiers for a key of the row, as the emulator counts them (libvterm's VTERM_MOD_CTRL), used up by it. */
    fun take(): Int = (if (ctrl) CTRL else 0).also { clearTransients() }

    private companion object {
        const val CTRL = 4
    }
}

private val CTRL_KEY = Regex("\u001b\\[(\\d+);5u")

/**
 * What a key with Ctrl sends, given what the emulator made of it. libvterm makes the control character of a to z (but
 * i, j and m) and of \ ] ^ _ alone, and of any other key a CSI u sequence (ESC [ code ; 5 u), which a shell does not
 * read: Ctrl with [ would type "91;5u" where Escape was meant, and Ctrl with C under Caps Lock would not interrupt.
 * Those become the control character too, and a key that has none goes as it is.
 */
fun ctrlKey(sent: ByteArray): ByteArray {
    val code = CTRL_KEY.matchEntire(String(sent, Charsets.ISO_8859_1))?.groupValues?.get(1)?.toIntOrNull() ?: return sent
    return when (code) {
        '?'.code -> byteArrayOf(0x7f)
        in '@'.code..'_'.code, in 'a'.code..'z'.code -> byteArrayOf((code and 0x1f).toByte())
        else -> if (Character.isValidCodePoint(code)) String(Character.toChars(code)).toByteArray() else sent
    }
}

/** What a host's terminal is called: the name someone gave it, else the title its shell set, else its folder (HostTerminals.name). */
val Terminal.HostTerminal.shown: String get() = name.ifEmpty { title.ifEmpty { cwd } }

/** How a host's terminals are ordered, kept for every host, as iOS keeps it (TerminalSort). */
enum class TerminalSort {
    OLDEST, NEWEST, NAME;

    fun sorted(list: List<Terminal.HostTerminal>): List<Terminal.HostTerminal> = when (this) {
        // The host lists them oldest first.
        OLDEST -> list
        NEWEST -> list.reversed()
        NAME -> list.sortedWith { a, b -> compareNames(a.shown, b.shown) }
    }
}
