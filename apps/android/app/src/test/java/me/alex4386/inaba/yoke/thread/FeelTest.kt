package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class FeelTest {
    private fun item() = Host.ThreadLogItem.newBuilder()
    private fun text(t: String) = item().setAssistant(Host.ThreadLogItem.Text.newBuilder().setText(t)).build()
    private fun turn(ended: Boolean, own: Boolean = false) = item().setTurn(
        Host.ThreadLogItem.Turn.newBuilder().setSeq(1).setOwn(own).apply { if (ended) setEndedAt(Timestamp.newBuilder().setSeconds(1)) },
    ).build()
    private fun permission(id: String, answered: Boolean = false) = item().setPermission(
        Host.ThreadLogItem.Permission.newBuilder().setRequestId(id).apply { if (answered) setAnswer("allow") },
    ).build()
    private fun error() = item().setError(Host.ThreadLogItem.Text.newBuilder().setText("boom")).build()
    private fun ended(reason: String) = item().setNote(Host.ThreadLogItem.Note.newBuilder().setKind(Host.ThreadLogItem.Note.Kind.KIND_TURN_ENDED).setReason(reason)).build()

    @Test fun ticksAreSpacedAndStrongerWithMoreText() {
        val r = Rhythm(gapMs = 70)
        val small = r.read(listOf(text("")), listOf(text("ab")), 1000) as Feel.Tick
        // Within the gap: none, the text owed to the next.
        assertNull(r.read(listOf(text("ab")), listOf(text("ab" + "x".repeat(100))), 1030))
        val big = r.read(listOf(text("")), listOf(text("y".repeat(10))), 1080) as Feel.Tick
        assertTrue(big.strength > small.strength)
        assertEquals(1f, big.strength)
        // No new text, no tick; nor for text that shrank, as a rewind does.
        assertNull(r.read(listOf(text("abc")), listOf(text("abc")), 2000))
        assertNull(r.read(listOf(text("abc")), listOf(text("a")), 3000))
    }

    @Test fun owedTextIsForgottenAfterAPause() {
        val r = Rhythm(gapMs = 70)
        r.read(emptyList(), listOf(text("a")), 1000)
        assertNull(r.read(emptyList(), listOf(text("x".repeat(200))), 1010))
        assertEquals(Feel.Tick(0.3f + 1 / 80f), r.read(emptyList(), listOf(text("a")), 5000))
    }

    @Test fun theTurnEndingAskingAndFailingAreFeltOverTicks() {
        val r = Rhythm()
        assertEquals(Feel.Done, r.read(listOf(turn(false), text("a")), listOf(turn(true), text("ab")), 1000))
        // A turn read already ended, or an own turn moving its end, is not one ending now.
        assertNull(r.read(emptyList(), listOf(turn(true)), 2000))
        assertNull(r.read(listOf(turn(true, own = true)), listOf(turn(true, own = true)), 3000))
        assertEquals(Feel.NeedsYou, r.read(listOf(turn(false)), listOf(turn(false), permission("p")), 4000))
        assertNull(r.read(listOf(permission("p")), listOf(permission("p")), 5000))
        assertNull(r.read(listOf(permission("p")), listOf(permission("p", answered = true)), 6000))
        assertEquals(Feel.Failed, r.read(listOf(turn(false)), listOf(turn(true), error()), 7000))
        assertEquals(Feel.Failed, r.read(listOf(turn(false)), listOf(turn(true), ended("max_tokens")), 8000))
        assertNull(r.read(listOf(turn(false)), listOf(turn(true), ended("cancelled")), 9000))
    }
}
