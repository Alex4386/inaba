package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Server
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ThreadMetaTest {
    @Test fun eventsSayWhatTheyChangeOnTheThread() {
        val t = Host.Thread.newBuilder().setLastSeq(1).build()
        val title: Host.Event.Builder.() -> Unit = { setThreadTitle(Host.ThreadTitle.newBuilder().setTitle("  Fix the build\nand more")) }
        val next = ThreadMeta.withEvents(t, listOf(ev(1, started), ev(2, started), ev(3, title), ev(4, tool("x", title = "Bash"))))
        assertEquals(Host.ThreadStatus.THREAD_STATUS_RUNNING, next.status)
        assertEquals("Fix the build", next.title)
        assertEquals("Bash", next.activity)
        assertEquals(4L, next.lastSeq)
        val named = t.toBuilder().setNamed(true).setTitle("mine").build()
        assertEquals("mine", ThreadMeta.withEvents(named, listOf(ev(2, title))).title)
        assertTrue(ThreadMeta.needsRead(listOf(ev(2, ended()))))
        assertFalse(ThreadMeta.needsRead(listOf(ev(2, tool("x", title = "a")))))
        // A task started or ended in the background: the tasks waited on are read, not carried.
        assertTrue(ThreadMeta.needsRead(listOf(ev(2) { setToolCall(Host.ToolCall.newBuilder().setId("x").setBackground("")) })))
        // A message queued from elsewhere is not in the event: the queue is read.
        assertTrue(ThreadMeta.needsRead(listOf(ev(2) { setQueueChanged(Host.QueueChanged.getDefaultInstance()) })))
    }

    @Test fun aLongTitleIsCut() {
        assertEquals(80, ThreadMeta.titleFrom("a".repeat(100)).length)
        assertEquals("a".repeat(80), ThreadMeta.titleFrom("a".repeat(80)))
    }

    @Test fun theSeatIsAnotherUsersOnlyWhenNoneOfMineHoldsIt() {
        fun r(driver: String, clients: List<String>, others: List<String> = emptyList()) = Server.HeartbeatResponse.newBuilder()
            .setDriver(driver).addAllClients(clients)
            .addPresent(Server.Presence.newBuilder().setUserId("them").setThreadId("t").addAllClients(others))
            .build()
        assertEquals(Seat(mine = true, taken = true, byAnotherUser = false, driver = "me"), Seat.of(r("me", listOf("me")), "me", "t", "u"))
        // My other tab.
        assertFalse(Seat.of(r("tab", listOf("me", "tab")), "me", "t", "u").byAnotherUser)
        // Theirs: among the thread's clients, and in their presence.
        assertTrue(Seat.of(r("x", listOf("me", "x"), others = listOf("x")), "me", "t", "u").byAnotherUser)
        // Not among the clients I can see.
        assertTrue(Seat.of(r("x", listOf("me")), "me", "t", "u").byAnotherUser)
        assertFalse(Seat.of(r("", listOf("me")), "me", "t", "u").taken)
    }
}
