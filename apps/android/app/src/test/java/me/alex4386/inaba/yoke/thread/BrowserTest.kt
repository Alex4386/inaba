package me.alex4386.inaba.yoke.thread

import android.view.KeyEvent
import inaba.v1.Browser
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class BrowserTest {
    @Test
    fun aBrowserToolIsToldByItsTitle() {
        assertTrue(BrowserRules.isBrowserTool("browser_navigate"))
        assertTrue(BrowserRules.isBrowserTool("mcp__playwright__Browser_click"))
        assertTrue(BrowserRules.isBrowserTool("inaba: sign_in_mcp_server"))
        assertFalse(BrowserRules.isBrowserTool("webbrowser_open"))
        assertFalse(BrowserRules.isBrowserTool("Bash: open the browser"))
        assertFalse(BrowserRules.isBrowserTool("sign_in_mcp_server_later"))
    }

    @Test
    fun aBareAddressIsHttpsButOnALocalNetwork() {
        assertNull(BrowserRules.address("  "))
        assertEquals("https://example.com/a", BrowserRules.address(" example.com/a "))
        assertEquals("http://localhost:5173", BrowserRules.address("localhost:5173"))
        assertEquals("http://192.168.0.4/x", BrowserRules.address("192.168.0.4/x"))
        assertEquals("http://[::1]:8080", BrowserRules.address("[::1]:8080"))
        assertEquals("https://localhost.example.com", BrowserRules.address("localhost.example.com"))
        assertEquals("HTTP://a.b", BrowserRules.address("HTTP://a.b"))
        assertEquals("about:blank", BrowserRules.address("about:blank"))
    }

    @Test
    fun aTabIsNamedByItsTitleThenItsAddress() {
        val page = Browser.BrowserPage.newBuilder()
        assertNull(BrowserRules.title(page.build()))
        assertNull(BrowserRules.title(page.setUrl("about:blank").build()))
        assertEquals("https://a.b", BrowserRules.title(page.setUrl("https://a.b").build()))
        assertEquals("A", BrowserRules.title(page.setTitle("A").build()))
    }

    private fun mouse(type: String, x: Double = 0.0, dy: Double = 0.0) =
        Browser.BrowserInputRequest.newBuilder().setMouse(Browser.MouseInput.newBuilder().setType(type).setX(x).setDeltaY(dy)).build()

    @Test
    fun movesAndScrollsJoinTheOneWaiting() {
        val queued = ArrayList<Browser.BrowserInputRequest>()
        BrowserRules.queue(queued, mouse("moved", x = 1.0))
        BrowserRules.queue(queued, mouse("moved", x = 2.0))
        assertEquals(listOf(2.0), queued.map { it.mouse.x })
        BrowserRules.queue(queued, mouse("wheel", x = 3.0, dy = 5.0))
        BrowserRules.queue(queued, mouse("wheel", x = 4.0, dy = 7.0))
        assertEquals(2, queued.size)
        assertEquals(12.0, queued[1].mouse.deltaY, 0.0)
        assertEquals(4.0, queued[1].mouse.x, 0.0)
        // Presses each go, and a move after one is its own.
        BrowserRules.queue(queued, mouse("pressed"))
        BrowserRules.queue(queued, mouse("pressed"))
        BrowserRules.queue(queued, mouse("moved"))
        BrowserRules.queue(queued, Browser.BrowserInputRequest.newBuilder().setText("a").build())
        BrowserRules.queue(queued, mouse("moved"))
        assertEquals(7, queued.size)
    }

    @Test
    fun whatTheKeyboardEditedReachesThePageAsBackspacesAndText() {
        assertEquals(0 to "b", BrowserRules.typed("a", "ab"))
        assertEquals(1 to "", BrowserRules.typed("ab", "a"))
        // A correction: the word's end goes, and the new one is typed.
        assertEquals(2 to "e ", BrowserRules.typed("tha", "te "))
        assertEquals(0 to "", BrowserRules.typed("same", "same"))
        // One Backspace takes an emoji, both halves of it.
        assertEquals(1 to "😁", BrowserRules.typed("😀", "😁"))
    }

    @Test
    fun actingKeysAndShortcutsGoToThePage() {
        val tab = BrowserRules.pageKey(KeyEvent.KEYCODE_TAB, alt = false, ctrl = false, meta = false, shift = true, down = true)!!
        assertEquals(listOf("down", "Tab", "Tab", 9, 8), listOf(tab.type, tab.key, tab.code, tab.keyCode, tab.modifiers))
        val all = BrowserRules.pageKey(KeyEvent.KEYCODE_A, alt = false, ctrl = true, meta = false, shift = false, down = true)!!
        assertEquals(listOf("a", "KeyA", 65, 2, listOf("selectAll")), listOf(all.key, all.code, all.keyCode, all.modifiers, all.commandsList))
        val redo = BrowserRules.pageKey(KeyEvent.KEYCODE_Z, alt = false, ctrl = false, meta = true, shift = true, down = true)!!
        assertEquals(listOf("redo"), redo.commandsList)
        // The release names no command.
        assertTrue(BrowserRules.pageKey(KeyEvent.KEYCODE_Z, alt = false, ctrl = true, meta = false, shift = false, down = false)!!.commandsList.isEmpty())
        // A letter alone types, and paste is this device's clipboard.
        assertNull(BrowserRules.pageKey(KeyEvent.KEYCODE_A, alt = false, ctrl = false, meta = false, shift = false, down = true))
        assertNull(BrowserRules.pageKey(KeyEvent.KEYCODE_V, alt = false, ctrl = true, meta = false, shift = false, down = true))
        val enter = BrowserRules.stroke("Enter", 13, "\r")
        assertEquals(listOf("down" to "\r", "up" to ""), enter.map { it.key.type to it.key.text })
    }

    @Test
    fun theKeyboardComesUpOnlyForATextFieldTapped() {
        assertEquals(BrowserRules.Keyboard.RAISE, BrowserRules.keyboard(editing = true, auto = false, tap = true))
        assertEquals(BrowserRules.Keyboard.KEEP, BrowserRules.keyboard(editing = false, auto = false, tap = true))
        // Up by itself, it goes once focus leaves a field, by a tap or a key (Enter sending a form).
        assertEquals(BrowserRules.Keyboard.LOWER, BrowserRules.keyboard(editing = false, auto = true, tap = true))
        assertEquals(BrowserRules.Keyboard.LOWER, BrowserRules.keyboard(editing = false, auto = true, tap = false))
        assertEquals(BrowserRules.Keyboard.KEEP, BrowserRules.keyboard(editing = true, auto = true, tap = false))
        // A host that does not say: every tap, as before it could.
        assertEquals(BrowserRules.Keyboard.RAISE, BrowserRules.keyboard(editing = null, auto = false, tap = true))
        assertEquals(BrowserRules.Keyboard.KEEP, BrowserRules.keyboard(editing = null, auto = true, tap = false))
        // With a hardware keyboard, the catcher keeps its keys: Tab off a field, or a tap elsewhere, leaves it up.
        assertEquals(BrowserRules.Keyboard.KEEP, BrowserRules.keyboard(editing = false, auto = true, tap = false, hardware = true))
        assertEquals(BrowserRules.Keyboard.KEEP, BrowserRules.keyboard(editing = false, auto = true, tap = true, hardware = true))
    }

    @Test
    fun thePageIsLiftedSoTheTapShowsOverTheKeyboard() {
        assertEquals(0f, BrowserRules.lift(tapped = 100f, keyboardTop = null, margin = 24f))
        assertEquals(0f, BrowserRules.lift(tapped = null, keyboardTop = 500f, margin = 24f))
        assertEquals(0f, BrowserRules.lift(tapped = 100f, keyboardTop = 500f, margin = 24f))
        assertEquals(124f, BrowserRules.lift(tapped = 600f, keyboardTop = 500f, margin = 24f))
    }

    @Test
    fun theAgentTakingTheThreadsBrowserIsSeenOnce() {
        fun st(control: Browser.BrowserControl, thread: String = "") = Browser.BrowserState.newBuilder().setControl(control).setAgentThread(thread).build()
        val mine = st(Browser.BrowserControl.BROWSER_CONTROL_AGENT, "t")
        assertTrue(BrowserRules.agentTook(null, mine, "t"))
        assertTrue(BrowserRules.agentTook(st(Browser.BrowserControl.BROWSER_CONTROL_UNSPECIFIED), mine, "t"))
        assertTrue(BrowserRules.agentTook(st(Browser.BrowserControl.BROWSER_CONTROL_AGENT, "other"), mine, "t"))
        assertFalse(BrowserRules.agentTook(mine, mine, "t"))
        assertFalse(BrowserRules.agentTook(null, st(Browser.BrowserControl.BROWSER_CONTROL_AGENT, "other"), "t"))
        assertFalse(BrowserRules.agentTook(null, st(Browser.BrowserControl.BROWSER_CONTROL_USER), "t"))
    }
}
