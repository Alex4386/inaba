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
    fun aThreadsStateIsTheHostsPhase() {
        fun state(b: Host.Thread.Builder.() -> Unit) = TurnState.of(Host.Thread.newBuilder().apply(b).build())
        // The host's phase and its start, whatever the row would say: the app keeps no clock of its own.
        val since = com.google.protobuf.Timestamp.newBuilder().setSeconds(1_765_000_000).setNanos(250_000_000).build()
        val waiting = state { status = Host.ThreadStatus.THREAD_STATUS_RUNNING; phase = TurnState.WAITING; phaseSince = since }
        assertEquals(TurnState.WAITING, waiting?.phase)
        assertEquals(1_765_000_000_250L, waiting?.at)
        // No start from the host: no time, never now.
        assertEquals(0L, state { phase = TurnState.WORKING }?.at)
        // An older host says no phase, and the app does not guess one.
        assertEquals(null, state { status = Host.ThreadStatus.THREAD_STATUS_RUNNING })
    }

    @Test
    fun noStartShowsNoTimer() {
        val untimed = LiveLook.of(TurnState(TurnState.WORKING, 0))
        assertEquals(false, untimed.timer)
        assertEquals(LiveLook.NO_TIME, untimed.chip)
        assertEquals("1/2", LiveLook.of(TurnState(TurnState.WAITING, 0, 1, 2)).chip)
        assertEquals(null, LiveLook.of(TurnState(TurnState.NEEDS_YOU, 0)).chip)
    }

    @Test
    fun aPushedStateReplacesOnlyAnOlderOneOfATurnGoingOn() {
        val pushed = TurnState(TurnState.WORKING, 1000, sent = 20)
        assertEquals(true, pushed.replaces(false, 10, 0))
        // One held up on the way, after a later one came.
        assertEquals(false, pushed.replaces(false, 20, 0))
        assertEquals(false, pushed.replaces(false, 30, 0))
        // An ended turn comes back by the app's own read alone.
        assertEquals(false, pushed.replaces(true, 10, 0))
        assertEquals(false, TurnState(TurnState.DONE, 1000, sent = 40).replaces(true, 10, 0))
        // A countdown shown in place of the end is no end: what the host does next replaces it.
        assertEquals(true, pushed.replaces(false, 10, 0))
        // The connection's states carry no stamp, and come in order.
        assertEquals(true, TurnState(TurnState.WAITING, 1000).replaces(false, 30, 0))
        // The turn before's end, retried after the app posted a new turn (stamp 0, followed at 5.5 s): older than it.
        assertEquals(false, TurnState(TurnState.DONE, 4000, sent = 50).replaces(false, 0, 5500))
        // The shown turn's own end, in the second it was followed.
        assertEquals(true, TurnState(TurnState.DONE, 5000, sent = 50).replaces(false, 0, 5500))
    }

    @Test
    fun theThreadsTitleGoesOnOneLine() {
        assertEquals("a b", TurnState.of(Host.Thread.newBuilder().setPhase(TurnState.DONE).setTitle(" a\n b").build())?.title)
    }

    @Test
    fun aPlannedResumeOrSendCountsDownInPlaceOfTheEnd() {
        val resume = TurnState(TurnState.FAILED, 1000, planned = TurnState.RESUME, until = 5000)
        assertEquals(false, resume.ended)
        assertEquals(LiveLook(R.string.quota_exceeded, null, null, timer = false, stop = false, progress = false, countdown = true), LiveLook.of(resume))
        val send = TurnState(TurnState.DONE, 1000, activity = "Run the tests", planned = TurnState.CONTINUE, until = 5000)
        assertEquals("Run the tests", LiveLook.of(send).text)
        assertEquals(true, TurnState(TurnState.DONE, 1000).ended)
        // From the thread, as the host's thread.state tells it: a resume first.
        val at = com.google.protobuf.Timestamp.newBuilder().setSeconds(9).build()
        val th = TurnState.of(Host.Thread.newBuilder().setPhase(TurnState.DONE).setContinueAt(at).setContinueText("next").build())
        assertEquals(Triple(TurnState.CONTINUE, 9000L, "next"), th?.let { Triple(it.planned, it.until, it.activity) })
    }
}
