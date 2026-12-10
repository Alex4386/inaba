package me.alex4386.inaba.yoke.notify

import inaba.v1.Host
import me.alex4386.inaba.yoke.R
import org.junit.Assert.assertEquals
import org.junit.Test

class LiveLookTest {
    private fun look(phase: String, running: Int = 0, total: Int = 0) = LiveLook.of(TurnState(phase, 1000, running, total))

    @Test
    fun phasesAreTheThreadListsWords() {
        assertEquals(LiveLook(R.string.working, null, null, timer = true, stop = true, progress = true), look(TurnState.WORKING))
        assertEquals(LiveLook(R.string.live_waiting, null, null, timer = true, stop = false, progress = true), look(TurnState.WAITING))
        assertEquals(LiveLook(R.string.needs_you, null, null, timer = false, stop = false, progress = false), look(TurnState.NEEDS_YOU))
        assertEquals(LiveLook(R.string.state_done, null, null, timer = false, stop = false, progress = false), look(TurnState.DONE))
        assertEquals(LiveLook(R.string.state_failed, null, null, timer = false, stop = false, progress = false), look(TurnState.FAILED))
    }

    @Test
    fun runningAgentsShowFinishedOfAll() {
        // 1 of 4 running: 3 finished.
        assertEquals(LiveLook(R.string.live_agents, 3 to 4, "3/4", timer = true, stop = true, progress = true), look(TurnState.WORKING, 1, 4))
        assertEquals("0/2", look(TurnState.WAITING, 2, 2).chip)
        // Needs you always says so; counts a host gets wrong, or none running, are not shown.
        assertEquals(R.string.needs_you, look(TurnState.NEEDS_YOU, 1, 4).words)
        assertEquals(null, look(TurnState.WORKING, 5, 4).agents)
        assertEquals(null, look(TurnState.WORKING, 0, 4).chip)
    }

    @Test
    fun whatTheAgentIsDoingTakesTheWordsPlace() {
        fun doing(phase: String, running: Int = 0, total: Int = 0) = LiveLook.of(TurnState(phase, 1000, running, total, "Bash: go test")).text
        assertEquals("Bash: go test", doing(TurnState.WORKING))
        assertEquals("Bash: go test", doing(TurnState.WAITING))
        // Needs you and the end say so; running agents' counts go first.
        assertEquals(null, doing(TurnState.NEEDS_YOU))
        assertEquals(null, doing(TurnState.DONE))
        assertEquals(null, doing(TurnState.WORKING, 1, 4))
        assertEquals(null, look(TurnState.WORKING).text)
        // The app's own, from the thread, goes on one line and short, as the server's does.
        assertEquals("Bash: cat <<EOF a EOF", TurnState.oneLine("Bash: cat <<EOF\n  a\nEOF"))
        assertEquals(100, TurnState.oneLine("x".repeat(5000)).length)
    }

    @Test
    fun aThreadsStateIsItsTurnsPhase() {
        fun phase(b: Host.Thread.Builder.() -> Unit) = TurnState.of(Host.Thread.newBuilder().apply(b).build(), 0).phase
        assertEquals(TurnState.NEEDS_YOU, phase { status = Host.ThreadStatus.THREAD_STATUS_WAITING })
        assertEquals(TurnState.WORKING, phase { status = Host.ThreadStatus.THREAD_STATUS_RUNNING })
        assertEquals(TurnState.WAITING, phase { status = Host.ThreadStatus.THREAD_STATUS_IDLE; backgroundAgents = 1; backgroundAgentsTotal = 2 })
        assertEquals(TurnState.FAILED, phase { status = Host.ThreadStatus.THREAD_STATUS_IDLE; lastTurnFailed = true })
        assertEquals(TurnState.DONE, phase { status = Host.ThreadStatus.THREAD_STATUS_IDLE; activitySeq = 3 })
    }

    @Test
    fun aPushedStateReplacesOnlyAnOlderOneOfATurnGoingOn() {
        val pushed = TurnState(TurnState.WORKING, 1000, sent = 20)
        assertEquals(true, pushed.replaces(TurnState.WORKING, 10, 0))
        // One held up on the way, after a later one came.
        assertEquals(false, pushed.replaces(TurnState.NEEDS_YOU, 20, 0))
        assertEquals(false, pushed.replaces(TurnState.WAITING, 30, 0))
        // An ended turn comes back by the app's own read alone.
        assertEquals(false, pushed.replaces(TurnState.DONE, 10, 0))
        assertEquals(false, TurnState(TurnState.DONE, 1000, sent = 40).replaces(TurnState.FAILED, 10, 0))
        // The connection's states carry no stamp, and come in order.
        assertEquals(true, TurnState(TurnState.WAITING, 1000).replaces(TurnState.WORKING, 30, 0))
        // The turn before's end, retried after the app posted a new turn (stamp 0, begun at 5.5 s): older than it.
        assertEquals(false, TurnState(TurnState.DONE, 4000, sent = 50).replaces(TurnState.WORKING, 0, 5500))
        // The shown turn's own end, in the second it began.
        assertEquals(true, TurnState(TurnState.DONE, 5000, sent = 50).replaces(TurnState.WORKING, 0, 5500))
    }

    @Test
    fun theThreadsTitleGoesOnOneLine() {
        assertEquals("a b", TurnState.of(Host.Thread.newBuilder().setTitle(" a\n b").build(), 0).title)
    }
}
