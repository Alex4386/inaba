package me.alex4386.inaba.yoke.thread

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

/** InabaKit's FileTextTests (GitFilesTests.swift), case for case, and the recents FilesView.swift keeps. */
class FileTextTest {
    @Test
    fun tablesKeepQuotedSeparatorsAndBreaks() {
        assertEquals(
            listOf(listOf("a", "b"), listOf("x, y", "say \"hi\""), listOf("two\nlines", "")),
            FileText.table("a,b\n\"x, y\",\"say \"\"hi\"\"\"\n\"two\nlines\",", ','),
        )
        assertEquals(listOf(listOf("a", "b"), listOf("c", "d")), FileText.table("a\tb\r\nc\td\r\n", '\t'))
    }

    @Test
    fun linksResolveInsideTheFolderOnly() {
        assertEquals("README.md", FileText.resolve("../README.md#top", "docs/guide.md"))
        assertEquals("docs/img/a b.png", FileText.resolve("img/a%20b.png", "docs/guide.md"))
        assertEquals("web/x.ts", FileText.resolve("/web/x.ts", "docs/guide.md"))
        assertNull(FileText.resolve("../../x", "docs/guide.md"))
        assertNull(FileText.resolve("https://example.com", "a.md"))
        assertNull(FileText.resolve("mailto:a@example.com", "a.md"))
        assertNull(FileText.resolve("#section", "a.md"))
    }

    @Test
    fun previewsGoByExtension() {
        assertEquals(FileText.Preview.Markdown, FileText.preview("docs/READ.ME.MD"))
        assertEquals(FileText.Preview.Tsv, FileText.preview("a.tsv"))
        assertNull(FileText.preview("md"))
        assertNull(FileText.preview("a.md/b"))
    }

    @Test
    fun recentsKeepTheLatestEightOnce() {
        var r = emptyList<String>()
        for (i in 1..9) r = FileText.opened(r, "f$i")
        assertEquals(listOf("f9", "f8", "f7", "f6", "f5", "f4", "f3", "f2"), r)
        assertEquals("f5", FileText.opened(r, "f5").first())
        assertEquals(8, FileText.opened(r, "f5").size)
        assertEquals(listOf("b"), FileText.forgotten(listOf("a", "a/x", "b"), "a"))
        assertEquals(listOf("ab"), FileText.forgotten(listOf("ab"), "a"))
    }
}
