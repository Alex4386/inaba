import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { AgentTouchSchema } from "@/gen/inaba/v1/devices_pb";
import {
  androidKey,
  codecOf,
  hidUsage,
  nalUnits,
  nextOrientation,
  type Orientation,
  parseFrame,
  rawPoint,
  shownPoint,
  tagged,
  takeRecords,
  textChunks,
  touchPoint,
} from "./stream";

// One stream.avcc record: [u32 BE 1 + payload length][tag][payload].
function record(tag: number, payload: number[]) {
  const out = new Uint8Array(5 + payload.length);
  new DataView(out.buffer).setUint32(0, 1 + payload.length);
  out[4] = tag;
  out.set(payload, 5);
  return out;
}

const join = (...parts: Uint8Array[]) => {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
};

describe("takeRecords", () => {
  it("takes every whole record packed in one read", () => {
    const [records, rest] = takeRecords(join(record(1, [1, 0x64, 0, 0x1f]), record(2, [9, 9]), record(3, [])));
    expect(records.map((r) => [r.tag, [...r.payload]])).toEqual([
      [1, [1, 0x64, 0, 0x1f]],
      [2, [9, 9]],
      [3, []],
    ]);
    expect(rest.length).toBe(0);
  });

  it("keeps a record split across reads until it is whole", () => {
    const bytes = join(record(2, [1, 2, 3]), record(3, [4]));
    let [records, rest] = takeRecords(bytes.subarray(0, 6));
    expect(records).toEqual([]);
    expect(rest.length).toBe(6);
    [records, rest] = takeRecords(join(rest, bytes.subarray(6, 10)));
    expect(records.map((r) => r.tag)).toEqual([2]);
    expect([...rest]).toEqual([0, 0]);
    [records, rest] = takeRecords(join(rest, bytes.subarray(10)));
    expect(records.map((r) => [r.tag, [...r.payload]])).toEqual([[3, [4]]]);
    expect(rest.length).toBe(0);
  });

  it("skips a zero length", () => {
    const [records] = takeRecords(join(new Uint8Array(4), record(4, [0xff, 0xd8])));
    expect(records.map((r) => r.tag)).toEqual([4]);
  });
});

describe("codecOf", () => {
  it("reads profile, constraints and level from an avcC or an SPS", () => {
    expect(codecOf(new Uint8Array([1, 0x64, 0x00, 0x1f, 0xff]))).toBe("avc1.64001F");
    expect(codecOf(new Uint8Array([0x67, 0x42, 0xc0, 0x28]))).toBe("avc1.42C028");
  });

  it("falls back to baseline for a record too short", () => {
    expect(codecOf(new Uint8Array([1, 2]))).toBe("avc1.42E01E");
  });
});

// A serve-emu frame header: SEMU, version, flags, reserved, pts, and in version 2 the send time.
function header(version: number, key: boolean, pts: bigint) {
  const out = new Uint8Array(version === 2 ? 24 : 16);
  const view = new DataView(out.buffer);
  view.setUint32(0, 0x53454d55);
  out[4] = version;
  out[5] = key ? 1 : 0;
  view.setBigUint64(8, pts);
  if (version === 2) view.setBigUint64(16, 1_700_000_000_000_000n);
  return out;
}

describe("parseFrame", () => {
  const annexB = new Uint8Array([0, 0, 0, 1, 0x65, 0xaa]);

  it("reads a version 2 header", () => {
    const frame = parseFrame(join(header(2, true, 33_333n), annexB));
    expect(frame.key).toBe(true);
    expect(frame.pts).toBe(33_333);
    expect([...frame.payload]).toEqual([...annexB]);
  });

  it("reads a version 1 header", () => {
    const frame = parseFrame(join(header(1, false, 5n), annexB));
    expect(frame.key).toBe(false);
    expect(frame.pts).toBe(5);
    expect([...frame.payload]).toEqual([...annexB]);
  });

  it("takes a message without the magic as bare Annex B", () => {
    const frame = parseFrame(annexB);
    expect(frame.key).toBeUndefined();
    expect(frame.pts).toBeUndefined();
    expect(frame.payload).toEqual(annexB);
  });

  it("drops a pts too large for a number", () => {
    expect(parseFrame(join(header(2, true, 2n ** 60n), annexB)).pts).toBeUndefined();
  });
});

describe("nalUnits", () => {
  it("splits on three- and four-byte start codes", () => {
    const au = new Uint8Array([0, 0, 0, 1, 0x67, 1, 2, 0, 0, 1, 0x68, 3, 0, 0, 0, 1, 0x65, 4, 5]);
    expect(nalUnits(au).map((n) => [...n])).toEqual([
      [0x67, 1, 2],
      [0x68, 3],
      [0x65, 4, 5],
    ]);
  });
});

describe("tagged", () => {
  it("puts the tag before the JSON", () => {
    const bytes = tagged(3, { type: "begin", x: 0.5, y: 0.25 });
    expect(bytes[0]).toBe(3);
    expect(JSON.parse(new TextDecoder().decode(bytes.subarray(1)))).toEqual({ type: "begin", x: 0.5, y: 0.25 });
  });

  it("is one byte without a body", () => {
    expect([...tagged(17)]).toEqual([17]);
  });
});

describe("hidUsage", () => {
  it("maps codes to HID keyboard usages", () => {
    expect(hidUsage("KeyA")).toBe(4);
    expect(hidUsage("KeyZ")).toBe(29);
    expect(hidUsage("Digit1")).toBe(30);
    expect(hidUsage("Digit9")).toBe(38);
    expect(hidUsage("Digit0")).toBe(39);
    expect(hidUsage("F1")).toBe(58);
    expect(hidUsage("F12")).toBe(69);
    expect(hidUsage("Numpad1")).toBe(89);
    expect(hidUsage("Numpad0")).toBe(98);
    expect(hidUsage("Enter")).toBe(40);
    expect(hidUsage("ArrowUp")).toBe(82);
    expect(hidUsage("MetaRight")).toBe(231);
    expect(hidUsage("Fn")).toBeUndefined();
  });
});

describe("androidKey", () => {
  const key = (over: Partial<KeyboardEvent>) =>
    androidKey({ key: "", code: "", shiftKey: false, altKey: false, ctrlKey: false, metaKey: false, isComposing: false, keyCode: 0, ...over });

  it("sends a character as text", () => {
    expect(key({ key: "a", code: "KeyA" })).toEqual({ type: "text", text: "a", ack: false });
  });

  it("sends named keys as keycodes with what is held", () => {
    expect(key({ key: "Backspace" })).toEqual({ type: "key", keycode: 67, metaState: 0, ack: false });
    expect(key({ key: "ArrowLeft", shiftKey: true, ctrlKey: true })).toEqual({ type: "key", keycode: 21, metaState: 0x1001, ack: false });
  });

  it("sends Ctrl chords by code", () => {
    expect(key({ key: "c", code: "KeyC", ctrlKey: true })).toEqual({ type: "key", keycode: 31, metaState: 0x1000, ack: false });
    expect(key({ key: "q", code: "KeyQ", ctrlKey: true })).toBeUndefined();
  });

  it("makes Escape back and ignores composing", () => {
    expect(key({ key: "Escape" })).toEqual({ type: "back", ack: false });
    expect(key({ key: "a", isComposing: true })).toBeUndefined();
    expect(key({ key: "Process", keyCode: 229 })).toBeUndefined();
  });
});

describe("textChunks", () => {
  const bytes = (s: string) => new TextEncoder().encode(s).length;

  it("keeps short text whole", () => {
    expect(textChunks("hello", 300)).toEqual(["hello"]);
    expect(textChunks("", 300)).toEqual([]);
  });

  it("splits at the byte limit, between code points", () => {
    const text = "가".repeat(150) + "😀".repeat(80);
    const chunks = textChunks(text, 300);
    expect(chunks.join("")).toBe(text);
    for (const c of chunks) expect(bytes(c)).toBeLessThanOrEqual(300);
    expect(chunks[0]).toBe("가".repeat(100));
    // No chunk starts or ends inside a surrogate pair.
    for (const c of chunks) expect(new TextDecoder().decode(new TextEncoder().encode(c))).toBe(c);
  });
});

describe("orientation", () => {
  const all: Orientation[] = ["portrait", "landscape_left", "portrait_upside_down", "landscape_right"];

  it("maps shown points to raw and back", () => {
    for (const o of all) expect(shownPoint(o, rawPoint(o, { x: 0.25, y: 0.625 }))).toEqual({ x: 0.25, y: 0.625 });
    expect(rawPoint("landscape_left", { x: 0.25, y: 0.625 })).toEqual({ x: 0.625, y: 0.75 });
    expect(rawPoint("landscape_right", { x: 0.25, y: 0.5 })).toEqual({ x: 0.5, y: 0.25 });
  });

  it("turns through all four", () => {
    expect(all.map(nextOrientation)).toEqual(["landscape_left", "portrait_upside_down", "landscape_right", "portrait"]);
  });
});

describe("touchPoint", () => {
  const touch = (x: number, y: number, width = 0, height = 0) => create(AgentTouchSchema, { x, y, width, height });

  it("uses the agent's own size", () => {
    expect(touchPoint(touch(100, 400, 200, 800), "ios")).toEqual({ x: 0.5, y: 0.5 });
    expect(touchPoint(touch(-5, 900, 200, 800), "android")).toEqual({ x: 0, y: 1 });
  });

  it("falls back to the picture's size on Android only", () => {
    const screen = { width: 1080, height: 2400, orientation: "portrait" as const };
    expect(touchPoint(touch(540, 600), "android", screen)).toEqual({ x: 0.5, y: 0.25 });
    expect(touchPoint(touch(540, 600), "android")).toBeUndefined();
    expect(touchPoint(touch(540, 600), "ios", screen)).toBeUndefined();
  });

  it("turns a raw point on a turned simulator, but not a landscape one", () => {
    const screen = { width: 1170, height: 2532, orientation: "landscape_left" as const };
    expect(touchPoint(touch(50, 200, 200, 800), "ios", screen)).toEqual(shownPoint("landscape_left", { x: 0.25, y: 0.25 }));
    expect(touchPoint(touch(200, 50, 800, 200), "ios", screen)).toEqual({ x: 0.25, y: 0.25 });
  });
});
