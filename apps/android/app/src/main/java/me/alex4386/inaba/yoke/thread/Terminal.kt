package me.alex4386.inaba.yoke.thread

import inaba.v1.Terminal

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

    companion object {
        private val NAMES = listOf("black", "red", "green", "yellow", "blue", "magenta", "cyan", "white")

        // Terminal.app's, which SwiftTerm draws with (darkANSI in TerminalPane.swift).
        private val DARK_ANSI = listOf(
            0x000000, 0xc23621, 0x25bc24, 0xadad27, 0x492ee1, 0xd338d3, 0x33bbc8, 0xcbcccd,
            0x818383, 0xfc391f, 0x31e722, 0xeaec23, 0x5833ff, 0xf935f8, 0x14f0f0, 0xe9ebeb,
        )

        // The web's light terminal's (web/src/Terminal.tsx; lightANSI in TerminalPane.swift): the dark one's yellow, cyan and white are unreadable on white.
        private val LIGHT_ANSI = listOf(
            0x24292f, 0xcf222e, 0x116329, 0x7d4e00, 0x0969da, 0x8250df, 0x1b7c83, 0x6e7781,
            0x57606a, 0xa40e26, 0x1a7f37, 0x633c01, 0x218bff, 0xa475f9, 0x3192aa, 0x8c959f,
        )

        /** The background, the text and the 16 ANSI colors, light or dark, as xterm.js names them in its theme (TerminalSession.paint). */
        fun palette(dark: Boolean): Map<String, String> = buildMap {
            val (background, foreground) = if (dark) "#0b0b0d" to "#ffffff" else "#ffffff" to "#1f2328"
            put("background", background)
            put("foreground", foreground)
            put("cursor", foreground)
            put("cursorAccent", background)
            if (!dark) put("selectionBackground", "#0969da33")
            (if (dark) DARK_ANSI else LIGHT_ANSI).forEachIndexed { i, hex ->
                put(if (i < 8) NAMES[i] else "bright" + NAMES[i - 8].replaceFirstChar { it.uppercase() }, "#%06x".format(hex))
            }
        }

        /** A palette as the JSON object the terminal's page takes. Its names and colors need no escaping. */
        fun json(palette: Map<String, String>): String = palette.entries.joinToString(",", "{", "}") { "\"${it.key}\":\"${it.value}\"" }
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
 * What a key sends with Ctrl held, for the Ctrl of the row over the keyboard: a letter or one of @ [ \ ] ^ _ its
 * control character, space NUL, ? DEL; anything else as it is. SwiftTerm's own accessory does this on iOS.
 */
fun withCtrl(typed: String): String {
    val c = typed.singleOrNull() ?: return typed
    return when (c) {
        ' ' -> "\u0000"
        '?' -> "\u007f"
        in 'a'..'z', in '@'..'_' -> (c.code and 0x1f).toChar().toString()
        else -> typed
    }
}

/** What a host's terminal is called: the name someone gave it, else the title its shell set, else its folder (HostTerminals.name). */
val Terminal.HostTerminal.shown: String get() = name.ifEmpty { title.ifEmpty { cwd } }
