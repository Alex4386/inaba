package me.alex4386.inaba.yoke.thread

import android.media.MediaCodec
import android.media.MediaFormat
import android.net.Uri
import android.os.Build
import android.os.Handler
import android.os.HandlerThread
import android.view.KeyEvent
import android.view.Surface
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.connectrpc.getOrThrow
import inaba.v1.Devices
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import me.alex4386.inaba.yoke.Inaba
import me.alex4386.inaba.yoke.Problem
import me.alex4386.inaba.yoke.R
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONObject

/**
 * The device hub's stream formats and input, as the web reads and writes them: web/src/modules/devices/stream.ts, whose
 * tests (stream.test.ts) DevicesTest mirrors. iOS (serve-sim) sends length-prefixed AVCC records over a streamed body and
 * takes tagged input on a socket of its own; Android (serve-emu) sends Annex B frames and takes JSON over one socket.
 * What WebCodecs takes as it is and MediaCodec does not (the avcC record, length-prefixed units) is turned here.
 */
object DeviceRules {
    class Record(val tag: Int, val payload: ByteArray)

    private fun u32(b: ByteArray, at: Int) = (0 until 4).fold(0L) { n, i -> (n shl 8) or (b[at + i].toLong() and 0xff) }

    /** Splits the whole records off the front of buf: [u32 BE length = 1 + payload][u8 tag][payload]. The rest waits for more bytes. */
    fun takeRecords(buf: ByteArray): Pair<List<Record>, ByteArray> {
        val records = ArrayList<Record>()
        var at = 0
        while (buf.size - at >= 4) {
            val length = u32(buf, at)
            if (length < 1) {
                at += 4
                continue
            }
            if (buf.size - at - 4 < length) break
            records += Record(buf[at + 4].toInt() and 0xff, buf.copyOfRange(at + 5, at + 4 + length.toInt()))
            at += 4 + length.toInt()
        }
        return records to buf.copyOfRange(at, buf.size)
    }

    class EmuFrame(val key: Boolean?, val pts: Long?, val payload: ByteArray)

    private const val FRAME_MAGIC = 0x53454d55L // "SEMU"
    private const val MAX_SAFE = (1L shl 53) - 1

    /** Reads serve-emu's frame header, asked for with frame-meta=1; a message without one is taken as bare Annex B. */
    fun parseFrame(data: ByteArray): EmuFrame {
        if (data.size > 16 && u32(data, 0) == FRAME_MAGIC) {
            val version = data[4].toInt()
            val head = if (version == 2 && data.size > 24) 24 else if (version == 1) 16 else 0
            if (head > 0) {
                val pts = (u32(data, 8) shl 32) or u32(data, 12)
                // As the web, which has no integers past 2^53.
                return EmuFrame(data[5].toInt() and 1 == 1, pts.takeIf { it in 0..MAX_SAFE }, data.copyOfRange(head, data.size))
            }
        }
        return EmuFrame(null, null, data)
    }

    /** The NAL units of an Annex B access unit, without their start codes. */
    fun nalUnits(data: ByteArray): List<ByteArray> {
        val starts = ArrayList<Int>()
        var i = 0
        while (i + 2 < data.size) {
            if (data[i].toInt() == 0 && data[i + 1].toInt() == 0 && data[i + 2].toInt() == 1) {
                starts += i + 3
                i += 2
            }
            i++
        }
        return starts.mapIndexed { n, start ->
            if (n + 1 == starts.size) return@mapIndexed data.copyOfRange(start, data.size)
            var end = starts[n + 1] - 3
            // A four-byte start code's leading zero belongs to it, not to the unit before.
            if (end > start && data[end - 1].toInt() == 0) end--
            data.copyOfRange(start, end)
        }
    }

    fun nalType(nal: ByteArray) = if (nal.isEmpty()) -1 else nal[0].toInt() and 0x1f
    const val NAL_IDR = 5
    const val NAL_SPS = 7
    const val NAL_PPS = 8

    private val START = byteArrayOf(0, 0, 0, 1)

    /** A NAL unit with a start code before it, as MediaCodec takes its parameter sets. */
    fun startCoded(units: List<ByteArray>): ByteArray = ByteArrayOutputStream().apply { units.forEach { write(START); write(it) } }.toByteArray()

    /** What an avcC record says: how many bytes each unit's length takes, and its parameter sets. */
    class AvcConfig(val lengthSize: Int, val sps: List<ByteArray>, val pps: List<ByteArray>)

    fun avcConfig(avcC: ByteArray): AvcConfig? = runCatching {
        var at = 6
        fun unit(): ByteArray {
            val n = ((avcC[at].toInt() and 0xff) shl 8) or (avcC[at + 1].toInt() and 0xff)
            at += 2 + n
            return avcC.copyOfRange(at - n, at)
        }
        val sps = List(avcC[5].toInt() and 0x1f) { unit() }
        val pps = List(avcC[at++].toInt() and 0xff) { unit() }
        AvcConfig((avcC[4].toInt() and 3) + 1, sps, pps)
    }.getOrNull()

    /** An AVCC frame's length-prefixed units as Annex B, which MediaCodec takes. */
    fun annexB(data: ByteArray, lengthSize: Int): ByteArray {
        val out = ByteArrayOutputStream(data.size + 16)
        var at = 0
        while (at + lengthSize <= data.size) {
            var n = 0L
            repeat(lengthSize) { n = (n shl 8) or (data[at + it].toLong() and 0xff) }
            at += lengthSize
            if (n > data.size - at) break
            out.write(START)
            out.write(data, at, n.toInt())
            at += n.toInt()
        }
        return out.toByteArray()
    }

    /** One serve-sim input message: a tag byte, then the body as JSON when there is one. */
    fun tagged(tag: Int, json: String = ""): ByteArray = byteArrayOf(tag.toByte()) + json.toByteArray()

    /** USB HID keyboard usages (page 0x07) by Android key code, as serve-sim takes them (stream.ts's by KeyboardEvent.code). */
    private val hid: Map<Int, Int> = buildMap {
        putAll(
            listOf(
                KeyEvent.KEYCODE_ENTER to 40, KeyEvent.KEYCODE_ESCAPE to 41, KeyEvent.KEYCODE_DEL to 42, KeyEvent.KEYCODE_TAB to 43, KeyEvent.KEYCODE_SPACE to 44,
                KeyEvent.KEYCODE_MINUS to 45, KeyEvent.KEYCODE_EQUALS to 46, KeyEvent.KEYCODE_LEFT_BRACKET to 47, KeyEvent.KEYCODE_RIGHT_BRACKET to 48,
                KeyEvent.KEYCODE_BACKSLASH to 49, KeyEvent.KEYCODE_SEMICOLON to 51, KeyEvent.KEYCODE_APOSTROPHE to 52, KeyEvent.KEYCODE_GRAVE to 53,
                KeyEvent.KEYCODE_COMMA to 54, KeyEvent.KEYCODE_PERIOD to 55, KeyEvent.KEYCODE_SLASH to 56, KeyEvent.KEYCODE_CAPS_LOCK to 57,
                KeyEvent.KEYCODE_SYSRQ to 70, KeyEvent.KEYCODE_SCROLL_LOCK to 71, KeyEvent.KEYCODE_BREAK to 72, KeyEvent.KEYCODE_INSERT to 73,
                KeyEvent.KEYCODE_MOVE_HOME to 74, KeyEvent.KEYCODE_PAGE_UP to 75, KeyEvent.KEYCODE_FORWARD_DEL to 76, KeyEvent.KEYCODE_MOVE_END to 77,
                KeyEvent.KEYCODE_PAGE_DOWN to 78, KeyEvent.KEYCODE_DPAD_RIGHT to 79, KeyEvent.KEYCODE_DPAD_LEFT to 80, KeyEvent.KEYCODE_DPAD_DOWN to 81,
                KeyEvent.KEYCODE_DPAD_UP to 82, KeyEvent.KEYCODE_NUM_LOCK to 83, KeyEvent.KEYCODE_NUMPAD_DIVIDE to 84, KeyEvent.KEYCODE_NUMPAD_MULTIPLY to 85,
                KeyEvent.KEYCODE_NUMPAD_SUBTRACT to 86, KeyEvent.KEYCODE_NUMPAD_ADD to 87, KeyEvent.KEYCODE_NUMPAD_ENTER to 88, KeyEvent.KEYCODE_NUMPAD_0 to 98,
                KeyEvent.KEYCODE_NUMPAD_DOT to 99, KeyEvent.KEYCODE_CTRL_LEFT to 224, KeyEvent.KEYCODE_SHIFT_LEFT to 225, KeyEvent.KEYCODE_ALT_LEFT to 226,
                KeyEvent.KEYCODE_META_LEFT to 227, KeyEvent.KEYCODE_CTRL_RIGHT to 228, KeyEvent.KEYCODE_SHIFT_RIGHT to 229, KeyEvent.KEYCODE_ALT_RIGHT to 230,
                KeyEvent.KEYCODE_META_RIGHT to 231, KeyEvent.KEYCODE_0 to 39,
            ),
        )
        for (i in 0 until 26) put(KeyEvent.KEYCODE_A + i, 4 + i)
        for (i in 1..9) {
            put(KeyEvent.KEYCODE_0 + i, 29 + i)
            put(KeyEvent.KEYCODE_NUMPAD_0 + i, 88 + i)
        }
        for (i in 1..12) put(KeyEvent.KEYCODE_F1 + i - 1, 57 + i)
    }

    fun hidUsage(keyCode: Int): Int? = hid[keyCode]

    // serve-emu takes Android's own key codes, so a key of this phone goes as its code (stream.ts's ANDROID_CHORDS and ANDROID_KEYS).
    private val chords = setOf(KeyEvent.KEYCODE_A, KeyEvent.KEYCODE_C, KeyEvent.KEYCODE_V, KeyEvent.KEYCODE_X, KeyEvent.KEYCODE_Y, KeyEvent.KEYCODE_Z)
    private val androidKeys = setOf(
        KeyEvent.KEYCODE_DEL, KeyEvent.KEYCODE_FORWARD_DEL, KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_DPAD_LEFT,
        KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_TAB, KeyEvent.KEYCODE_MOVE_HOME, KeyEvent.KEYCODE_MOVE_END, KeyEvent.KEYCODE_PAGE_UP,
        KeyEvent.KEYCODE_PAGE_DOWN, KeyEvent.KEYCODE_ENTER,
    )
    private const val META_SHIFT = 1
    private const val META_ALT = 2
    private const val META_CTRL = 0x1000

    /** The serve-emu message for a key pressed, or null for one it has no use for (a character, which goes as text). */
    fun androidKey(keyCode: Int, shift: Boolean, alt: Boolean, ctrl: Boolean, meta: Boolean): Map<String, Any>? {
        if (keyCode == KeyEvent.KEYCODE_ESCAPE) return mapOf("type" to "back", "ack" to false)
        if ((ctrl || meta) && keyCode in chords) return mapOf("type" to "key", "keycode" to keyCode, "metaState" to META_CTRL, "ack" to false)
        if (keyCode !in androidKeys) return null
        val metaState = (if (shift) META_SHIFT else 0) or (if (alt) META_ALT else 0) or (if (ctrl) META_CTRL else 0)
        return mapOf("type" to "key", "keycode" to keyCode, "metaState" to metaState, "ack" to false)
    }

    /** Splits text into pieces of at most max UTF-8 bytes, only between code points. */
    fun textChunks(text: String, max: Int): List<String> {
        val chunks = ArrayList<String>()
        val chunk = StringBuilder()
        var bytes = 0
        var i = 0
        while (i < text.length) {
            val cp = text.codePointAt(i)
            val n = if (cp < 0x80) 1 else if (cp < 0x800) 2 else if (cp < 0x10000) 3 else 4
            if (bytes + n > max && chunk.isNotEmpty()) {
                chunks += chunk.toString()
                chunk.clear()
                bytes = 0
            }
            chunk.appendCodePoint(cp)
            bytes += n
            i += Character.charCount(cp)
        }
        if (chunk.isNotEmpty()) chunks += chunk.toString()
        return chunks
    }

    enum class Orientation(val wire: String) { Portrait("portrait"), LandscapeLeft("landscape_left"), PortraitUpsideDown("portrait_upside_down"), LandscapeRight("landscape_right") }

    fun orientation(wire: String?) = Orientation.entries.find { it.wire == wire }

    // shortcut: the turn's direction is read from the hub's code, not tried on a simulator, as the web's.
    fun nextOrientation(o: Orientation) = Orientation.entries[(o.ordinal + 1) % Orientation.entries.size]

    data class Screen(val width: Int, val height: Int, val orientation: Orientation)
    data class Point(val x: Double, val y: Double)

    /** Whether serve-sim's picture is the portrait framebuffer of a turned simulator, which the screen turns upright. */
    fun turned(screen: Screen?) = screen != null && screen.width <= screen.height && screen.orientation != Orientation.Portrait

    /** A point on the upright picture as shown, in the turned simulator's raw framebuffer. */
    fun rawPoint(o: Orientation, p: Point) = when (o) {
        Orientation.LandscapeLeft -> Point(p.y, 1 - p.x)
        Orientation.LandscapeRight -> Point(1 - p.y, p.x)
        Orientation.PortraitUpsideDown -> Point(1 - p.x, 1 - p.y)
        Orientation.Portrait -> p
    }

    /** A point in the turned simulator's raw framebuffer, on the upright picture as shown: rawPoint's inverse. */
    fun shownPoint(o: Orientation, p: Point) = when (o) {
        Orientation.LandscapeLeft -> Point(1 - p.y, p.x)
        Orientation.LandscapeRight -> Point(p.y, 1 - p.x)
        Orientation.PortraitUpsideDown -> Point(1 - p.x, 1 - p.y)
        Orientation.Portrait -> p
    }

    /** Where the agent last touched, as parts of the upright picture as shown, or null when that cannot be told. */
    fun touchPoint(touch: Devices.AgentTouch, ios: Boolean, screen: Screen?): Point? {
        var width = touch.width
        var height = touch.height
        if (!(width > 0 && height > 0)) {
            // An iOS screen's points are not its picture's pixels, so without the agent's own size there is no scale.
            if (ios || screen == null) return null
            width = screen.width.toDouble()
            height = screen.height.toDouble()
        }
        val at = Point((touch.x / width).coerceIn(0.0, 1.0), (touch.y / height).coerceIn(0.0, 1.0))
        // A portrait-shaped size on a turned simulator is the raw framebuffer's; a landscape one is already upright.
        return if (ios && turned(screen) && width <= height) shownPoint(screen!!.orientation, at) else at
    }

    /** The screen's shape as shown, width over height: turned devices are wide (DevicesPanel's aspectOf). */
    fun aspect(ios: Boolean, screen: Screen?): Float {
        if (screen == null) return if (ios) 9f / 19.5f else 9f / 20f
        val long = maxOf(screen.width, screen.height).toFloat()
        val short = minOf(screen.width, screen.height).toFloat()
        return if (screen.orientation == Orientation.LandscapeLeft || screen.orientation == Orientation.LandscapeRight) long / short else short / long
    }

    /** serve-sim sends the raw portrait framebuffer when iOS is turned; the picture is turned to match (DevicesPanel's rotationOf). */
    fun rotation(ios: Boolean, screen: Screen?): Float {
        if (!ios || screen == null || screen.width > screen.height) return 0f
        return when (screen.orientation) {
            Orientation.LandscapeLeft -> 90f
            Orientation.LandscapeRight -> -90f
            Orientation.PortraitUpsideDown -> 180f
            Orientation.Portrait -> 0f
        }
    }
}

/** The host's devices for the thread: their list, which the thread has open, and who has each (the web's DevicesPanel). */
class DevicesSession(private val inaba: Inaba, val hostId: String, private val threadId: String, private val scope: CoroutineScope, private val report: (String) -> Unit) {
    private val devices = inaba.devices(hostId)
    var state by mutableStateOf<Devices.DeviceState?>(null)
        private set

    /** The device last opened here, shown while the thread has it open. */
    var picked by mutableStateOf<String?>(null)
    var busy by mutableStateOf(false)
        private set

    /** This app holds the thread's driver seat; others watch. */
    var driving by mutableStateOf(false)

    /** The thread's open devices. */
    val mine get() = state?.sessionsList.orEmpty().filter { it.threadId == threadId }.map { it.deviceId }.distinct()

    /** The device shown: the one picked while it is open, else one the thread has open, as one the agent just opened. */
    val shown: Devices.Device?
        get() {
            val open = mine
            val id = picked?.takeIf { it in open } ?: open.firstOrNull() ?: return null
            return state?.devicesList?.find { it.id == id }
        }

    /** The thread's agent's use of the device shown, with where it last touched. */
    val agent get() = shown?.let { d -> state?.sessionsList?.find { it.threadId == threadId && it.deviceId == d.id && it.agent } }
    val control get() = shown?.let { d -> state?.holdersList?.find { it.deviceId == d.id }?.control } ?: Devices.DeviceControl.DEVICE_CONTROL_UNSPECIFIED

    /** Watching starts the hub, installing it if need be: this screen is only open when someone wants devices. */
    suspend fun follow() {
        while (true) {
            val stream = devices.watchDeviceState(emptyMap())
            try {
                stream.sendAndClose(Devices.WatchDeviceStateRequest.getDefaultInstance())
                for (s in stream.responseChannel()) state = s
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // Again below.
            } finally {
                stream.receiveClose()
            }
            delay(1000)
        }
    }

    private fun act(call: suspend () -> Unit) {
        busy = true
        scope.launch {
            try {
                call()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                report(Problem.describe(e))
            } finally {
                busy = false
            }
        }
    }

    /** Lists afresh; retry tries again to install and start a hub that failed. */
    fun refresh(retry: Boolean = false) = act { state = devices.listDevices(Devices.DeviceListRequest.newBuilder().setRetry(retry).build()).getOrThrow() }

    fun open(d: Devices.Device) = act {
        devices.openDevice(Devices.OpenDeviceRequest.newBuilder().setDeviceId(d.id).setThreadId(threadId).build()).getOrThrow()
        picked = d.id
    }

    /** Closed or shut down, the screen goes back to the list. */
    fun close(d: Devices.Device) = act {
        devices.closeDevice(Devices.CloseDeviceRequest.newBuilder().setDeviceId(d.id).setThreadId(threadId).build()).getOrThrow()
        picked = null
    }

    fun shutdown(d: Devices.Device) = act {
        devices.shutdownDevice(Devices.ShutdownDeviceRequest.newBuilder().setDeviceId(d.id).build()).getOrThrow()
        picked = null
    }

    fun stream(d: Devices.Device) = DeviceStream(inaba, hostId, d.id, d.platform == "ios")

    fun hand(d: Devices.Device, to: Devices.DeviceControl) = act {
        state = devices.setDeviceControl(Devices.SetDeviceControlRequest.newBuilder().setDeviceId(d.id).setThreadId(threadId).setControl(to).build()).getOrThrow()
    }
}

/**
 * One open device's screen from the host's device hub, decoded with MediaCodec onto a surface, and the person's input
 * sent back: createStream in the web's stream.ts, with the same tries, waits and giving up. run goes until it is
 * cancelled or gives up, which leaves status at Error for Reconnect to make a new one.
 */
class DeviceStream(private val inaba: Inaba, private val hostId: String, deviceId: String, val ios: Boolean) {
    enum class Status { Connecting, Streaming, Error }

    var status by mutableStateOf(Status.Connecting)
        private set

    /** What to say with the status, a string of the app's. */
    var detail by mutableStateOf<Int?>(null)
        private set
    var screen by mutableStateOf<DeviceRules.Screen?>(null)
        private set

    /** Input is taken now. */
    var input by mutableStateOf(false)
        private set

    private val id = Uri.encode(deviceId)
    private val videoPath = "$HUB/vendor/serve-sim/helper/$id/stream.avcc"
    private val iosInputPath = "$HUB/vendor/serve-sim/helper/ws?device=$id"
    private val emuPath = "$HUB/vendor/serve-emu/ws?device=$id&frame-meta=1"

    // Everything of the stream's own runs on one thread at a time; the decoder's callbacks come back to it.
    @OptIn(kotlinx.coroutines.ExperimentalCoroutinesApi::class)
    private val serial = Dispatchers.Default.limitedParallelism(1)
    private var life: Job? = null
    private var scope: CoroutineScope? = null
    private var surface: Surface? = null
    private var everStreamed = false

    private fun status(next: Status, note: Int? = null) {
        if (next == status && note == detail) return
        status = next
        detail = note
        if (next == Status.Streaming) everStreamed = true
    }

    private fun report(next: DeviceRules.Screen) {
        if (next != screen) screen = next
    }

    /** Gives up for good: Reconnect makes a new stream. */
    private fun halt(note: Int) {
        input = false
        status(Status.Error, note)
        life?.cancel()
    }

    suspend fun run(surface: Surface) = withContext(serial) {
        this@DeviceStream.surface = surface
        scope = this
        status(Status.Connecting)
        val work = launch {
            if (ios) launch { simInput() }
            videoLoop()
        }
        life = work
        try {
            work.join()
        } finally {
            work.cancel()
            closeDecoder()
            input = false
            scope = null
        }
    }

    // The video connection now open; cancelling it ends that attempt, and its timers with it.
    private var conn: Job? = null
    private var decoder: Decoder? = null
    private var decoderKey: String? = null // the avcC or SPS the decoder was made with
    private var lengthSize = 4
    private var needKey = true
    private var timestamp = 0L

    @Volatile private var pictured = false // a decoded frame on this connection
    private var failedSinceFrame = false
    @Volatile private var emuSocket: WebSocket? = null
    @Volatile private var simSocket: WebSocket? = null

    private fun closeDecoder() {
        decoder?.release()
        decoder = null
        decoderKey = null
    }

    private fun configure(key: String, csd: List<ByteArray>) {
        closeDecoder()
        val s = surface ?: return
        decoder = try {
            Decoder(s, csd, ::decoded, ::decoderFailed)
        } catch (e: Exception) {
            return halt(R.string.devices_cannot_decode)
        }
        decoderKey = key
        needKey = true
    }

    private fun decode(key: Boolean, data: ByteArray, at: Long) {
        val d = decoder ?: return
        if (needKey && !key) return
        needKey = false
        d.decode(data, at, key)
    }

    /** From the decoder's thread: a picture is on the surface, and its size, once it says. */
    private fun decoded(width: Int, height: Int) {
        scope?.launch {
            pictured = true
            failedSinceFrame = false
            if (!ios && width > 0 && height > 0) report(DeviceRules.Screen(width, height, if (width > height) DeviceRules.Orientation.LandscapeLeft else DeviceRules.Orientation.Portrait))
            status(Status.Streaming)
        }
    }

    private fun decoderFailed(from: Decoder) {
        scope?.launch {
            if (from !== decoder) return@launch
            closeDecoder()
            if (failedSinceFrame) return@launch halt(R.string.devices_cannot_decode)
            failedSinceFrame = true
            status(Status.Connecting, R.string.devices_decoder_restarted)
            needKey = true
            // serve-emu inlines the SPS in every keyframe, so a new decoder is made from the next one; serve-sim sends
            // its description only at the start of a stream or on a new size, so its stream is opened again.
            if (!ios) sendEmu(mapOf("type" to "reset-video", "ack" to false)) else conn?.cancel()
        }
    }

    /** A connection is open: a decoded frame has to come soon after. */
    private fun CoroutineScope.opened() {
        launch {
            delay(FIRST_FRAME_MS)
            if (!pictured) halt(R.string.devices_no_video)
        }
    }

    private fun simRecord(r: DeviceRules.Record) {
        when (r.tag) {
            AVCC_DESCRIPTION -> {
                // AVCC frames decode only with the avcC they were cut by.
                val config = DeviceRules.avcConfig(r.payload) ?: return halt(R.string.devices_cannot_decode)
                lengthSize = config.lengthSize
                configure(r.payload.contentToString(), listOf(DeviceRules.startCoded(config.sps), DeviceRules.startCoded(config.pps)))
            }
            AVCC_KEY, AVCC_DELTA -> decode(r.tag == AVCC_KEY, DeviceRules.annexB(r.payload, lengthSize), FRAME_US * ++timestamp)
            // AVCC_SEED, a JPEG of the screen before the video: shortcut: not shown, the video follows within a moment.
        }
    }

    private suspend fun simVideo() = coroutineScope {
        val chunks = Channel<ByteArray>(64)
        val call = inaba.hostCall(hostId, videoPath)
        val reading = async(Dispatchers.IO) {
            call.execute().use { res ->
                if (!res.isSuccessful) return@use
                chunks.send(ByteArray(0)) // opened
                val source = res.body.source()
                val buf = ByteArray(64 * 1024)
                while (true) {
                    val n = source.read(buf)
                    if (n < 0) break
                    chunks.send(buf.copyOf(n))
                }
            }
        }
        reading.invokeOnCompletion { chunks.close() }
        try {
            var rest = ByteArray(0)
            for (chunk in chunks) {
                if (chunk.isEmpty()) {
                    opened()
                    continue
                }
                val (records, left) = DeviceRules.takeRecords(rest + chunk)
                rest = left
                records.forEach(::simRecord)
            }
        } finally {
            call.cancel()
        }
        coroutineContext[Job]?.children?.forEach { it.cancel() }
    }

    private fun emuFrame(data: ByteArray, ws: WebSocket) {
        val frame = DeviceRules.parseFrame(data)
        // The header says which frames are keys; without it, a frame with an IDR unit is one.
        val nals = if (frame.key != false) DeviceRules.nalUnits(frame.payload) else emptyList()
        val key = frame.key ?: nals.any { DeviceRules.nalType(it) == DeviceRules.NAL_IDR }
        if (key) {
            val sps = nals.find { DeviceRules.nalType(it) == DeviceRules.NAL_SPS }
            // A new SPS is a new size: the decoder is made again for it.
            if (sps != null && sps.contentToString() != decoderKey) {
                configure(sps.contentToString(), listOf(DeviceRules.startCoded(listOf(sps)), DeviceRules.startCoded(nals.filter { DeviceRules.nalType(it) == DeviceRules.NAL_PPS })))
            }
        } else if ((decoder?.queued ?: 0) > MAX_DECODE_QUEUE) {
            needKey = true
            ws.send(JSONObject(mapOf("type" to "reset-video", "ack" to false)).toString())
            return
        }
        decode(key, frame.payload, frame.pts ?: (FRAME_US * ++timestamp))
    }

    private fun emuText(text: String) {
        val message = runCatching { JSONObject(text) }.getOrNull() ?: return
        if (message.optString("type") == "video-session") {
            // The encoder started again, at a new size: everything until its next keyframe is of no use.
            needKey = true
            val size = message.optJSONObject("size")
            val width = size?.optInt("width") ?: 0
            val height = size?.optInt("height") ?: 0
            if (width > 0 && height > 0) report(DeviceRules.Screen(width, height, if (width > height) DeviceRules.Orientation.LandscapeLeft else DeviceRules.Orientation.Portrait))
        }
    }

    private suspend fun emuVideo() = coroutineScope {
        val allowed = probe(emuPath)
        if (allowed == false) return@coroutineScope halt(R.string.devices_unauthorized)
        if (allowed != true) return@coroutineScope
        var heard = System.currentTimeMillis()
        var kicked = false
        socket(emuPath, onOpen = { ws ->
            emuSocket = ws
            input = true
            opened()
            launch {
                while (true) {
                    delay(1000)
                    val quiet = System.currentTimeMillis() - heard
                    if (status != Status.Streaming || quiet < QUIET_MS) continue
                    if (!kicked) {
                        kicked = true
                        ws.send(JSONObject(mapOf("type" to "reset-video", "ack" to false)).toString())
                    } else if (quiet >= 2 * QUIET_MS) {
                        status(Status.Connecting, R.string.devices_stalled)
                        conn?.cancel()
                    }
                }
            }
        }) { ws, message ->
            if (message is String) return@socket emuText(message)
            heard = System.currentTimeMillis()
            kicked = false
            emuFrame(message as ByteArray, ws)
        }
        emuSocket = null
        input = false
        coroutineContext[Job]?.children?.forEach { it.cancel() }
    }

    /** Asks whether a socket path may be opened: the hub says 426 to a plain GET of it, 403 when the account may not. */
    private suspend fun probe(path: String): Boolean? {
        val call = inaba.hostCall(hostId, path)
        return try {
            withContext(Dispatchers.IO) { runCatching { call.execute().use { it.code } }.getOrNull() }.let { if (it == 426) true else if (it == 403) false else null }
        } finally {
            call.cancel()
        }
    }

    /** A socket to the hub, its messages (String, or ByteArray) handed over here until it closes. */
    private suspend fun socket(path: String, onOpen: (WebSocket) -> Unit, onMessage: (WebSocket, Any) -> Unit) {
        val messages = Channel<Any>(Channel.UNLIMITED)
        val ws = inaba.hostSocket(hostId, path, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                messages.trySend(OPENED)
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                messages.trySend(text)
            }

            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                messages.trySend(bytes.toByteArray())
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
                messages.close()
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                messages.close()
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                messages.close()
            }
        })
        try {
            for (m in messages) if (m === OPENED) onOpen(ws) else onMessage(ws, m)
        } finally {
            ws.cancel()
        }
    }

    /** Opens the video again and again until stopped, each attempt with a fresh decoder. */
    private suspend fun videoLoop() = coroutineScope {
        var misses = 0
        while (true) {
            closeDecoder()
            needKey = true
            timestamp = 0
            pictured = false
            val attempt = launch {
                try {
                    if (ios) simVideo() else emuVideo()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    // A dropped or refused connection is tried again below.
                }
            }
            conn = attempt
            attempt.join()
            misses = if (pictured) 0 else misses + 1
            // shortcut: an ended session is told only by attempts that keep bringing nothing, as the web's.
            if (everStreamed && misses >= ENDED_AFTER) return@coroutineScope halt(R.string.devices_ended)
            if (status == Status.Streaming) status(Status.Connecting, R.string.devices_reconnecting)
            delay(1000)
        }
    }

    private suspend fun simInput() {
        while (true) {
            val allowed = probe(iosInputPath)
            if (allowed == false) return halt(R.string.devices_unauthorized)
            if (allowed == true) {
                var admitted = false
                var unavailable = false
                socket(iosInputPath, onOpen = { simSocket = it }) { _, message ->
                    val bytes = message as? ByteArray ?: return@socket
                    if (bytes.isEmpty()) return@socket
                    val body = { runCatching { JSONObject(String(bytes, 1, bytes.size - 1)) }.getOrDefault(JSONObject()) }
                    when (bytes[0].toInt() and 0xff) {
                        WS_ADMITTED -> admitted = true
                        WS_CONFIG -> {
                            val config = body()
                            unavailable = config.optBoolean("inputUnavailable")
                            val (w, h) = config.optInt("width") to config.optInt("height")
                            if (w > 0 && h > 0) report(DeviceRules.Screen(w, h, DeviceRules.orientation(config.optString("orientation")) ?: DeviceRules.Orientation.Portrait))
                        }
                    }
                    input = admitted && !unavailable
                }
                simSocket = null
                input = false
            }
            delay(1000)
        }
    }

    private fun sendSim(tag: Int, body: Map<String, Any?>) {
        if (input) simSocket?.send(DeviceRules.tagged(tag, JSONObject(body.filterValues { it != null }).toString()).toByteString())
    }

    private fun sendEmu(message: Map<String, Any>) {
        emuSocket?.send(JSONObject(message).toString())
    }

    private fun sendEmuInput(message: Map<String, Any>) {
        if (input) sendEmu(message)
    }

    private var pasteId = 0

    /** A finger on the picture as shown, its place as parts of it. */
    fun touch(phase: String, x: Double, y: Double) {
        if (ios) {
            val s = screen
            val at = if (DeviceRules.turned(s)) DeviceRules.rawPoint(s!!.orientation, DeviceRules.Point(x, y)) else DeviceRules.Point(x, y)
            sendSim(WS_TOUCH, mapOf("type" to phase, "x" to at.x, "y" to at.y))
        } else {
            val action = mapOf("begin" to "down", "move" to "move", "end" to "up").getValue(phase)
            sendEmuInput(mapOf("type" to "touch", "action" to action, "x" to x, "y" to y, "pointerId" to 0, "ack" to false))
        }
    }

    /** A key of this phone's, pressed (down) or let go; char is what it types, if anything. */
    fun key(keyCode: Int, down: Boolean, shift: Boolean = false, alt: Boolean = false, ctrl: Boolean = false, meta: Boolean = false, char: String? = null): Boolean {
        if (ios) {
            val usage = DeviceRules.hidUsage(keyCode) ?: return false
            sendSim(WS_KEY, mapOf("type" to if (down) "down" else "up", "usage" to usage, "key" to char))
            return true
        }
        val message = DeviceRules.androidKey(keyCode, shift, alt, ctrl, meta) ?: return false
        if (down) sendEmuInput(message)
        return true
    }

    fun text(text: String) {
        if (ios) {
            val frame = DeviceRules.tagged(WS_PASTE, JSONObject(mapOf("requestId" to ++pasteId, "text" to text)).toString())
            if (frame.size <= MAX_PASTE_BYTES && input) simSocket?.send(frame.toByteString())
        } else {
            for (chunk in DeviceRules.textChunks(text, MAX_TEXT_BYTES)) sendEmuInput(mapOf("type" to "text", "text" to chunk, "ack" to false))
        }
    }

    /** home, back or recents. */
    fun press(button: String) = if (ios) sendSim(WS_BUTTON, mapOf("button" to button)) else sendEmuInput(mapOf("type" to button, "ack" to false))

    fun rotate() {
        if (ios) sendSim(WS_ORIENTATION, mapOf("orientation" to DeviceRules.nextOrientation(screen?.orientation ?: DeviceRules.Orientation.Portrait).wire))
    }

    /** MediaCodec fed from the stream and drawing onto the surface, its callbacks on a thread of its own. */
    private class Decoder(surface: Surface, csd: List<ByteArray>, private val onPicture: (Int, Int) -> Unit, private val onFailed: (Decoder) -> Unit) {
        private val thread = HandlerThread("device-video").apply { start() }
        private val codec = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
        private val free = ArrayDeque<Int>()
        private val waiting = ArrayDeque<Triple<ByteArray, Long, Boolean>>()
        private var released = false
        private var width = 0
        private var height = 0

        val queued get() = synchronized(this) { waiting.size }

        init {
            codec.setCallback(object : MediaCodec.Callback() {
                override fun onInputBufferAvailable(codec: MediaCodec, index: Int) = synchronized(this@Decoder) {
                    free += index
                    pump()
                }

                override fun onOutputBufferAvailable(codec: MediaCodec, index: Int, info: MediaCodec.BufferInfo) {
                    synchronized(this@Decoder) { if (!released) runCatching { codec.releaseOutputBuffer(index, true) } }
                    onPicture(width, height)
                }

                override fun onError(codec: MediaCodec, e: MediaCodec.CodecException) = onFailed(this@Decoder)

                override fun onOutputFormatChanged(codec: MediaCodec, format: MediaFormat) {
                    val crop = format.containsKey("crop-right") && format.containsKey("crop-bottom")
                    width = if (crop) format.getInteger("crop-right") - format.getInteger("crop-left") + 1 else format.getInteger(MediaFormat.KEY_WIDTH)
                    height = if (crop) format.getInteger("crop-bottom") - format.getInteger("crop-top") + 1 else format.getInteger(MediaFormat.KEY_HEIGHT)
                }
            }, Handler(thread.looper))
            val format = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, 1080, 1920).apply {
                csd.forEachIndexed { i, b -> if (b.isNotEmpty()) setByteBuffer("csd-$i", ByteBuffer.wrap(b)) }
                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 4 shl 20)
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
            }
            try {
                codec.configure(format, surface, null, 0)
                codec.start()
            } catch (e: Exception) {
                release()
                throw e
            }
        }

        fun decode(data: ByteArray, at: Long, key: Boolean) = synchronized(this) {
            waiting += Triple(data, at, key)
            pump()
        }

        private fun pump() {
            while (!released && free.isNotEmpty() && waiting.isNotEmpty()) {
                val i = free.removeFirst()
                val (data, at, key) = waiting.removeFirst()
                try {
                    val buf = codec.getInputBuffer(i) ?: continue
                    // Too big for the buffer: the frame is lost, and the decoder catches up at the next keyframe.
                    if (data.size > buf.capacity()) {
                        free.addFirst(i)
                        continue
                    }
                    buf.clear()
                    buf.put(data)
                    codec.queueInputBuffer(i, 0, data.size, at, if (key) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0)
                } catch (e: IllegalStateException) {
                    return
                }
            }
        }

        fun release() {
            synchronized(this) { released = true }
            runCatching { codec.stop() }
            runCatching { codec.release() }
            thread.quitSafely()
        }
    }

    private companion object {
        val OPENED = Any()
        const val HUB = "/v1/device-hub"

        // The hub's own client gives up on H.264 when no frame is decoded this long after the stream opens.
        const val FIRST_FRAME_MS = 4_000L

        // A still Android screen sends little, so a quiet socket is first asked for a keyframe, and only called stalled
        // when that brings nothing either.
        const val QUIET_MS = 5_000L

        // Attempts in a row that bring no picture, after the device had streamed, before it is taken to have ended.
        const val ENDED_AFTER = 5

        // Frames waiting in the decoder past which it has fallen behind, and Android is asked for a fresh keyframe.
        const val MAX_DECODE_QUEUE = 30

        // serve-sim has no timestamps on the wire; its own client counts a 60 Hz frame each, in microseconds.
        const val FRAME_US = 16_667L
        const val MAX_PASTE_BYTES = 4 * 1024 * 1024
        const val MAX_TEXT_BYTES = 300

        // serve-sim's stream.avcc record tags.
        const val AVCC_DESCRIPTION = 1
        const val AVCC_KEY = 2
        const val AVCC_DELTA = 3

        // serve-sim's input socket tags.
        const val WS_TOUCH = 3
        const val WS_BUTTON = 4
        const val WS_KEY = 6
        const val WS_ORIENTATION = 7
        const val WS_PASTE = 18
        const val WS_CONFIG = 130
        const val WS_ADMITTED = 131
    }
}
