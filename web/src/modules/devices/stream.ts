import type { HostLink, HostSocket } from "@/api";
import type { AgentTouch } from "@/gen/inaba/v1/devices_pb";
import type { MessageKey } from "@/lib/i18n";

/**
 * A device's screen from the host's device hub, drawn into a canvas, and the person's input sent back.
 *
 * iOS (serve-sim) sends its video as a streamed body of length-prefixed AVCC records and takes input on a socket
 * of its own, which also says the screen's size and orientation. Android (serve-emu) sends Annex B frames and takes
 * JSON input over one socket. Both are decoded with WebCodecs.
 */

export type Platform = "ios" | "android";
export type Orientation = "portrait" | "portrait_upside_down" | "landscape_left" | "landscape_right";
export type ScreenSize = { width: number; height: number; orientation: Orientation };
export type StreamStatus = "connecting" | "streaming" | "error";
export type HardwareButton = "home" | "back" | "recents";

export type StreamEvents = {
  onStatus: (status: StreamStatus, detail?: MessageKey) => void;
  onScreen: (screen: ScreenSize) => void;
  onInput: (ready: boolean) => void;
};

export type DeviceStream = {
  start(): void;
  stop(): void;
  sendTouch(phase: "begin" | "move" | "end", x: number, y: number): void;
  sendKey(event: KeyboardEvent, type: "down" | "up"): void;
  sendText(text: string): void;
  pressButton(button: HardwareButton): void;
  rotate(): void;
};

const HUB = "/v1/device-hub";
// The hub's own client gives up on H.264 when no frame is decoded this long after the stream opens.
const FIRST_FRAME_MS = 4_000;
// A still Android screen sends little, so a quiet socket is first asked for a keyframe, and only called stalled
// when that brings nothing either.
const QUIET_MS = 5_000;
// Attempts in a row that bring no picture, after the device had streamed, before it is taken to have ended.
const ENDED_AFTER = 5;
// Frames waiting in the decoder past which it has fallen behind, and Android is asked for a fresh keyframe.
const MAX_DECODE_QUEUE = 30;
// serve-sim has no timestamps on the wire; its own client counts a 60 Hz frame each.
const FRAME_US = 16_667;
// serve-sim refuses a paste frame larger than this.
const MAX_PASTE_BYTES = 4 * 1024 * 1024;
// serve-emu keeps this many UTF-8 bytes of a text message and drops the rest without saying so.
const MAX_TEXT_BYTES = 300;

// serve-sim's stream.avcc record tags.
const AVCC_DESCRIPTION = 1;
const AVCC_KEY = 2;
const AVCC_DELTA = 3;
const AVCC_SEED = 4;

// serve-sim's input socket tags, browser to server and back.
const WS_TOUCH = 3;
const WS_BUTTON = 4;
const WS_KEY = 6;
const WS_ORIENTATION = 7;
const WS_PASTE = 18;
const WS_CONFIG = 130;
const WS_ADMITTED = 131;
const WS_PASTE_DONE = 146;

export type AvccRecord = { tag: number; payload: Uint8Array };

/** Splits the whole records off the front of buf: [u32 BE length = 1 + payload][u8 tag][payload]. The rest waits for more bytes. */
export function takeRecords(buf: Uint8Array): [AvccRecord[], Uint8Array] {
  const view = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
  const records: AvccRecord[] = [];
  let at = 0;
  while (buf.length - at >= 4) {
    const length = view.getUint32(at);
    if (length < 1) {
      at += 4;
      continue;
    }
    if (buf.length - at - 4 < length) break;
    records.push({ tag: buf[at + 4], payload: buf.subarray(at + 5, at + 4 + length) });
    at += 4 + length;
  }
  return [records, buf.subarray(at)];
}

/**
 * The WebCodecs codec string for H.264 from an avcC record or an SPS NAL unit: both carry profile, constraint
 * flags and level in bytes 1 to 3.
 */
export function codecOf(bytes: Uint8Array): string {
  if (bytes.length < 4) return "avc1.42E01E";
  return "avc1." + [...bytes.subarray(1, 4)].map((b) => b.toString(16).padStart(2, "0").toUpperCase()).join("");
}

export type EmuFrame = { key?: boolean; pts?: number; payload: Uint8Array };

const FRAME_MAGIC = 0x53454d55; // "SEMU"

/** Reads serve-emu's frame header, asked for with frame-meta=1; a message without one is taken as bare Annex B. */
export function parseFrame(data: Uint8Array): EmuFrame {
  const view = new DataView(data.buffer, data.byteOffset, data.byteLength);
  if (data.length > 16 && view.getUint32(0) === FRAME_MAGIC) {
    const version = data[4];
    const head = version === 2 && data.length > 24 ? 24 : version === 1 ? 16 : 0;
    if (head) {
      const pts = view.getBigUint64(8);
      return { key: (data[5] & 1) === 1, pts: pts <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(pts) : undefined, payload: data.subarray(head) };
    }
  }
  return { payload: data };
}

/** The NAL units of an Annex B access unit, without their start codes. */
export function nalUnits(data: Uint8Array): Uint8Array[] {
  const starts: number[] = [];
  for (let i = 0; i + 2 < data.length; i++) {
    if (data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 1) {
      starts.push(i + 3);
      i += 2;
    }
  }
  return starts.map((start, n) => {
    if (n + 1 === starts.length) return data.subarray(start);
    let end = starts[n + 1] - 3;
    // A four-byte start code's leading zero belongs to it, not to the unit before.
    if (end > start && data[end - 1] === 0) end--;
    return data.subarray(start, end);
  });
}

const nalType = (nal: Uint8Array) => nal[0] & 0x1f;
const NAL_IDR = 5;
const NAL_SPS = 7;

/** One serve-sim input message: a tag byte, then the body as JSON when there is one. */
export function tagged(tag: number, body?: unknown): Uint8Array<ArrayBuffer> {
  const json = body === undefined ? new Uint8Array(0) : new TextEncoder().encode(JSON.stringify(body));
  const out = new Uint8Array(1 + json.length);
  out[0] = tag;
  out.set(json, 1);
  return out;
}

// USB HID keyboard usages (page 0x07) by KeyboardEvent.code, as serve-sim takes them.
const HID_USAGES: Record<string, number> = {
  Enter: 40, Escape: 41, Backspace: 42, Tab: 43, Space: 44, Minus: 45, Equal: 46, BracketLeft: 47, BracketRight: 48,
  Backslash: 49, Semicolon: 51, Quote: 52, Backquote: 53, Comma: 54, Period: 55, Slash: 56, CapsLock: 57,
  PrintScreen: 70, ScrollLock: 71, Pause: 72, Insert: 73, Home: 74, PageUp: 75, Delete: 76, End: 77, PageDown: 78,
  ArrowRight: 79, ArrowLeft: 80, ArrowDown: 81, ArrowUp: 82, NumLock: 83, NumpadDivide: 84, NumpadMultiply: 85,
  NumpadSubtract: 86, NumpadAdd: 87, NumpadEnter: 88, Numpad0: 98, NumpadDecimal: 99, IntlBackslash: 100,
  ControlLeft: 224, ShiftLeft: 225, AltLeft: 226, MetaLeft: 227, ControlRight: 228, ShiftRight: 229, AltRight: 230, MetaRight: 231,
  Digit0: 39,
};
for (let i = 0; i < 26; i++) HID_USAGES[`Key${String.fromCharCode(65 + i)}`] = 4 + i;
for (let i = 1; i <= 9; i++) {
  HID_USAGES[`Digit${i}`] = 29 + i;
  HID_USAGES[`Numpad${i}`] = 88 + i;
}
for (let i = 1; i <= 12; i++) HID_USAGES[`F${i}`] = 57 + i;

export const hidUsage = (code: string): number | undefined => HID_USAGES[code];

const isOneChar = (key: string) => [...key].length === 1;

// Android KeyEvent keycodes, as serve-emu's own page maps keys: chords by code, named keys by key.
const ANDROID_CHORDS: Record<string, number> = { KeyA: 29, KeyC: 31, KeyV: 50, KeyX: 52, KeyY: 53, KeyZ: 54 };
const ANDROID_KEYS: Record<string, number> = {
  Backspace: 67, Delete: 112, ArrowUp: 19, ArrowDown: 20, ArrowLeft: 21, ArrowRight: 22, Tab: 61, Home: 122, End: 123,
  PageUp: 92, PageDown: 93, Enter: 66,
};
const META_SHIFT = 1;
const META_ALT = 2;
const META_CTRL = 0x1000;

type KeyFields = Pick<KeyboardEvent, "key" | "code" | "shiftKey" | "altKey" | "ctrlKey" | "metaKey" | "isComposing" | "keyCode">;

/** The serve-emu message for a key pressed, or undefined for one it has no use for. */
export function androidKey(e: KeyFields): object | undefined {
  // An input method is still composing; its result comes as text.
  if (e.isComposing || e.keyCode === 229) return;
  if (e.key === "Escape") return { type: "back", ack: false };
  const chord = (e.ctrlKey || e.metaKey) && ANDROID_CHORDS[e.code];
  if (chord) return { type: "key", keycode: chord, metaState: META_CTRL, ack: false };
  const keycode = ANDROID_KEYS[e.key];
  if (keycode !== undefined) {
    const metaState = (e.shiftKey ? META_SHIFT : 0) | (e.altKey ? META_ALT : 0) | (e.ctrlKey ? META_CTRL : 0);
    return { type: "key", keycode, metaState, ack: false };
  }
  if (!e.ctrlKey && !e.metaKey && isOneChar(e.key)) return { type: "text", text: e.key, ack: false };
}

const utf8Length = (codePoint: number) => (codePoint < 0x80 ? 1 : codePoint < 0x800 ? 2 : codePoint < 0x10000 ? 3 : 4);

/** Splits text into pieces of at most max UTF-8 bytes, only between code points. */
export function textChunks(text: string, max: number): string[] {
  const chunks: string[] = [];
  let chunk = "";
  let bytes = 0;
  for (const ch of text) {
    const n = utf8Length(ch.codePointAt(0)!);
    if (bytes + n > max && chunk) {
      chunks.push(chunk);
      chunk = "";
      bytes = 0;
    }
    chunk += ch;
    bytes += n;
  }
  if (chunk) chunks.push(chunk);
  return chunks;
}

type Point = { x: number; y: number };

/** Whether serve-sim's picture is the portrait framebuffer of a turned simulator, which the panel turns upright. */
const turned = (screen?: ScreenSize): screen is ScreenSize => !!screen && screen.width <= screen.height && screen.orientation !== "portrait";

/** A point on the upright picture as shown, in the turned simulator's raw framebuffer. */
export function rawPoint(orientation: Orientation, { x, y }: Point): Point {
  if (orientation === "landscape_left") return { x: y, y: 1 - x };
  if (orientation === "landscape_right") return { x: 1 - y, y: x };
  if (orientation === "portrait_upside_down") return { x: 1 - x, y: 1 - y };
  return { x, y };
}

/** A point in the turned simulator's raw framebuffer, on the upright picture as shown: rawPoint's inverse. */
export function shownPoint(orientation: Orientation, { x, y }: Point): Point {
  if (orientation === "landscape_left") return { x: 1 - y, y: x };
  if (orientation === "landscape_right") return { x: y, y: 1 - x };
  if (orientation === "portrait_upside_down") return { x: 1 - x, y: 1 - y };
  return { x, y };
}

// shortcut: the turn's direction is read from the hub's code, not tried on a simulator; swap the middle two if
// the rotate button turns it the wrong way.
const ORIENTATIONS: Orientation[] = ["portrait", "landscape_left", "portrait_upside_down", "landscape_right"];

export const nextOrientation = (o: Orientation): Orientation => ORIENTATIONS[(ORIENTATIONS.indexOf(o) + 1) % ORIENTATIONS.length];

const clamp = (n: number) => Math.min(1, Math.max(0, n));

/** Where the agent last touched, as parts of the upright picture as shown, or undefined when that cannot be told. */
export function touchPoint(touch: AgentTouch, platform: Platform, screen?: ScreenSize): Point | undefined {
  let width = touch.width;
  let height = touch.height;
  if (!(width > 0 && height > 0)) {
    // An iOS screen's points are not its picture's pixels, so without the agent's own size there is no scale.
    if (platform === "ios" || !screen) return;
    width = screen.width;
    height = screen.height;
  }
  const at = { x: clamp(touch.x / width), y: clamp(touch.y / height) };
  // A portrait-shaped size on a turned simulator is the raw framebuffer's; a landscape one is already upright.
  return platform === "ios" && turned(screen) && width <= height ? shownPoint(screen.orientation, at) : at;
}

const isOrientation = (o: unknown): o is Orientation => ORIENTATIONS.includes(o as Orientation);

/** Turns a socket into a promise that settles when it closes, fails or signal aborts, its handlers cleared then. */
function runSocket(link: HostLink, path: string, signal: AbortSignal, onOpen: (ws: HostSocket) => void, onMessage: (data: string | ArrayBuffer) => void) {
  return new Promise<void>((resolve) => {
    const ws = link.socket(path);
    ws.binaryType = "arraybuffer";
    const end = () => {
      ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
      signal.removeEventListener("abort", end);
      try {
        ws.close();
      } catch {
        // Already closed.
      }
      resolve();
    };
    if (signal.aborted) return end();
    signal.addEventListener("abort", end);
    ws.onopen = () => onOpen(ws);
    ws.onmessage = (e) => onMessage(e.data);
    ws.onclose = end;
    ws.onerror = end;
  });
}

export function createStream(target: { platform: Platform; deviceId: string; link: HostLink }, canvas: HTMLCanvasElement, events: StreamEvents): DeviceStream {
  const { platform, link } = target;
  const id = encodeURIComponent(target.deviceId);
  const videoPath = `${HUB}/vendor/serve-sim/helper/${id}/stream.avcc`;
  const iosInputPath = `${HUB}/vendor/serve-sim/helper/ws?device=${id}`;
  const emuPath = `${HUB}/vendor/serve-emu/ws?device=${id}&frame-meta=1`;

  const life = new AbortController();
  const stopped = () => life.signal.aborted;
  let ctx: CanvasRenderingContext2D | null = null;

  let shown: { status?: StreamStatus; detail?: MessageKey } = {};
  let screen: ScreenSize | undefined;
  let inputReady = false;
  let everStreamed = false;

  const status = (next: StreamStatus, detail?: MessageKey) => {
    if (stopped() || (next === shown.status && detail === shown.detail)) return;
    shown = { status: next, detail };
    if (next === "streaming") everStreamed = true;
    events.onStatus(next, detail);
  };
  const reportScreen = (next: ScreenSize) => {
    if (stopped() || (screen && screen.width === next.width && screen.height === next.height && screen.orientation === next.orientation)) return;
    screen = next;
    events.onScreen(next);
  };
  const setInput = (ready: boolean) => {
    if (stopped() || ready === inputReady) return;
    inputReady = ready;
    events.onInput(ready);
  };
  // Gives up for good: the panel's Reconnect makes a new stream.
  const halt = (detail: MessageKey) => {
    setInput(false);
    status("error", detail);
    stop();
  };

  // The video connection now open; aborting it ends that attempt, and its timers and late callbacks with it.
  let conn: AbortController | undefined;
  let decoder: VideoDecoder | undefined;
  let decoderKey: string | undefined; // the avcC or SPS the decoder was configured with
  let needKey = true;
  let timestamp = 0;
  let pictured = false; // a decoded frame on this connection
  let firstFrame: ReturnType<typeof setTimeout> | undefined;
  let failedSinceFrame = false;
  let emuSocket: HostSocket | undefined;
  let simSocket: HostSocket | undefined;

  const closeDecoder = () => {
    const d = decoder;
    decoder = undefined;
    decoderKey = undefined;
    if (d && d.state !== "closed") d.close();
  };

  const draw = (image: VideoFrame | ImageBitmap, width: number, height: number) => {
    try {
      if (stopped()) return;
      if (canvas.width !== width) canvas.width = width;
      if (canvas.height !== height) canvas.height = height;
      ctx!.drawImage(image, 0, 0, width, height);
      status("streaming");
    } catch {
      halt("devices.cannotShow");
    } finally {
      image.close();
    }
  };

  const decoded = (frame: VideoFrame) => {
    pictured = true;
    failedSinceFrame = false;
    clearTimeout(firstFrame);
    if (platform === "android") {
      const { displayWidth: width, displayHeight: height } = frame;
      reportScreen({ width, height, orientation: width > height ? "landscape_left" : "portrait" });
    }
    draw(frame, frame.displayWidth, frame.displayHeight);
  };

  const decoderFailed = (error: DOMException) => {
    closeDecoder();
    if (error.name === "NotSupportedError" || failedSinceFrame) return halt("devices.cannotDecode");
    failedSinceFrame = true;
    status("connecting", "devices.decoderRestarted");
    needKey = true;
    // serve-emu inlines the SPS in every keyframe, so a new decoder is built from the next one; serve-sim sends its
    // description only at the start of a stream or on a new size, so its stream is opened again.
    if (platform === "android") sendEmu({ type: "reset-video", ack: false });
    else conn?.abort();
  };

  const configure = (codec: string, key: string, description?: Uint8Array<ArrayBuffer>) => {
    closeDecoder();
    const d: VideoDecoder = new VideoDecoder({
      output: (frame) => (d === decoder && !stopped() ? decoded(frame) : frame.close()),
      error: (e) => d === decoder && !stopped() && decoderFailed(e),
    });
    try {
      d.configure({ codec, description, optimizeForLatency: true, hardwareAcceleration: "prefer-hardware" });
    } catch {
      d.close();
      return halt("devices.cannotDecode");
    }
    decoder = d;
    decoderKey = key;
    needKey = true;
  };

  const decode = (key: boolean, data: Uint8Array<ArrayBuffer>, at: number) => {
    if (decoder?.state !== "configured" || (needKey && !key)) return;
    needKey = false;
    decoder.decode(new EncodedVideoChunk({ type: key ? "key" : "delta", timestamp: at, data }));
  };

  // A connection is open: a decoded frame has to come soon after.
  const opened = (signal: AbortSignal) => {
    firstFrame = setTimeout(() => !signal.aborted && halt("devices.noVideo"), FIRST_FRAME_MS);
    signal.addEventListener("abort", () => clearTimeout(firstFrame));
  };

  const simRecord = ({ tag, payload }: AvccRecord, signal: AbortSignal) => {
    if (tag === AVCC_DESCRIPTION) {
      const description = payload.slice();
      // AVCC frames decode only with the avcC they were cut by.
      configure(codecOf(description), description.join(), description);
    } else if (tag === AVCC_KEY || tag === AVCC_DELTA) {
      decode(tag === AVCC_KEY, payload.slice(), (timestamp += FRAME_US));
    } else if (tag === AVCC_SEED && !pictured) {
      createImageBitmap(new Blob([payload.slice()], { type: "image/jpeg" })).then(
        (bitmap) => (signal.aborted || pictured ? bitmap.close() : draw(bitmap, bitmap.width, bitmap.height)),
        () => {}, // a seed that does not decode is only a lost preview
      );
    }
  };

  const simVideo = async (signal: AbortSignal) => {
    const res = await link.fetch(videoPath, { signal });
    if (!res.ok || !res.body) return void res.body?.cancel();
    opened(signal);
    const reader = res.body.getReader();
    let buf: Uint8Array = new Uint8Array(0);
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done || signal.aborted) return;
        if (buf.length) {
          const joined = new Uint8Array(buf.length + value.length);
          joined.set(buf);
          joined.set(value, buf.length);
          buf = joined;
        } else buf = value;
        let records: AvccRecord[];
        [records, buf] = takeRecords(buf);
        for (const record of records) if (!signal.aborted) simRecord(record, signal);
      }
    } finally {
      reader.cancel().catch(() => {});
    }
  };

  const emuFrame = (data: ArrayBuffer, ws: HostSocket) => {
    const frame = parseFrame(new Uint8Array(data));
    // The header says which frames are keys; without it, a frame with an IDR unit is one.
    const nals = frame.key !== false ? nalUnits(frame.payload) : [];
    const key = frame.key ?? nals.some((nal) => nalType(nal) === NAL_IDR);
    if (key) {
      const sps = nals.find((nal) => nalType(nal) === NAL_SPS);
      // A new SPS is a new size: the decoder is configured again for it.
      if (sps && sps.join() !== decoderKey) configure(codecOf(sps), sps.join());
    } else if (decoder && decoder.decodeQueueSize > MAX_DECODE_QUEUE) {
      needKey = true;
      ws.send(JSON.stringify({ type: "reset-video", ack: false }));
      return;
    }
    decode(key, frame.payload.slice(), frame.pts ?? (timestamp += FRAME_US));
  };

  const emuText = (text: string) => {
    let message: { type?: string; size?: { width?: unknown; height?: unknown }; ok?: boolean; error?: unknown };
    try {
      message = JSON.parse(text);
    } catch {
      return;
    }
    if (message.type === "video-session") {
      // The encoder started again, at a new size: everything until its next keyframe is of no use.
      needKey = true;
      const { width, height } = message.size ?? {};
      if (typeof width === "number" && typeof height === "number" && width > 0 && height > 0) {
        reportScreen({ width, height, orientation: width > height ? "landscape_left" : "portrait" });
      }
    } else if (message.ok === false) console.warn("device input refused:", message.error);
  };

  const emuVideo = async (signal: AbortSignal) => {
    const allowed = await probe(emuPath);
    if (allowed === false) return halt("devices.unauthorized");
    if (!allowed || signal.aborted) return;
    let heard = Date.now();
    let kicked = false;
    await runSocket(
      link,
      emuPath,
      signal,
      (ws) => {
        emuSocket = ws;
        setInput(true);
        opened(signal);
        const watch = setInterval(() => {
          if (shown.status !== "streaming" || Date.now() - heard < QUIET_MS) return;
          if (!kicked) {
            kicked = true;
            ws.send(JSON.stringify({ type: "reset-video", ack: false }));
          } else if (Date.now() - heard >= 2 * QUIET_MS) {
            status("connecting", "devices.stalled");
            conn?.abort();
          }
        }, 1_000);
        signal.addEventListener("abort", () => clearInterval(watch));
      },
      (data) => {
        if (signal.aborted) return;
        if (typeof data === "string") return emuText(data);
        heard = Date.now();
        kicked = false;
        emuFrame(data, emuSocket!);
      },
    );
    emuSocket = undefined;
    setInput(false);
  };

  /** Asks whether a socket path may be opened: the hub says 426 to a plain GET of it, 403 when the account may not. */
  const probe = async (path: string): Promise<boolean | undefined> => {
    try {
      const res = await link.fetch(path, { signal: life.signal });
      void res.body?.cancel();
      return res.status === 426 ? true : res.status === 403 ? false : undefined;
    } catch {
      return undefined;
    }
  };

  // Opens the video again and again until stopped, each attempt with a fresh decoder.
  const videoLoop = async (attempt: (signal: AbortSignal) => Promise<void>) => {
    let misses = 0;
    while (!stopped()) {
      const c = (conn = new AbortController());
      closeDecoder();
      needKey = true;
      timestamp = 0;
      pictured = false;
      try {
        await attempt(c.signal);
      } catch {
        // A dropped or refused connection is tried again below.
      }
      c.abort();
      if (stopped()) return;
      misses = pictured ? 0 : misses + 1;
      // shortcut: an ended session is told only by attempts that keep bringing nothing while the host answers,
      // since over the direct connection every close is 1006; read the hub's close reasons if that proves too slow.
      if (everStreamed && link.reachable && misses >= ENDED_AFTER) return halt("devices.ended");
      if (shown.status === "streaming") status("connecting", "devices.reconnecting");
      await link.settle(life.signal);
    }
  };

  const simInputLoop = async () => {
    while (!stopped()) {
      const allowed = await probe(iosInputPath);
      if (allowed === false) return halt("devices.unauthorized");
      if (allowed && !stopped()) {
        let admitted = false;
        let unavailable = false;
        await runSocket(
          link,
          iosInputPath,
          life.signal,
          (ws) => (simSocket = ws),
          (data) => {
            if (typeof data === "string" || stopped()) return;
            const bytes = new Uint8Array(data);
            const body = () => {
              try {
                return JSON.parse(new TextDecoder().decode(bytes.subarray(1)));
              } catch {
                return {};
              }
            };
            if (bytes[0] === WS_ADMITTED) admitted = true;
            else if (bytes[0] === WS_CONFIG) {
              const config = body();
              unavailable = config.inputUnavailable === true;
              if (config.width > 0 && config.height > 0) {
                reportScreen({ width: config.width, height: config.height, orientation: isOrientation(config.orientation) ? config.orientation : "portrait" });
              }
            } else if (bytes[0] === WS_PASTE_DONE) {
              const reply = body();
              if (reply.ok === false) console.warn("device paste failed:", reply.error);
            }
            setInput(admitted && !unavailable);
          },
        );
        simSocket = undefined;
        setInput(false);
      }
      await link.settle(life.signal);
    }
  };

  const sendSim = (tag: number, body?: unknown) => {
    if (inputReady && simSocket?.readyState === WebSocket.OPEN) simSocket.send(tagged(tag, body));
  };
  function sendEmu(message: object) {
    if (emuSocket?.readyState === WebSocket.OPEN) emuSocket.send(JSON.stringify(message));
  }
  const sendEmuInput = (message: object) => inputReady && sendEmu(message);

  let pasteId = 0;

  function stop() {
    if (stopped()) return;
    life.abort();
    conn?.abort();
    closeDecoder();
  }

  return {
    start() {
      if (typeof VideoDecoder === "undefined") return halt("devices.noWebCodecs");
      ctx = canvas.getContext("2d");
      if (!ctx) return halt("devices.cannotShow");
      status("connecting");
      if (platform === "ios") {
        void videoLoop(simVideo);
        void simInputLoop();
      } else void videoLoop(emuVideo);
    },
    stop,
    sendTouch(phase, x, y) {
      if (platform === "ios") {
        const at = turned(screen) ? rawPoint(screen.orientation, { x, y }) : { x, y };
        sendSim(WS_TOUCH, { type: phase, ...at });
      } else {
        const action = { begin: "down", move: "move", end: "up" }[phase];
        sendEmuInput({ type: "touch", action, x, y, pointerId: 0, ack: false });
      }
    },
    sendKey(event, type) {
      if (platform === "ios") {
        const usage = hidUsage(event.code);
        if (usage !== undefined) sendSim(WS_KEY, { type, usage, key: isOneChar(event.key) ? event.key : undefined });
      } else if (type === "down") {
        const message = androidKey(event);
        if (message) sendEmuInput(message);
      }
    },
    sendText(text) {
      if (platform === "ios") {
        const frame = tagged(WS_PASTE, { requestId: ++pasteId, text });
        if (frame.length > MAX_PASTE_BYTES) return console.warn("device paste too large:", frame.length, "bytes");
        if (inputReady && simSocket?.readyState === WebSocket.OPEN) simSocket.send(frame);
      } else for (const chunk of textChunks(text, MAX_TEXT_BYTES)) sendEmuInput({ type: "text", text: chunk, ack: false });
    },
    pressButton(button) {
      if (platform === "ios") sendSim(WS_BUTTON, { button });
      else sendEmuInput({ type: button, ack: false });
    },
    rotate() {
      if (platform === "ios") sendSim(WS_ORIENTATION, { orientation: nextOrientation(screen?.orientation ?? "portrait") });
    },
  };
}
