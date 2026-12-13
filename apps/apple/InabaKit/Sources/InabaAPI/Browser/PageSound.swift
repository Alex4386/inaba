import Foundation

/// A page's sound as the host sends it (PageFrame.audio): 16-bit signed little-endian samples, the channels
/// interleaved. Written again here from the web's web/src/modules/browser/pcm.ts; a change to one is made to the other.
public enum PageSound {
    /// The samples of each channel apart, from -1 to 1, as a player takes them; empty for no whole frame.
    public static func channels(pcm: Data, count: Int) -> [[Float]] {
        guard count > 0 else { return [] }
        let frames = pcm.count / 2 / count
        guard frames > 0 else { return [] }
        var out = Array(repeating: [Float](repeating: 0, count: frames), count: count)
        pcm.withUnsafeBytes { raw in
            for i in 0..<frames {
                for c in 0..<count {
                    let at = (i * count + c) * 2
                    let sample = Int16(bitPattern: UInt16(raw[at]) | UInt16(raw[at + 1]) << 8)
                    out[c][i] = Float(sample) / 32768
                }
            }
        }
        return out
    }
}
