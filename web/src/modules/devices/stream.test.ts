import { describe, expect, it } from "vitest";
import { AvccDemuxer, avcCodecString, hidUsage, parseSemuPacket, scanAccessUnit, type ScreenSize, textChunks, touchPoint } from "./stream";

// One AVCC frame: [u32 big-endian length of tag + payload][u8 tag][payload].
const frame = (tag: number, ...payload: number[]) => [0, 0, 0, payload.length + 1, tag, ...payload];

describe("AvccDemuxer", () => {
  it("cuts whole frames and names them by tag", () => {
    const d = new AvccDemuxer();
    const chunks = d.push(new Uint8Array([...frame(1, 1, 0x64, 0, 0x1f), ...frame(2, 9, 9), ...frame(3, 7)]));
    expect(chunks.map((c) => c.type)).toEqual(["description", "keyframe", "delta"]);
    expect([...chunks[1].payload]).toEqual([9, 9]);
    expect(avcCodecString(chunks[0].payload)).toBe("avc1.64001f");
  });

  it("waits for a frame split across reads", () => {
    const d = new AvccDemuxer();
    const bytes = frame(3, 1, 2, 3);
    expect(d.push(new Uint8Array(bytes.slice(0, 2)))).toEqual([]);
    expect(d.push(new Uint8Array(bytes.slice(2, 6)))).toEqual([]);
    const [chunk] = d.push(new Uint8Array(bytes.slice(6)));
    expect(chunk.type).toBe("delta");
    expect([...chunk.payload]).toEqual([1, 2, 3]);
  });

  it("skips unknown tags and empty frames", () => {
    const d = new AvccDemuxer();
    const chunks = d.push(new Uint8Array([...frame(9, 1), 0, 0, 0, 0, ...frame(7)]));
    expect(chunks.map((c) => c.type)).toEqual(["end"]);
  });

  it("grows past its first buffer", () => {
    const d = new AvccDemuxer();
    const big = 70_000;
    const head = new Uint8Array([(big + 1) >>> 24, ((big + 1) >>> 16) & 255, ((big + 1) >>> 8) & 255, (big + 1) & 255, 2]);
    expect(d.push(head)).toEqual([]);
    const [chunk] = d.push(new Uint8Array(big).fill(5));
    expect(chunk.payload.length).toBe(big);
  });
});

describe("parseSemuPacket", () => {
  const semu = (flags: number, pts: number, ...data: number[]) => {
    const buf = new ArrayBuffer(16 + data.length);
    const view = new DataView(buf);
    view.setUint32(0, 0x53454d55);
    view.setUint8(4, 1);
    view.setUint8(5, flags);
    view.setBigUint64(8, BigInt(pts));
    new Uint8Array(buf).set(data, 16);
    return buf;
  };

  it("reads the key flag and timestamp, and strips the header", () => {
    const p = parseSemuPacket(semu(1, 33_333, 0, 0, 1, 0x65));
    expect(p.isKey).toBe(true);
    expect(p.timestamp).toBe(33_333);
    expect([...p.data]).toEqual([0, 0, 1, 0x65]);
    expect(parseSemuPacket(semu(0, 0, 1)).isKey).toBe(false);
  });

  it("passes bare Annex-B through", () => {
    const raw = new Uint8Array([0, 0, 0, 1, 0x67, 1, 2, 3]).buffer;
    expect(parseSemuPacket(raw)).toEqual({ data: new Uint8Array(raw), isKey: null, timestamp: null });
  });

  it("takes a wrong version as bare", () => {
    const buf = semu(1, 5, 1);
    new DataView(buf).setUint8(4, 2);
    expect(parseSemuPacket(buf).isKey).toBeNull();
  });
});

describe("scanAccessUnit", () => {
  it("finds the SPS and IDR", () => {
    const au = new Uint8Array([0, 0, 0, 1, 0x67, 0x42, 0xc0, 0x1e, 0, 0, 1, 0x68, 0, 0, 1, 0x65, 0x88]);
    const { isKey, sps } = scanAccessUnit(au);
    expect(isKey).toBe(true);
    expect(avcCodecString(sps!)).toBe("avc1.42c01e");
  });

  it("says a delta frame is not a key", () => {
    expect(scanAccessUnit(new Uint8Array([0, 0, 1, 0x41, 0x9a]))).toEqual({ isKey: false, sps: null });
  });
});

it("maps key codes to HID usages", () => {
  expect(hidUsage("KeyA")).toBe(0x04);
  expect(hidUsage("Digit1")).toBe(0x1e);
  expect(hidUsage("Digit0")).toBe(0x27);
  expect(hidUsage("Enter")).toBe(0x28);
  expect(hidUsage("F13")).toBeNull();
});

it("splits text into whole characters of at most 300 bytes", () => {
  const chunks = textChunks("가".repeat(150));
  expect(chunks.map((c) => c.length)).toEqual([100, 50]);
  expect(textChunks("x".repeat(300 * 70))).toHaveLength(64);
});

describe("touchPoint", () => {
  const screen = (orientation: ScreenSize["orientation"]): ScreenSize => ({ width: 1170, height: 2532, orientation });
  const points = { x: 195, y: 211, width: 390, height: 844 };

  it("reads iOS points by the size agent-device gave, not the stream's pixels", () => {
    expect(touchPoint(points, "ios", screen("portrait"))).toEqual({ x: 0.5, y: 0.25 });
    // A tap at a point before any size is known cannot be placed.
    expect(touchPoint({ x: 195, y: 211, width: 0, height: 0 }, "ios", screen("portrait"))).toBeUndefined();
  });

  it("reads Android pixels by the stream's size when none is given", () => {
    expect(touchPoint({ x: 540, y: 600, width: 0, height: 0 }, "android", { width: 1080, height: 2400, orientation: "portrait" })).toEqual({ x: 0.5, y: 0.25 });
  });

  it("keeps a turned app's point, whose space is the picture's", () => {
    expect(touchPoint({ x: 211, y: 195, width: 844, height: 390 }, "ios", screen("landscape_left"))).toEqual({ x: 0.25, y: 0.5 });
  });

  it("turns the point with the picture for an app that did not turn", () => {
    expect(touchPoint(points, "ios", screen("landscape_left"))).toEqual({ x: 0.75, y: 0.5 });
    expect(touchPoint(points, "ios", screen("landscape_right"))).toEqual({ x: 0.25, y: 0.5 });
    expect(touchPoint(points, "ios", screen("portrait_upside_down"))).toEqual({ x: 0.5, y: 0.75 });
  });
});
