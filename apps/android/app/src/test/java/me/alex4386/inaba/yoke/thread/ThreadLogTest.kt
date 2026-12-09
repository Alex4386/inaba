package me.alex4386.inaba.yoke.thread

import com.google.protobuf.Value
import inaba.v1.Host
import me.alex4386.inaba.yoke.thread.ThreadLog.Block
import me.alex4386.inaba.yoke.thread.ThreadLog.Item
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The cases of InabaKit's ThreadTests.swift (and web/src/lib/thread-log.test.ts).
class ThreadLogTest {
    @Test fun aBatchFoldsAsOneEventAtATimeWould() {
        var one = ThreadLog()
        for (e in events) one = one.applying(listOf(e))
        assertEquals(one, ThreadLog().applying(events.subList(0, 3)).applying(events.subList(3, events.size)))
    }

    @Test fun aLogReadFromPartwayFoldsAsTheWholeWould() {
        val all = events + ev(9, rewound(1))
        // From inside the tool call: its update and a rewind above where it begins show nothing.
        assertFalse(ThreadLog().applying(all.drop(4)).items.any { it is Item.Tool || it is Item.User })
        assertEquals(1, ThreadLog().applying(all.subList(4, 8)).items.count { it is Item.Assistant })
        // From the start, the same update is kept with its call.
        val t = ThreadLog().applying(events).items.filterIsInstance<Item.Tool>().first()
        assertEquals(listOf("completed", "a", "ls"), listOf(t.status, t.output, t.title))
    }

    @Test fun aToolKeepsItsImagesAndTheirEventThroughUpdatesWithoutThem() {
        val image = Host.Attachment.newBuilder().setMimeType("image/png").setSize(3).build()
        val log = ThreadLog().applying(
            listOf(
                ev(1, tool("t", title = "Read a.png")),
                ev(2) { setToolCall(Host.ToolCall.newBuilder().setId("t").addImages(image)) },
                ev(3, tool("t", status = "completed")),
            ),
        )
        val t = log.items.filterIsInstance<Item.Tool>().first()
        assertEquals("completed", t.status)
        assertEquals(listOf(image), t.images)
        assertEquals(2L, t.imagesSeq)
    }

    @Test fun whatAResumedStreamSendsAgainIsSkipped() {
        assertEquals(ThreadLog().applying(events), ThreadLog().applying(events.subList(0, 5)).applying(events.drop(2)))
    }

    @Test fun deltasOfOneKindAreOneMessage() {
        assertEquals(Item.Assistant("hello", AT, 6), ThreadLog().applying(events).items.last())
    }

    @Test fun aFormStandsInForTheToolThatAsksThenSaysItsAnswer() {
        val answer = Value.newBuilder().setStringValue("A").build()
        val log = ThreadLog().applying(
            listOf(
                ev(1, tool("t", title = "Which?")),
                ev(2) { setFormRequest(Host.FormRequest.newBuilder().setRequestId("r").setMessage("Which?").setToolCallId("t")) },
                ev(3, tool("t", status = "completed")),
                ev(4) {
                    setPermissionResolved(
                        Host.PermissionResolved.newBuilder().setRequestId("r").setOptionId("accept")
                            .setContent(com.google.protobuf.Struct.newBuilder().putFields("question_0", answer)),
                    )
                },
            ),
        )
        assertEquals(1, log.items.size)
        val f = log.items.first() as Item.Form
        assertEquals("accept", f.answer)
        assertEquals(answer, f.content?.fieldsMap?.get("question_0"))
    }

    @Test fun plansAreKeptByIdPerTurnAndSuggestionsLastUntilThePersonSpeaks() {
        val log = ThreadLog().applying(
            listOf(
                ev(1, user("go")),
                ev(2, plan("plan", listOf("a" to "pending"))),
                ev(3, plan("approved", markdown = "# Do it")),
                ev(4, plan("plan", listOf("a" to "completed"))),
                ev(5, plan("plan:sub", listOf("b" to ""))),
                ev(6, plan("plan:sub", removed = true)),
                ev(7) { setNotice(Host.Notice.newBuilder().setSeverity("warning").setTitle("Limit").setDescription("soon")) },
                ev(8) { setPromptSuggestions(Host.PromptSuggestions.newBuilder().addSuggestions("run the tests")) },
            ),
        )
        val plans = log.items.filterIsInstance<Item.Plan>()
        assertEquals(listOf("plan", "approved"), plans.map { it.id })
        assertEquals("completed", plans[0].entries.first().status)
        assertEquals("# Do it", plans[1].markdown)
        assertEquals(Item.Notice("warning", "Limit", "soon"), log.items.last())
        assertEquals(listOf("run the tests"), log.suggestions)
        assertNull(log.applying(listOf(ev(9, user("ok")))).suggestions)
    }

    @Test fun aCompactionShowsOnceAsItLastStoodAndEndsWithItsTurn() {
        fun compaction(id: String, status: String, summary: String = ""): Host.Event.Builder.() -> Unit =
            { setCompaction(Host.Compaction.newBuilder().setId(id).setStatus(status).setSummary(summary)) }
        val log = ThreadLog().applying(
            listOf(
                ev(1, started),
                ev(2, compaction("a", "in_progress")),
                ev(3, compaction("a", "completed", "we did it")),
                ev(4, compaction("b", "in_progress")),
                ev(5) { setTurnEnded(Host.TurnEnded.getDefaultInstance()) },
            ),
        )
        assertEquals(
            listOf(listOf("a", "completed", "we did it"), listOf("b", "cancelled", "")),
            log.items.filterIsInstance<Item.Compaction>().map { listOf(it.id, it.status, it.summary) },
        )
    }

    private val two = listOf(
        ev(1, user("one")), ev(2, delta("a")), ev(3, user("two")), ev(4, delta("b")),
        ev(5) { setPromptSuggestions(Host.PromptSuggestions.newBuilder().addSuggestions("more")) },
    )

    @Test fun aRewindCutsAtItsMessageNotesItOnceAndDropsSuggestions() {
        val log = ThreadLog().applying(two + ev(6, rewound(3)))
        assertEquals(listOf("user", "assistant", "note"), kinds(log))
        assertNull(log.suggestions)
        assertEquals(listOf("user", "assistant", "note"), kinds(log.applying(listOf(ev(7, rewound(99))))))
    }

    @Test fun aRewindLeavesNoNoteWithNoMessageLeft() {
        assertEquals(emptyList<Item>(), ThreadLog().applying(two + ev(6, rewound(1))).items)
    }

    @Test fun aRewindPastWhatWasReadInClearsAPartialLog() {
        assertEquals(emptyList<Item>(), ThreadLog().applying(two.drop(2) + ev(6, rewound(1))).items)
    }

    @Test fun aTurnEndedOddlyOrFailedSaysSo() {
        val log = ThreadLog().applying(
            listOf(ev(1, user("x")), ev(2, started), ev(3, ended("cancelled")), ev(4, started), ev(5, ended(error = "boom")), ev(6, user("y", resume = true))),
        )
        assertEquals(Item.Note(ThreadLog.NoteKind.TurnEnded("cancelled")), log.items[2])
        assertEquals(Item.Error("boom", AT), log.items[4])
        assertEquals(Item.Restarted(AT), log.items[5])
    }

    @Test fun aSideChatForksThroughTheLastTurnThatEnded() {
        assertNull(ThreadLog().sideForkSeq)
        // Asked but not yet answered: nothing has ended to fork through.
        assertNull(ThreadLog().applying(events.subList(0, 7)).sideForkSeq)
        assertEquals(1L, ThreadLog().applying(events).sideForkSeq)
        // A second turn still running forks through the first.
        assertEquals(1L, ThreadLog().applying(events + listOf(ev(9, user("more")), ev(10, started), ev(11, delta("so")))).sideForkSeq)
        assertEquals(9L, ThreadLog().applying(events + listOf(ev(9, user("more")), ev(10, started), ev(11, ended()))).sideForkSeq)
    }

    @Test fun workAfterATurnEndedGetsATurnOfItsOwn() {
        val log = ThreadLog().applying(events + ev(9, delta("report")))
        val own = log.items[log.items.size - 2] as Item.Turn
        assertTrue(own.own)
        assertEquals(9L, own.seq)
    }

    @Test fun rawParamsArePrettyJson() {
        val params = Value.newBuilder().setStructValue(
            com.google.protobuf.Struct.newBuilder()
                .putFields("a", Value.newBuilder().setNumberValue(1.0).build())
                .putFields("b", Value.newBuilder().setStringValue("x\"y").build()),
        ).build()
        val log = ThreadLog().applying(listOf(ev(1) { setRaw(Host.RawEvent.newBuilder().setMethod("m").setParams(params)) }))
        assertEquals(Item.Raw("m", "{\n  \"a\": 1,\n  \"b\": \"x\\\"y\"\n}"), log.items.single())
    }
}

class ThreadBlocksTest {
    @Test fun aTurnsStepsFoldAndItsAnswerStandsAlone() {
        val blocks = ThreadLog.blocks(ThreadLog().applying(events).items)
        assertEquals(3, blocks.size)
        val work = blocks[1] as Block.Work
        assertTrue(work.turn.endedAt != null)
        assertEquals(2, work.work.size)
        assertEquals(Block.Single(Item.Assistant("hello", AT, 6)), blocks[2])
    }

    @Test fun aRunningTurnFoldsEvenItsTextAndAnAnswerAloneIsNotFolded() {
        val running = ThreadLog.blocks(ThreadLog().applying(listOf(ev(1, user("hi")), ev(2, started), ev(3, delta("so far")))).items)
        assertEquals(1, (running[1] as Block.Work).work.size)
        val plain = ThreadLog.blocks(ThreadLog().applying(listOf(ev(1, user("hi")), ev(2, started), ev(3, delta("hey")), ev(4, ended()))).items)
        assertEquals(2, plain.size)
    }

    @Test fun keysStayAndRepeatsAreCountedAfterTheLastMark() {
        val changes: Host.Event.Builder.() -> Unit = { setTurnChanges(Host.TurnChanges.getDefaultInstance()) }
        val keys = ThreadLog.keyed(ThreadLog.blocks(ThreadLog().applying(events + listOf(ev(9, changes), ev(10, changes))).items)).map { it.first }
        assertEquals(listOf("s1", "s2", "s6", "s6+1", "s6+2"), keys)
    }

    @Test fun theTurnsThatChangedFilesAreListedOldestFirst() {
        val log = ThreadLog().applying(
            events + listOf(
                ev(9) { setTurnChanges(Host.TurnChanges.newBuilder().setBefore("a").setAfter("b").setFiles(2)) },
                ev(10) { setTurnChanges(Host.TurnChanges.newBuilder().setBefore("b").setAfter("c")) },
            ),
        )
        assertEquals(listOf("b", "c"), log.turnChanges.map { it.after })
        assertEquals(2, log.turnChanges.first().files)
    }
}
