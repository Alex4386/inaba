package me.alex4386.inaba.yoke.thread

import inaba.v1.Host

/**
 * What a shared terminal's owner does to its share: the host's calls for a host terminal or a thread's shell (the
 * web's ShareActions in terminal-share.tsx, InabaKit's TerminalShareActions).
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

/** How many of a host's threads are offered to share with, the latest first, as the web's picker. */
private const val MAX_SHAREABLE = 50

/** The threads a terminal can be shared with: ones whose agent holds a conversation, as the tools are its; not except. */
fun shareable(threads: List<Host.Thread>?, except: String? = null): List<Host.Thread> =
    threads.orEmpty().filter { !it.isArchived && it.mode == Host.ThreadMode.THREAD_MODE_STRUCTURED && it.id != except }
        .sortedByDescending { it.lastActive }.take(MAX_SHAREABLE)
