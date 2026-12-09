package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import org.junit.Assert.assertEquals
import org.junit.Test

class ThreadLogTest {
    private fun text(t: String) = Host.ThreadLogItem.newBuilder().setAssistant(Host.ThreadLogItem.Text.newBuilder().setText(t)).build()
    private fun single(key: String, i: Int) = Host.ThreadLogBlock.newBuilder().setKey(key).setItem(i).build()
    private fun delta(items: Int, blocks: Int, vararg set: Pair<Int, String>, block: Pair<Int, String>? = null) = Host.ThreadLogDelta.newBuilder()
        .setItemCount(items).setBlockCount(blocks).setLastSeq(9).setFirstSeq(3)
        .addAllItems(set.map { (i, t) -> Host.ThreadLogEntry.newBuilder().setIndex(i).setItem(text(t)).build() })
        .apply { if (block != null) addBlocks(Host.ThreadLogBlockAt.newBuilder().setIndex(block.first).setBlock(single(block.second, block.first))) }
        .build()

    @Test fun deltasGrowReplaceAndShrinkTheLog() {
        val first = ThreadLog().applying(delta(2, 1, 0 to "a", 1 to "b", block = 0 to "s1"))
        assertEquals(listOf(text("a"), text("b")), first.items)
        assertEquals(listOf(single("s1", 0)), first.blocks)
        assertEquals(3L, first.firstSeq)
        assertEquals(emptyList<String>(), first.suggestions)
        // A streaming answer changes one item and no block.
        val streamed = first.applying(delta(3, 1, 1 to "bc", 2 to "d"))
        assertEquals(listOf(text("a"), text("bc"), text("d")), streamed.items)
        assertEquals(first.blocks, streamed.blocks)
        // A rewind drops what is past the new counts.
        assertEquals(listOf(text("a")), streamed.applying(delta(1, 0)).items)
        assertEquals(emptyList<Host.ThreadLogBlock>(), streamed.applying(delta(1, 0)).blocks)
    }

    @Test fun suggestionsAreTheWholeValue() {
        val d = delta(0, 0).toBuilder().setSuggestions(Host.ThreadLogSuggestions.newBuilder().addTexts("go on")).build()
        val log = ThreadLog().applying(d)
        assertEquals(listOf("go on"), log.suggestions)
        assertEquals(emptyList<String>(), log.applying(delta(0, 0)).suggestions)
    }
}
