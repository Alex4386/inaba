package me.alex4386.inaba.yoke.thread

import inaba.v1.Terminal
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class TerminalTest {
    @Test
    fun themeFollowsWhatItIsSetTo() {
        assertTrue(TerminalTheme.GLOBAL.dark(app = true, system = false))
        assertTrue(TerminalTheme.SYSTEM.dark(app = false, system = true))
        assertTrue(!TerminalTheme.LIGHT.dark(app = true, system = true))
        assertTrue(TerminalTheme.DARK.dark(app = false, system = false))
    }

    @Test
    fun palettesAreTheSwiftOnes() {
        val dark = TerminalTheme.palette(true)
        assertEquals(0xff0b0b0d.toInt(), dark.background)
        assertEquals(0xffffffff.toInt(), dark.foreground)
        assertEquals(0xff000000.toInt(), dark.ansi[0])
        assertEquals(0xffe9ebeb.toInt(), dark.ansi[15])
        val light = TerminalTheme.palette(false)
        assertEquals(0xffffffff.toInt(), light.background)
        assertEquals(0xff1f2328.toInt(), light.foreground)
        assertEquals(0xff7d4e00.toInt(), light.ansi[3])
        assertEquals(0xff57606a.toInt(), light.ansi[8])
        assertEquals(16, light.ansi.size)
    }

    @Test
    fun queueJoinsKeysAndKeepsTheLastSize() {
        val q = TerminalQueue()
        q.add(TerminalQueue.Data("a".toByteArray()))
        q.add(TerminalQueue.Data("b".toByteArray()))
        q.add(TerminalQueue.Size(80, 24))
        q.add(TerminalQueue.Size(100, 30))
        q.add(TerminalQueue.Data("c".toByteArray()))
        assertEquals("ab", String((q.next() as TerminalQueue.Data).bytes))
        assertEquals(TerminalQueue.Size(100, 30), q.next())
        assertEquals("c", String((q.next() as TerminalQueue.Data).bytes))
        assertNull(q.next())
    }

    @Test
    fun ctrlGoesWithOneKeyThenLetsGo() {
        val m = TerminalModifiers()
        assertEquals(0, m.take())
        m.ctrl = true
        assertTrue(m.isCtrlActive())
        assertEquals(4, m.take())
        assertTrue(!m.isCtrlActive())
        assertEquals(0, m.take())
        // A key typed on the keyboard uses it up too, as the terminal says once it has sent it.
        m.ctrl = true
        m.clearTransients()
        assertTrue(!m.ctrl)
        assertTrue(!m.isAltActive() && !m.isShiftActive())
    }

    @Test
    fun sessionsKeepATerminalUntilItIsClosed() {
        val made = mutableListOf<String>()
        val closed = mutableListOf<String>()
        val sessions = TerminalSessions<AutoCloseable>(CoroutineScope(Job()))
        val make = { key: String -> { made += key; AutoCloseable { closed += key } } }
        val first = sessions.session("a", make("a"))
        assertTrue(first === sessions.session("a", make("a")))
        sessions.session("b", make("b"))
        assertEquals(listOf("a", "b"), made)
        // Started again, the screen showing it is told; ended for good, it is not, so it does not make another.
        sessions.restart("a")
        assertEquals(listOf("a"), closed)
        assertEquals(1, sessions.runs)
        assertTrue(first !== sessions.session("a", make("a")))
        sessions.close("b")
        sessions.close("none")
        assertEquals(1, sessions.runs)
        assertEquals(listOf("a", "b"), closed)
        sessions.session("b", make("b"))
        sessions.close()
        assertEquals(listOf("a", "a", "b", "b"), closed.sorted())
    }

    @Test
    fun hostTerminalIsCalledByNameThenTitleThenFolder() {
        val t = Terminal.HostTerminal.newBuilder().setCwd("/home/me")
        assertEquals("/home/me", t.build().shown)
        assertEquals("vim", t.setTitle("vim").build().shown)
        assertEquals("build", t.setName("build").build().shown)
    }
}
