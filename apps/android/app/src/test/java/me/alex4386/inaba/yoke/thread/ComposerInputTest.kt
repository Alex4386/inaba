package me.alex4386.inaba.yoke.thread

import com.google.protobuf.ByteString
import inaba.v1.Embed.AttachmentProblem
import inaba.v1.Host
import me.alex4386.inaba.yoke.thread.ComposerInput.Trigger
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class ComposerInputTest {
    /** The cases of internal/rules/attachments_test.go, which this rule is written again from. */
    @Test
    fun problem() {
        val (count, upload) = ComposerInput.MAX_ATTACHMENTS to ComposerInput.MAX_UPLOAD_BYTES.toLong()
        assertEquals(AttachmentProblem.ATTACHMENT_PROBLEM_EMPTY, ComposerInput.problem(0, 0))
        assertEquals(AttachmentProblem.ATTACHMENT_PROBLEM_TOO_MANY, ComposerInput.problem(1, count))
        assertNull(ComposerInput.problem(1, count - 1))
        // A large image or file goes up ahead of the message rather than being refused.
        assertNull(ComposerInput.problem(ComposerInput.MAX_FILE_BYTES + 1L, 0))
        assertNull(ComposerInput.problem(upload, 0))
        assertEquals(AttachmentProblem.ATTACHMENT_PROBLEM_FILE_TOO_LARGE, ComposerInput.problem(upload + 1, 0))
    }

    /** internal/rules/attachments.go's Inline: images the agent is shown, while the message's own bytes stay under the total. */
    @Test
    fun inline() {
        val image = ComposerInput.MAX_IMAGE_BYTES.toLong()
        assertEquals(true, ComposerInput.inline(image, "image/png", 0))
        assertEquals(false, ComposerInput.inline(image + 1, "image/png", 0))
        assertEquals(false, ComposerInput.inline(1, "text/plain", 0))
        assertEquals(true, ComposerInput.inline(image, "image/png", ComposerInput.MAX_TOTAL_BYTES - image))
        assertEquals(false, ComposerInput.inline(image, "image/png", ComposerInput.MAX_TOTAL_BYTES - image + 1))
    }

    /** The caps are the Go's: a change to internal/rules/attachments.go fails here until the copy follows it. */
    @Test
    fun capsFollowTheHost() {
        // Gradle runs the tests in the app module's folder.
        val go = java.io.File("../../../internal/rules/attachments.go").readText()
        fun cap(name: String) = Regex("""\b$name\s*=\s*(\d+)(?:\s*<<\s*(\d+))?""").find(go)!!.destructured.let { (n, shift) -> n.toInt() shl (shift.toIntOrNull() ?: 0) }
        assertEquals(cap("MaxAttachments"), ComposerInput.MAX_ATTACHMENTS)
        assertEquals(cap("MaxImageBytes"), ComposerInput.MAX_IMAGE_BYTES)
        assertEquals(cap("MaxFileBytes"), ComposerInput.MAX_FILE_BYTES)
        assertEquals(cap("MaxAttachmentBytes"), ComposerInput.MAX_TOTAL_BYTES)
        assertEquals(cap("MaxUploadBytes"), ComposerInput.MAX_UPLOAD_BYTES)
        assertEquals(cap("MaxUploadPiece"), ComposerInput.MAX_UPLOAD_PIECE)
    }

    @Test
    fun bytes() {
        val inline = Host.Attachment.newBuilder().setData(ByteString.copyFrom(ByteArray(3))).build()
        val written = Host.Attachment.newBuilder().setSize(40).build()
        assertEquals(43, ComposerInput.bytes(listOf(inline, written)))
    }

    @Test
    fun builtin() {
        assertEquals("clear" to "", ComposerInput.builtin(" /clear "))
        assertEquals("compact" to "keep the plan", ComposerInput.builtin("/compact  keep the plan\n"))
        assertNull(ComposerInput.builtin("/review this"))
        assertNull(ComposerInput.builtin("say /clear"))
        assertNull(ComposerInput.builtin("/"))
    }

    @Test
    fun trigger() {
        assertEquals(Trigger.Command(""), ComposerInput.trigger("/"))
        assertEquals(Trigger.Command("mo"), ComposerInput.trigger("/mo"))
        assertNull(ComposerInput.trigger("/model x"))
        assertEquals(Trigger.File("", 0), ComposerInput.trigger("@"))
        assertEquals(Trigger.File("src/ma", 5), ComposerInput.trigger("read @src/ma"))
        assertEquals(Trigger.File("b", 3), ComposerInput.trigger("@a\n@b"))
        // An address is not a mention, and a finished one asks for nothing more.
        assertNull(ComposerInput.trigger("mail me@example"))
        assertNull(ComposerInput.trigger("read @a.go now"))
        assertNull(ComposerInput.trigger("plain"))
        assertEquals("read @src/main.go ", Trigger.File("src/ma", 5).insert("read @src/ma", "@src/main.go "))
        assertEquals("/model ", Trigger.Command("mo").insert("/mo", "/model "))
    }

    @Test
    fun mentions() {
        val got = ComposerInput.mentions("see @a.go and\n@dir/b.kt, @a.go @ me@x @c@d")
        assertEquals(listOf("a.go", "dir/b.kt,"), got.map { it.path })
        assertEquals(got.map { it.path }, got.map { it.name })
        assertEquals(emptyList<Host.Attachment>(), ComposerInput.mentions("  "))
    }

    @Test
    fun commands() {
        fun c(name: String) = Host.Command.newBuilder().setName(name).build()
        val (ours, theirs) = ComposerInput.commands("C", listOf(c("review"), c("security"), c("Commit"), c("clear")))
        assertEquals(listOf("clear", "compact"), ours)
        assertEquals(listOf("Commit", "security"), theirs.map { it.name })
        assertEquals(ComposerInput.builtins, ComposerInput.commands("", emptyList()).first)
    }
}
