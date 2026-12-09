package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host
import inaba.v1.Server
import java.util.Calendar
import java.util.TimeZone
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HostWorkspaceTest {
    @Test
    fun branchNamesAreTakenAsGitTakesThem() {
        for (ok in listOf("main", "feat/x", "a.b", "fix-1", "feature/login", "user/a_b", "v1@2")) assertTrue(ok, validBranchName(ok))
        for (bad in listOf("", "@", "a b", "a..b", "-x", "x/", "x.lock", "a~1", "a:b", "x//y", "a/.b", "a@{b", "a\\b", "a\tb", "x.lock/y", ".x", "x.")) {
            assertFalse(bad, validBranchName(bad))
        }
    }

    @Test
    fun aThreadIsUnreadOnceItMovedPastItsMark() {
        val t = Host.Thread.newBuilder().setId("t").setActivitySeq(5).build()
        // Before the marks are read nothing is unread, rather than everything.
        assertFalse(t.isUnread(null))
        // Never opened, it is unread once it has anything.
        assertTrue(t.isUnread(emptyMap()))
        assertFalse(Host.Thread.newBuilder().setId("new").build().isUnread(emptyMap()))
        assertTrue(t.isUnread(mapOf("t" to 4L)))
        assertFalse(t.isUnread(mapOf("t" to 5L)))
    }

    @Test
    fun aSnoozeWakesByTheWallClock() {
        val zone = TimeZone.getTimeZone("America/New_York")
        fun at(y: Int, mo: Int, d: Int, h: Int, mi: Int) = Calendar.getInstance(zone).apply {
            clear()
            set(y, mo - 1, d, h, mi)
        }
        val now = at(2026, 3, 7, 23, 30)
        assertEquals(at(2026, 3, 8, 0, 30).timeInMillis, SnoozePreset.HOUR.until(now))
        // 09:00 the next day, though that day is an hour short as the clocks go forward.
        assertEquals(at(2026, 3, 8, 9, 0).timeInMillis, SnoozePreset.TOMORROW.until(now))
        assertEquals(at(2026, 3, 14, 23, 30).timeInMillis, SnoozePreset.WEEK.until(now))
        assertNull(SnoozePreset.FOREVER.until(now))
    }

    @Test
    fun aSnoozeThatHasWokenIsNotInForce() {
        fun snooze(kind: Server.SnoozeKind, id: String, until: Long? = null) = Server.Snooze.newBuilder().setKind(kind).setTargetId(id)
            .apply { if (until != null) setUntil(Timestamp.newBuilder().setSeconds(until)) }.build()
        val thread = Server.SnoozeKind.SNOOZE_KIND_THREAD
        val project = Server.SnoozeKind.SNOOZE_KIND_PROJECT
        val s = Snoozes(listOf(snooze(thread, "past", 100), snooze(thread, "later", 300), snooze(project, "p")))
        assertNull(s.find(thread, "past", now = 200_000))
        assertEquals(Muted(300_000), s.find(thread, "later", now = 200_000))
        assertEquals(Muted(null), s.find(project, "p", now = 200_000))
        // A project's snooze is not a thread's of the same id.
        assertNull(s.find(thread, "p", now = 200_000))
    }
}
