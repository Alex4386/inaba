package me.alex4386.inaba.yoke.thread

import android.view.KeyEvent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** DesktopRules: the web's DesktopPanel.tsx rules for placing input on the display and naming keys. */
class DesktopTest {
    @Test
    fun aRemotePointerIsTheSizeItIsOnThePictureButNotASpeck() {
        // A Retina Mac's 64-pixel arrow on a picture at half size; a 32-pixel pointer of a 4K screen in a small view.
        assertEquals(0.5f, DesktopRules.pointerScale(64, 0.5f, 16f), 0.001f)
        assertEquals(0.5f, DesktopRules.pointerScale(32, 0.1f, 16f), 0.001f)
    }

    @Test
    fun cssKeywordsAreTheSystemsPointers() {
        assertEquals(android.view.PointerIcon.TYPE_TEXT, DesktopRules.pointerType("text"))
        assertEquals(android.view.PointerIcon.TYPE_HORIZONTAL_DOUBLE_ARROW, DesktopRules.pointerType("col-resize"))
        assertEquals(android.view.PointerIcon.TYPE_NULL, DesktopRules.pointerType("none"))
        assertNull(DesktopRules.pointerType("an-app's-own"))
    }

    @Test
    fun aPointOfTheViewIsInTheDisplaysPixelsClampedToIt() {
        // A 1920-pixel display drawn 480 wide from 100 in.
        assertEquals(960.0, DesktopRules.pixel(340f, 100f, 480f, 1920), 0.001)
        assertEquals(0.0, DesktopRules.pixel(40f, 100f, 480f, 1920), 0.001)
        assertEquals(1920.0, DesktopRules.pixel(900f, 100f, 480f, 1920), 0.001)
        assertEquals(0.0, DesktopRules.pixel(5f, 0f, 0f, 1920), 0.001)
    }

    @Test
    fun namedKeysGoWithWhatIsHeldAndCharactersOnlyAsChords() {
        val enter = DesktopRules.key(KeyEvent.KEYCODE_ENTER, shift = false, ctrl = false, alt = false, meta = false)!!
        assertEquals("Enter", enter.key)
        assertTrue(enter.modifiersList.isEmpty())
        val left = DesktopRules.key(KeyEvent.KEYCODE_DPAD_LEFT, shift = true, ctrl = true, alt = false, meta = false)!!
        assertEquals("ArrowLeft", left.key)
        assertEquals(listOf("Shift", "Control"), left.modifiersList)
        assertEquals("F12", DesktopRules.key(KeyEvent.KEYCODE_F12, false, false, false, false)!!.key)
        assertNull(DesktopRules.key(KeyEvent.KEYCODE_A, shift = true, ctrl = false, alt = false, meta = false))
        val copy = DesktopRules.key(KeyEvent.KEYCODE_C, shift = false, ctrl = true, alt = false, meta = false)!!
        assertEquals("c", copy.key)
        assertEquals(listOf("Control"), copy.modifiersList)
        assertEquals("Space", DesktopRules.key(KeyEvent.KEYCODE_SPACE, false, false, false, true)!!.key)
    }

    @Test
    fun typingWithHeldModifiersIsAKey() {
        assertEquals("hello", DesktopRules.typed("hello", emptyList()).type.text)
        val chord = DesktopRules.typed("T", listOf("Control"))
        assertTrue(chord.hasKey())
        assertEquals("t", chord.key.key)
        assertEquals(listOf("Shift", "Control"), chord.key.modifiersList)
        assertEquals("Space", DesktopRules.typed(" ", listOf("Alt")).key.key)
        assertFalse(DesktopRules.typed("ab", listOf("Control")).hasKey())
    }

    @Test
    fun anActsDetailIsReadAsItsLabelNeedsIt() {
        assertEquals(DesktopRules.Act("down", "3", "down 3", "down 3"), DesktopRules.act("scroll", "down 3"))
        val hold = DesktopRules.act("hold_key", "ctrl shift 2")
        assertEquals("ctrl shift", hold.keys)
        assertEquals("2", hold.seconds)
        assertEquals("ctrl+s", DesktopRules.act("key", "ctrl+s").keys)
        assertEquals("1.5", DesktopRules.act("wait", "1.5").seconds)
    }
}
