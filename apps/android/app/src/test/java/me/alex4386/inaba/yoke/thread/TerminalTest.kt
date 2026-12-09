package me.alex4386.inaba.yoke.thread

import inaba.v1.Terminal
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
        assertEquals("#0b0b0d", dark["background"])
        assertEquals("#000000", dark["black"])
        assertEquals("#e9ebeb", dark["brightWhite"])
        val light = TerminalTheme.palette(false)
        assertEquals("#1f2328", light["foreground"])
        assertEquals("#7d4e00", light["yellow"])
        assertEquals("#57606a", light["brightBlack"])
        assertEquals(21, light.size)
        assertEquals("""{"a":"#000000","b":"#ffffff"}""", TerminalTheme.json(linkedMapOf("a" to "#000000", "b" to "#ffffff")))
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
    fun ctrlMakesControlCharacters() {
        assertEquals("\u0003", withCtrl("c"))
        assertEquals("\u0003", withCtrl("C"))
        assertEquals("\u001b", withCtrl("["))
        assertEquals("\u0000", withCtrl(" "))
        assertEquals("\u007f", withCtrl("?"))
        assertEquals("1", withCtrl("1"))
        assertEquals("ab", withCtrl("ab"))
    }

    @Test
    fun hostTerminalIsCalledByNameThenTitleThenFolder() {
        val t = Terminal.HostTerminal.newBuilder().setCwd("/home/me")
        assertEquals("/home/me", t.build().shown)
        assertEquals("vim", t.setTitle("vim").build().shown)
        assertEquals("build", t.setName("build").build().shown)
    }
}
