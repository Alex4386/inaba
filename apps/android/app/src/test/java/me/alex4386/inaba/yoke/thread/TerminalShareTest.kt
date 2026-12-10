package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TerminalShareTest {
    private fun share(thread: String, holder: Host.TerminalHolder) = Host.TerminalShare.newBuilder().setThreadId(thread).setHolder(holder).build()

    @Test
    fun theBannerSaysWhoHasIt() {
        assertNull((null as Host.TerminalShare?).mode)
        // A host says "not shared" with a share that names no thread.
        assertNull(share("", Host.TerminalHolder.TERMINAL_HOLDER_AGENT).mode)
        assertEquals(ShareMode.AGENT, share("t", Host.TerminalHolder.TERMINAL_HOLDER_AGENT).mode)
        assertEquals(ShareMode.IDLE, share("t", Host.TerminalHolder.TERMINAL_HOLDER_UNSPECIFIED).mode)
        assertEquals(ShareMode.PERSON, share("t", Host.TerminalHolder.TERMINAL_HOLDER_PERSON).mode)
    }

    @Test
    fun onlyConversationsAreOfferedLatestFirst() {
        fun thread(id: String, at: Long, mode: Host.ThreadMode = Host.ThreadMode.THREAD_MODE_STRUCTURED, archived: Boolean = false) =
            Host.Thread.newBuilder().setId(id).setMode(mode).setUpdatedAt(Timestamp.newBuilder().setSeconds(at)).apply { if (archived) putLabels("archived", "1") }.build()
        val threads = listOf(thread("old", 1), thread("new", 3), thread("tui", 4, Host.ThreadMode.THREAD_MODE_TERMINAL), thread("away", 5, archived = true), thread("me", 6))
        assertEquals(listOf("new", "old"), shareable(threads, except = "me").map { it.id })
    }
}
