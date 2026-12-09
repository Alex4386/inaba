package me.alex4386.inaba.yoke.thread

import inaba.v1.AutomationOuterClass.Automation
import inaba.v1.AutomationOuterClass.Daily
import inaba.v1.AutomationOuterClass.NewThread
import inaba.v1.AutomationOuterClass.Schedule
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import java.util.TimeZone
import org.junit.Test

/** The sums of Inaba Yoke's AutomationsView.swift. */
class AutomationsTest {
    private val new = NewThreadEdits("claude", "p1", true, mapOf("model" to "opus"))

    private fun edited(base: Automation = Automation.getDefaultInstance(), trigger: AutomationTrigger = AutomationTrigger.Hand, threadId: String? = null) =
        editedAutomation(base, " Nightly ", "Check {{payload}}", true, trigger, 45, 9, 5, setOf(5, 1), 1_700_000_000_500, threadId, new, "ko")

    @Test
    fun aWebhookIsCalledUnderHooksOutsideTheApi() {
        assertEquals("https://inaba.example/hooks/h1/a1", webhookURL("https://inaba.example/", "h1", "a1"))
    }

    @Test
    fun theStepperStepsByFiveUnderAnHourAndFifteenAbove() {
        assertEquals(60, stepEvery(55, true))
        assertEquals(75, stepEvery(60, true))
        assertEquals(45, stepEvery(60, false))
        // Kept on the grid: 7 goes to 10, not 12.
        assertEquals(10, stepEvery(7, true))
        assertEquals(5, stepEvery(1, true))
        assertEquals(1, stepEvery(5, false))
        assertEquals(1, stepEvery(1, false))
        assertEquals(EVERY_MAX, stepEvery(EVERY_MAX, true))
    }

    @Test
    fun aDailyTimeIsReadOnlyWhenItIsOne() {
        assertEquals(9 to 5, dailyTime("09:05"))
        assertNull(dailyTime("9"))
        assertNull(dailyTime("25:00"))
        assertNull(dailyTime("ab:cd"))
    }

    @Test
    fun itIsSavedOnlyWithANameAMessageAndSomewhereToSendIt() {
        assertTrue(automationReady("a", "b", false, "", "claude"))
        assertTrue(automationReady("a", "b", true, "t1", ""))
        assertFalse(automationReady(" ", "b", false, "", "claude"))
        assertFalse(automationReady("a", " ", false, "", "claude"))
        assertFalse(automationReady("a", "b", true, "", "claude"))
        assertFalse(automationReady("a", "b", false, "t1", ""))
    }

    @Test
    fun aDailyTimeIsWrittenInTheHostsDigitsWhateverThePhones() {
        val was = java.util.Locale.getDefault()
        java.util.Locale.setDefault(java.util.Locale.forLanguageTag("fa"))
        try {
            assertEquals("09:05", edited(trigger = AutomationTrigger.Daily).schedule.daily.at)
        } finally {
            java.util.Locale.setDefault(was)
        }
    }

    @Test
    fun theScheduleIsWrittenAsItsChoice() {
        assertFalse(edited().hasSchedule())
        assertEquals(45, edited(trigger = AutomationTrigger.Every).schedule.everyMinutes)
        assertEquals(Daily.newBuilder().setAt("09:05").addWeekdays(1).addWeekdays(5).build(), edited(trigger = AutomationTrigger.Daily).schedule.daily)
        val once = edited(trigger = AutomationTrigger.Once).schedule.onceAt
        assertEquals(1_700_000_000L to 500_000_000, once.seconds to once.nanos)
        // By hand takes away the schedule it had.
        val scheduled = Automation.newBuilder().setSchedule(Schedule.newBuilder().setEveryMinutes(5)).build()
        assertFalse(edited(scheduled).hasSchedule())
        for (t in AutomationTrigger.entries) assertEquals(t, automationTrigger(edited(trigger = t)))
    }

    @Test
    fun itGoesToANewThreadEachRunOrToOneThread() {
        val a = edited()
        assertEquals("Nightly", a.name)
        assertTrue(a.webhook)
        assertEquals("", a.threadId)
        assertEquals(NewThread.newBuilder().setProvider("claude").setProjectId("p1").setWorktree(true).putOptions("model", "opus").setLanguage("ko").build(), a.newThread)
        // Changed, it keeps the language it was made with, and what the editor does not show.
        val had = Automation.newBuilder().setId("a1").setEnabled(true).setNewThread(NewThread.newBuilder().setLanguage("ja").putOptions("old", "x")).build()
        val kept = edited(had)
        assertEquals("ja", kept.newThread.language)
        assertEquals(mapOf("model" to "opus"), kept.newThread.optionsMap)
        assertTrue(kept.enabled)
        val sent = edited(had, threadId = "t1")
        assertEquals("t1", sent.threadId)
        assertFalse(sent.hasNewThread())
    }

    @Test
    fun theDatePickersDayIsTheDayHereNotInUtc() {
        val seoul = TimeZone.getTimeZone("Asia/Seoul")
        // 2026-12-10 03:30 in Seoul is still the 9th in UTC.
        val at = 1_796_841_000_000
        val day = pickerDay(at, seoul)
        assertEquals(1_796_860_800_000, day)
        assertEquals(at, onPickerDay(at, day, seoul))
        assertEquals(at + 86_400_000, onPickerDay(at, day + 86_400_000, seoul))
    }
}
