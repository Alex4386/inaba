package me.alex4386.inaba.yoke.thread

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
}
