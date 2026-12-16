package me.alex4386.inaba.yoke.thread

import android.content.Context
import android.net.Uri
import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.connectrpc.getOrThrow
import com.google.protobuf.ByteString
import com.google.protobuf.UnsafeByteOperations
import inaba.v1.Host
import inaba.v1.ThreadServiceClient
import java.io.ByteArrayOutputStream
import java.io.FileNotFoundException
import java.io.InputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * A message's files made ready to send, for the composer, a new thread and a queued message alike: an image the agent
 * is shown stays in the message (ComposerInput.inline), any other file goes up ahead of it (UploadAttachment) and is
 * named by the path the host gives it.
 */
object Upload {
    /**
     * A file too large to hold in memory is held as the content Uri it was picked from, in its path, with its size, until it
     * goes up; such a path never leaves the device.
     * shortcut: read from where it was picked when it goes up, so a drop's or a paste's lend of it may have ended by then
     * (the activity gone); copy it into the cache when it is picked if that is seen.
     */
    fun local(a: Host.Attachment) = a.path.startsWith("content:")

    /** Uploads the files of a message for the thread, through the host the client reaches, reading a held file from its Uri. */
    suspend fun prepare(context: Context, client: ThreadServiceClient, threadId: String, files: List<Host.Attachment>, inlineHeld: Long, progress: MutableMap<Int, Float>) =
        prepare(threadId, files, inlineHeld, progress, open = { context.contentResolver.openInputStream(Uri.parse(it.path)) ?: throw FileNotFoundException(it.name) }) {
            client.uploadAttachment(it).getOrThrow()
        }

    /**
     * The files as the message sends them. progress has, by a file's place, how much of it the host has, from 0 to 1, for
     * each that goes up. A host from before uploads answers unimplemented: from then on files go in the message, as before,
     * and the host refuses one too large.
     */
    suspend fun prepare(
        threadId: String,
        files: List<Host.Attachment>,
        inlineHeld: Long,
        progress: MutableMap<Int, Float>,
        open: (Host.Attachment) -> InputStream,
        send: suspend (Host.UploadAttachmentRequest) -> Host.UploadAttachmentResponse,
    ): List<Host.Attachment> {
        var inline = inlineHeld
        var uploads = true
        return files.mapIndexed { i, a ->
            val held = !a.data.isEmpty
            // Named by path: the file is in the thread's folder already.
            if (!held && !local(a)) return@mapIndexed a
            val size = ComposerInput.bytes(listOf(a))
            if (held && ComposerInput.inline(size, a.mimeType, inline)) {
                inline += size
                return@mapIndexed a
            }
            if (uploads) {
                try {
                    return@mapIndexed upload(threadId, a, size, if (held) a.data.newInput() else withContext(Dispatchers.IO) { open(a) }, send) { progress[i] = it }
                } catch (e: ConnectException) {
                    if (e.code != Code.UNIMPLEMENTED) throw e
                    uploads = false
                    progress.remove(i)
                }
            }
            if (held) {
                a
            } else {
                // Only enough of it for the host to refuse it, as one from before uploads takes no file past this in a message.
                val data = withContext(Dispatchers.IO) { open(a).use { it.readUpTo(ComposerInput.MAX_FILE_BYTES + 1) } }
                a.toBuilder().clearPath().clearSize().setData(ByteString.copyFrom(data)).build()
            }
        }
    }

    /** One file up, a piece at a time, in order: each piece's answer gives the upload's id for the next. */
    private suspend fun upload(
        threadId: String,
        a: Host.Attachment,
        size: Long,
        input: InputStream,
        send: suspend (Host.UploadAttachmentRequest) -> Host.UploadAttachmentResponse,
        acked: (Float) -> Unit,
    ): Host.Attachment = input.use {
        acked(0f)
        var res: Host.UploadAttachmentResponse? = null
        var offset = 0L
        do {
            val piece = withContext(Dispatchers.IO) { input.readUpTo(ComposerInput.MAX_UPLOAD_PIECE) }
            res = send(
                Host.UploadAttachmentRequest.newBuilder().setThreadId(threadId).setName(a.name).setUploadId(res?.uploadId.orEmpty())
                    .setOffset(offset).setData(UnsafeByteOperations.unsafeWrap(piece)).build(),
            )
            offset += piece.size
            acked((res.size.toFloat() / size).coerceAtMost(1f))
        } while (piece.size == ComposerInput.MAX_UPLOAD_PIECE)
        a.toBuilder().clearData().setPath(res.path).setSize(res.size).build()
    }
}

/** At most limit bytes, fewer only at the stream's end. */
internal fun InputStream.readUpTo(limit: Int): ByteArray {
    val out = ByteArrayOutputStream()
    val buffer = ByteArray(64 shl 10)
    while (out.size() < limit) {
        val n = read(buffer, 0, minOf(buffer.size, limit - out.size()))
        if (n < 0) break
        out.write(buffer, 0, n)
    }
    return out.toByteArray()
}
