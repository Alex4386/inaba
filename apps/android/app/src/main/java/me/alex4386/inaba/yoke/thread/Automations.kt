package me.alex4386.inaba.yoke.thread

import java.util.Locale
import com.google.protobuf.Timestamp
import inaba.v1.AutomationOuterClass.Automation
import inaba.v1.AutomationOuterClass.Daily
import inaba.v1.AutomationOuterClass.NewThread
import inaba.v1.AutomationOuterClass.Schedule
import java.util.Calendar
import java.util.TimeZone

// The sums of Inaba Yoke's HostSettings/AutomationsView.swift: what its editor reads from an automation and writes
// back, and its minutes stepper. libinaba has no routine for any of it; the host checks what is saved.

/** The address an automation's webhook is called at, outside the API. Mirrors HostAdmin.webhookURL in InabaKit's HostAdmin.swift. */
fun webhookURL(server: String, host: String, automation: String): String = "${server.trimEnd('/')}/hooks/$host/$automation"

/** What starts an automation, as the editor offers it (AutomationEditor.Trigger). */
enum class AutomationTrigger { Hand, Every, Daily, Once }

/** Which of the editor's choices an automation's schedule is (AutomationEditor.take). */
fun automationTrigger(a: Automation): AutomationTrigger = when (a.schedule.whenCase) {
    Schedule.WhenCase.EVERY_MINUTES -> AutomationTrigger.Every
    Schedule.WhenCase.DAILY -> AutomationTrigger.Daily
    Schedule.WhenCase.ONCE_AT -> AutomationTrigger.Once
    else -> AutomationTrigger.Hand
}

/** The most minutes between two runs the stepper reaches: a week. */
const val EVERY_MAX = 10080

/**
 * The minutes one step up or down from every: by 5 under an hour and 15 from there, kept on the steps' grid so a value
 * set elsewhere (7) still reaches 60, and never under 1 or over a week. Mirrors the Stepper of AutomationEditor.
 */
fun stepEvery(every: Int, up: Boolean): Int {
    val step = if (every < 60) 5 else 15
    return maxOf(1, (every + if (up) step else -step).coerceIn(1, EVERY_MAX) / step * step)
}

/** A daily schedule's "HH:MM" as hour and minute; null when it is not one (AutomationEditor.take). */
fun dailyTime(at: String): Pair<Int, Int>? {
    val parts = at.split(":").map { it.toIntOrNull() ?: return null }
    return if (parts.size == 2 && parts[0] in 0..23 && parts[1] in 0..59) parts[0] to parts[1] else null
}

/** Whether the editor has what an automation needs: a name, a message, and somewhere to send it (the Save button of AutomationEditor). */
fun automationReady(name: String, prompt: String, existing: Boolean, threadId: String, provider: String): Boolean =
    name.isNotBlank() && prompt.isNotBlank() && (if (existing) threadId else provider).isNotEmpty()

/** What the editor has of where a new thread is made each run. */
class NewThreadEdits(val provider: String, val projectId: String, val worktree: Boolean, val options: Map<String, String>)

/**
 * The automation as the editor leaves it. An automation changed keeps the language its new threads had; one new here
 * runs in language, the account's agent language. Mirrors AutomationEditor.submit.
 */
fun editedAutomation(
    base: Automation, name: String, prompt: String, webhook: Boolean,
    trigger: AutomationTrigger, every: Int, hour: Int, minute: Int, days: Set<Int>, onceMs: Long,
    /** The thread it is sent to, or null for a new one each run. */
    threadId: String?, new: NewThreadEdits, language: String,
): Automation {
    val b = base.toBuilder().setName(name.trim()).setPrompt(prompt).setWebhook(webhook)
    when (trigger) {
        AutomationTrigger.Hand -> b.clearSchedule()
        AutomationTrigger.Every -> b.setSchedule(Schedule.newBuilder().setEveryMinutes(every))
        AutomationTrigger.Daily -> b.setSchedule(
            Schedule.newBuilder().setDaily(Daily.newBuilder().setAt("%02d:%02d".format(Locale.ROOT, hour, minute)).addAllWeekdays(days.sorted())),
        )
        AutomationTrigger.Once -> b.setSchedule(
            Schedule.newBuilder().setOnceAt(Timestamp.newBuilder().setSeconds(Math.floorDiv(onceMs, 1000L)).setNanos((Math.floorMod(onceMs, 1000L) * 1_000_000).toInt())),
        )
    }
    if (threadId != null) {
        b.setThreadId(threadId).clearNewThread()
    } else {
        b.setThreadId("").setNewThread(
            NewThread.newBuilder().setProvider(new.provider).setProjectId(new.projectId).setWorktree(new.worktree).putAllOptions(new.options)
                .setLanguage(base.newThread.language.ifEmpty { language }),
        )
    }
    return b.build()
}

private val UTC = TimeZone.getTimeZone("UTC")

/**
 * The day a time falls on in zone, as Material's date picker counts days: that date's midnight in UTC. The iPhone's
 * DatePicker works in the phone's zone by itself; this is the picker's own sum, not the Swift's.
 */
fun pickerDay(ms: Long, zone: TimeZone = TimeZone.getDefault()): Long {
    val here = Calendar.getInstance(zone).apply { timeInMillis = ms }
    return Calendar.getInstance(UTC).apply {
        clear()
        set(here.get(Calendar.YEAR), here.get(Calendar.MONTH), here.get(Calendar.DAY_OF_MONTH))
    }.timeInMillis
}

/** A time moved to the day the date picker gave, keeping its time of day in zone. */
fun onPickerDay(ms: Long, day: Long, zone: TimeZone = TimeZone.getDefault()): Long {
    val picked = Calendar.getInstance(UTC).apply { timeInMillis = day }
    return Calendar.getInstance(zone).apply {
        timeInMillis = ms
        set(picked.get(Calendar.YEAR), picked.get(Calendar.MONTH), picked.get(Calendar.DAY_OF_MONTH))
    }.timeInMillis
}
