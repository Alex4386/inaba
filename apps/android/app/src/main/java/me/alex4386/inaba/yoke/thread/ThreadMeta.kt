package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Server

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
