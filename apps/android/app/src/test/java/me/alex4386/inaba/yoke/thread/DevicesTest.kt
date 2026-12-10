package me.alex4386.inaba.yoke.thread

import android.view.KeyEvent
import inaba.v1.Devices
import java.nio.ByteBuffer
import me.alex4386.inaba.yoke.thread.DeviceRules.Orientation
import me.alex4386.inaba.yoke.thread.DeviceRules.Point
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** The cases of the web's web/src/modules/devices/stream.test.ts, against DeviceRules, its port. */
class DevicesTest {
    // One stream.avcc record: [u32 BE 1 + payload length][tag][payload].
    private fun record(tag: Int, vararg payload: Int) =
        ByteBuffer.allocate(5 + payload.size).putInt(1 + payload.size).put(tag.toByte()).put(ByteArray(payload.size) { payload[it].toByte() }).array()

    private fun bytes(vararg b: Int) = ByteArray(b.size) { b[it].toByte() }

    @Test
    fun takesEveryWholeRecordPackedInOneRead() {
        val (records, rest) = DeviceRules.takeRecords(record(1, 1, 0x64, 0, 0x1f) + record(2, 9, 9) + record(3))
        assertEquals(listOf(1, 2, 3), records.map { it.tag })
        assertArrayEquals(bytes(1, 0x64, 0, 0x1f), records[0].payload)
        assertArrayEquals(bytes(9, 9), records[1].payload)
        assertEquals(0, records[2].payload.size)
        assertEquals(0, rest.size)
    }

    @Test
    fun keepsARecordSplitAcrossReadsUntilItIsWhole() {
        val all = record(2, 1, 2, 3) + record(3, 4)
        var (records, rest) = DeviceRules.takeRecords(all.copyOfRange(0, 6))
        assertEquals(0, records.size)
        assertEquals(6, rest.size)
        DeviceRules.takeRecords(rest + all.copyOfRange(6, 10)).let { (r, left) -> records = r; rest = left }
        assertEquals(listOf(2), records.map { it.tag })
        assertArrayEquals(bytes(0, 0), rest)
        DeviceRules.takeRecords(rest + all.copyOfRange(10, all.size)).let { (r, left) -> records = r; rest = left }
        assertEquals(listOf(3), records.map { it.tag })
        assertArrayEquals(bytes(4), records[0].payload)
        assertEquals(0, rest.size)
    }

    @Test
    fun skipsAZeroLength() {
        assertEquals(listOf(4), DeviceRules.takeRecords(ByteArray(4) + record(4, 0xff, 0xd8)).first.map { it.tag })
    }

    // A serve-emu frame header: SEMU, version, flags, reserved, pts, and in version 2 the send time.
    private fun header(version: Int, key: Boolean, pts: Long) = ByteBuffer.allocate(if (version == 2) 24 else 16).apply {
        putInt(0x53454d55)
        put(version.toByte())
        put(if (key) 1 else 0)
        putShort(0)
        putLong(pts)
        if (version == 2) putLong(1_700_000_000_000_000L)
    }.array()

    private val annexB = bytes(0, 0, 0, 1, 0x65, 0xaa)

    @Test
    fun readsAVersion2Header() {
        val frame = DeviceRules.parseFrame(header(2, true, 33_333) + annexB)
        assertEquals(true, frame.key)
        assertEquals(33_333L, frame.pts)
        assertArrayEquals(annexB, frame.payload)
    }

    @Test
    fun readsAVersion1Header() {
        val frame = DeviceRules.parseFrame(header(1, false, 5) + annexB)
        assertEquals(false, frame.key)
        assertEquals(5L, frame.pts)
        assertArrayEquals(annexB, frame.payload)
    }

    @Test
    fun takesAMessageWithoutTheMagicAsBareAnnexB() {
        val frame = DeviceRules.parseFrame(annexB)
        assertNull(frame.key)
        assertNull(frame.pts)
        assertArrayEquals(annexB, frame.payload)
    }

    @Test
    fun dropsAPtsTooLargeForANumber() {
        assertNull(DeviceRules.parseFrame(header(2, true, 1L shl 60) + annexB).pts)
    }

    @Test
    fun splitsOnThreeAndFourByteStartCodes() {
        val au = bytes(0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 4, 5)
        assertEquals(listOf(listOf(0x67, 1, 2), listOf(0x68, 3), listOf(0x65, 4, 5)), DeviceRules.nalUnits(au).map { u -> u.map { it.toInt() and 0xff } })
    }

    // MediaCodec takes Annex B and parameter sets where WebCodecs took the avcC whole: this side's own.
    @Test
    fun readsAnAvcCAndTurnsAvccFramesToAnnexB() {
        val avcC = bytes(1, 0x64, 0, 0x1f, 0xff, 0xe1, 0, 3, 0x67, 0x64, 0x1f, 1, 0, 2, 0x68, 0xee)
        val config = DeviceRules.avcConfig(avcC)!!
        assertEquals(4, config.lengthSize)
        assertArrayEquals(bytes(0, 0, 0, 1, 0x67, 0x64, 0x1f), DeviceRules.startCoded(config.sps))
        assertArrayEquals(bytes(0, 0, 0, 1, 0x68, 0xee), DeviceRules.startCoded(config.pps))
        assertNull(DeviceRules.avcConfig(bytes(1, 0x64, 0, 0x1f, 0xff, 0xe1, 0, 9, 0x67)))
        assertArrayEquals(bytes(0, 0, 0, 1, 0x65, 1, 0, 0, 0, 1, 0x41), DeviceRules.annexB(bytes(0, 0, 0, 2, 0x65, 1, 0, 0, 0, 1, 0x41), 4))
    }

    @Test
    fun putsTheTagBeforeTheJson() {
        val b = DeviceRules.tagged(3, """{"type":"begin","x":0.5,"y":0.25}""")
        assertEquals(3, b[0].toInt())
        assertEquals("""{"type":"begin","x":0.5,"y":0.25}""", String(b, 1, b.size - 1))
        assertArrayEquals(bytes(17), DeviceRules.tagged(17))
    }

    @Test
    fun mapsKeysToHidKeyboardUsages() {
        assertEquals(4, DeviceRules.hidUsage(KeyEvent.KEYCODE_A))
        assertEquals(29, DeviceRules.hidUsage(KeyEvent.KEYCODE_Z))
        assertEquals(30, DeviceRules.hidUsage(KeyEvent.KEYCODE_1))
        assertEquals(38, DeviceRules.hidUsage(KeyEvent.KEYCODE_9))
        assertEquals(39, DeviceRules.hidUsage(KeyEvent.KEYCODE_0))
        assertEquals(58, DeviceRules.hidUsage(KeyEvent.KEYCODE_F1))
        assertEquals(69, DeviceRules.hidUsage(KeyEvent.KEYCODE_F12))
        assertEquals(89, DeviceRules.hidUsage(KeyEvent.KEYCODE_NUMPAD_1))
        assertEquals(98, DeviceRules.hidUsage(KeyEvent.KEYCODE_NUMPAD_0))
        assertEquals(40, DeviceRules.hidUsage(KeyEvent.KEYCODE_ENTER))
        assertEquals(82, DeviceRules.hidUsage(KeyEvent.KEYCODE_DPAD_UP))
        assertEquals(231, DeviceRules.hidUsage(KeyEvent.KEYCODE_META_RIGHT))
        assertNull(DeviceRules.hidUsage(KeyEvent.KEYCODE_FUNCTION))
    }

    private fun key(code: Int, shift: Boolean = false, ctrl: Boolean = false) = DeviceRules.androidKey(code, shift, alt = false, ctrl = ctrl, meta = false)

    @Test
    fun sendsNamedKeysAsKeycodesWithWhatIsHeld() {
        assertEquals(mapOf("type" to "key", "keycode" to 67, "metaState" to 0, "ack" to false), key(KeyEvent.KEYCODE_DEL))
        assertEquals(mapOf("type" to "key", "keycode" to 21, "metaState" to 0x1001, "ack" to false), key(KeyEvent.KEYCODE_DPAD_LEFT, shift = true, ctrl = true))
    }

    @Test
    fun sendsCtrlChordsAndLeavesCharactersToText() {
        assertEquals(mapOf("type" to "key", "keycode" to 31, "metaState" to 0x1000, "ack" to false), key(KeyEvent.KEYCODE_C, ctrl = true))
        assertNull(key(KeyEvent.KEYCODE_Q, ctrl = true))
        assertNull(key(KeyEvent.KEYCODE_A))
        assertEquals(mapOf("type" to "back", "ack" to false), key(KeyEvent.KEYCODE_ESCAPE))
    }

    @Test
    fun keepsShortTextWhole() {
        assertEquals(listOf("hello"), DeviceRules.textChunks("hello", 300))
        assertEquals(emptyList<String>(), DeviceRules.textChunks("", 300))
    }

    @Test
    fun splitsAtTheByteLimitBetweenCodePoints() {
        val text = "가".repeat(150) + "😀".repeat(80)
        val chunks = DeviceRules.textChunks(text, 300)
        assertEquals(text, chunks.joinToString(""))
        for (c in chunks) assertTrue(c.toByteArray().size <= 300)
        assertEquals("가".repeat(100), chunks[0])
        // No chunk starts or ends inside a surrogate pair.
        for (c in chunks) assertEquals(c, String(c.toByteArray()))
    }

    @Test
    fun mapsShownPointsToRawAndBack() {
        for (o in Orientation.entries) assertEquals(Point(0.25, 0.625), DeviceRules.shownPoint(o, DeviceRules.rawPoint(o, Point(0.25, 0.625))))
        assertEquals(Point(0.625, 0.75), DeviceRules.rawPoint(Orientation.LandscapeLeft, Point(0.25, 0.625)))
        assertEquals(Point(0.5, 0.25), DeviceRules.rawPoint(Orientation.LandscapeRight, Point(0.25, 0.5)))
    }

    @Test
    fun turnsThroughAllFour() {
        assertEquals(
            listOf(Orientation.LandscapeLeft, Orientation.PortraitUpsideDown, Orientation.LandscapeRight, Orientation.Portrait),
            Orientation.entries.map(DeviceRules::nextOrientation),
        )
    }

    private fun touch(x: Double, y: Double, width: Double = 0.0, height: Double = 0.0) = Devices.AgentTouch.newBuilder().setX(x).setY(y).setWidth(width).setHeight(height).build()

    @Test
    fun usesTheAgentsOwnSize() {
        assertEquals(Point(0.5, 0.5), DeviceRules.touchPoint(touch(100.0, 400.0, 200.0, 800.0), ios = true, screen = null))
        assertEquals(Point(0.0, 1.0), DeviceRules.touchPoint(touch(-5.0, 900.0, 200.0, 800.0), ios = false, screen = null))
    }

    @Test
    fun fallsBackToThePicturesSizeOnAndroidOnly() {
        val screen = DeviceRules.Screen(1080, 2400, Orientation.Portrait)
        assertEquals(Point(0.5, 0.25), DeviceRules.touchPoint(touch(540.0, 600.0), ios = false, screen = screen))
        assertNull(DeviceRules.touchPoint(touch(540.0, 600.0), ios = false, screen = null))
        assertNull(DeviceRules.touchPoint(touch(540.0, 600.0), ios = true, screen = screen))
    }

    @Test
    fun turnsARawPointOnATurnedSimulatorButNotALandscapeOne() {
        val screen = DeviceRules.Screen(1170, 2532, Orientation.LandscapeLeft)
        assertEquals(DeviceRules.shownPoint(Orientation.LandscapeLeft, Point(0.25, 0.25)), DeviceRules.touchPoint(touch(50.0, 200.0, 200.0, 800.0), ios = true, screen = screen))
        assertEquals(Point(0.25, 0.25), DeviceRules.touchPoint(touch(200.0, 50.0, 800.0, 200.0), ios = true, screen = screen))
    }
}
