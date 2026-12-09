package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Timestamp
import inaba.v1.Host

// The fixtures of InabaKit's ThreadTests.swift, so the clients fold a thread alike.

val time: Timestamp = Timestamp.newBuilder().setSeconds(1_700_000_000).build()
const val AT = 1_700_000_000_000L

fun ev(seq: Long, payload: Host.Event.Builder.() -> Unit): Host.Event = Host.Event.newBuilder().setSeq(seq).setTime(time).apply(payload).build()

fun user(text: String, resume: Boolean = false): Host.Event.Builder.() -> Unit = { setUserMessage(Host.UserMessage.newBuilder().setText(text).setResume(resume)) }

fun delta(text: String, thought: Boolean = false): Host.Event.Builder.() -> Unit = {
    setTextDelta(Host.TextDelta.newBuilder().setText(text).setKind(if (thought) Host.TextDelta.Kind.KIND_THOUGHT else Host.TextDelta.Kind.KIND_MESSAGE))
}

fun tool(id: String, title: String = "", status: String = "", output: String = ""): Host.Event.Builder.() -> Unit = {
    setToolCall(Host.ToolCall.newBuilder().setId(id).setTitle(title).setStatus(status).setOutput(output))
}

fun ended(reason: String = "end_turn", error: String = ""): Host.Event.Builder.() -> Unit = { setTurnEnded(Host.TurnEnded.newBuilder().setStopReason(reason).setError(error)) }

val started: Host.Event.Builder.() -> Unit = { setTurnStarted(Host.TurnStarted.getDefaultInstance()) }

fun rewound(to: Long): Host.Event.Builder.() -> Unit = { setRewound(Host.Rewound.newBuilder().setToSeq(to)) }

fun plan(id: String, entries: List<Pair<String, String>> = emptyList(), markdown: String = "", removed: Boolean = false): Host.Event.Builder.() -> Unit = {
    setPlan(
        Host.Plan.newBuilder().setId(id).setMarkdown(markdown).setRemoved(removed)
            .addAllEntries(entries.map { (c, s) -> Host.Plan.Entry.newBuilder().setContent(c).setStatus(s).build() }),
    )
}

val events = listOf(
    ev(1, user("hi")),
    ev(2, started),
    ev(3, delta("hm", thought = true)),
    ev(4, tool("t", title = "ls", status = "pending")),
    ev(5, tool("t", status = "completed", output = "a")),
    ev(6, delta("he")),
    ev(7, delta("llo")),
    ev(8, ended()),
)

fun kinds(log: ThreadLog) = log.items.map { it::class.simpleName!!.lowercase() }
