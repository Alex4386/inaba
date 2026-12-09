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
    fun aThreadsStateIsItsTurnsPhase() {
        fun phase(b: Host.Thread.Builder.() -> Unit) = TurnState.of(Host.Thread.newBuilder().apply(b).build(), 0).phase
        assertEquals(TurnState.NEEDS_YOU, phase { status = Host.ThreadStatus.THREAD_STATUS_WAITING })
        assertEquals(TurnState.WORKING, phase { status = Host.ThreadStatus.THREAD_STATUS_RUNNING })
        assertEquals(TurnState.WAITING, phase { status = Host.ThreadStatus.THREAD_STATUS_IDLE; backgroundAgents = 1; backgroundAgentsTotal = 2 })
        assertEquals(TurnState.FAILED, phase { status = Host.ThreadStatus.THREAD_STATUS_IDLE; lastTurnFailed = true })
        assertEquals(TurnState.DONE, phase { status = Host.ThreadStatus.THREAD_STATUS_IDLE; activitySeq = 3 })
    }
}
