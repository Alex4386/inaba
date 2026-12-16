package me.alex4386.inaba.yoke.thread

import inaba.v1.Embed.AttachmentProblem
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.setValue
import inaba.v1.Host
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/**
 * What the composer checks before anything leaves the device: ComposerInput in InabaKit's ThreadText.swift
 * (web/src/lib/composer-input.ts).
 */
object ComposerInput {
    // The host's caps on a message's files, and its rules for them, written again from internal/rules/attachments.go
    // (MaxAttachments…, Inline, AttachmentProblem): the Swift asks libinaba (inaba_attachment_limits, inaba_attachment_problem),
    // which cmd/libinaba/jni.go does not hand to Android.
    // shortcut: a copy until libinaba's JNI has the routines, then call those; ComposerInputTest fails when the Go's caps move from these.
    const val MAX_ATTACHMENTS = 20

    /** An image sent in the message itself, for the agent to see. */
    const val MAX_IMAGE_BYTES = 5 shl 20

    /** A file sent in the message itself, to a host from before uploads; a larger one is not held in memory here. */
    const val MAX_FILE_BYTES = 10 shl 20

    /** All the files a message carries in itself. */
    const val MAX_TOTAL_BYTES = 20 shl 20

    /** A file uploaded ahead of its message (UploadAttachment), and each piece it goes up in. */
    const val MAX_UPLOAD_BYTES = 1 shl 30
    const val MAX_UPLOAD_PIECE = 4 shl 20

    /** Why a file cannot join the attachments already held (their count), or null when it can. */
    fun problem(size: Long, heldCount: Int): AttachmentProblem? = when {
        size <= 0 -> AttachmentProblem.ATTACHMENT_PROBLEM_EMPTY
        heldCount >= MAX_ATTACHMENTS -> AttachmentProblem.ATTACHMENT_PROBLEM_TOO_MANY
        size > MAX_UPLOAD_BYTES -> AttachmentProblem.ATTACHMENT_PROBLEM_FILE_TOO_LARGE
        else -> null
    }

    /** Whether a file goes in its message itself, as an image the agent is shown, beside the inlineHeld bytes the message carries already; any other is uploaded first. */
    fun inline(size: Long, mimeType: String, inlineHeld: Long): Boolean =
        mimeType.startsWith("image/") && size <= MAX_IMAGE_BYTES && inlineHeld + size <= MAX_TOTAL_BYTES

    /** The bytes a message's files come to: those it carries, and those uploaded or still to go up by their size. */
    fun bytes(held: List<Host.Attachment>): Long = held.sumOf { it.data.size() + it.size }

    /** inaba's own slash commands, handled by the thread view instead of the agent. */
    val builtins = listOf("side", "clear", "model", "compact")

    /** Commands that need no text after them run as soon as they are picked. */
    val runsAtOnce = setOf("clear", "model", "compact")

    /** The built-in command a message is, with the text after it; null for an ordinary prompt. */
    fun builtin(message: String): Pair<String, String>? {
        val text = message.trim()
        if (!text.startsWith("/")) return null
        val end = text.indexOfFirst { it.isWhitespace() }.let { if (it < 0) text.length else it }
        val name = text.substring(1, end)
        return if (name in builtins) name to text.substring(end).trim() else null
    }

    sealed interface Trigger {
        data class Command(val query: String) : Trigger

        /** start is where the @ is. */
        data class File(val query: String, val start: Int) : Trigger

        /** The text with what was picked in the token's place. */
        fun insert(text: String, picked: String): String = when (this) {
            is Command -> picked
            is File -> text.substring(0, start) + picked
        }
    }

    /**
     * The token being typed at the end that asks for suggestions: "/name" at the start, or "@path" after a space.
     * Read at the end of the text, not at the caret, as the Swift does.
     */
    fun trigger(text: String): Trigger? {
        if (text.startsWith("/") && text.none { it.isWhitespace() }) return Trigger.Command(text.drop(1))
        val at = text.lastIndexOf('@')
        if (at < 0) return null
        val query = text.substring(at + 1)
        if (query.any { it.isWhitespace() }) return null
        if (at != 0 && !text[at - 1].isWhitespace()) return null
        return Trigger.File(query, at)
    }

    /** The files a message names with @path, each once, as attachments the agent reads by path. */
    fun mentions(message: String): List<Host.Attachment> = message.split(Regex("\\s+"))
        .filter { it.startsWith("@") && it.length > 1 && !it.drop(1).contains("@") }
        .map { it.drop(1) }.distinct()
        .map { Host.Attachment.newBuilder().setName(it).setPath(it).build() }

    /**
     * The commands "/query" lists: inaba's own, then the agent's, those starting with what was typed first
     * (Composer.suggestions in Composer.swift). Ours win a name clash with the agent's.
     */
    fun commands(query: String, agents: List<Host.Command>): Pair<List<String>, List<Host.Command>> {
        val q = query.lowercase()
        // sortedByDescending is stable, so the order given is kept among those that start alike.
        return builtins.filter { it.contains(q) }.sortedByDescending { it.startsWith(q) } to
            agents.filter { it.name.lowercase().contains(q) && it.name !in builtins }.sortedByDescending { it.name.lowercase().startsWith(q) }
    }
}

/**
 * The files being read for a message: how many rounds are under way, and the scope they run in. Kept by a view model,
 * so a read goes on, and is still counted, when the box that asked for it leaves the screen for a rotation or for Find.
 */
class Reading(private val scope: CoroutineScope) {
    var count by mutableIntStateOf(0)
        private set

    fun launch(round: suspend () -> Unit) {
        count++
        scope.launch {
            try {
                round()
            } finally {
                count--
            }
        }
    }
}
