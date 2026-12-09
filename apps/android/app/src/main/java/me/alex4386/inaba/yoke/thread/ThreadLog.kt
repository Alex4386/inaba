package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host

/**
 * The conversation as the host folds it (internal/threadlog) and streams it over SubscribeLog: the client only applies
 * each message's changes, as SubscribeLogResponse says, and draws what it holds.
 */
data class ThreadLog(
    val items: List<Host.ThreadLogItem> = emptyList(),
    /** Point at items by index: a turn's steps folded into one, or an item on its own. */
    val blocks: List<Host.ThreadLogBlock> = emptyList(),
    val lastSeq: Long = 0,
    /** The first event read in; past 1, there is more above to read. */
    val firstSeq: Long = 0,
    /** What the agent offers the person to say next, until they say something. */
    val suggestions: List<String> = emptyList(),
    /** Where a side chat (/side) forks: the message that began the last turn to end; 0 before any has. */
    val sideForkSeq: Long = 0,
) {
    /** The log with one message of SubscribeLog applied; a stream's first message holds every item and block. */
    fun applying(d: Host.ThreadLogDelta) = ThreadLog(
        resized(items, d.itemCount, Host.ThreadLogItem.getDefaultInstance()).apply { d.itemsList.forEach { this[it.index] = it.item } },
        resized(blocks, d.blockCount, Host.ThreadLogBlock.getDefaultInstance()).apply { d.blocksList.forEach { this[it.index] = it.block } },
        d.lastSeq, d.firstSeq, d.suggestions.textsList, d.sideForkSeq,
    )

    private fun <T> resized(list: List<T>, n: Int, empty: T) = list.take(n).toMutableList().apply { while (size < n) add(empty) }

    companion object {
        /** A time of the log in epoch milliseconds; unset when its event had none, which is shown as now. */
        fun ms(t: Timestamp): Long = if (t == Timestamp.getDefaultInstance()) System.currentTimeMillis() else t.seconds * 1000 + t.nanos / 1_000_000
    }
}
