package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Server

/** A thread kept current from its own event stream: InabaKit's ThreadMeta.swift (web/src/lib/thread-meta.ts). */
object ThreadMeta {
    /** The host's titleFrom: a title is its first line, cut short at 80 code points. */
    fun titleFrom(text: String): String {
        val line = text.trim().substringBefore('\n')
        val n = line.codePointCount(0, line.length)
        return if (n > 80) line.substring(0, line.offsetByCodePoints(0, 79)) + "…" else line
    }

    /** What an event changes on its thread, as the host's own bookkeeping does; false when it changes nothing kept here. */
    fun change(t: Host.Thread.Builder, e: Host.Event): Boolean {
        when (e.payloadCase) {
            Host.Event.PayloadCase.OPTIONS_CHANGED -> t.clearOptions().addAllOptions(e.optionsChanged.optionsList)
            Host.Event.PayloadCase.COMMANDS_CHANGED -> t.clearCommands().addAllCommands(e.commandsChanged.commandsList)
            Host.Event.PayloadCase.USAGE_CHANGED -> t.setUsage(e.usageChanged.usage)
            Host.Event.PayloadCase.LAYOUT_CHANGED -> t.setLayout(e.layoutChanged.layout)
            Host.Event.PayloadCase.MODE_CHANGED -> t.setMode(e.modeChanged.mode)
            Host.Event.PayloadCase.PROVIDER_CHANGED -> t.setProvider(e.providerChanged.provider)
            Host.Event.PayloadCase.THREAD_TITLE -> {
                // Someone's own name for the thread stays.
                val title = titleFrom(e.threadTitle.title)
                if (t.named || title.isEmpty()) return false
                t.setTitle(title)
            }
            Host.Event.PayloadCase.TURN_STARTED -> t.setStatus(Host.ThreadStatus.THREAD_STATUS_RUNNING).setActivity("").setLastTurnFailed(false)
            Host.Event.PayloadCase.TURN_ENDED ->
                t.setStatus(Host.ThreadStatus.THREAD_STATUS_IDLE).setActivity("").setLastTurnFailed(e.turnEnded.error.isNotEmpty())
            Host.Event.PayloadCase.PERMISSION_REQUEST, Host.Event.PayloadCase.FORM_REQUEST -> t.setStatus(Host.ThreadStatus.THREAD_STATUS_WAITING)
            Host.Event.PayloadCase.PERMISSION_RESOLVED -> {
                if (t.status != Host.ThreadStatus.THREAD_STATUS_WAITING) return false
                t.setStatus(Host.ThreadStatus.THREAD_STATUS_RUNNING)
            }
            Host.Event.PayloadCase.TOOL_CALL -> {
                if (e.toolCall.title.isEmpty()) return false
                t.setActivity(e.toolCall.title)
            }
            else -> return false
        }
        return true
    }

    /** The thread with the events after its lastSeq applied. */
    fun withEvents(thread: Host.Thread, events: List<Host.Event>): Host.Thread {
        val next = thread.toBuilder()
        for (e in events) {
            if (e.seq > next.lastSeq && change(next, e)) next.lastSeq = e.seq
        }
        return next.build()
    }

    /** Whether the thread has to be read again for what events change but do not carry: the queue, background tasks, a rewind. */
    fun needsRead(events: List<Host.Event>): Boolean = events.any {
        when (it.payloadCase) {
            Host.Event.PayloadCase.USER_MESSAGE, Host.Event.PayloadCase.TURN_ENDED, Host.Event.PayloadCase.REWOUND,
            Host.Event.PayloadCase.PROVIDER_CHANGED, Host.Event.PayloadCase.QUEUE_CHANGED -> true
            Host.Event.PayloadCase.TOOL_CALL -> it.toolCall.agentsCount > 0 || it.toolCall.hasBackground()
            else -> false
        }
    }
}

/** What a thread is doing now, or how it was left (InabaKit's Workspace.swift). */
sealed interface ThreadState {
    data object Asks : ThreadState
    data class Working(val what: String) : ThreadState
    data class Waiting(val what: String, val more: Int) : ThreadState
    data class Background(val n: Int) : ThreadState
    data object Failed : ThreadState
    data object InTerminal : ThreadState
    data object Done : ThreadState
    data object NotStarted : ThreadState
}

/** In a turn, or with background agents or tasks it waits on still running after it. */
val Host.Thread.isWorking: Boolean
    get() = status == Host.ThreadStatus.THREAD_STATUS_RUNNING || backgroundAgents > 0 || waitingForCount > 0

/** The last turn ended in an error; a new turn clears it. */
val Host.Thread.hasFailed: Boolean get() = status == Host.ThreadStatus.THREAD_STATUS_IDLE && lastTurnFailed

// Labels are on when set to anything, as the web UI reads them.
val Host.Thread.isPinned: Boolean get() = labelsMap["pinned"].orEmpty().isNotEmpty()
val Host.Thread.isArchived: Boolean get() = labelsMap["archived"].orEmpty().isNotEmpty()

val Host.Thread.state: ThreadState
    get() = when {
        status == Host.ThreadStatus.THREAD_STATUS_WAITING -> ThreadState.Asks
        status == Host.ThreadStatus.THREAD_STATUS_RUNNING -> ThreadState.Working(activity)
        // What it waits on rather than done: the agent goes on once the task ends.
        waitingForCount > 0 -> ThreadState.Waiting(waitingForList[0], waitingForCount - 1)
        backgroundAgents > 0 -> ThreadState.Background(backgroundAgents)
        hasFailed -> ThreadState.Failed
        mode == Host.ThreadMode.THREAD_MODE_TERMINAL -> ThreadState.InTerminal
        activitySeq > 0 -> ThreadState.Done
        else -> ThreadState.NotStarted
    }

/** A thread's driver seat as presence says it (InabaKit's Seat.swift). */
data class Seat(val mine: Boolean, val taken: Boolean, val byAnotherUser: Boolean, val driver: String) {
    /** A free seat or one's own is anyone's, another user's only for those the server says take seats. */
    fun mayTake(takesSeats: Boolean) = !byAnotherUser || takesSeats

    companion object {
        fun of(r: Server.HeartbeatResponse, client: String, thread: String, me: String?): Seat {
            val people = r.presentList.filter { it.userId != me }
            // Another user's, unless the driver is one of this account's own clients, as heldByOther in the web's presence.tsx.
            val other = r.driver.isNotEmpty() && r.driver != client &&
                (r.driver !in r.clientsList || people.any { it.threadId == thread && r.driver in it.clientsList })
            return Seat(mine = r.driver == client, taken = r.driver.isNotEmpty(), byAnotherUser = other, driver = r.driver)
        }
    }
}
