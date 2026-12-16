import type { DescService } from "@bufbuild/protobuf";
import { type Client, createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { AutomationService } from "./gen/inaba/v1/automation_pb";
import { McpService } from "./gen/inaba/v1/mcp_pb";
import { BrowserService } from "./gen/inaba/v1/browser_pb";
import { DesktopService } from "./gen/inaba/v1/desktop_pb";
import { DevicesService } from "./gen/inaba/v1/devices_pb";
import { FileService } from "./gen/inaba/v1/files_pb";
import { ShellService } from "./gen/inaba/v1/shell_pb";
import { HostTerminalService } from "./gen/inaba/v1/terminal_pb";
import { GitService, HousekeepingService, ModuleService, PeerService, ProjectService, TerminalService, ThreadService } from "./gen/inaba/v1/host_pb";
import { AdminService, AgentReachService, AuthService, HostService, NotificationService, PresenceService } from "./gen/inaba/v1/server_pb";
import { sessionInterceptor } from "./lib/session";

const interceptors = [sessionInterceptor];
const serverTransport = createConnectTransport({ baseUrl: location.origin, interceptors });
export const auth = createClient(AuthService, serverTransport);
export const hosts = createClient(HostService, serverTransport);
export const admin = createClient(AdminService, serverTransport);
export const notifications = createClient(NotificationService, serverTransport);
export const presence = createClient(PresenceService, serverTransport);
/** Where a host's agents may reach through inaba's agent tools; kept on the server. */
export const agentReach = createClient(AgentReachService, serverTransport);

/** A service of any host, through the server's relay: the admin panel and host settings reach hosts other than the one in use. */
export const onHost = <T extends DescService>(hostId: string, service: T) =>
  createClient(service, createConnectTransport({ baseUrl: `${location.origin}/hosts/${hostId}`, useBinaryFormat: true, interceptors }));
export const housekeepingOf = (hostId: string) => onHost(hostId, HousekeepingService);

// Browsers cap a data channel message; the host uses the same limit.
const MAX_CHANNEL_MESSAGE = 16 * 1024;
const encoder = new TextEncoder();

function concat(a: Uint8Array, b: Uint8Array): Uint8Array<ArrayBuffer> {
  const out = new Uint8Array(a.length + b.length);
  out.set(a);
  out.set(b, a.length);
  return out;
}

// What is under way over each direct connection, ended by closePeer: a connection closed here fires no close on its
// channels, so a call on one would wait forever for the rest of its answer (a message stays "Sending").
const underway = new WeakMap<RTCPeerConnection, Set<() => void>>();

function whenClosed(pc: RTCPeerConnection, end: () => void): () => void {
  let ends = underway.get(pc);
  if (!ends) underway.set(pc, (ends = new Set()));
  ends.add(end);
  return () => void ends.delete(end);
}

export function closePeer(pc: RTCPeerConnection) {
  pc.close();
  for (const end of [...(underway.get(pc) ?? [])]) end();
  underway.delete(pc);
}

/**
 * One API call over its own data channel, spoken as HTTP/1.0: the request goes out
 * as text, and the response body is everything until the host closes the channel.
 */
export function channelFetch(pc: RTCPeerConnection, path: string, init: RequestInit = {}): Promise<Response> {
  return new Promise((resolve, reject) => {
    const dc = pc.createDataChannel("rpc");
    dc.binaryType = "arraybuffer";
    const body =
      init.body == null ? new Uint8Array() : typeof init.body === "string" ? encoder.encode(init.body) : new Uint8Array(init.body as ArrayBuffer);
    let head = `${init.method ?? "GET"} ${path} HTTP/1.0\r\nContent-Length: ${body.length}\r\n`;
    const requestHeaders = new Headers(init.headers);
    // fetch asks for gzip by itself and decodes it; here it is up to us.
    requestHeaders.set("Accept-Encoding", "gzip");
    requestHeaders.forEach((value, name) => {
      head += `${name}: ${value}\r\n`;
    });

    let pending = new Uint8Array();
    let stream: ReadableStreamDefaultController<BufferSource> | undefined;
    const fail = (error: unknown) => {
      forget();
      if (stream) stream.error(error);
      else reject(error);
      dc.close();
    };
    const forget = whenClosed(pc, () => fail(new TypeError("The direct connection closed before the host answered.")));
    init.signal?.addEventListener("abort", () => fail(new DOMException("The call was cancelled.", "AbortError")));

    dc.onopen = () => {
      const request = concat(encoder.encode(head + "\r\n"), body);
      for (let i = 0; i < request.length; i += MAX_CHANNEL_MESSAGE) dc.send(request.subarray(i, i + MAX_CHANNEL_MESSAGE));
    };
    dc.onmessage = (event) => {
      const chunk = new Uint8Array(event.data as ArrayBuffer);
      if (stream) return stream.enqueue(chunk);
      pending = concat(pending, chunk);
      const text = new TextDecoder("latin1").decode(pending);
      const end = text.indexOf("\r\n\r\n");
      if (end < 0) return;
      const [statusLine, ...lines] = text.slice(0, end).split("\r\n");
      const headers = new Headers();
      for (const line of lines) headers.append(line.slice(0, line.indexOf(":")), line.slice(line.indexOf(":") + 1).trim());
      const rest = pending.subarray(end + 4);
      const bodyStream = new ReadableStream<BufferSource>({
        start(controller) {
          stream = controller;
          if (rest.length) controller.enqueue(rest);
        },
        cancel: () => dc.close(),
      });
      let decoded: ReadableStream<BufferSource> = bodyStream;
      if (headers.get("content-encoding")?.toLowerCase() === "gzip") {
        decoded = bodyStream.pipeThrough(new DecompressionStream("gzip"));
        // What follows is the decoded body, which neither header describes any more.
        headers.delete("content-encoding");
        headers.delete("content-length");
      }
      resolve(new Response(decoded, { status: Number(statusLine.split(" ")[1]), headers }));
    };
    dc.onclose = () => {
      forget();
      if (stream) {
        try {
          stream.close();
        } catch {
          // Already failed or cancelled.
        }
      } else reject(new TypeError("The direct connection closed before the host answered."));
    };
    dc.onerror = () => fail(new TypeError("The direct connection failed."));
  });
}

/** What a socket to the host is, over a direct connection or through the relay: the part of WebSocket the panels use. */
export type HostSocket = {
  binaryType: BinaryType;
  readonly readyState: number;
  send(data: string | ArrayBuffer | ArrayBufferView): void;
  close(): void;
  onopen: (() => void) | null;
  onmessage: ((event: { data: string | ArrayBuffer }) => void) | null;
  onclose: ((event: { code: number }) => void) | null;
  onerror: (() => void) | null;
};

// A socket message crosses a direct connection as chunks; the first byte of each says this.
const CHUNK_FINAL = 1;
const CHUNK_TEXT = 2;

/**
 * A WebSocket over the direct connection: its own data channel, whose first message is the path; the host
 * says whether it opened, then each message crosses as chunks under the channel's size, the host's
 * socket/bridge code on the other side (internal/host/socket.go).
 */
function channelSocket(pc: RTCPeerConnection, path: string): HostSocket {
  const dc = pc.createDataChannel("ws");
  dc.binaryType = "arraybuffer";
  let state: number = WebSocket.CONNECTING;
  let parts: Uint8Array[] = [];
  const close = (code: number) => {
    if (state === WebSocket.CLOSED) return;
    state = WebSocket.CLOSED;
    forget();
    dc.close();
    socket.onclose?.({ code });
  };
  const socket: HostSocket = {
    binaryType: "arraybuffer",
    get readyState() {
      return state;
    },
    send(data) {
      if (state !== WebSocket.OPEN) return;
      const text = typeof data === "string";
      const bytes = text ? encoder.encode(data) : data instanceof ArrayBuffer ? new Uint8Array(data) : new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
      const step = MAX_CHANNEL_MESSAGE - 1;
      for (let off = 0; ; off += step) {
        const end = Math.min(off + step, bytes.length);
        const chunk = new Uint8Array(1 + end - off);
        chunk[0] = (text ? CHUNK_TEXT : 0) | (end === bytes.length ? CHUNK_FINAL : 0);
        chunk.set(bytes.subarray(off, end), 1);
        dc.send(chunk);
        if (end === bytes.length) break;
      }
    },
    close: () => close(1000),
    onopen: null,
    onmessage: null,
    onclose: null,
    onerror: null,
  };
  const forget = whenClosed(pc, () => close(1006));
  dc.onopen = () => dc.send(path);
  dc.onmessage = (event) => {
    if (state === WebSocket.CONNECTING) {
      const answer = JSON.parse(typeof event.data === "string" ? event.data : new TextDecoder().decode(event.data as ArrayBuffer)) as { ok?: boolean };
      // A refused socket closes as a refused upgrade does: with no reason.
      if (!answer.ok) return close(1006);
      state = WebSocket.OPEN;
      return socket.onopen?.();
    }
    const chunk = new Uint8Array(event.data as ArrayBuffer);
    parts.push(chunk.subarray(1));
    if (!(chunk[0] & CHUNK_FINAL)) return;
    const whole = parts.length === 1 ? parts[0] : parts.reduce((a, b) => concat(a, b));
    parts = [];
    socket.onmessage?.({ data: chunk[0] & CHUNK_TEXT ? new TextDecoder().decode(whole) : whole.slice().buffer });
  };
  dc.onclose = () => close(1006);
  dc.onerror = () => socket.onerror?.();
  return socket;
}

/**
 * A host's API. Calls go through the server's relay until a direct WebRTC connection
 * to the host is up, then over that; if it drops, they go back to the relay.
 */
export class HostLink {
  readonly threads: Client<typeof ThreadService>;
  readonly terminal: Client<typeof TerminalService>;
  readonly projects: Client<typeof ProjectService>;
  readonly git: Client<typeof GitService>;
  readonly automations: Client<typeof AutomationService>;
  readonly modules: Client<typeof ModuleService>;
  readonly mcp: Client<typeof McpService>;
  readonly browser: Client<typeof BrowserService>;
  readonly devices: Client<typeof DevicesService>;
  readonly desktop: Client<typeof DesktopService>;
  readonly files: Client<typeof FileService>;
  readonly shell: Client<typeof ShellService>;
  readonly hostTerminals: Client<typeof HostTerminalService>;
  /** Whether calls currently go straight to the host. */
  direct = false;
  /** Whether the host answers: false from a call that could not reach it until one does. */
  reachable = true;
  // Calls in a row that could not reach the host, for how long to wait before the next.
  private failures = 0;
  // Those waiting to try again, woken as soon as the host answers anything.
  private readonly wakers = new Set<() => void>();
  private readonly watchers = new Set<() => void>();

  private pc: RTCPeerConnection | undefined;
  private closed = false;
  private retry: ReturnType<typeof setTimeout> | undefined;
  private readonly prefix: string;

  constructor(
    readonly hostId: string,
    private readonly iceUrls: string[],
    private readonly onChange: () => void,
  ) {
    this.prefix = `/hosts/${hostId}`;
    const transport = createConnectTransport({
      baseUrl: location.origin + this.prefix,
      // Protobuf rather than JSON: bytes go as they are, not base64, and field names are not repeated.
      useBinaryFormat: true,
      interceptors,
      fetch: async (input, init) => {
        const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url);
        try {
          const direct = this.direct ? this.pc : undefined;
          const res = await (direct ? channelFetch(direct, url.pathname.slice(this.prefix.length) + url.search, init) : fetch(input, init));
          // The relay says so when the host never got the call, and its 401 is the server refusing this
          // browser's session, which says nothing of the host; any other answer is the host's.
          if (direct || res.status !== 401) this.heard(res.headers.get("Inaba-Host") !== "unreachable");
          return res;
        } catch (e) {
          if (!init?.signal?.aborted) this.heard(false);
          throw e;
        }
      },
    });
    this.threads = createClient(ThreadService, transport);
    this.terminal = createClient(TerminalService, transport);
    this.projects = createClient(ProjectService, transport);
    this.git = createClient(GitService, transport);
    this.automations = createClient(AutomationService, transport);
    this.modules = createClient(ModuleService, transport);
    this.mcp = createClient(McpService, transport);
    this.browser = createClient(BrowserService, transport);
    this.devices = createClient(DevicesService, transport);
    this.desktop = createClient(DesktopService, transport);
    this.files = createClient(FileService, transport);
    this.shell = createClient(ShellService, transport);
    this.hostTerminals = createClient(HostTerminalService, transport);
    void this.connect();
  }

  /** Calls watch whenever the host goes out of reach or comes back. */
  onReachable(watch: () => void): () => void {
    this.watchers.add(watch);
    return () => void this.watchers.delete(watch);
  }

  /**
   * Waits before trying again after a call failed: a second while the host answers, and longer the
   * longer it has been out of reach, up to 15 s, but only until it answers anything again. Every
   * stream and poll waits here, so a host that restarts is not asked again by each of them every second.
   */
  settle(signal?: AbortSignal): Promise<void> {
    const delay = this.reachable ? 1_000 : Math.min(15_000, 1_000 * 2 ** Math.min(this.failures - 1, 4)) * (0.8 + Math.random() * 0.4);
    return new Promise((resolve) => {
      const done = () => {
        clearTimeout(timer);
        this.wakers.delete(done);
        signal?.removeEventListener("abort", done);
        resolve();
      };
      const timer = setTimeout(done, delay);
      this.wakers.add(done);
      signal?.addEventListener("abort", done);
    });
  }

  /** Has every stream and poll waiting on settle try again now, as when the server says the host is back. */
  wake() {
    for (const wake of [...this.wakers]) wake();
    // The direct connection went with the host: ask for it again now, rather than at its next try.
    if (!this.pc && !this.closed) {
      clearTimeout(this.retry);
      void this.connect();
    }
  }

  /**
   * A request to one of the host's own paths (/v1/...), as its API's calls go: over the direct
   * connection when it is up, else through the relay, which serves the host's /v1/x at /v1/hosts/{id}/x.
   */
  fetch(path: string, init?: RequestInit): Promise<Response> {
    return this.direct && this.pc ? channelFetch(this.pc, path, init) : fetch(this.relayed(path), init);
  }

  /** A WebSocket to one of the host's own paths, chosen as fetch is. */
  socket(path: string): HostSocket {
    if (this.direct && this.pc) return channelSocket(this.pc, path);
    const ws = new WebSocket(`${location.protocol === "https:" ? "wss:" : "ws:"}//${location.host}${this.relayed(path)}`);
    ws.binaryType = "arraybuffer";
    return ws as HostSocket;
  }

  /** The relay's URL for one of the host's own paths, for what must be a plain URL (a download link, a picture). */
  relayed(path: string) {
    return `/v1/hosts/${this.hostId}/${path.replace(/^\/v1\//, "")}`;
  }

  private heard(answered: boolean) {
    if (answered) {
      this.failures = 0;
      if (this.reachable) return;
      this.reachable = true;
      for (const wake of [...this.wakers]) wake();
      // The direct connection went with the host; ask for it again now rather than at its next try.
      if (!this.pc && !this.closed) {
        clearTimeout(this.retry);
        void this.connect();
      }
    } else {
      this.failures++;
      if (!this.reachable) return;
      this.reachable = false;
    }
    for (const watch of this.watchers) watch();
  }

  close() {
    this.closed = true;
    clearTimeout(this.retry);
    if (this.pc) closePeer(this.pc);
  }

  private async connect() {
    if (this.closed) return;
    const pc = new RTCPeerConnection({ iceServers: this.iceUrls.map((urls) => ({ urls })) });
    this.pc = pc;
    const lost = () => {
      if (this.pc !== pc) return;
      this.pc = undefined;
      closePeer(pc);
      if (this.direct) {
        this.direct = false;
        this.onChange();
      }
      if (!this.closed) this.retry = setTimeout(() => void this.connect(), 30_000);
    };
    pc.onconnectionstatechange = () => {
      if (pc.connectionState === "connected" && !this.direct) {
        this.direct = true;
        this.onChange();
        // A direct connection is the host answering, though no call has yet: a call that failed while it was away
        // need not be followed by another for the page to know it is back.
        this.heard(true);
      } else if (pc.connectionState === "failed" || pc.connectionState === "disconnected" || pc.connectionState === "closed") lost();
    };
    try {
      // A channel must exist for the offer to ask for data channels at all.
      pc.createDataChannel("init");
      await pc.setLocalDescription(await pc.createOffer());
      // The host takes one complete offer, so wait until every candidate is in it.
      if (pc.iceGatheringState !== "complete") {
        await new Promise<void>((done) => {
          pc.onicegatheringstatechange = () => pc.iceGatheringState === "complete" && done();
          setTimeout(done, 5_000);
        });
      }
      // The offer itself always travels through the relay.
      const relay = createClient(PeerService, createConnectTransport({ baseUrl: location.origin + this.prefix, useBinaryFormat: true, interceptors }));
      const answer = await relay.connect({ offerSdp: pc.localDescription!.sdp, iceUrls: this.iceUrls });
      await pc.setRemoteDescription({ type: "answer", sdp: answer.answerSdp });
    } catch {
      lost();
    }
  }
}
