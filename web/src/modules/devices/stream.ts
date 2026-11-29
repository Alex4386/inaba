// A device's picture and input, from the host's device hub (expo-device-hub's serve-sim and serve-emu), ported from
// t3code's client-runtime stream.ts: iOS as AVCC over a fetch, Android as SEMU over a WebSocket, both decoded with
// WebCodecs; input over each one's socket. No WebRTC or MJPEG: a browser without WebCodecs is told why.
import type { MessageKey } from "@/lib/i18n";

export type Platform = "ios" | "android";
export type StreamStatus = "connecting" | "streaming" | "error";
export type Orientation = "portrait" | "portrait_upside_down" | "landscape_left" | "landscape_right";
export type ScreenSize = { width: number; height: number; orientation: Orientation };
export type HardwareButton = "home" | "back" | "recents";

export interface StreamEvents {
  onStatus: (status: StreamStatus, detail?: MessageKey) => void;
  onScreen: (screen: ScreenSize) => void;
  onInput: (connected: boolean) => void;
}

const RETRY_DELAY_MS = 1_000;
const FIRST_FRAME_TIMEOUT_MS = 15_000;
const FRAME_DURATION_US = 16_667;
const SEMU_MAGIC = 0x53454d55;
const SEMU_HEADER_BYTES = 16;
const SEMU_FLAG_KEY = 1;
const SOFT_DECODE_QUEUE = 8;
// serve-emu's input takes packets of at most 300 UTF-8 bytes, and queues 128 of them.
const ANDROID_MAX_TEXT_BYTES = 300;
const ANDROID_MAX_TEXT_CHUNKS = 64;
const HOME_DOUBLE_TAP_MS = 400;

const IOS_MSG_TOUCH = 0x03;
const IOS_MSG_BUTTON = 0x04;
const IOS_MSG_KEY = 0x06;
const IOS_MSG_ORIENTATION = 0x07;
const IOS_TAG_SCREEN_CONFIG = 0x82;
const IOS_TAG_INPUT_ADMITTED = 0x83;

const encoder = new TextEncoder();
const decoder = new TextDecoder();
const ORIENTATIONS: Orientation[] = ["portrait", "landscape_left", "portrait_upside_down", "landscape_right"];

export const webCodecs = () => "VideoDecoder" in globalThis && "EncodedVideoChunk" in globalThis;

function taggedJson(tag: number, payload: unknown): Uint8Array<ArrayBuffer> {
  const json = encoder.encode(JSON.stringify(payload));
  const out = new Uint8Array(1 + json.length);
  out[0] = tag;
  out.set(json, 1);
  return out;
}

/** The WebCodecs codec an avcC record or SPS NAL names: its profile, constraints and level bytes. */
export function avcCodecString(bytes: Uint8Array): string {
  if (bytes.length < 4) return "avc1.42E01E";
  const hex = (byte: number) => byte.toString(16).padStart(2, "0");
  return `avc1.${hex(bytes[1]!)}${hex(bytes[2]!)}${hex(bytes[3]!)}`;
}

/** A serve-emu packet: a 16-byte header ("SEMU", version 1, flags, pad, u64 pts) before Annex-B, or bare Annex-B. */
export function parseSemuPacket(raw: ArrayBuffer): { data: Uint8Array; isKey: boolean | null; timestamp: number | null } {
  const bytes = new Uint8Array(raw);
  if (bytes.byteLength > SEMU_HEADER_BYTES) {
    const view = new DataView(raw, 0, SEMU_HEADER_BYTES);
    if (view.getUint32(0, false) === SEMU_MAGIC && view.getUint8(4) === 1) {
      const pts = view.getBigUint64(8, false);
      return {
        data: bytes.subarray(SEMU_HEADER_BYTES),
        isKey: (view.getUint8(5) & SEMU_FLAG_KEY) !== 0,
        timestamp: pts <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(pts) : null,
      };
    }
  }
  return { data: bytes, isKey: null, timestamp: null };
}

/** Whether an Annex-B access unit holds an IDR, and its SPS (from the NAL header on) if it has one. */
export function scanAccessUnit(buf: Uint8Array): { isKey: boolean; sps: Uint8Array | null } {
  let isKey = false;
  let sps: Uint8Array | null = null;
  let i = 0;
  while (i + 2 < buf.length) {
    if (buf[i] === 0 && buf[i + 1] === 0) {
      const codeLen = buf[i + 2] === 1 ? 3 : i + 3 < buf.length && buf[i + 2] === 0 && buf[i + 3] === 1 ? 4 : 0;
      if (codeLen) {
        const nalType = buf[i + codeLen]! & 0x1f;
        if (nalType === 7 && !sps) sps = buf.subarray(i + codeLen);
        if (nalType === 5) isKey = true;
        i += codeLen + 1;
        continue;
      }
    }
    i++;
  }
  return { isKey, sps };
}

export type AvccChunk = { type: "description" | "keyframe" | "delta" | "seed" | "end"; payload: Uint8Array };
const AVCC_TAGS: Record<number, AvccChunk["type"] | undefined> = { 1: "description", 2: "keyframe", 3: "delta", 4: "seed", 7: "end" };

/** Cuts serve-sim's stream.avcc into its frames, [u32 length][u8 tag][payload], however the bytes arrive. */
export class AvccDemuxer {
  private buffer = new Uint8Array(64 * 1024);
  private length = 0;

  push(bytes: Uint8Array): AvccChunk[] {
    if (this.length + bytes.length > this.buffer.length) {
      let capacity = this.buffer.length;
      while (capacity < this.length + bytes.length) capacity *= 2;
      const grown = new Uint8Array(capacity);
      grown.set(this.buffer.subarray(0, this.length));
      this.buffer = grown;
    }
    this.buffer.set(bytes, this.length);
    this.length += bytes.length;
    const chunks: AvccChunk[] = [];
    let offset = 0;
    while (this.length - offset >= 4) {
      const frameLength = new DataView(this.buffer.buffer, offset, 4).getUint32(0, false);
      if (this.length - offset - 4 < frameLength) break;
      // Tags it does not know are skipped, as the hub adds kinds.
      const type = frameLength >= 1 ? AVCC_TAGS[this.buffer[offset + 4]!] : undefined;
      if (type) chunks.push({ type, payload: this.buffer.slice(offset + 5, offset + 4 + frameLength) });
      offset += 4 + frameLength;
    }
    if (offset > 0) {
      this.buffer.copyWithin(0, offset, this.length);
      this.length -= offset;
    }
    return chunks;
  }
}

/** serve-sim's screen config, if it is one: a size and an orientation. */
function screenConfig(payload: unknown): ScreenSize | undefined {
  const c = payload as Partial<ScreenSize> | null;
  if (!c || !(Number(c.width) > 0) || !(Number(c.height) > 0) || !ORIENTATIONS.includes(c.orientation!)) return;
  return { width: Number(c.width), height: Number(c.height), orientation: c.orientation! };
}

// Browser key codes as USB HID usages, which serve-sim takes.
const HID_USAGE_BY_CODE: Record<string, number> = {
  Enter: 0x28, Escape: 0x29, Backspace: 0x2a, Tab: 0x2b, Space: 0x2c, Minus: 0x2d, Equal: 0x2e, BracketLeft: 0x2f,
  BracketRight: 0x30, Backslash: 0x31, Semicolon: 0x33, Quote: 0x34, Backquote: 0x35, Comma: 0x36, Period: 0x37,
  Slash: 0x38, Delete: 0x4c, ArrowRight: 0x4f, ArrowLeft: 0x50, ArrowDown: 0x51, ArrowUp: 0x52,
  ControlLeft: 0xe0, ShiftLeft: 0xe1, AltLeft: 0xe2, MetaLeft: 0xe3, ControlRight: 0xe4, ShiftRight: 0xe5, AltRight: 0xe6, MetaRight: 0xe7,
};
export function hidUsage(code: string): number | null {
  if (/^Key[A-Z]$/.test(code)) return 0x04 + (code.charCodeAt(3) - 65);
  if (/^Digit[1-9]$/.test(code)) return 0x1e + (code.charCodeAt(5) - 49);
  if (code === "Digit0") return 0x27;
  return HID_USAGE_BY_CODE[code] ?? null;
}
const ANDROID_KEYCODE_BY_KEY: Record<string, number> = {
  ArrowUp: 19, ArrowDown: 20, ArrowLeft: 21, ArrowRight: 22, Tab: 61, Enter: 66, Backspace: 67, Delete: 112, Home: 122, End: 123, PageUp: 92, PageDown: 93,
};

/** Splits text into serve-emu text packets: whole characters, at most 300 UTF-8 bytes each, 64 at most. */
export function textChunks(text: string): string[] {
  const out: string[] = [];
  let chunk = "";
  let bytes = 0;
  for (const ch of text) {
    const n = encoder.encode(ch).length;
    if (bytes + n > ANDROID_MAX_TEXT_BYTES) {
      out.push(chunk);
      if (out.length >= ANDROID_MAX_TEXT_CHUNKS) return out;
      chunk = "";
      bytes = 0;
    }
    chunk += ch;
    bytes += n;
  }
  if (chunk) out.push(chunk);
  return out;
}

/**
 * Where an agent's touch shows, from 0 to 1 across the picture as shown. Its x and y are in the
 * space of size (agent-device's reference size: points on iOS); without one they are read as
 * the stream's pixels, which only Android's are. A turned iOS screen whose size is still
 * upright belongs to an app that did not turn, so the point is turned with the picture.
 */
export function touchPoint(
  touch: { x: number; y: number; width: number; height: number },
  platform: Platform,
  screen?: ScreenSize,
): { x: number; y: number } | undefined {
  const size = touch.width > 0 && touch.height > 0 ? touch : platform === "android" ? screen : undefined;
  if (!size) return;
  const u = Math.min(1, Math.max(0, touch.x / size.width));
  const v = Math.min(1, Math.max(0, touch.y / size.height));
  if (platform !== "ios" || !screen || screen.orientation === "portrait") return { x: u, y: v };
  const sideways = screen.orientation.startsWith("landscape");
  // The app turned with the device: its space is the picture's.
  if (sideways && size.width > size.height) return { x: u, y: v };
  switch (screen.orientation) {
    case "landscape_left":
      return { x: 1 - v, y: u };
    case "landscape_right":
      return { x: v, y: 1 - u };
    default:
      return { x: 1 - u, y: 1 - v };
  }
}

/** One device's stream into a canvas, and its input. httpBase is the hub's path, as /v1/hosts/{id}/device-hub. */
export function createStream(target: { platform: Platform; deviceId: string; httpBase: string }, canvas: HTMLCanvasElement, events: StreamEvents) {
  const { platform, httpBase } = target;
  const ios = platform === "ios";
  const vendor = `${httpBase}/vendor/${ios ? "serve-sim" : "serve-emu"}`;
  const wsVendor = `${location.protocol === "https:" ? "wss:" : "ws:"}//${location.host}${vendor}`;
  const device = encodeURIComponent(target.deviceId);

  let stopped = true;
  let generation = 0;
  let socket: WebSocket | null = null;
  let controller: AbortController | null = null;
  const retryTimers = new Map<"video" | "input", ReturnType<typeof setTimeout>>();
  let videoDecoder: VideoDecoder | null = null;
  let decoderEpoch = 0;
  let awaitingKeyframe = true;
  let configuring = false;
  let timestamp = 0;
  let screen: ScreenSize | null = null;
  let firstFrame = false;
  let frameTimer: ReturnType<typeof setTimeout> | null = null;
  let iosAdmitted = false;
  let iosUnavailable = false;
  let lastHome = -Infinity;

  const setStatus = (status: StreamStatus, detail?: MessageKey) => !stopped && events.onStatus(status, detail);
  const clearFrameTimer = () => {
    if (frameTimer !== null) clearTimeout(frameTimer);
    frameTimer = null;
  };
  const fail = (detail: MessageKey) => {
    if (stopped) return;
    stop();
    events.onInput(false);
    events.onStatus("error", detail);
  };
  const connecting = (detail?: MessageKey) => {
    firstFrame = false;
    frameTimer ??= setTimeout(() => fail("devices.noVideo"), FIRST_FRAME_TIMEOUT_MS);
    setStatus("connecting", detail);
  };
  const paint = (source: CanvasImageSource, width: number, height: number) => {
    if (stopped) return;
    // serve-emu says nothing of the screen but its frames; serve-sim sends its config.
    if (!ios && (screen?.width !== width || screen.height !== height)) {
      screen = { width, height, orientation: width > height ? "landscape_left" : "portrait" };
      events.onScreen(screen);
    }
    const context = canvas.getContext("2d");
    if (!context) return fail("devices.cannotShow");
    if (canvas.width !== width || canvas.height !== height) {
      canvas.width = width;
      canvas.height = height;
    }
    context.drawImage(source, 0, 0, width, height);
    if (firstFrame) return;
    firstFrame = true;
    clearFrameTimer();
    setStatus("streaming");
  };

  const closeDecoder = () => {
    decoderEpoch++;
    try {
      videoDecoder?.close();
    } catch {
      // Already closed.
    }
    videoDecoder = null;
    awaitingKeyframe = true;
  };
  const requestKeyframe = () => {
    if (!ios && socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: "reset-video", ack: false }));
  };
  // A new AVCC request starts with a keyframe; serve-emu sends one when asked.
  const recoverDecoder = () => {
    closeDecoder();
    if (ios) controller?.abort();
    else {
      connecting("devices.decoderRestarted");
      requestKeyframe();
    }
  };
  const makeDecoder = () => {
    const d: VideoDecoder = new VideoDecoder({
      output: (frame) => {
        try {
          if (videoDecoder === d) paint(frame, frame.displayWidth, frame.displayHeight);
        } finally {
          frame.close();
        }
      },
      error: () => !stopped && videoDecoder === d && recoverDecoder(),
    });
    return d;
  };
  const configureDecoder = async (config: VideoDecoderConfig, isCurrent: () => boolean) => {
    const epoch = decoderEpoch;
    const full: VideoDecoderConfig = { ...config, optimizeForLatency: true };
    const support = await VideoDecoder.isConfigSupported(full).catch(() => ({ supported: false }));
    if (!isCurrent() || epoch !== decoderEpoch) return false;
    if (!support.supported) return (fail("devices.cannotDecode"), false);
    try {
      if (!videoDecoder || videoDecoder.state === "closed") videoDecoder = makeDecoder();
      videoDecoder.configure(full);
      return true;
    } catch {
      return (fail("devices.cannotDecode"), false);
    }
  };
  const decode = (isKey: boolean, data: Uint8Array, pts?: number | null) => {
    if (!videoDecoder || videoDecoder.state !== "configured") return;
    if (awaitingKeyframe) {
      if (!isKey) return;
      awaitingKeyframe = false;
    }
    // Behind: start again from a keyframe rather than show the past.
    if (videoDecoder.decodeQueueSize > SOFT_DECODE_QUEUE) return recoverDecoder();
    try {
      videoDecoder.decode(new EncodedVideoChunk({ type: isKey ? "key" : "delta", timestamp: pts ?? timestamp, data }));
      timestamp += FRAME_DURATION_US;
    } catch {
      recoverDecoder();
    }
  };
  const scheduleRetry = (channel: "video" | "input", run: () => void) => {
    if (stopped || retryTimers.has(channel)) return;
    retryTimers.set(channel, setTimeout(() => (retryTimers.delete(channel), run()), RETRY_DELAY_MS));
  };
  const unauthorized = () => fail("devices.unauthorized");
  // A refused upgrade closes as 1006 with no reason; the same path over plain HTTP says whether it was refused.
  const refused = (path: string) =>
    fetch(`${vendor}${path}`).then(
      (response) => response.status === 401 || response.status === 403,
      () => false,
    );

  const readIosVideo = async () => {
    const lifecycle = generation;
    const demuxer = new AvccDemuxer();
    const videoController = new AbortController();
    controller = videoController;
    const isCurrent = () => !stopped && generation === lifecycle && controller === videoController;
    let retryDetail: MessageKey | undefined;
    try {
      const response = await fetch(`${vendor}/helper/${device}/stream.avcc`, { signal: videoController.signal });
      if (!isCurrent()) return void response.body?.cancel();
      if (response.status === 401 || response.status === 403) return unauthorized();
      if (!response.ok || !response.body) throw new Error(`stream ${response.status}`);
      const reader = response.body.getReader();
      for (;;) {
        // A body can stay open after the helper stops sending frames.
        const timer = setTimeout(() => {
          if (!isCurrent()) return;
          retryDetail = "devices.stalled";
          videoController.abort();
        }, FIRST_FRAME_TIMEOUT_MS);
        let result: ReadableStreamReadResult<Uint8Array>;
        try {
          result = await reader.read();
        } finally {
          clearTimeout(timer);
        }
        if (!isCurrent()) return;
        if (result.done) break;
        for (const chunk of demuxer.push(result.value)) {
          if (videoController.signal.aborted) break;
          switch (chunk.type) {
            case "seed":
              // A still to show until the first decoded frame.
              void createImageBitmap(new Blob([chunk.payload as BlobPart], { type: "image/jpeg" })).then(
                (bitmap) => {
                  if (isCurrent() && !firstFrame) paint(bitmap, bitmap.width, bitmap.height);
                  bitmap.close();
                },
                () => {},
              );
              break;
            case "description":
              awaitingKeyframe = true;
              if (!(await configureDecoder({ codec: avcCodecString(chunk.payload), description: chunk.payload }, isCurrent))) {
                await reader.cancel().catch(() => {});
                return;
              }
              if (!isCurrent()) return;
              break;
            case "keyframe":
            case "delta":
              decode(chunk.type === "keyframe", chunk.payload);
              break;
            case "end":
              return fail("devices.ended");
          }
        }
      }
    } catch {
      if (!isCurrent()) return;
      retryDetail ??= "devices.reconnecting";
    }
    if (!isCurrent()) return;
    controller = null;
    videoController.abort();
    closeDecoder();
    connecting(retryDetail);
    scheduleRetry("video", () => void readIosVideo());
  };

  // serve-sim's helper takes input and sends its screen config only once capture runs, which touching its MJPEG
  // stream starts; one read, then let go.
  const primeIosHelper = async () => {
    const prime = new AbortController();
    const timeout = setTimeout(() => prime.abort(), 2_000);
    try {
      const response = await fetch(`${vendor}/helper/${device}/stream.mjpeg`, { signal: prime.signal });
      await response.body?.getReader().read();
    } catch {
      // Best effort.
    } finally {
      clearTimeout(timeout);
      prime.abort();
    }
  };

  const connectIosInput = async () => {
    const lifecycle = generation;
    await primeIosHelper();
    if (stopped || generation !== lifecycle) return;
    const ws = new WebSocket(`${wsVendor}/helper/ws?device=${device}`);
    ws.binaryType = "arraybuffer";
    socket = ws;
    iosAdmitted = false;
    iosUnavailable = false;
    ws.onmessage = (event) => {
      if (stopped || socket !== ws || !(event.data instanceof ArrayBuffer)) return;
      const bytes = new Uint8Array(event.data);
      if (bytes[0] === IOS_TAG_INPUT_ADMITTED) {
        iosAdmitted = true;
        return events.onInput(!iosUnavailable);
      }
      if (bytes[0] !== IOS_TAG_SCREEN_CONFIG) return;
      let payload: unknown;
      try {
        payload = JSON.parse(decoder.decode(bytes.subarray(1)));
      } catch {
        return;
      }
      const config = screenConfig(payload);
      if (!config) return;
      iosUnavailable = (payload as { inputUnavailable?: boolean }).inputUnavailable === true;
      events.onInput(iosAdmitted && !iosUnavailable);
      screen = config;
      events.onScreen(config);
    };
    let opened = false;
    ws.onopen = () => (opened = true);
    ws.onclose = async (event) => {
      if (socket !== ws) return;
      socket = null;
      iosAdmitted = false;
      if (stopped) return;
      events.onInput(false);
      if (event.code === 1008 || event.code === 4401) return unauthorized();
      // Watching needs no input: an account that may not use the device keeps the picture.
      if (!opened && (await refused(`/helper/ws?device=${device}`))) return;
      if (generation !== lifecycle) return;
      scheduleRetry("input", () => void connectIosInput());
    };
    ws.onerror = () => ws.close();
  };

  const connectAndroid = () => {
    const ws = new WebSocket(`${wsVendor}/ws?device=${device}&frame-meta=1`);
    ws.binaryType = "arraybuffer";
    socket = ws;
    let opened = false;
    ws.onopen = () => {
      opened = true;
      if (stopped || socket !== ws) return;
      connecting();
      events.onInput(true);
    };
    ws.onmessage = (event) => {
      if (stopped || socket !== ws) return;
      if (typeof event.data === "string") {
        // The encoder starts again at a new size when the device turns; its next keyframe carries the new SPS.
        try {
          if ((JSON.parse(event.data) as { type?: unknown }).type !== "video-session") return;
        } catch {
          return;
        }
        closeDecoder();
        configuring = false;
        connecting();
        return requestKeyframe();
      }
      if (!(event.data instanceof ArrayBuffer)) return;
      const packet = parseSemuPacket(event.data);
      const ready = videoDecoder?.state === "configured";
      const scanned = packet.isKey === null || (packet.isKey && !ready) ? scanAccessUnit(packet.data) : null;
      const isKey = packet.isKey ?? scanned?.isKey ?? false;
      if (scanned?.sps && !ready) {
        if (configuring) return;
        configuring = true;
        const epoch = decoderEpoch;
        const isCurrent = () => !stopped && socket === ws;
        void configureDecoder({ codec: avcCodecString(scanned.sps) }, isCurrent).then((configured) => {
          if (!isCurrent() || epoch !== decoderEpoch) return;
          configuring = false;
          awaitingKeyframe = true;
          if (configured) requestKeyframe();
        });
        return;
      }
      if (!ready) return void (isKey || requestKeyframe());
      decode(isKey, packet.data, packet.timestamp);
    };
    ws.onclose = async (event) => {
      if (socket !== ws) return;
      socket = null;
      closeDecoder();
      if (stopped) return;
      events.onInput(false);
      if (event.code === 1008 || event.code === 4401) return unauthorized();
      // serve-emu sends its picture over its input socket, so one refused shows nothing.
      const lifecycle = generation;
      if (!opened && (await refused(`/ws?device=${device}`))) return generation === lifecycle && unauthorized();
      if (stopped || generation !== lifecycle) return;
      configuring = false;
      connecting("devices.reconnecting");
      scheduleRetry("input", connectAndroid);
    };
    ws.onerror = () => ws.close();
  };

  const start = () => {
    if (!stopped) return;
    stopped = false;
    generation++;
    configuring = false;
    connecting();
    if (!webCodecs()) return fail("devices.noWebCodecs");
    if (ios) {
      void connectIosInput();
      void readIosVideo();
    } else connectAndroid();
  };

  const stop = () => {
    if (stopped) return;
    stopped = true;
    generation++;
    clearFrameTimer();
    for (const timer of retryTimers.values()) clearTimeout(timer);
    retryTimers.clear();
    controller?.abort();
    controller = null;
    const discarded = socket;
    socket = null;
    discarded?.close();
    closeDecoder();
  };

  const send = (payload: Uint8Array<ArrayBuffer> | string) => {
    if (!stopped && (!ios || (iosAdmitted && !iosUnavailable)) && socket?.readyState === WebSocket.OPEN) socket.send(payload);
  };
  // serve-sim streams the raw framebuffer, portrait even when the device is turned; input is put back in that space.
  const rawPoint = (x: number, y: number) => {
    if (!ios || !screen || screen.width > screen.height) return { x, y };
    switch (screen.orientation) {
      case "landscape_left":
        return { x: y, y: 1 - x };
      case "landscape_right":
        return { x: 1 - y, y: x };
      case "portrait_upside_down":
        return { x: 1 - x, y: 1 - y };
      default:
        return { x, y };
    }
  };

  return {
    start,
    stop,
    /** x and y from 0 to 1 across the picture as shown. */
    sendTouch(phase: "begin" | "move" | "end", x: number, y: number) {
      if (ios) return send(taggedJson(IOS_MSG_TOUCH, { type: phase, ...rawPoint(x, y) }));
      send(JSON.stringify({ type: "touch", action: phase === "begin" ? "down" : phase === "move" ? "move" : "up", x, y }));
    },
    sendKey(event: KeyboardEvent, phase: "down" | "up") {
      if (ios) {
        const usage = hidUsage(event.code);
        if (usage !== null) send(taggedJson(IOS_MSG_KEY, { type: phase, usage }));
        return;
      }
      if (phase !== "down") return;
      if (event.key === "Escape") return send(JSON.stringify({ type: "back" }));
      const keycode = ANDROID_KEYCODE_BY_KEY[event.key];
      if (keycode !== undefined) return send(JSON.stringify({ type: "key", keycode }));
      if (event.key.length === 1 && !event.metaKey && !event.ctrlKey) send(JSON.stringify({ type: "text", text: event.key }));
    },
    /** Android only: iOS takes HID key codes, which cannot carry any text. */
    sendText(text: string) {
      if (!ios) for (const chunk of textChunks(text)) send(JSON.stringify({ type: "text", text: chunk }));
    },
    pressButton(pressed: HardwareButton) {
      // Home twice quickly is the app switcher, as on the device.
      const now = Date.now();
      const twice = pressed === "home" && now - lastHome < HOME_DOUBLE_TAP_MS;
      lastHome = pressed === "home" && !twice ? now : -Infinity;
      if (ios) {
        const name = twice || pressed === "recents" ? "app_switcher" : pressed === "home" ? "home" : null;
        if (name) send(taggedJson(IOS_MSG_BUTTON, { button: name }));
        return;
      }
      send(JSON.stringify({ type: twice ? "recents" : pressed }));
    },
    /** iOS only: serve-emu turns a device by host command, which this panel does not run. */
    rotate() {
      if (!ios) return;
      const next = ORIENTATIONS[(ORIENTATIONS.indexOf(screen?.orientation ?? "portrait") + 1) % ORIENTATIONS.length];
      send(taggedJson(IOS_MSG_ORIENTATION, { orientation: next }));
    },
  };
}

export type DeviceStream = ReturnType<typeof createStream>;
