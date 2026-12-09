package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ThreadTextTest {
    private fun item(build: Host.ThreadLogItem.Builder.() -> Unit) = Host.ThreadLogItem.newBuilder().apply(build).build()
    private fun said(t: String) = item { setAssistant(Host.ThreadLogItem.Text.newBuilder().setText(t)) }

    // InabaKit's ThreadTests cases.
    @Test fun quoteIsABlockquoteWithRoomForTheReply() {
        assertEquals("> a\n>\n> b\n\n", ThreadText.quote("  a\n\nb\n"))
        assertEquals("> a\n\n", ThreadText.quoted("", "a"))
        assertEquals("hi\n\n> a\n\n", ThreadText.quoted("hi", "a"))
        assertEquals("hi\n\n> a\n\n", ThreadText.quoted("hi\n", "a"))
        assertEquals("hi\n\n> a\n\n", ThreadText.quoted("hi\n\n", "a"))
    }

    @Test fun planIsATaskList() {
        val entries = listOf("completed" to "one", "in_progress" to "two", "pending" to "three").map { (s, c) -> Host.Plan.Entry.newBuilder().setStatus(s).setContent(c).build() }
        assertEquals("- [x] one\n- [ ] two (in progress)\n- [ ] three", ThreadText.planMarkdown(entries))
    }

    @Test fun matchesIgnoreCaseAndDiacriticsAndDoNotOverlap() {
        assertEquals(listOf(0..2, 8..10), ThreadText.matches("foo", "Foo bar FOO"))
        assertEquals(listOf(0..1), ThreadText.matches("aa", "aaa"))
        assertEquals(listOf(0..3), ThreadText.matches("cafe", "Café"))
        // Decomposed: the mark belongs to what was found.
        assertEquals(listOf(0..4), ThreadText.matches("cafe", "Café"))
        assertEquals(listOf(2..5), ThreadText.matches("CAFÉ", "a cafe"))
        assertEquals(emptyList<IntRange>(), ThreadText.matches("", "abc"))
        // A syllable is not found inside another that begins like it.
        assertEquals(emptyList<IntRange>(), ThreadText.matches("가", "각"))
        assertEquals(listOf(1..2), ThreadText.matches("스레", "새스레드"))
    }

    @Test fun findCountsWhatIsDrawnAndStepsRound() {
        val tool = item { setTool(Host.ThreadLogItem.Tool.newBuilder().setTitle("go test").setInput("go go").setOutput("go")) }
        val log = ThreadLog(
            items = listOf(item { setUser(Host.ThreadLogItem.User.newBuilder().setText("Go on")) }, item { setTurn(Host.ThreadLogItem.Turn.getDefaultInstance()) }, tool, said("no"), said("go, go")),
            blocks = listOf(
                Host.ThreadLogBlock.newBuilder().setKey("u").setItem(0).build(),
                Host.ThreadLogBlock.newBuilder().setKey("w").setWork(Host.ThreadLogBlock.Work.newBuilder().setTurn(1).addItems(2).addItems(3)).build(),
                Host.ThreadLogBlock.newBuilder().setKey("a").setItem(4).build(),
            ),
        )
        val hits = ThreadText.hits(" go ", log)
        assertEquals(listOf("u" to 1, "w" to 1, "a" to 2), hits)
        assertEquals(emptyList<Pair<String, Int>>(), ThreadText.hits("  ", log))
        assertEquals("u", ThreadText.target(hits, 0))
        assertEquals("w", ThreadText.target(hits, 1))
        assertEquals("a", ThreadText.target(hits, 3))
        assertNull(ThreadText.target(hits, 4))
        assertEquals(1, ThreadText.step(hits, 0, 1))
        assertEquals(3, ThreadText.step(hits, 0, -1))
        assertEquals(0, ThreadText.step(hits, 3, 1))
        assertEquals(0, ThreadText.step(emptyList(), 2, 1))
    }
}
