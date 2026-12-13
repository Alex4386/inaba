import AVFoundation
import InabaAPI

/// A browser page's sound, played as it comes (PageFrame.audio): each stretch queued right after the last, as the web's
/// PcmPlayer (web/src/modules/browser/pcm.ts). After silence, which comes as nothing, the next plays at once.
@MainActor
final class PagePlayer {
    private let engine = AVAudioEngine()
    private let node = AVAudioPlayerNode()
    private var format: AVAudioFormat?

    init() {
        // Played as a page's sound is: over the silent switch, beside the person's own music.
        let session = AVAudioSession.sharedInstance()
        try? session.setCategory(.playback, options: .mixWithOthers)
        try? session.setActive(true)
        engine.attach(node)
    }

    func play(_ audio: Inaba_V1_PageAudio) {
        let samples = PageSound.channels(pcm: audio.pcm, count: Int(audio.channels))
        guard let frames = samples.first?.count, audio.sampleRate > 0,
              let format = AVAudioFormat(standardFormatWithSampleRate: Double(audio.sampleRate), channels: AVAudioChannelCount(samples.count)),
              let buffer = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(frames)),
              let data = buffer.floatChannelData
        else { return }
        buffer.frameLength = AVAudioFrameCount(frames)
        for (c, channel) in samples.enumerated() {
            channel.withUnsafeBufferPointer { data[c].update(from: $0.baseAddress!, count: frames) }
        }
        if format != self.format {
            engine.stop()
            engine.connect(node, to: engine.mainMixerNode, format: format)
            self.format = format
        }
        if !engine.isRunning { try? engine.start() }
        node.scheduleBuffer(buffer)
        if !node.isPlaying { node.play() }
    }

    func stop() {
        node.stop()
        engine.stop()
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
}
