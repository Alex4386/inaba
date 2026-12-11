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

    func testLargeFilesAreManyLinesOrAVeryLongOne() {
        XCTAssertFalse(Diff.parse(patch)[0].large)
        let many = (1...DiffFile.largeLines + 1).map { "+\($0)" }.joined(separator: "\n")
        XCTAssertTrue(Diff.parse("diff --git a/x b/x\n@@ -0,0 +1,\(DiffFile.largeLines + 1) @@\n\(many)")[0].large)
        let long = "+" + String(repeating: "a", count: DiffFile.largeLine + 1)
        XCTAssertTrue(Diff.parse("diff --git a/x b/x\n@@ -0,0 +1 @@\n\(long)")[0].large)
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

    func testQuotedPathsAreDecoded() {
        XCTAssertEqual(Diff.unquote(#""a/\355\225\234.txt""#), "a/한.txt")
        XCTAssertEqual(Diff.unquote(#""a/say \"hi\"\\\t.txt""#), "a/say \"hi\"\\\t.txt")
        XCTAssertEqual(Diff.unquote(#""\a\b\n\v\f\r\q""#), "\u{07}\u{08}\n\u{0B}\u{0C}\rq")
        XCTAssertEqual(Diff.unquote("a/plain name.txt"), "a/plain name.txt")
        // Escapes mean something only inside quotes, and an unknown one keeps its letter.
        XCTAssertEqual(Diff.unquote(#"a/back\slash"#), #"a/back\slash"#)
        // An octal escape is at most three digits.
        XCTAssertEqual(Diff.unquote(#""\1010""#), "A0")

        let files = Diff.parse("""
        diff --git "a/\\355\\225\\234 \\"q\\".txt" "b/\\355\\225\\234 \\"q\\".txt"
        new file mode 100644
        --- /dev/null
        +++ "b/\\355\\225\\234 \\"q\\".txt"\t
        @@ -0,0 +1 @@
        +x
        diff --git "a/tab\\there" "b/tab\\there"
        --- "a/tab\\there"
        +++ "b/tab\\there"
        @@ -1 +1 @@
        -y
        +z
        diff --git "a/old\\\\name" "b/\\355\\225\\234"
        similarity index 100%
        rename from "old\\\\name"
        rename to "\\355\\225\\234"
        """)
        XCTAssertEqual(files.map(\.path), ["한 \"q\".txt", "tab\there", "한"])
        XCTAssertEqual(files[1].oldPath, "tab\there")
        // A pure rename has no ---/+++ lines, so its rename lines alone name it.
        XCTAssertEqual(files[2].oldPath, "old\\name")
        XCTAssertEqual(files[2].change, .renamed)
    }

    func testTestFiles() {
        XCTAssertTrue(Diff.isTest("internal/x_test.go"))
        XCTAssertTrue(Diff.isTest("web/src/a.test.tsx"))
        XCTAssertTrue(Diff.isTest("tests/a.py"))
        XCTAssertFalse(Diff.isTest("src/latest.go"))
    }
}

final class FileTextTests: XCTestCase {
    func testPreviewByExtension() {
        XCTAssertEqual(FileText.preview("a/b.SVG"), .svg)
        XCTAssertEqual(FileText.preview("README.md"), .markdown)
        XCTAssertNil(FileText.preview("a.svgz"))
    }

    func testTablesKeepQuotedSeparatorsAndBreaks() {
        XCTAssertEqual(FileText.table("a,b\n\"x, y\",\"say \"\"hi\"\"\"\n\"two\nlines\",", separator: ","),
                       [["a", "b"], ["x, y", "say \"hi\""], ["two\nlines", ""]])
        XCTAssertEqual(FileText.table("a\tb\r\nc\td\r\n", separator: "\t"), [["a", "b"], ["c", "d"]])
    }

    func testLinesKeepTheirAttributes() {
        var a = AttributedString("/* one\ntwo */\n\nx")
        a[a.range(of: "/* one\ntwo */")!].inlinePresentationIntent = .emphasized
        let lines = FileText.lines(a)
        XCTAssertEqual(lines.map { String($0.characters) }, ["/* one", "two */", "", "x"])
        XCTAssertEqual(lines[1].runs.first?.inlinePresentationIntent, .emphasized)
        XCTAssertNil(lines[3].runs.first?.inlinePresentationIntent)
        XCTAssertEqual(FileText.lines(AttributedString("")).count, 1)
        XCTAssertEqual(FileText.lines(AttributedString("a\n")).map { String($0.characters) }, ["a", ""])
    }

    func testLinksResolveInsideTheFolderOnly() {
        XCTAssertEqual(FileText.resolve("../README.md#top", from: "docs/guide.md"), "README.md")
        XCTAssertEqual(FileText.resolve("img/a%20b.png", from: "docs/guide.md"), "docs/img/a b.png")
        XCTAssertEqual(FileText.resolve("/web/x.ts", from: "docs/guide.md"), "web/x.ts")
        XCTAssertNil(FileText.resolve("../../x", from: "docs/guide.md"))
        XCTAssertNil(FileText.resolve("https://example.com", from: "a.md"))
        XCTAssertNil(FileText.resolve("#section", from: "a.md"))
        // A file outside the folder, opened by its full path, keeps it.
        XCTAssertEqual(FileText.resolve("b.md", from: "/etc/x/a.md"), "/etc/x/b.md")
    }
}
