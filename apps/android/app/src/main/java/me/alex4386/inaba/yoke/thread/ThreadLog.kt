package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Struct
import com.google.protobuf.Value
import inaba.v1.Host

/**
 * How a thread's events become what the thread view shows: InabaKit's ThreadLog.swift (and web/src/lib/thread-log.ts),
 * kept in step with them. Times are epoch milliseconds, as java.time.Instant needs API 26.
 */
data class ThreadLog(
    val items: List<Item> = emptyList(),
    val lastSeq: Long = 0,
    /** The log begins after the thread's first event, as a long one opens at its last turns. */
    val partial: Boolean = false,
    /** What the agent offers the person to say next, until they say something. */
    val suggestions: List<String>? = null,
) {
    sealed interface Item {
        data class User(val text: String, val at: Long, val seq: Long, val attachments: List<Host.Attachment>) : Item
        data class Assistant(val text: String, val at: Long, val seq: Long) : Item
        data class Thought(val text: String, val at: Long) : Item
        data class Error(val text: String, val at: Long) : Item

        /** One of the agent's plans for the turn, as it last stood. id is empty for an agent that keeps one plan. */
        data class Plan(val id: String, val entries: List<Host.Plan.Entry>, val markdown: String?) : Item
        data class Notice(val severity: String, val title: String, val description: String) : Item

        /** The agent compacting its context; status is in_progress, completed, failed or cancelled. */
        data class Compaction(val id: String, val status: String, val summary: String, val error: String) : Item
        data class Note(val note: NoteKind) : Item

        /** inaba's own message carrying on a turn the host's restart cut short, in place of a person's. */
        data class Restarted(val at: Long) : Item

        /** agents are a background workflow's; images those the tool gave back, and imagesSeq the event carrying them. */
        data class Tool(
            val id: String, val title: String, val kind: String, val status: String, val input: String, val output: String,
            val agents: List<Host.WorkflowAgent>, val images: List<Host.Attachment> = emptyList(), val imagesSeq: Long = 0,
        ) : Item
        data class Permission(val requestId: String, val title: String, val options: List<Host.PermissionRequest.Option>, val answer: String? = null) : Item

        /** A form the agent asks the person to fill in; answer is accept, decline or cancelled. */
        data class Form(
            val requestId: String, val message: String, val schema: Struct, val url: String?,
            val answer: String? = null, val content: Struct? = null, val toolId: String?,
        ) : Item
        data class Raw(val method: String, val json: String) : Item
        data class Changes(val before: String, val after: String, val files: Int, val additions: Int, val deletions: Int) : Item

        /** Where a turn began and, once over, ended. An own turn is work the agent did after its turn had ended. */
        data class Turn(val seq: Long, val startedAt: Long, val endedAt: Long? = null, val own: Boolean = false) : Item
    }

    sealed interface NoteKind {
        data object Rewound : NoteKind

        /** Taken back in the agent's session elsewhere: it goes on in that session rather than a new one. */
        data object RewoundElsewhere : NoteKind
        data class ProviderChanged(val from: String, val to: String) : NoteKind
        data class TurnEnded(val reason: String) : NoteKind
        data object ToTerminal : NoteKind
        data object FromTerminal : NoteKind
    }

    /** A turn's steps folded into one block, or an item standing on its own. */
    sealed interface Block {
        data class Single(val item: Item) : Block
        data class Work(val turn: Item.Turn, val work: List<Item>) : Block
    }

    /** The turns that changed files, oldest first. */
    val turnChanges: List<Item.Changes> get() = items.filterIsInstance<Item.Changes>()

    /** Where a side chat forks: the message that began the last turn to end; null until a turn has ended. */
    val sideForkSeq: Long?
        get() {
            var seq: Long? = null
            var asked: Long? = null
            for (item in items) {
                if (item is Item.User) asked = item.seq
                if (item is Item.Turn && item.endedAt != null) seq = asked
            }
            return seq
        }

    /** Folds events that arrived together. Events at or before lastSeq were already applied. */
    fun applying(events: List<Host.Event>): ThreadLog {
        if (events.none { it.seq > lastSeq }) return this
        val f = Fold(this)
        f.locate()
        events.forEach(f::fold)
        return f.log()
    }

    companion object {
        fun time(e: Host.Event): Long = if (e.hasTime()) e.time.seconds * 1000 + e.time.nanos / 1_000_000 else System.currentTimeMillis()

        /** A workflow's agents stay in view, as they go on after the turn that started them. */
        fun isWork(item: Item): Boolean = item is Item.Thought || item is Item.Raw || (item is Item.Tool && item.agents.isEmpty())

        /**
         * Lays a transcript out for reading. Within each turn, the steps the agent took become one foldable block,
         * and the turn's last message stands on its own as the answer. Questions, errors and notes stay in view.
         */
        fun blocks(items: List<Item>): List<Block> {
            val out = mutableListOf<Block>()
            var i = 0
            while (i < items.size) {
                val turn = items[i]
                if (turn !is Item.Turn) {
                    out += Block.Single(turn)
                    i++
                    continue
                }
                var end = i + 1
                while (end < items.size && items[end] !is Item.Turn && items[end] !is Item.User) end++
                val rest = items.subList(i + 1, end)
                val answer = if (turn.endedAt == null) -1 else rest.indexOfLast { it is Item.Assistant }
                val folded = rest.indices.filter { j -> j != answer && (isWork(rest[j]) || rest[j] is Item.Assistant) }.toMutableSet()
                if (folded.any { isWork(rest[it]) } || turn.endedAt == null) {
                    out += Block.Work(turn, folded.sorted().map { rest[it] })
                } else {
                    folded.clear()
                }
                // What is not folded stays in its original order.
                rest.forEachIndexed { j, it -> if (j == answer || j !in folded) out += Block.Single(it) }
                i = end
            }
            return out
        }

        /**
         * Keys for the blocks that stay with them as older turns are read in above. One without a mark of its own
         * is keyed after the last block before it that has one.
         */
        fun keyed(list: List<Block>): List<Pair<String, Block>> {
            var mark = "top"
            var n = 0
            val used = HashSet<String>()
            return list.map { b ->
                val own = when (b) {
                    is Block.Work -> "s${b.turn.seq}"
                    is Block.Single -> when (val it = b.item) {
                        is Item.User -> "s${it.seq}"
                        is Item.Assistant -> "s${it.seq}"
                        is Item.Tool -> "t${it.id}"
                        is Item.Permission -> "p${it.requestId}"
                        is Item.Form -> "p${it.requestId}"
                        else -> null
                    }
                }
                // A provider reusing an id is no reason to break the list.
                if (own != null && used.add(own)) {
                    mark = own
                    n = 0
                    own to b
                } else {
                    "$mark+${++n}" to b
                }
            }
        }

        /** A JSON value, indented by two, as the raw rows show it: javalite has no JsonFormat. */
        fun prettyJson(v: Value, indent: String = ""): String {
            val inner = "$indent  "
            return when (v.kindCase) {
                Value.KindCase.NUMBER_VALUE -> v.numberValue.let { if (it == Math.rint(it) && Math.abs(it) < 1e15) it.toLong().toString() else it.toString() }
                Value.KindCase.STRING_VALUE -> quote(v.stringValue)
                Value.KindCase.BOOL_VALUE -> v.boolValue.toString()
                Value.KindCase.STRUCT_VALUE -> v.structValue.fieldsMap.takeIf { it.isNotEmpty() }
                    ?.entries?.joinToString(",\n", "{\n", "\n$indent}") { (k, x) -> "$inner${quote(k)}: ${prettyJson(x, inner)}" } ?: "{}"
                Value.KindCase.LIST_VALUE -> v.listValue.valuesList.takeIf { it.isNotEmpty() }
                    ?.joinToString(",\n", "[\n", "\n$indent]") { "$inner${prettyJson(it, inner)}" } ?: "[]"
                else -> "null"
            }
        }

        private fun quote(s: String) = buildString {
            append('"')
            for (c in s) {
                when {
                    c == '"' -> append("\\\"")
                    c == '\\' -> append("\\\\")
                    c == '\n' -> append("\\n")
                    c == '\t' -> append("\\t")
                    c == '\r' -> append("\\r")
                    c < ' ' -> append("\\u%04x".format(c.code))
                    else -> append(c)
                }
            }
            append('"')
        }
    }
}

/** A log being folded: tools has where each tool call, or the form standing in for it, is, and turn where the last turn is. */
private class Fold(log: ThreadLog) {
    private val items = log.items.toMutableList()
    private var lastSeq = log.lastSeq
    private var partial = log.partial
    private var suggestions = log.suggestions
    private val tools = HashMap<String, Int>()
    private var turn = -1

    fun log() = ThreadLog(items.toList(), lastSeq, partial, suggestions)

    fun locate() {
        tools.clear()
        turn = -1
        items.forEachIndexed { i, it ->
            when (it) {
                is ThreadLog.Item.Tool -> tools[it.id] = i
                is ThreadLog.Item.Form -> it.toolId?.let { id -> tools[id] = i }
                is ThreadLog.Item.Turn -> turn = i
                else -> {}
            }
        }
    }

    /**
     * Gives work the agent does after its turn ended a turn of its own, so it does not fold the ended turn's answer away.
     * shortcut: the own turn shows as done while the agent still works, as nothing says when it stops.
     */
    private fun continueTurn(at: Long, seq: Long) {
        val t = items.getOrNull(turn) as? ThreadLog.Item.Turn ?: return
        if (t.endedAt == null) return
        if (t.own) {
            items[turn] = t.copy(endedAt = at)
        } else {
            items += ThreadLog.Item.Turn(seq, at, at, own = true)
            turn = items.size - 1
        }
    }

    fun fold(e: Host.Event) {
        if (e.seq <= lastSeq) return
        if (lastSeq == 0L) partial = e.seq > 1
        lastSeq = e.seq
        val at = ThreadLog.time(e)
        val partial = partial
        when (e.payloadCase) {
            Host.Event.PayloadCase.USER_MESSAGE -> {
                val m = e.userMessage
                suggestions = null
                items += if (m.resume) ThreadLog.Item.Restarted(at) else ThreadLog.Item.User(m.text, at, e.seq, m.attachmentsList)
            }
            Host.Event.PayloadCase.REWOUND -> {
                val r = e.rewound
                // Everything from the message rewound to onward is no longer part of the conversation.
                val i = items.indexOfFirst { it is ThreadLog.Item.User && it.seq == r.toSeq }
                if (i >= 0) {
                    items.subList(i, items.size).clear()
                } else if (partial) {
                    // A message not read in yet is above all that is, so none of it stands.
                    items.clear()
                }
                // One note for rewinds in a row, and none when no conversation is left above it.
                while (items.lastOrNull().let { it is ThreadLog.Item.Note && (it.note == ThreadLog.NoteKind.Rewound || it.note == ThreadLog.NoteKind.RewoundElsewhere) }) {
                    items.removeAt(items.size - 1)
                }
                if (items.any { it is ThreadLog.Item.User }) {
                    items += ThreadLog.Item.Note(if (r.elsewhere) ThreadLog.NoteKind.RewoundElsewhere else ThreadLog.NoteKind.Rewound)
                }
                suggestions = null
                locate()
            }
            Host.Event.PayloadCase.PROVIDER_CHANGED ->
                items += ThreadLog.Item.Note(ThreadLog.NoteKind.ProviderChanged(e.providerChanged.from, e.providerChanged.provider))
            Host.Event.PayloadCase.TEXT_DELTA -> {
                continueTurn(at, e.seq)
                val d = e.textDelta
                val thought = d.kind == Host.TextDelta.Kind.KIND_THOUGHT
                // Consecutive chunks of the same kind are one message.
                val last = items.lastOrNull()
                when {
                    last is ThreadLog.Item.Thought && thought -> items[items.size - 1] = last.copy(text = last.text + d.text)
                    last is ThreadLog.Item.Assistant && !thought -> items[items.size - 1] = last.copy(text = last.text + d.text)
                    else -> items += if (thought) ThreadLog.Item.Thought(d.text, at) else ThreadLog.Item.Assistant(d.text, at, e.seq)
                }
            }
            Host.Event.PayloadCase.TOOL_CALL -> {
                val c = e.toolCall
                val index = tools[c.id]
                val found = index?.let { items[it] }
                // A tool that asks through a form, such as AskUserQuestion, shows as the form alone.
                if (found is ThreadLog.Item.Form) return
                val old = found as? ThreadLog.Item.Tool
                // A late update to a tool whose call is above where the log begins: it shows once that is read in.
                if (partial && c.title.isEmpty() && old == null) return
                // Late updates to a tool from an ended turn stay with it; only a new tool continues.
                if (old == null) continueTurn(at, e.seq)
                // Updates carry only what changed.
                val next = ThreadLog.Item.Tool(
                    id = c.id,
                    title = c.title.ifEmpty { old?.title ?: "" },
                    kind = c.kind.ifEmpty { old?.kind ?: "" },
                    status = c.status.ifEmpty { old?.status ?: "" },
                    input = c.input.ifEmpty { old?.input ?: "" },
                    output = c.output.ifEmpty { old?.output ?: "" },
                    agents = c.agentsList.ifEmpty { old?.agents ?: emptyList() },
                    images = c.imagesList.ifEmpty { old?.images ?: emptyList() },
                    imagesSeq = if (c.imagesList.isEmpty()) old?.imagesSeq ?: 0 else e.seq,
                )
                if (old != null && index != null) {
                    items[index] = next
                } else {
                    items += next
                    tools[c.id] = items.size - 1
                }
            }
            Host.Event.PayloadCase.PERMISSION_REQUEST -> {
                val p = e.permissionRequest
                items += ThreadLog.Item.Permission(p.requestId, p.title, p.optionsList)
            }
            Host.Event.PayloadCase.FORM_REQUEST -> {
                val p = e.formRequest
                val toolId = p.toolCallId.ifEmpty { null }
                val form = ThreadLog.Item.Form(p.requestId, p.message, p.schema, p.url.ifEmpty { null }, toolId = toolId)
                // In place of the tool that asks, so the question is shown once, where it was asked.
                val i = toolId?.let { tools[it] }
                if (i != null && items[i] is ThreadLog.Item.Tool) {
                    items[i] = form
                } else {
                    items += form
                    if (toolId != null) tools[toolId] = items.size - 1
                }
            }
            Host.Event.PayloadCase.PERMISSION_RESOLVED -> {
                val r = e.permissionResolved
                val answer = r.optionId.ifEmpty { "cancelled" }
                val i = items.indexOfFirst {
                    (it is ThreadLog.Item.Permission && it.requestId == r.requestId) || (it is ThreadLog.Item.Form && it.requestId == r.requestId)
                }
                if (i < 0) return
                when (val it = items[i]) {
                    is ThreadLog.Item.Permission -> items[i] = it.copy(answer = answer)
                    is ThreadLog.Item.Form -> items[i] = it.copy(answer = answer, content = if (r.hasContent()) r.content else null)
                    else -> {}
                }
            }
            Host.Event.PayloadCase.TURN_STARTED -> {
                items += ThreadLog.Item.Turn(e.seq, at)
                turn = items.size - 1
            }
            Host.Event.PayloadCase.TURN_ENDED -> {
                val t = items.getOrNull(turn) as? ThreadLog.Item.Turn
                if (t != null) {
                    items[turn] = t.copy(endedAt = at)
                    // A compaction the agent never said the end of, as when it died, is over with the turn.
                    for (j in turn + 1 until items.size) {
                        val c = items[j]
                        if (c is ThreadLog.Item.Compaction && c.status == "in_progress") items[j] = c.copy(status = "cancelled")
                    }
                }
                val r = e.turnEnded
                if (r.error.isNotEmpty()) {
                    items += ThreadLog.Item.Error(r.error, at)
                } else if (r.stopReason.isNotEmpty() && r.stopReason != "end_turn" && r.stopReason != "host_restarted") {
                    // Cut short by the host's restart and going on: the next turn says so.
                    items += ThreadLog.Item.Note(ThreadLog.NoteKind.TurnEnded(r.stopReason))
                }
            }
            Host.Event.PayloadCase.PLAN -> {
                // A plan is sent whole each time it changes; the turn shows each of its plans once, as it stands.
                val p = e.plan
                val asked = items.indexOfLast { it is ThreadLog.Item.User }
                val i = items.indexOfLast { it is ThreadLog.Item.Plan && it.id == p.id }
                val plan = ThreadLog.Item.Plan(p.id, p.entriesList, p.markdown.ifEmpty { null })
                if (p.removed) {
                    if (i > asked) {
                        items.removeAt(i)
                        locate()
                    }
                } else if (i > asked) {
                    items[i] = plan
                } else {
                    items += plan
                }
            }
            Host.Event.PayloadCase.NOTICE -> e.notice.let { items += ThreadLog.Item.Notice(it.severity, it.title, it.description) }
            Host.Event.PayloadCase.COMPACTION -> {
                // Its end takes the place of its start.
                val c = e.compaction
                val next = ThreadLog.Item.Compaction(c.id, c.status, c.summary, c.error)
                val i = items.indexOfLast { it is ThreadLog.Item.Compaction && it.id == c.id }
                if (i >= 0) items[i] = next else items += next
            }
            Host.Event.PayloadCase.PROMPT_SUGGESTIONS -> suggestions = e.promptSuggestions.suggestionsList.ifEmpty { null }
            Host.Event.PayloadCase.TURN_CHANGES -> e.turnChanges.let {
                items += ThreadLog.Item.Changes(it.before, it.after, it.files, it.additions, it.deletions)
            }
            Host.Event.PayloadCase.MODE_CHANGED -> items += ThreadLog.Item.Note(
                if (e.modeChanged.mode == Host.ThreadMode.THREAD_MODE_TERMINAL) ThreadLog.NoteKind.ToTerminal else ThreadLog.NoteKind.FromTerminal,
            )
            Host.Event.PayloadCase.RAW -> items += ThreadLog.Item.Raw(e.raw.method, if (e.raw.hasParams()) ThreadLog.prettyJson(e.raw.params) else "")
            else -> {}
        }
    }
}
