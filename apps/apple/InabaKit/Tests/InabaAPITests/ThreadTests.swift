import Foundation
@testable import InabaAPI
import XCTest

// The fold itself is the host's, tested in internal/threadlog; here, that what SubscribeLog sends is applied as
// host.proto says.

private let time = Google_Protobuf_Timestamp(seconds: 1_700_000_000, nanos: 0)

private func item(_ kind: Inaba_V1_ThreadLogItem.OneOf_Kind) -> Inaba_V1_ThreadLogItem { .with { $0.kind = kind } }
private func entry(_ i: UInt32, _ kind: Inaba_V1_ThreadLogItem.OneOf_Kind) -> Inaba_V1_ThreadLogEntry {
    .with { ($0.index, $0.item) = (i, item(kind)) }
}
private func block(_ i: UInt32, _ key: String, _ kind: Inaba_V1_ThreadLogBlock.OneOf_Kind) -> Inaba_V1_ThreadLogBlockAt {
    .with { ($0.index, $0.block) = (i, .with { ($0.key, $0.kind) = (key, kind) }) }
}
private func text(_ s: String, seq: UInt64 = 0) -> Inaba_V1_ThreadLogItem.Text { .with { ($0.text, $0.at, $0.seq) = (s, time, seq) } }

final class ThreadLogTests: XCTestCase {
    /// A user's message, then a turn whose thought is folded and whose answer streams.
    private let snapshot = Inaba_V1_ThreadLogDelta.with {
        $0.itemCount = 4
        $0.items = [
            entry(0, .user(.with { ($0.text, $0.seq, $0.at) = ("hi", 1, time) })),
            entry(1, .turn(.with { ($0.seq, $0.startedAt) = (2, time) })),
            entry(2, .thought(text("hm"))),
            entry(3, .assistant(text("he", seq: 4))),
        ]
        $0.blockCount = 3
        $0.blocks = [block(0, "s1", .item(0)), block(1, "s2", .work(.with { ($0.turn, $0.items) = (1, [2, 3]) })), block(2, "s2+1", .item(3))]
        ($0.lastSeq, $0.firstSeq, $0.partial) = (4, 1, false)
    }

    func testTheFirstMessageIsTheWholeLog() {
        var log = ThreadLog()
        XCTAssertEqual(log.apply(snapshot), 0)
        XCTAssertEqual(log.items.count, 4)
        XCTAssertEqual(log.blocks.map(\.key), ["s1", "s2", "s2+1"])
        guard case .work(let turn, let work) = log.blocks[1].block else { return XCTFail("no work block") }
        XCTAssertEqual(turn, .init(seq: 2, startedAt: time.date))
        XCTAssertNil(turn.endedAt)
        XCTAssertEqual(work, [.thought(text: "hm", at: time.date), .assistant(text: "he", at: time.date, seq: 4)])
        XCTAssertEqual(log.lastSeq, 4)
        XCTAssertNil(log.suggestions)
        XCTAssertNil(log.sideForkSeq)
    }

    func testAStreamingAnswerChangesItsItemAndTheBlocksShowIt() {
        var log = ThreadLog()
        log.apply(snapshot)
        let added = log.apply(.with {
            ($0.itemCount, $0.blockCount, $0.lastSeq, $0.firstSeq) = (4, 3, 5, 1)
            $0.items = [entry(3, .assistant(text("hello", seq: 4)))]
        })
        XCTAssertEqual(added, 4)
        XCTAssertEqual(log.blocks.last?.block, .item(.assistant(text: "hello", at: time.date, seq: 4)))
        XCTAssertEqual(log.items.count, 4)
    }

    func testTheLogGrowsAndShrinksToItsCountsAndTakesTheRestWhole() {
        var log = ThreadLog()
        log.apply(snapshot)
        // The turn ends: a new item past the old count, the turn's item replaced.
        let added = log.apply(.with {
            ($0.itemCount, $0.blockCount, $0.lastSeq, $0.firstSeq, $0.sideForkSeq) = (5, 3, 7, 1, 1)
            $0.items = [entry(1, .turn(.with { ($0.seq, $0.startedAt, $0.endedAt) = (2, time, time) })), entry(4, .note(.with { $0.kind = .turnEnded; $0.reason = "max_tokens" }))]
            $0.blocks = [block(2, "s4", .item(3))]
            $0.suggestions = .with { $0.texts = ["more"] }
        })
        XCTAssertEqual(added, 4)
        XCTAssertEqual(log.items.last, .note(.turnEnded(reason: "max_tokens")))
        XCTAssertEqual(log.blocks.map(\.key), ["s1", "s2", "s4"])
        XCTAssertEqual(log.sideForkSeq, 1)
        XCTAssertEqual(log.suggestions, ["more"])
        // A rewind to the first message: all of it goes, but for a note; what is new starts no further than the end.
        let shrunk = log.apply(.with {
            ($0.itemCount, $0.blockCount, $0.lastSeq, $0.firstSeq) = (1, 1, 8, 1)
            $0.items = [entry(0, .note(.with { $0.kind = .rewound }))]
            $0.blocks = [block(0, "top+1", .item(0))]
        })
        XCTAssertEqual(log.items, [.note(.rewound)])
        XCTAssertEqual(shrunk, 1)
        XCTAssertEqual(log.blocks.count, 1)
        XCTAssertNil(log.suggestions)
        XCTAssertNil(log.sideForkSeq)
    }

    func testAKindThisAppDoesNotKnowKeepsItsPlaceAndABlockPastTheItemsIsLeftOut() {
        var log = ThreadLog()
        log.apply(.with {
            ($0.itemCount, $0.blockCount) = (2, 3)
            $0.items = [.with { $0.index = 0 }, entry(1, .error(text("boom")))]
            $0.blocks = [block(0, "a", .item(0)), block(1, "b", .item(1)), block(2, "c", .item(9))]
        })
        XCTAssertEqual(log.items, [.unknown, .error(text: "boom", at: time.date)])
        XCTAssertEqual(log.blocks.map(\.key), ["a", "b"])
    }

    func testAFormComesWithItsFieldsAndAnswers() {
        var log = ThreadLog()
        log.apply(.with {
            $0.itemCount = 2
            $0.items = [
                entry(0, .form(.with {
                    ($0.requestID, $0.message, $0.answer) = ("r", "Which?", "accept")
                    $0.fields = [.with { ($0.key, $0.type, $0.description_p, $0.hasChoices_p) = ("q", "string", "Pick", true); $0.choices = [.with { ($0.value, $0.title) = ("a", "A") }] }]
                    $0.pairs = [.with { ($0.question, $0.answer) = ("Which?", "a") }]
                })),
                entry(1, .form(.with { ($0.requestID, $0.url) = ("u", "") })),
            ]
        })
        guard case .form(let f) = log.items[0], case .form(let page) = log.items[1] else { return XCTFail("no forms") }
        XCTAssertEqual(f.fields, [.init(key: "q", type: "string", title: nil, description: "Pick", choices: [.init(value: "a", title: "A")], multiple: false)])
        XCTAssertEqual(f.pairs.map(\.answer), ["a"])
        XCTAssertNil(f.url)
        // A URL form whose page is not a web page: still a URL form, with nothing to open.
        XCTAssertEqual(page.url, "")
        XCTAssertNil(page.answer)
    }

    func testABrokenStreamComesBackToTheSameStretch() {
        var log = ThreadLog()
        XCTAssertEqual(log.subscription("t", tail: 300), .with { ($0.threadID, $0.tail) = ("t", 300) })
        log.apply(snapshot)
        XCTAssertEqual(log.subscription("t", tail: 300), .with { $0.threadID = "t" })
        log.firstSeq = 40
        XCTAssertEqual(log.subscription("t", tail: 300), .with { ($0.threadID, $0.beforeSeq, $0.tail) = ("t", 41, 1) })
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
        XCTAssertEqual([ComposerInput.maxAttachments, ComposerInput.maxImageBytes, ComposerInput.maxFileBytes, ComposerInput.maxTotalBytes, ComposerInput.maxUploadPieceBytes],
                       [20, 5 << 20, 1 << 30, 20 << 20, 4 << 20])
        XCTAssertEqual(ComposerInput.problem(size: 0, mimeType: "image/png", heldCount: 0, heldBytes: 0), .empty)
        XCTAssertEqual(ComposerInput.problem(size: 1, mimeType: "image/png", heldCount: 20, heldBytes: 0), .tooMany)
        // A large image or file is uploaded, so only the upload's cap refuses it.
        XCTAssertNil(ComposerInput.problem(size: 6 << 20, mimeType: "image/png", heldCount: 0, heldBytes: 0))
        XCTAssertNil(ComposerInput.problem(size: 6 << 20, mimeType: "text/plain", heldCount: 0, heldBytes: 15 << 20))
        XCTAssertEqual(ComposerInput.problem(size: (1 << 30) + 1, mimeType: "", heldCount: 0, heldBytes: 0), .fileTooLarge)
        XCTAssertTrue(ComposerInput.inline(size: 5 << 20, mimeType: "image/png", inlineHeld: 15 << 20))
        XCTAssertFalse(ComposerInput.inline(size: 5 << 20, mimeType: "image/png", inlineHeld: (15 << 20) + 1))
        XCTAssertFalse(ComposerInput.inline(size: 1, mimeType: "text/plain", inlineHeld: 0))
        XCTAssertNil(ComposerInput.problem(size: 1, mimeType: "", heldCount: 19, heldBytes: 0))
    }

    @MainActor
    func testFilesGoUpInPiecesAndImagesStayInTheMessage() async throws {
        let piece = ComposerInput.maxUploadPieceBytes
        func file(_ name: String, _ mime: String, _ size: Int) -> Inaba_V1_Attachment {
            .with { ($0.name, $0.mimeType, $0.data) = (name, mime, Data(repeating: 1, count: size)) }
        }
        let mention = Inaba_V1_Attachment.with { ($0.name, $0.path) = ("a.go", "a.go") }
        let given = [file("p.png", "image/png", 10), file("big.zip", "application/zip", piece * 2 + 3), mention]
        var calls: [Inaba_V1_UploadAttachmentRequest] = []
        var seen: [Double] = []
        let sent = try await AttachmentUpload.prepare(given, threadID: "t", piece: { req in
            calls.append(req)
            return .with { ($0.uploadID, $0.path, $0.size) = ("u1", ".inaba/uploads/t/u1/big.zip", req.offset + UInt64(req.data.count)) }
        }, progress: { i, f in XCTAssertEqual(i, 1); seen.append(f) })
        XCTAssertEqual(calls.map(\.offset), [0, UInt64(piece), UInt64(piece * 2)])
        XCTAssertEqual(calls.map(\.uploadID), ["", "u1", "u1"])
        XCTAssertEqual(calls.map(\.data.count), [piece, piece, 3])
        XCTAssertEqual(seen.last, 1)
        XCTAssertEqual(sent[0], given[0])
        XCTAssertEqual([sent[1].path, sent[1].mimeType], [".inaba/uploads/t/u1/big.zip", "application/zip"])
        XCTAssertEqual(sent[1].size, UInt64(piece * 2 + 3))
        XCTAssertTrue(sent[1].data.isEmpty)
        XCTAssertEqual(sent[2], mention)

        // A host from before uploads takes every file in the message, as it did.
        let old = try await AttachmentUpload.prepare([given[1], file("c.txt", "text/plain", 1)], threadID: "t", piece: { _ in
            throw ConnectError(code: .unimplemented, message: nil, exception: nil, details: [], metadata: [:])
        })
        XCTAssertEqual(old.map(\.data.count), [piece * 2 + 3, 1])
    }
}

final class FormSchemaTests: XCTestCase {
    func testAFormIsFilled() {
        let fields: [FormSchema.Field] = [
            .init(key: "n", type: "number", multiple: false),
            .init(key: "question_0", type: "string", choices: [.init(value: "A", title: "A")], multiple: false),
            .init(key: "question_0_custom", type: "string", multiple: false),
            .init(key: "question_1", type: "array", choices: [], multiple: true),
        ]
        let content = FormSchema.content(fields, ["n": .text("3"), "question_0": .text(""), "question_0_custom": .text("B"), "question_1": .picks(["x", "y"])])
        XCTAssertEqual(content.fields["n"], .init(numberValue: 3))
        XCTAssertNil(content.fields["question_0"])
        XCTAssertEqual(content.fields["question_1"], .init(listValue: .init(values: [.init(stringValue: "x"), .init(stringValue: "y")])))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("1,5")], locale: Locale(identifier: "de_DE")).fields["n"], .init(numberValue: 1.5))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("1.5")], locale: Locale(identifier: "en_US")).fields["n"], .init(numberValue: 1.5))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("nan")]).fields["n"], .init(stringValue: "nan"))
        XCTAssertEqual(FormSchema.content(fields, ["n": .text("lots")]).fields["n"], .init(stringValue: "lots"))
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

// The reading is Go's (internal/rules.PoppedOut, tested there); here, that it reaches the apps through libinaba.
final class PoppedOutTests: XCTestCase {
    func testReadsTheLayoutsPopouts() {
        let tabs = PoppedOut.of(layout: #"{"dock":{},"pages":{"browser-2":"p7"},"popouts":{"browser-2":{"width":800,"height":600}}}"#)
        XCTAssertEqual(tabs.map(\.tab), ["browser-2"])
        XCTAssertEqual(tabs.first?.target, "p7")
        XCTAssertEqual(tabs.first?.width, 800)
        XCTAssertTrue(tabs.has("browser", target: "p7"))
        XCTAssertFalse(tabs.has("files"))
        XCTAssertTrue(PoppedOut.of(layout: #"{"right":{"open":true,"tabs":["shell-1"]}}"#).isEmpty)
        XCTAssertTrue(PoppedOut.of(layout: "garbage").isEmpty)
    }
}
