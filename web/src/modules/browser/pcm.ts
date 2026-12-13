// A page's sound as the host sends it (PageFrame.audio): stretches of 16-bit PCM, each played right after the last.

/** The part of an AudioContext the player uses. */
type Output = Pick<AudioContext, "currentTime" | "destination" | "createBuffer" | "createBufferSource" | "close">;

/** How far ahead a stretch is started after a gap, to ride out the network's jitter, in seconds. */
const lead = 0.15;

/** Plays stretches of a page's sound one after another. Made on a click, which a browser waits on to play sound. */
export class PcmPlayer {
  // When the next stretch starts, in the output's time.
  private next = 0;
  constructor(private out: Output = new AudioContext()) {}

  play(a: { pcm: Uint8Array; sampleRate: number; channels: number }) {
    const frames = Math.floor(a.pcm.byteLength / 2 / a.channels);
    if (!a.channels || !a.sampleRate || !frames) return;
    const view = new DataView(a.pcm.buffer, a.pcm.byteOffset, a.pcm.byteLength);
    const buffer = this.out.createBuffer(a.channels, frames, a.sampleRate);
    for (let c = 0; c < a.channels; c++) {
      const channel = buffer.getChannelData(c);
      for (let i = 0; i < frames; i++) channel[i] = view.getInt16((i * a.channels + c) * 2, true) / 32768;
    }
    const source = this.out.createBufferSource();
    source.buffer = buffer;
    source.connect(this.out.destination);
    const now = this.out.currentTime;
    // After silence, which comes as nothing, or having fallen behind or far ahead: a little ahead of now again.
    if (this.next < now || this.next > now + 1) this.next = now + lead;
    source.start(this.next);
    this.next += frames / a.sampleRate;
  }

  close() {
    void this.out.close();
  }
}
