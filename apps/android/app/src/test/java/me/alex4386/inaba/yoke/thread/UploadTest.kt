package me.alex4386.inaba.yoke.thread

import com.connectrpc.Code
import com.connectrpc.ConnectException
import com.google.protobuf.ByteString
import inaba.v1.Host
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test

class UploadTest {
    private fun file(name: String, mime: String, size: Int) =
        Host.Attachment.newBuilder().setName(name).setMimeType(mime).setData(ByteString.copyFrom(ByteArray(size) { it.toByte() })).build()

    /** A host that keeps what it is sent, as UploadAttachment does. */
    private class FakeHost {
        val sent = mutableListOf<Host.UploadAttachmentRequest>()
        val written = HashMap<String, ByteString>()

        fun take(req: Host.UploadAttachmentRequest): Host.UploadAttachmentResponse {
            sent += req
            val id = req.uploadId.ifEmpty { "u${written.size}" }
            val before = written[id] ?: ByteString.EMPTY
            assertEquals(before.size().toLong(), req.offset)
            written[id] = before.concat(req.data)
            return Host.UploadAttachmentResponse.newBuilder().setUploadId(id).setPath(".inaba/uploads/$id/${req.name}").setSize(written[id]!!.size().toLong()).build()
        }
    }

    @Test
    fun piecesInOrder() = runBlocking {
        val host = FakeHost()
        val piece = ComposerInput.MAX_UPLOAD_PIECE
        val big = file("log.txt", "text/plain", piece * 2 + 5)
        val small = file("shot.png", "image/png", 10)
        val progress = HashMap<Int, Float>()
        val seen = mutableListOf<Float>()
        val out = Upload.prepare("t", listOf(small, big), 0, progress, open = { error("held") }) { host.take(it).also { seen += progress[1]!! } }
        // The image stays in the message; the file goes up in pieces, each after the one before.
        assertEquals(small, out[0])
        assertEquals(listOf(0L, piece.toLong(), piece * 2L), host.sent.map { it.offset })
        assertEquals(listOf("", "u0", "u0"), host.sent.map { it.uploadId })
        assertEquals(big.data, host.written["u0"])
        assertEquals(Host.Attachment.newBuilder().setName("log.txt").setMimeType("text/plain").setPath(".inaba/uploads/u0/log.txt").setSize(piece * 2L + 5).build(), out[1])
        assertEquals(1f, progress[1])
        assertEquals(null, progress[0])
        assertEquals(0f, seen.first())
    }

    @Test
    fun imagesPastTheTotalGoUp() = runBlocking {
        val host = FakeHost()
        val image = file("a.png", "image/png", 10)
        val out = Upload.prepare("t", listOf(image), ComposerInput.MAX_TOTAL_BYTES.toLong(), HashMap(), open = { error("held") }, send = host::take)
        assertEquals(".inaba/uploads/u0/a.png", out[0].path)
    }

    @Test
    fun oldHostTakesFilesInTheMessage() = runBlocking {
        val big = file("log.txt", "text/plain", 30)
        val local = Host.Attachment.newBuilder().setName("movie.mp4").setMimeType("video/mp4").setPath("content://x/1").setSize(ComposerInput.MAX_FILE_BYTES * 3L).build()
        val progress = HashMap<Int, Float>()
        var asked = 0
        val out = Upload.prepare("t", listOf(big, local), 0, progress, open = { java.io.ByteArrayInputStream(ByteArray(ComposerInput.MAX_FILE_BYTES * 2)) }) {
            asked++
            throw ConnectException(Code.UNIMPLEMENTED)
        }
        // Asked once; then every file goes in the message, one too large for the old host just past its cap, to be refused there.
        assertEquals(1, asked)
        assertEquals(big, out[0])
        assertEquals(ComposerInput.MAX_FILE_BYTES + 1, out[1].data.size())
        assertEquals("", out[1].path)
        assertEquals(emptyMap<Int, Float>(), progress)
    }
}
