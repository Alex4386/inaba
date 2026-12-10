package me.alex4386.inaba.yoke.thread

import me.alex4386.inaba.yoke.thread.Highlight.Kind
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class HighlightTest {
    private fun read(code: String, language: String) = Highlight.spans(code, language)!!.map { code.substring(it.start, it.end) to it.kind }

    @Test fun unknownLanguagesAndLongCodeStayPlain() {
        assertNull(Highlight.spans("x", ""))
        assertNull(Highlight.spans("x", "brainfuck"))
        assertNull(Highlight.spans("x".repeat(Highlight.LIMIT + 1), "kotlin"))
    }

    @Test fun wordsStringsCommentsAndNumbers() {
        assertEquals(
            listOf("// hi" to Kind.Comment, "val" to Kind.Keyword, "\"a \\\" b\"" to Kind.String, "fun" to Kind.Keyword, "go" to Kind.Title, "Int" to Kind.Title, "return" to Kind.Keyword, "0x1F" to Kind.Literal, "null" to Kind.Literal),
            read("// hi\nval s = \"a \\\" b\"\nfun go(x: Int) { return 0x1F ?: null }", "Kotlin"),
        )
        assertEquals(listOf("/* a\n b */" to Kind.Comment, "#include" to Kind.Keyword, "int" to Kind.Keyword, "main" to Kind.Title), read("/* a\n b */\n#include <x.h>\nint main() {}", "c"))
        assertEquals(listOf("def" to Kind.Keyword, "f" to Kind.Title, "\"\"\"doc\nmore\"\"\"" to Kind.String, "# c" to Kind.Comment), read("def f():\n  \"\"\"doc\nmore\"\"\"  # c", "py"))
        // An apostrophe is not the start of a string that swallows the line.
        assertEquals(listOf("fn" to Kind.Keyword, "str" to Kind.Keyword), read("fn f<'a>(x: &'a str)", "rust"))
        assertEquals(listOf("it" to Kind.Title), read("don't call it()", "js"))
        assertEquals(listOf("select" to Kind.Keyword, "FROM" to Kind.Keyword, "-- all" to Kind.Comment), read("select * FROM t -- all", "sql"))
        assertEquals(listOf("echo" to Kind.Keyword, "\$HOME" to Kind.Literal, "# x" to Kind.Comment), read("echo \$HOME # x", "bash"))
    }

    @Test fun jsonKeysAreNotValues() {
        assertEquals(listOf("\"a\"" to Kind.Literal, "\"b\"" to Kind.String, "\"n\"" to Kind.Literal, "1.5" to Kind.Literal, "true" to Kind.Literal), read("{\"a\": \"b\", \"n\": 1.5, true}", "json"))
    }

    @Test fun diffConfigAndMarkup() {
        assertEquals(listOf("@@ -1 +1 @@" to Kind.Literal, "-old" to Kind.Deletion, "+new" to Kind.Addition), read("@@ -1 +1 @@\n-old\n+new\n same", "diff"))
        assertEquals(
            listOf("# c" to Kind.Comment, "name" to Kind.Tag, "\"x\"" to Kind.String, "on" to Kind.Tag, "true" to Kind.Literal, " # why" to Kind.Comment, "[tool]" to Kind.Title),
            read("# c\nname: \"x\"\n  on: true # why\n[tool]", "yaml"),
        )
        assertEquals(listOf("<!-- c -->" to Kind.Comment, "a" to Kind.Tag, "href" to Kind.Literal, "\"x\"" to Kind.String, "a" to Kind.Tag), read("<!-- c --><a href=\"x\">t</a>", "html"))
    }

    @Test fun markdownAsItIsWritten() {
        assertEquals(
            listOf(
                "# Rules" to Highlight.Kind.Title, "-" to Highlight.Kind.Keyword, "`go vet`" to Highlight.Kind.String, "**always**" to Highlight.Kind.Literal,
                "(https://go.dev)" to Highlight.Kind.Tag, "> said" to Highlight.Kind.Comment, "```sh\n# not a heading\n```" to Highlight.Kind.String,
            ),
            read("# Rules\n- run `go vet` **always**, see [go](https://go.dev)\n> said\n```sh\n# not a heading\n```\nplain", "md"),
        )
    }

    @Test fun spansAreInOrderAndApart() {
        val code = "class A { fun b() = \"c\" /* d */ } // e\n@X val y = 1"
        val spans = Highlight.spans(code, "kotlin")!!
        assertTrue(spans.zipWithNext().all { (a, b) -> a.end <= b.start })
    }

    @Test fun elixirHaskellAndZig() {
        assertEquals(Highlight.Kind.Keyword, read("defmodule A do\nend", "ex").first().second)
        assertEquals("-- c" to Highlight.Kind.Comment, read("f x' = x -- c", "hs").last())
        assertEquals("@import" to Highlight.Kind.Literal, read("const s = @import(\"std\");", "zig")[1])
    }
}
