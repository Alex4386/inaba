package me.alex4386.inaba.yoke.thread

import inaba.v1.Host

/**
 * What a thread's driver does to its shell handed to the thread's agent (the web's ShareActions in terminal-share.tsx,
 * InabaKit's TerminalShareActions).
 */
class ShareActions(val hold: () -> Unit, val giveBack: () -> Unit, val stop: () -> Unit)

/** Who has a terminal shared with an agent, for its banner: its agent acting, its agent between turns, or the person who took it back. */
enum class ShareMode { AGENT, IDLE, PERSON }

/** Null while it is not shared, as a share that names no thread says. */
val Host.TerminalShare?.mode: ShareMode?
    get() = when {
        this == null || threadId.isEmpty() -> null
        holder == Host.TerminalHolder.TERMINAL_HOLDER_PERSON -> ShareMode.PERSON
        holder == Host.TerminalHolder.TERMINAL_HOLDER_AGENT -> ShareMode.AGENT
        else -> ShareMode.IDLE
    }
