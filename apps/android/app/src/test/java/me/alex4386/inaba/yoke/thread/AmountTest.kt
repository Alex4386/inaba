package me.alex4386.inaba.yoke.thread

import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AmountTest {
    @Test
    fun bytesAreCountedAsMemoryIs() {
        val us = Locale.US
        assertEquals("0 bytes", bytes(0, us))
        assertEquals("1,023 bytes", bytes(1023, us))
        assertEquals("2 KB", bytes(1536, us))
        assertEquals("512 MB", bytes(512L shl 20, us))
        assertEquals("1.5 MB", bytes(3L shl 19, us))
        assertEquals("16 GB", bytes(16L shl 30, us))
        assertEquals("15.53 GB", bytes((15.53 * (1L shl 30)).toLong(), us))
        // A uint64 too large for Long does not read as less than nothing.
        assertEquals("8 EB", bytes(-1, us))
        assertEquals("1,5 MB", bytes(3L shl 19, Locale.GERMANY))
    }

    @Test
    fun shareOfNothingIsUnknown() {
        assertNull(share(1, 0))
        assertEquals(0.25, share(1, 4)!!, 0.0)
    }

    @Test
    fun uptimeIsItsTwoLargestUnits() {
        assertEquals(listOf(0L to UptimeUnit.MINUTES), uptimeParts(59))
        assertEquals(listOf(5L to UptimeUnit.MINUTES), uptimeParts(300))
        assertEquals(listOf(1L to UptimeUnit.HOURS, 1L to UptimeUnit.MINUTES), uptimeParts(3_660))
        assertEquals(listOf(1L to UptimeUnit.DAYS, 1L to UptimeUnit.HOURS), uptimeParts(86_400 + 3_600 + 60))
        // A unit of nothing between two is not said, nor is the one after it brought in.
        assertEquals(listOf(2L to UptimeUnit.DAYS), uptimeParts(2 * 86_400 + 120))
    }

    @Test
    fun archiveChoicesKeepWhatTheHostHas() {
        assertEquals(ARCHIVE_DAYS, archiveChoices(3))
        assertEquals(listOf(0, 1, 3, 7, 10, 14, 30, 90), archiveChoices(10))
    }
}
