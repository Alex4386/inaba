package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import inaba.v1.Host.ThreadLogItem.KindCase

/** What the open thread is felt as, with Haptic Feedback on (ui/Haptics.kt plays it). As Feel in InabaKit's Rhythm.swift. */
sealed interface Feel {
    /** Text of the agent's answer came in: strength, 0 to 1, with how much. */
    data class Tick(val strength: Float) : Feel
    data object Sent : Feel
    data object Done : Feel
    data object NeedsYou : Feel
    data object Failed : Feel
}

/**
 * When the open thread is felt, from what one message of its stream changed in the log: a tick as the answer's text
 * comes in, at most one a gap, so a fast stream is a gentle rhythm rather than a buzz, and stronger the more text came;
 * the turn ending, the agent asking, or the turn failing, over any tick. A stream's first message, the log read whole,
 * is not given to it: history is not felt. As Rhythm in InabaKit.
 */
class Rhythm(private val gapMs: Long = 70) {
    private var last = -gapMs
    private var owed = 0

    fun read(before: List<Host.ThreadLogItem>, after: List<Host.ThreadLogItem>, nowMs: Long): Feel? {
        var chars = 0
        var failed = false
        var asks = false
        var done = false
        var stopped = false
        after.forEachIndexed { i, it ->
            val was = before.getOrNull(i)
            when (it.kindCase) {
                KindCase.ASSISTANT -> chars += maxOf(0, it.assistant.text.length - (if (was?.hasAssistant() == true) was.assistant.text.length else 0))
                KindCase.ERROR -> if (was?.hasError() != true) failed = true
                // The person's own stop is neither a failure nor a turn done.
                KindCase.NOTE -> if (it.note.kind == Host.ThreadLogItem.Note.Kind.KIND_TURN_ENDED && was?.hasNote() != true) {
                    if (it.note.reason == "cancelled") stopped = true else failed = true
                }
                KindCase.PERMISSION -> if (!it.permission.hasAnswer() && was?.permission?.requestId != it.permission.requestId) asks = true
                KindCase.FORM -> if (!it.form.hasAnswer() && was?.form?.requestId != it.form.requestId) asks = true
                // An own turn is made ended and moves its end as the agent goes on: only a turn the person began ends.
                KindCase.TURN -> if (it.turn.hasEndedAt() && !it.turn.own && was?.hasTurn() == true && !was.turn.hasEndedAt()) done = true
                else -> {}
            }
        }
        when {
            failed -> return Feel.Failed
            asks -> return Feel.NeedsYou
            done -> return if (stopped) null else Feel.Done
        }
        if (chars == 0) return null
        // Text from a stream that paused is not saved up into the next tick.
        if (nowMs - last > 1000) owed = 0
        owed += chars
        if (nowMs - last < gapMs) return null
        last = nowMs
        val n = owed
        owed = 0
        return Feel.Tick(minOf(1f, 0.3f + n / 80f))
    }
}
