package me.alex4386.inaba.yoke.ui

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.unit.IntSize
import org.junit.Assert.assertEquals
import org.junit.Test

class PinchTest {
    private val room = IntSize(400, 800)
    private val fit = Rect(Offset(0f, 300f), Size(400f, 200f))

    @Test
    fun theSpotUnderTheFingersStaysUnderThem() {
        val z = Pinch().pinched(fit, room, 2f, Offset(100f, 400f), Offset(100f, 400f))
        val r = z.on(fit, room)
        assertEquals(2f, z.k)
        // 100 px in from the left at 1x is 200 px in at 2x: the left edge moves to -100.
        assertEquals(-100f, r.left, 0.01f)
        assertEquals(800f, r.width, 0.01f)
        // Shorter than the room, it stays in the middle down it.
        assertEquals(200f, r.top, 0.01f)
    }

    @Test
    fun itNeverLeavesAGapAndPinchingBackResets() {
        val z = Pinch().pinched(fit, room, 3f, Offset(0f, 400f), Offset(0f, 400f)).pinched(fit, room, 1f, Offset(0f, 400f), Offset(500f, 400f))
        assertEquals(0f, z.on(fit, room).left, 0.01f)
        assertEquals(Pinch(), z.pinched(fit, room, 0.2f, Offset(0f, 400f), Offset(0f, 400f)))
    }
}
