@testable import InabaAPI
import XCTest

final class DiffTests: XCTestCase {
    let patch = """
    diff --git a/src/a.go b/src/a.go
    index 1111111..2222222 100644
    --- a/src/a.go
    +++ b/src/a.go
    @@ -10,4 +10,5 @@ func main() {
     keep
    -old one
    -old two
    +new one
    +new two
    +new three
     tail
    \\ No newline at end of file
    diff --git a/added file.txt b/added file.txt
    new file mode 100644
    --- /dev/null
    +++ b/added file.txt
    @@ -0,0 +1 @@
    +hello
    diff --git a/gone.txt b/gone.txt
    deleted file mode 100644
    --- a/gone.txt
    +++ /dev/null
    @@ -1 +0,0 @@
    --- not a header
    diff --git a/old.png b/new.png
    similarity index 90%
    rename from old.png
    rename to new.png
    Binary files a/old.png and b/new.png differ
    """

    func testEachFileWithItsChangeAndCounts() {
        let files = Diff.parse(patch)
        XCTAssertEqual(files.map(\.path), ["src/a.go", "added file.txt", "gone.txt", "new.png"])
        XCTAssertEqual(files.map(\.letter), ["M", "A", "D", "R"])
        XCTAssertEqual(files[0].additions, 3)
        XCTAssertEqual(files[0].deletions, 2)
        XCTAssertEqual(files[2].deletions, 1)
        XCTAssertEqual(files[2].hunks[0].lines[0].text, "-- not a header")
        XCTAssertEqual(files[3].oldPath, "old.png")
        XCTAssertTrue(files[3].binary)
    }

    func testLinesAreNumberedOnTheirSides() {
        let lines = Diff.parse(patch)[0].hunks[0].lines
        XCTAssertEqual(lines[0], DiffLine(kind: .context, old: 10, new: 10, text: "keep"))
        XCTAssertEqual(lines[2], DiffLine(kind: .removed, old: 12, text: "old two"))
        XCTAssertEqual(lines[5], DiffLine(kind: .added, new: 13, text: "new three"))
        XCTAssertEqual(lines[6], DiffLine(kind: .context, old: 13, new: 14, text: "tail"))
        XCTAssertEqual(lines[7].kind, .note)
    }

    func testSideBySidePairsRemovedWithAdded() {
        let rows = Diff.parse(patch)[0].hunks[0].sideBySide
        XCTAssertEqual(rows.count, 6)
        XCTAssertEqual(rows[1].old?.text, "old one")
        XCTAssertEqual(rows[1].new?.text, "new one")
        XCTAssertNil(rows[3].old)
        XCTAssertEqual(rows[3].new?.text, "new three")
    }

    func testTestFiles() {
        XCTAssertTrue(Diff.isTest("internal/x_test.go"))
        XCTAssertTrue(Diff.isTest("web/src/a.test.tsx"))
        XCTAssertTrue(Diff.isTest("tests/a.py"))
        XCTAssertFalse(Diff.isTest("src/latest.go"))
    }
}

final class FileTextTests: XCTestCase {
    func testTablesKeepQuotedSeparatorsAndBreaks() {
        XCTAssertEqual(FileText.table("a,b\n\"x, y\",\"say \"\"hi\"\"\"\n\"two\nlines\",", separator: ","),
                       [["a", "b"], ["x, y", "say \"hi\""], ["two\nlines", ""]])
        XCTAssertEqual(FileText.table("a\tb\r\nc\td\r\n", separator: "\t"), [["a", "b"], ["c", "d"]])
    }

    func testMarkdownBlocks() {
        let md = "# Title #\nsome *text*\nmore\n\n- one\n2. two\n> quoted\n> on\n---\n```go\nfunc x() {}\n\n```\ntail"
        XCTAssertEqual(FileText.blocks(md), [
            .heading(level: 1, text: "Title"), .paragraph("some *text*\nmore"), .item(marker: "•", text: "one"),
            .item(marker: "2.", text: "two"), .quote("quoted\non"), .rule, .code("func x() {}\n"), .paragraph("tail"),
        ])
    }

    func testLinksResolveInsideTheFolderOnly() {
        XCTAssertEqual(FileText.resolve("../README.md#top", from: "docs/guide.md"), "README.md")
        XCTAssertEqual(FileText.resolve("img/a%20b.png", from: "docs/guide.md"), "docs/img/a b.png")
        XCTAssertEqual(FileText.resolve("/web/x.ts", from: "docs/guide.md"), "web/x.ts")
        XCTAssertNil(FileText.resolve("../../x", from: "docs/guide.md"))
        XCTAssertNil(FileText.resolve("https://example.com", from: "a.md"))
        XCTAssertNil(FileText.resolve("#section", from: "a.md"))
    }
}
