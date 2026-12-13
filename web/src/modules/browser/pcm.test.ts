import { expect, test } from "vitest";
import { PcmPlayer } from "./pcm";

// A stand-in output that records what is played when.
function output() {
  const played: { at: number; channels: number[][] }[] = [];
  const out = {
    currentTime: 10,
    destination: {} as AudioDestinationNode,
    createBuffer: (n: number, frames: number, rate: number) => {
      const data = Array.from({ length: n }, () => new Float32Array(frames));
      return { duration: frames / rate, getChannelData: (c: number) => data[c], data } as unknown as AudioBuffer;
    },
    createBufferSource: () => {
      const source = {
        buffer: null as AudioBuffer | null,
        connect: () => undefined,
        start: (at: number) => played.push({ at, channels: (source.buffer as unknown as { data: Float32Array[] }).data.map((d) => [...d]) }),
      };
      return source as unknown as AudioBufferSourceNode;
    },
    close: () => Promise.resolve(),
  };
  return { out, played };
}

const pcm = (...samples: number[]) => new Uint8Array(new Int16Array(samples).buffer);

test("stretches play one after another, a little ahead, the channels apart", () => {
  const { out, played } = output();
  const p = new PcmPlayer(out);
  p.play({ pcm: pcm(16384, -16384, 0, 32767), sampleRate: 4, channels: 2 });
  p.play({ pcm: pcm(1, 2), sampleRate: 4, channels: 2 });
  expect(played.map((s) => s.at)).toEqual([10.15, 10.65]);
  expect(played[0].channels).toEqual([
    [0.5, 0],
    [-0.5, 32767 / 32768],
  ]);
});

test("after a gap it starts a little ahead of now again", () => {
  const { out, played } = output();
  const p = new PcmPlayer(out);
  p.play({ pcm: pcm(1, 1), sampleRate: 1, channels: 2 });
  out.currentTime = 20;
  p.play({ pcm: pcm(1, 1), sampleRate: 1, channels: 2 });
  expect(played.map((s) => s.at)).toEqual([10.15, 20.15]);
});

test("nothing to play is skipped", () => {
  const { out, played } = output();
  new PcmPlayer(out).play({ pcm: new Uint8Array(0), sampleRate: 48000, channels: 2 });
  expect(played).toEqual([]);
});
