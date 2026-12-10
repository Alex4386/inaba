package me.alex4386.inaba.yoke.thread

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** InabaKit's DiffTests (GitFilesTests.swift), case for case: Diff.kt reads a patch as Diff.swift does. */
class DiffTest {
    private val patch = listOf(
        "diff --git a/src/a.go b/src/a.go",
        "index 1111111..2222222 100644",
        "--- a/src/a.go",
        "+++ b/src/a.go",
        "@@ -10,4 +10,5 @@ func main() {",
        " keep",
        "-old one",
        "-old two",
        "+new one",
        "+new two",
        "+new three",
        " tail",
        "\\ No newline at end of file",
        "diff --git a/added file.txt b/added file.txt",
        "new file mode 100644",
        "--- /dev/null",
        "+++ b/added file.txt",
        "@@ -0,0 +1 @@",
        "+hello",
        "diff --git a/gone.txt b/gone.txt",
        "deleted file mode 100644",
        "--- a/gone.txt",
        "+++ /dev/null",
        "@@ -1 +0,0 @@",
        "--- not a header",
        "diff --git a/old.png b/new.png",
        "similarity index 90%",
        "rename from old.png",
        "rename to new.png",
        "Binary files a/old.png and b/new.png differ",
    ).joinToString("\n")

    @Test fun eachFileWithItsChangeAndCounts() {
        val files = Diff.parse(patch)
        assertEquals(listOf("src/a.go", "added file.txt", "gone.txt", "new.png"), files.map { it.path })
        assertEquals(listOf("M", "A", "D", "R"), files.map { it.change.letter })
        assertEquals(3, files[0].additions)
        assertEquals(2, files[0].deletions)
        assertEquals(1, files[2].deletions)
        assertEquals("-- not a header", files[2].hunks[0].lines[0].text)
        assertEquals("old.png", files[3].oldPath)
        assertTrue(files[3].binary)
    }

    @Test fun linesAreNumberedOnTheirSides() {
        val lines = Diff.parse(patch)[0].hunks[0].lines
        assertEquals(DiffLine(DiffLine.Kind.Context, 10, 10, "keep"), lines[0])
        assertEquals(DiffLine(DiffLine.Kind.Removed, old = 12, text = "old two"), lines[2])
        assertEquals(DiffLine(DiffLine.Kind.Added, new = 13, text = "new three"), lines[5])
        assertEquals(DiffLine(DiffLine.Kind.Context, 13, 14, "tail"), lines[6])
        assertEquals(DiffLine.Kind.Note, lines[7].kind)
    }

    @Test fun sideBySidePairsRemovedWithAdded() {
        val rows = Diff.parse(patch)[0].hunks[0].sideBySide
        assertEquals(6, rows.size)
        assertEquals("old one", rows[1].first?.text)
        assertEquals("new one", rows[1].second?.text)
        assertNull(rows[3].first)
        assertEquals("new three", rows[3].second?.text)
    }

    @Test fun quotedPathsAreDecoded() {
        assertEquals("a/한.txt", Diff.unquote(""""a/\355\225\234.txt""""))
        assertEquals("a/say \"hi\"\\\t.txt", Diff.unquote(""""a/say \"hi\"\\\t.txt""""))
        assertEquals("\u0007\b\n\u000B\u000C\rq", Diff.unquote(""""\a\b\n\v\f\r\q""""))
        assertEquals("a/plain name.txt", Diff.unquote("a/plain name.txt"))
        // Escapes mean something only inside quotes, and an unknown one keeps its letter.
        assertEquals("""a/back\slash""", Diff.unquote("""a/back\slash"""))
        // An octal escape is at most three digits.
        assertEquals("A0", Diff.unquote(""""\1010""""))

        val files = Diff.parse(
            listOf(
                """diff --git "a/\355\225\234 \"q\".txt" "b/\355\225\234 \"q\".txt"""",
                "new file mode 100644",
                "--- /dev/null",
                """+++ "b/\355\225\234 \"q\".txt"""" + "\t",
                "@@ -0,0 +1 @@",
                "+x",
                """diff --git "a/tab\there" "b/tab\there"""",
                """--- "a/tab\there"""",
                """+++ "b/tab\there"""",
                "@@ -1 +1 @@",
                "-y",
                "+z",
                """diff --git "a/old\\name" "b/\355\225\234"""",
                "similarity index 100%",
                """rename from "old\\name"""",
                """rename to "\355\225\234"""",
            ).joinToString("\n"),
        )
        assertEquals(listOf("한 \"q\".txt", "tab\there", "한"), files.map { it.path })
        assertEquals("tab\there", files[1].oldPath)
        // A pure rename has no ---/+++ lines, so its rename lines alone name it.
        assertEquals("old\\name", files[2].oldPath)
        assertEquals(DiffFile.Change.Renamed, files[2].change)
    }

    @Test fun testFiles() {
        assertTrue(Diff.isTest("internal/x_test.go"))
        assertTrue(Diff.isTest("web/src/a.test.tsx"))
        assertTrue(Diff.isTest("tests/a.py"))
        assertFalse(Diff.isTest("src/latest.go"))
    }

    @Test fun largeFilesAreManyLinesOrAVeryLongOne() {
        val many = (1..DiffFile.LARGE_LINES + 1).joinToString("\n") { "+$it" }
        assertTrue(Diff.parse("diff --git a/x b/x\n@@ -0,0 +1,${DiffFile.LARGE_LINES + 1} @@\n$many")[0].large)
        assertTrue(Diff.parse("diff --git a/x b/x\n@@ -0,0 +1 @@\n+" + "a".repeat(DiffFile.LARGE_LINE + 1))[0].large)
        assertFalse(Diff.parse("diff --git a/x b/x\n@@ -0,0 +1 @@\n+a")[0].large)
    }
}
