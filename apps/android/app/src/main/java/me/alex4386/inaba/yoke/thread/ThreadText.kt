package me.alex4386.inaba.yoke.thread

import inaba.v1.Host
import java.text.Normalizer

/**
 * What the thread view does with text: quoting, plans, finding. InabaKit's ThreadText.swift (web/src/lib/thread-text.ts),
 * written again here as libinaba does not have it; with Conversation.swift's quote and its Find.
 */
object ThreadText {
    /** A selection as a markdown blockquote, with a blank line after it for the reply. */
    fun quote(text: String): String = text.trim().lines().joinToString("\n") { if (it.isEmpty()) ">" else "> $it" } + "\n\n"

    /** What the composer holds with a passage added as a blockquote, for the reply to follow (Conversation.quote). */
    fun quoted(draft: String, passage: String): String {
        val gap = if (draft.isEmpty() || draft.endsWith("\n\n")) "" else if (draft.endsWith("\n")) "\n" else "\n\n"
        return draft + gap + quote(passage)
    }

    /** The plan as a markdown task list. */
    fun planMarkdown(entries: List<Host.Plan.Entry>): String = entries.joinToString("\n") {
        "- [${if (it.status == "completed") "x" else " "}] ${it.content}${if (it.status == "in_progress") " (in progress)" else ""}"
    }

    /** Where a query is found in a text, case- and diacritic-insensitively, without overlaps. */
    fun matches(query: String, text: String): List<IntRange> {
        val q = fold(query).first
        if (q.isEmpty() || text.isEmpty()) return emptyList()
        val (folded, at) = fold(text)
        val out = ArrayList<IntRange>()
        var from = 0
        while (true) {
            val i = folded.indexOf(q, from)
            if (i < 0) break
            from = i + q.length
            var end = at[from - 1] + 1
            // The marks on the last letter are part of what was found.
            while (end < text.length && Character.getType(text[end]) == Character.NON_SPACING_MARK.toInt()) end++
            out += at[i] until end
        }
        return out
    }

    /**
     * A text in lower case without its diacritics, and where in the text each of its characters came from. Hangul is
     * kept whole: decomposed, a syllable would be found inside another that only begins like it.
     */
    private fun fold(text: String): Pair<String, IntArray> {
        val out = StringBuilder(text.length)
        var at = IntArray(text.length)
        fun put(c: Char, i: Int) {
            if (out.length == at.size) at = at.copyOf(at.size * 2 + 1)
            at[out.length] = i
            out.append(c.lowercaseChar())
        }
        text.forEachIndexed { i, c ->
            if (c.code < 0x80) return@forEachIndexed put(c, i)
            if (Character.getType(c) == Character.NON_SPACING_MARK.toInt()) return@forEachIndexed
            val base = Normalizer.normalize(c.toString(), Normalizer.Form.NFD).filter { Character.getType(it) != Character.NON_SPACING_MARK.toInt() }
            if (base.length == 1) put(base[0], i) else put(c, i)
        }
        return out.toString() to at
    }

    /**
     * The text of an item a reader can find: what was said, and what the tools did. A tool's input and output are left
     * out, as its row keeps them folded away; as on the web, only what is drawn is counted.
     */
    fun searchable(item: Host.ThreadLogItem): List<String> = when (item.kindCase) {
        Host.ThreadLogItem.KindCase.USER -> listOf(item.user.text)
        Host.ThreadLogItem.KindCase.ASSISTANT -> listOf(item.assistant.text)
        Host.ThreadLogItem.KindCase.THOUGHT -> listOf(item.thought.text)
        Host.ThreadLogItem.KindCase.ERROR -> listOf(item.error.text)
        Host.ThreadLogItem.KindCase.TOOL -> listOf(item.tool.title)
        Host.ThreadLogItem.KindCase.NOTICE -> listOf(item.notice.title, item.notice.description)
        Host.ThreadLogItem.KindCase.COMPACTION -> listOf(item.compaction.summary, item.compaction.error)
        Host.ThreadLogItem.KindCase.PERMISSION -> listOf(item.permission.title)
        Host.ThreadLogItem.KindCase.FORM -> listOf(item.form.message)
        Host.ThreadLogItem.KindCase.PLAN -> if (item.plan.hasMarkdown()) listOf(item.plan.markdown) else item.plan.entriesList.map { it.content }
        else -> emptyList()
    }

    /** The blocks a query is found in, by key, with how many times, in the log's order (Conversation.findAgain). */
    fun hits(query: String, log: ThreadLog): List<Pair<String, Int>> {
        val q = query.trim()
        if (q.isEmpty()) return emptyList()
        return log.blocks.mapNotNull { b ->
            val items = if (b.hasWork()) b.work.itemsList.map { log.items[it] } else listOf(log.items[b.item])
            val n = items.flatMap(::searchable).sumOf { matches(q, it).size }
            if (n > 0) b.key to n else null
        }
    }

    /** The block holding the match at a place among all of them; null when there is none (Conversation.target). */
    fun target(hits: List<Pair<String, Int>>, index: Int): String? {
        var i = index
        for ((key, n) in hits) {
            if (i < n) return key
            i -= n
        }
        return null
    }

    /** The match a step from the current one, going round at either end (Conversation.findStep). */
    fun step(hits: List<Pair<String, Int>>, index: Int, by: Int): Int {
        val total = hits.sumOf { it.second }
        if (total == 0) return 0
        return ((minOf(index, total - 1) + by) % total + total) % total
    }
}
