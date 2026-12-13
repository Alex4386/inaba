package me.alex4386.inaba.yoke.thread

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import inaba.v1.Browser
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.launch

/**
 * Plays a page's sound as the host sends it (PageFrame.audio): stretches of 16-bit little-endian PCM, the channels
 * interleaved, each right after the last. Written on a thread of its own, so the page's stream never waits on it.
 *
 * shortcut: no lead is kept against the network's jitter, as the web's player keeps; a stretch late plays late, with
 * a gap before it. Keep one if it stutters.
 */
class PcmPlayer(scope: CoroutineScope) {
    // A slow output loses the newest stretches rather than holding up the stream.
    private val stretches = Channel<Browser.PageAudio>(32)

    init {
        scope.launch(Dispatchers.IO) {
            var track: AudioTrack? = null
            var format: Pair<Int, Int>? = null
            try {
                for (a in stretches) {
                    if (format != a.sampleRate to a.channels) {
                        track?.release()
                        track = open(a.sampleRate, a.channels)
                        format = a.sampleRate to a.channels
                    }
                    val bytes = a.pcm.toByteArray()
                    track?.write(bytes, 0, bytes.size)
                }
            } finally {
                track?.release()
            }
        }
    }

    fun play(audio: Browser.PageAudio) {
        stretches.trySend(audio)
    }

    /** Stops, the stretches not yet played with it. */
    fun close() {
        stretches.cancel()
    }

    private fun open(rate: Int, channels: Int): AudioTrack? {
        val mask = when (channels) {
            1 -> AudioFormat.CHANNEL_OUT_MONO
            2 -> AudioFormat.CHANNEL_OUT_STEREO
            else -> return null
        }
        val min = AudioTrack.getMinBufferSize(rate, mask, AudioFormat.ENCODING_PCM_16BIT)
        if (min <= 0) return null
        // An output the device cannot open leaves the page silent, not the app gone.
        return runCatching {
            AudioTrack.Builder()
                .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).setContentType(AudioAttributes.CONTENT_TYPE_UNKNOWN).build())
                .setAudioFormat(AudioFormat.Builder().setSampleRate(rate).setChannelMask(mask).setEncoding(AudioFormat.ENCODING_PCM_16BIT).build())
                .setTransferMode(AudioTrack.MODE_STREAM)
                .setBufferSizeInBytes(min * 2)
                .build()
                .apply { play() }
        }.getOrNull()
    }
}
