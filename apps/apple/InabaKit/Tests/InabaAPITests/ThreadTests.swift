import Foundation
@testable import InabaAPI
import XCTest

// The same cases as web/src/lib/thread-log.test.ts, so both clients fold a thread alike.

private let time = Google_Protobuf_Timestamp(seconds: 1_700_000_000, nanos: 0)

private func ev(_ seq: UInt64, _ payload: Inaba_V1_Event.OneOf_Payload) -> Inaba_V1_Event {
    var e = Inaba_V1_Event()
    (e.seq, e.time, e.payload) = (seq, time, payload)
    return e
}

private func user(_ text: String, resume: Bool = false) -> Inaba_V1_Event.OneOf_Payload {
    var m = Inaba_V1_UserMessage()
    (m.text, m.resume) = (text, resume)
    return .userMessage(m)
}

private func delta(_ text: String, thought: Bool = false) -> Inaba_V1_Event.OneOf_Payload {
    var d = Inaba_V1_TextDelta()
    (d.text, d.kind) = (text, thought ? .thought : .message)
    return .textDelta(d)
}

private func tool(_ id: String, title: String = "", status: String = "", output: String = "") -> Inaba_V1_Event.OneOf_Payload {
    var t = Inaba_V1_ToolCall()
    (t.id, t.title, t.status, t.output) = (id, title, status, output)
    return .toolCall(t)
}

private func ended(_ reason: String = "end_turn", error: String = "") -> Inaba_V1_Event.OneOf_Payload {
    var t = Inaba_V1_TurnEnded()
    (t.stopReason, t.error) = (reason, error)
    return .turnEnded(t)
}

private func rewound(_ to: UInt64) -> Inaba_V1_Event.OneOf_Payload {
    var r = Inaba_V1_Rewound()
    r.toSeq = to
    return .rewound(r)
}

private func plan(_ id: String, _ entries: [(String, String)] = [], markdown: String = "", removed: Bool = false) -> Inaba_V1_Event.OneOf_Payload {
    var p = Inaba_V1_Plan()
    (p.id, p.markdown, p.removed) = (id, markdown, removed)
    p.entries = entries.map { var e = Inaba_V1_Plan.Entry(); (e.content, e.status) = $0; return e }
    return .plan(p)
}

private let events = [
    ev(1, user("hi")),
    ev(2, .turnStarted(.init())),
    ev(3, delta("hm", thought: true)),
    ev(4, tool("t", title: "ls", status: "pending")),
    ev(5, tool("t", status: "completed", output: "a")),
    ev(6, delta("he")),
    ev(7, delta("llo")),
    ev(8, ended()),
]

private func kinds(_ log: ThreadLog) -> [String] {
    log.items.map { String(describing: $0).prefix { $0 != "(" }.description }
}

final class ThreadLogTests: XCTestCase {
    func testABatchFoldsAsOneEventAtATimeWould() {
        var one = ThreadLog()
        for e in events { one.apply([e]) }
        let batched = ThreadLog().applying(Array(events[0..<3])).applying(Array(events[3...]))
        XCTAssertEqual(batched, one)
    }

    func testALogReadFromPartwayFoldsAsTheWholeWould() {
        let all = events + [ev(9, rewound(1))]
        // From inside the tool call: its update and a rewind above where it begins show nothing.
        XCTAssertFalse(ThreadLog().applying(Array(all[4...])).items.contains { if case .tool = $0 { true } else if case .user = $0 { true } else { false } })
        XCTAssertEqual(ThreadLog().applying(Array(all[4..<8])).items.filter { if case .assistant = $0 { true } else { false } }.count, 1)
        // From the start, the same update is kept with its call.
        let t = ThreadLog().applying(events).items.compactMap { if case .tool(let t) = $0 { t } else { nil } }.first
        XCTAssertEqual(t?.status, "completed")
        XCTAssertEqual(t?.output, "a")
        XCTAssertEqual(t?.title, "ls")
    }

    func testAToolKeepsItsImagesAndTheirEventThroughUpdatesWithoutThem() {
        var image = Inaba_V1_Attachment()
        (image.mimeType, image.size) = ("image/png", 3)
        var withImage = Inaba_V1_ToolCall()
        (withImage.id, withImage.images) = ("t", [image])
        let log = ThreadLog().applying([ev(1, tool("t", title: "Read a.png")), ev(2, .toolCall(withImage)), ev(3, tool("t", status: "completed"))])
        let t = log.items.compactMap { if case .tool(let t) = $0 { t } else { nil } }.first
        XCTAssertEqual(t?.status, "completed")
        XCTAssertEqual(t?.images, [image])
        XCTAssertEqual(t?.imagesSeq, 2)
    }

    func testWhatAResumedStreamSendsAgainIsSkipped() {
        let once = ThreadLog().applying(events)
        XCTAssertEqual(ThreadLog().applying(Array(events[0..<5])).applying(Array(events[2...])), once)
    }

    func testDeltasOfOneKindAreOneMessage() {
        let log = ThreadLog().applying(events)
        XCTAssertEqual(log.items.last, .assistant(text: "hello", at: time.date, seq: 6))
    }

    func testAFormStandsInForTheToolThatAsksThenSaysItsAnswer() {
        var form = Inaba_V1_FormRequest()
        (form.requestID, form.message, form.toolCallID) = ("r", "Which?", "t")
        var resolved = Inaba_V1_PermissionResolved()
        (resolved.requestID, resolved.optionID) = ("r", "accept")
        resolved.content.fields["question_0"] = .init(stringValue: "A")
        let log = ThreadLog().applying([ev(1, tool("t", title: "Which?")), ev(2, .formRequest(form)), ev(3, tool("t", status: "completed")), ev(4, .permissionResolved(resolved))])
        XCTAssertEqual(log.items.count, 1)
        guard case .form(let f) = log.items.first else { return XCTFail("no form") }
        XCTAssertEqual(f.answer, "accept")
        XCTAssertEqual(f.content?.fields["question_0"], .init(stringValue: "A"))
    }

    func testPlansAreKeptByIdPerTurnAndSuggestionsLastUntilThePersonSpeaks() {
        var notice = Inaba_V1_Notice()
        (notice.severity, notice.title, notice.description_p) = ("warning", "Limit", "soon")
        var suggestions = Inaba_V1_PromptSuggestions()
        suggestions.suggestions = ["run the tests"]
        let log = ThreadLog().applying([
            ev(1, user("go")),
            ev(2, plan("plan", [("a", "pending")])),
            ev(3, plan("approved", markdown: "# Do it")),
            ev(4, plan("plan", [("a", "completed")])),
            ev(5, plan("plan:sub", [("b", "")])),
            ev(6, plan("plan:sub", removed: true)),
            ev(7, .notice(notice)),
            ev(8, .promptSuggestions(suggestions)),
        ])
        let plans = log.items.compactMap { if case .plan(let p) = $0 { p } else { nil } }
        XCTAssertEqual(plans.map(\.id), ["plan", "approved"])
        XCTAssertEqual(plans[0].entries.first?.status, "completed")
        XCTAssertEqual(plans[1].markdown, "# Do it")
        XCTAssertEqual(log.items.last, .notice(severity: "warning", title: "Limit", description: "soon"))
        XCTAssertEqual(log.suggestions, ["run the tests"])
        XCTAssertNil(log.applying([ev(9, user("ok"))]).suggestions)
    }

    func testACompactionShowsOnceAsItLastStoodAndEndsWithItsTurn() {
        func compaction(_ id: String, _ status: String, _ summary: String = "") -> Inaba_V1_Event.OneOf_Payload {
            .compaction(.with { ($0.id, $0.status, $0.summary) = (id, status, summary) })
        }
        let log = ThreadLog().applying([
            ev(1, .turnStarted(.init())),
            ev(2, compaction("a", "in_progress")),
            ev(3, compaction("a", "completed", "we did it")),
            ev(4, compaction("b", "in_progress")),
            ev(5, .turnEnded(.init())),
        ])
        let got = log.items.compactMap { if case .compaction(let c) = $0 { [c.id, c.status, c.summary] } else { nil } }
        XCTAssertEqual(got, [["a", "completed", "we did it"], ["b", "cancelled", ""]])
    }

    private let two = [ev(1, user("one")), ev(2, delta("a")), ev(3, user("two")), ev(4, delta("b")), ev(5, .promptSuggestions(.with { $0.suggestions = ["more"] }))]

    func testARewindCutsAtItsMessageNotesItOnceAndDropsSuggestions() {
        let log = ThreadLog().applying(two + [ev(6, rewound(3))])
        XCTAssertEqual(kinds(log), ["user", "assistant", "note"])
        XCTAssertNil(log.suggestions)
        XCTAssertEqual(kinds(log.applying([ev(7, rewound(99))])), ["user", "assistant", "note"])
    }

    func testARewindLeavesNoNoteWithNoMessageLeft() {
        XCTAssertEqual(ThreadLog().applying(two + [ev(6, rewound(1))]).items, [])
    }

    func testARewindPastWhatWasReadInClearsAPartialLog() {
        XCTAssertEqual(ThreadLog().applying(Array(two[2...]) + [ev(6, rewound(1))]).items, [])
    }

    func testATurnEndedOddlyOrFailedSaysSo() {
        let log = ThreadLog().applying([ev(1, user("x")), ev(2, .turnStarted(.init())), ev(3, ended("cancelled")), ev(4, .turnStarted(.init())), ev(5, ended(error: "boom")), ev(6, user("y", resume: true))])
        XCTAssertEqual(log.items[2], .note(.turnEnded(reason: "cancelled")))
        XCTAssertEqual(log.items[4], .error(text: "boom", at: time.date))
        XCTAssertEqual(log.items[5], .restarted(at: time.date))
    }

    func testASideChatForksThroughTheLastTurnThatEnded() {
        XCTAssertNil(ThreadLog().sideForkSeq)
        // Asked but not yet answered: nothing has ended to fork through.
        XCTAssertNil(ThreadLog().applying(Array(events[0..<7])).sideForkSeq)
        XCTAssertEqual(ThreadLog().applying(events).sideForkSeq, 1)
        // A second turn still running forks through the first.
        XCTAssertEqual(ThreadLog().applying(events + [ev(9, user("more")), ev(10, .turnStarted(.init())), ev(11, delta("so"))]).sideForkSeq, 1)
        XCTAssertEqual(ThreadLog().applying(events + [ev(9, user("more")), ev(10, .turnStarted(.init())), ev(11, ended())]).sideForkSeq, 9)
    }

    func testWorkAfterATurnEndedGetsATurnOfItsOwn() {
        let log = ThreadLog().applying(events + [ev(9, delta("report"))])
        guard case .turn(let own) = log.items[log.items.count - 2] else { return XCTFail("no own turn") }
        XCTAssertTrue(own.own)
        XCTAssertEqual(own.seq, 9)
    }
}

final class ThreadBlocksTests: XCTestCase {
    func testATurnsStepsFoldAndItsAnswerStandsAlone() {
        let blocks = ThreadLog.blocks(ThreadLog().applying(events).items)
        XCTAssertEqual(blocks.count, 3)
        guard case .work(let turn, let work) = blocks[1] else { return XCTFail("no work") }
        XCTAssertNotNil(turn.endedAt)
        XCTAssertEqual(work.count, 2)
        XCTAssertEqual(blocks[2], .item(.assistant(text: "hello", at: time.date, seq: 6)))
    }

    func testARunningTurnFoldsEvenItsTextAndAnAnswerAloneIsNotFolded() {
        let running = ThreadLog.blocks(ThreadLog().applying([ev(1, user("hi")), ev(2, .turnStarted(.init())), ev(3, delta("so far"))]).items)
        guard case .work(_, let work) = running[1] else { return XCTFail("no work") }
        XCTAssertEqual(work.count, 1)
        let plain = ThreadLog.blocks(ThreadLog().applying([ev(1, user("hi")), ev(2, .turnStarted(.init())), ev(3, delta("hey")), ev(4, ended())]).items)
        XCTAssertEqual(plain.count, 2)
    }

    func testKeysStayAndRepeatsAreCountedAfterTheLastMark() {
        let keys = ThreadLog.keyed(ThreadLog.blocks(ThreadLog().applying(events + [ev(9, .turnChanges(.init())), ev(10, .turnChanges(.init()))]).items)).map(\.key)
        XCTAssertEqual(keys, ["s1", "s2", "s6", "s6+1", "s6+2"])
    }

    func testTheTurnsThatChangedFilesAreListedOldestFirst() {
        let log = ThreadLog().applying(events + [ev(9, .turnChanges(.with { ($0.before, $0.after, $0.files) = ("a", "b", 2) })), ev(10, .turnChanges(.with { ($0.before, $0.after) = ("b", "c") }))])
        XCTAssertEqual(log.turnChanges.map(\.after), ["b", "c"])
        XCTAssertEqual(log.turnChanges.first?.files, 2)
    }
}

final class ThreadMetaTests: XCTestCase {
    func testEventsSayWhatTheyChangeOnTheThread() {
        var t = Inaba_V1_Thread()
        t.lastSeq = 1
        var title = Inaba_V1_ThreadTitle()
        title.title = "  Fix the build\nand more"
        let next = ThreadMeta.withEvents(t, [ev(1, .turnStarted(.init())), ev(2, .turnStarted(.init())), ev(3, .threadTitle(title)), ev(4, tool("x", title: "Bash"))])
        XCTAssertEqual(next.status, .running)
        XCTAssertEqual(next.title, "Fix the build")
        XCTAssertEqual(next.activity, "Bash")
        XCTAssertEqual(next.lastSeq, 4)
        t.named = true
        t.title = "mine"
        XCTAssertEqual(ThreadMeta.withEvents(t, [ev(2, .threadTitle(title))]).title, "mine")
        XCTAssertTrue(ThreadMeta.needsRead([ev(2, ended())]))
        XCTAssertFalse(ThreadMeta.needsRead([ev(2, tool("x", title: "a"))]))
        // A task started or ended in the background: the tasks waited on are read, not carried.
        XCTAssertTrue(ThreadMeta.needsRead([ev(2, .toolCall(.with { $0.id = "x"; $0.background = "" }))]))
        // A message queued, from a notification's reply or another tab, is not in the event: the queue is read.
        XCTAssertTrue(ThreadMeta.needsRead([ev(2, .queueChanged(.init()))]))
    }

    func testALongTitleIsCut() {
        XCTAssertEqual(ThreadMeta.titleFrom(String(repeating: "a", count: 100)).count, 80)
    }
}

final class ThreadTextTests: XCTestCase {
    func testQuotesPlansAndMatches() {
        XCTAssertEqual(ThreadText.quote(" a\n\nb "), "> a\n>\n> b\n\n")
        var e = Inaba_V1_Plan.Entry()
        (e.content, e.status) = ("x", "in_progress")
        XCTAssertEqual(ThreadText.planMarkdown([e]), "- [ ] x (in progress)")
        XCTAssertEqual(ThreadText.matches(of: "ab", in: "AbabxAB").count, 3)
    }

    func testTheComposerKnowsItsCommandsTriggersAndCaps() {
        XCTAssertEqual(ComposerInput.builtin("/clear  start over")?.arg, "start over")
        XCTAssertNil(ComposerInput.builtin("/clearer"))
        XCTAssertEqual(ComposerInput.builtin("/side why?")?.command, "side")
        XCTAssertEqual(ComposerInput.trigger("/com"), .command(query: "com"))
        let text = "see @src/ma"
        XCTAssertEqual(ComposerInput.trigger(text), .file(query: "src/ma", start: text.firstIndex(of: "@")!))
        XCTAssertNil(ComposerInput.trigger("mail me@home"))
        XCTAssertEqual(ComposerInput.mentions("@a and @b and @a").map(\.path), ["a", "b"])
        // The host's caps and rule, through libinaba.
        XCTAssertEqual([ComposerInput.maxAttachments, ComposerInput.maxImageBytes, ComposerInput.maxFileBytes, ComposerInput.maxTotalBytes],
                       [20, 5 << 20, 10 << 20, 20 << 20])
        XCTAssertEqual(ComposerInput.problem(size: 0, mimeType: "image/png", heldCount: 0, heldBytes: 0), .empty)
        XCTAssertEqual(ComposerInput.problem(size: 1, mimeType: "image/png", heldCount: 20, heldBytes: 0), .tooMany)
        XCTAssertEqual(ComposerInput.problem(size: 6 << 20, mimeType: "image/png", heldCount: 0, heldBytes: 0), .imageTooLarge)
        XCTAssertNil(ComposerInput.problem(size: 6 << 20, mimeType: "text/plain", heldCount: 0, heldBytes: 0))
        XCTAssertEqual(ComposerInput.problem(size: 11 << 20, mimeType: "", heldCount: 0, heldBytes: 0), .fileTooLarge)
        XCTAssertEqual(ComposerInput.problem(size: 6 << 20, mimeType: "text/plain", heldCount: 0, heldBytes: 15 << 20), .totalTooLarge)
        XCTAssertNil(ComposerInput.problem(size: 1, mimeType: "", heldCount: 19, heldBytes: 0))
    }
}

final class FormSchemaTests: XCTestCase {
    func testAFormIsReadFilledAndSummed() throws {
        let json = #"{"type":"object","properties":{"question_1":{"type":"array","title":"Which","items":{"anyOf":[{"const":"x","title":"X"},{"const":"y"}]}},"question_0":{"type":"string","description":"Pick one","oneOf":[{"const":"A","title":"A"}]},"question_0_custom":{"type":"string"},"n":{"type":"number"}}}"#
        let schema = try Google_Protobuf_Struct(jsonString: json)
        let fields = FormSchema.fields(schema)
        XCTAssertEqual(fields.map(\.key), ["n", "question_0", "question_0_custom", "question_1"])
        XCTAssertEqual(fields[3].choices?.map(\.title), ["X", "y"])
        XCTAssertTrue(fields[3].multiple)
        let content = FormSchema.content(fields, ["n": .text("3"), "question_0": .text(""), "question_0_custom": .text("B"), "question_1": .picks(["x", "y"])])
        XCTAssertEqual(content.fields["n"], .init(numberValue: 3))
        XCTAssertNil(content.fields["question_0"])
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("1,5")], locale: Locale(identifier: "de_DE")).fields["n"], .init(numberValue: 1.5))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("1.5")], locale: Locale(identifier: "en_US")).fields["n"], .init(numberValue: 1.5))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("nan")]).fields["n"], .init(stringValue: "nan"))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("lots")]).fields["n"], .init(stringValue: "lots"))
        let pairs = FormSchema.pairs(message: "", fields: fields, content: content)
        XCTAssertEqual(pairs.map(\.question), ["n", "Pick one", "Which"])
        XCTAssertEqual(pairs.map(\.answer), ["3", "B", "x, y"])
        XCTAssertNil(FormSchema.webURL("javascript:alert(1)"))
        XCTAssertNotNil(FormSchema.webURL("https://example.com/a"))
    }
}

final class MarkdownBlocksTests: XCTestCase {
    /// The blocks with their text only, the inline marks taken off, to compare the cutting alone.
    private func cut(_ md: String) -> [MarkdownBlock] {
        func strip(_ t: AttributedString) -> AttributedString { AttributedString(String(t.characters)) }
        func strip(_ blocks: [MarkdownBlock]) -> [MarkdownBlock] {
            blocks.map { b in
                switch b {
                case .heading(let l, let t): .heading(level: l, text: strip(t))
                case .paragraph(let t): .paragraph(strip(t))
                case .quote(let inner): .quote(strip(inner))
                case .list(let items): .list(items.map { .init(marker: $0.marker, blocks: strip($0.blocks)) })
                case .table(let h, let rows): .table(header: h.map(strip), rows: rows.map { $0.map(strip) })
                case .code, .rule: b
                }
            }
        }
        return strip(MarkdownBlock.parse(md))
    }

    func testBlocksAreCutAsGitHubDoes() {
        let md = """
        # Title
        Some *text*
        on two lines

        Setext
        ===

        ```swift
        let a = 1

        ```
        ```swift title="a.swift"
        b
        ```
        - one
          more
        - [x] done
        - [ ] todo

        > quoted
        > **bold**
        >
        > > deeper

        | a | b |
        |---|:-:|
        | 1 | 2 \\| 3 |
        | 4 |
        ***
        ```
        open
        """
        XCTAssertEqual(cut(md), [
            .heading(level: 1, text: "Title"),
            // A soft break reads as a space, as on the web.
            .paragraph("Some text on two lines"),
            .heading(level: 1, text: "Setext"),
            .code(language: "swift", code: "let a = 1\n"),
            .code(language: "swift", code: "b"),
            .list([
                .init(marker: "•", blocks: [.paragraph("one more")]),
                .init(marker: "☑", blocks: [.paragraph("done")]),
                .init(marker: "☐", blocks: [.paragraph("todo")]),
            ]),
            .quote([.paragraph("quoted bold"), .quote([.paragraph("deeper")])]),
            .table(header: ["a", "b"], rows: [["1", "2 | 3"], ["4", ""]]),
            .rule,
            .code(language: "", code: "open"),
        ])
    }

    func testListsNestAndKeepTheirNumbersAndBlocks() {
        let md = """
        3. first
           - inner
             1. deepest
        4. second

           more of it

           ```
           code
           ```
        """
        XCTAssertEqual(cut(md), [
            .list([
                .init(marker: "3.", blocks: [
                    .paragraph("first"),
                    .list([.init(marker: "•", blocks: [.paragraph("inner"), .list([.init(marker: "1.", blocks: [.paragraph("deepest")])])])]),
                ]),
                .init(marker: "4.", blocks: [.paragraph("second"), .paragraph("more of it"), .code(language: "", code: "code")]),
            ]),
        ])
    }

    func testEdges() {
        XCTAssertEqual(cut(""), [])
        XCTAssertEqual(cut("plain"), [.paragraph("plain")])
        // A line ending in two spaces breaks there.
        XCTAssertEqual(cut("a  \nb"), [.paragraph("a\nb")])
        // A box with nothing after it is text, not a task.
        XCTAssertEqual(cut("- [x]"), [.list([.init(marker: "•", blocks: [.paragraph("[x]")])])])
    }

    func testInlineMarksStayOnTheText() {
        guard case .paragraph(let p) = MarkdownBlock.parse("**bold** and [docs](docs/a.md)").first else { return XCTFail() }
        XCTAssertEqual(p.runs.compactMap(\.inlinePresentationIntent), [.stronglyEmphasized])
        // Links keep where they lead, for the view to open.
        XCTAssertEqual(p.runs.compactMap(\.link).map(\.relativeString), ["docs/a.md"])
    }
}
