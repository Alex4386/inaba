import { BotIcon, ChevronLeftIcon, HandIcon, HomeIcon, PowerIcon, RefreshCwIcon, RotateCcwIcon, SmartphoneIcon, SquareIcon, XIcon } from "lucide-react";
import { type PointerEvent, useEffect, useRef, useState } from "react";
import type { HostLink } from "@/api";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { type Device, DeviceControl, DeviceHubStatus, type DeviceSession, type DeviceState } from "@/gen/inaba/v1/devices_pb";
import { ThreadSchema } from "@/gen/inaba/v1/host_pb";
import { usePageShown } from "@/hooks/use-in-sight";
import { cached } from "@/lib/host-cache";
import { showError } from "@/lib/errors";
import { type MessageKey, useI18n } from "@/lib/i18n";
import { createStream, type DeviceStream, type Platform, type ScreenSize, type StreamStatus, touchPoint } from "./stream";

/**
 * One tab of the host's devices for the thread: the screen of the device the tab shows, to watch and to use, or a
 * list to open one from. Each tab shows a device of its own; a device the thread opens that no tab shows gets a tab.
 */
export function DevicesPanel({
  link,
  threadId,
  device,
  taken,
  onBind,
  onDevices,
  onTitle,
  driving = true,
}: {
  link: HostLink;
  threadId: string;
  /** The device this tab shows, when it has one. */
  device?: string;
  /** The devices other tabs show, which this one does not take. */
  taken: string[];
  /** free: only if no other tab shows it, for a tab taking a device by itself. */
  onBind: (deviceId: string | undefined, free?: boolean) => void;
  /** The devices the thread has open, as they change. */
  onDevices: (deviceIds: string[]) => void;
  onTitle: (title: string | undefined) => void;
  driving?: boolean;
}) {
  const { t } = useI18n();
  const [state, setState] = useState<DeviceState>();
  // Watching starts the hub, installing it if need be; the panel is only open when someone wants devices.
  useEffect(() => {
    const abort = new AbortController();
    void (async () => {
      while (!abort.signal.aborted) {
        try {
          for await (const s of link.devices.watchDeviceState({}, { signal: abort.signal })) setState(s);
        } catch {
          // Retried below.
        }
        await link.settle(abort.signal);
      }
    })();
    return () => abort.abort();
  }, [link]);
  const [busy, setBusy] = useState(false);
  const act = (call: () => Promise<unknown>) => {
    setBusy(true);
    return call()
      .catch(showError)
      .finally(() => setBusy(false));
  };
  const open = (d: Device) => act(() => link.devices.openDevice({ deviceId: d.id, threadId }).then(() => onBind(d.id)));
  // Closed or shut down, the tab goes back to the list.
  const close = (d: Device) => act(() => link.devices.closeDevice({ deviceId: d.id, threadId }).then(() => onBind(undefined)));
  const shutdown = (d: Device) => act(() => link.devices.shutdownDevice({ deviceId: d.id }).then(() => onBind(undefined)));

  // The thread's open devices; this tab shows its own while it is open.
  const mine = [...new Set(state?.sessions.filter((s) => s.threadId === threadId).map((s) => s.deviceId) ?? [])];
  const mineKey = mine.join();
  const shownId = device && mine.includes(device) ? device : undefined;
  const shown = state?.devices.find((d) => d.id === shownId);
  // A tab without one takes an open device no other tab shows: the one the agent just opened.
  const free = mine.find((id) => !taken.includes(id));
  useEffect(() => {
    if (state && !shownId && free) onBind(free, true);
  }, [state, shownId, free]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (state) onDevices(mine);
  }, [mineKey, state !== undefined]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => onTitle(shown?.name), [shown?.name]); // eslint-disable-line react-hooks/exhaustive-deps
  // The thread's agent's use of it, with where it last touched.
  const agent = state?.sessions.find((s) => s.threadId === threadId && s.deviceId === shownId && s.agent);
  // Who has it, as the desktop's control: an agent using it, or a person who took it from one.
  const control = state?.holders.find((h) => h.deviceId === shownId)?.control ?? DeviceControl.UNSPECIFIED;
  const setControl = (c: DeviceControl) => link.devices.setDeviceControl({ deviceId: shownId, threadId, control: c }).then(setState, showError);
  // Another thread's hold on a device: its agent using it, or the device open in it. The thread's title as last listed.
  const titleOf = (id: string) => cached(link.hostId, "threads", ThreadSchema)?.find((x) => x.id === id)?.title || t("devices.anotherThread");
  const otherAgent = (id: string) => {
    const h = state?.holders.find((x) => x.deviceId === id);
    return h?.control === DeviceControl.AGENT && h.agentThreadId && h.agentThreadId !== threadId ? h.agentThreadId : undefined;
  };
  const otherOpen = (id: string) => state?.sessions.find((s) => s.deviceId === id && s.threadId && s.threadId !== threadId)?.threadId;
  // Opened here from another thread's agent, it is taken from it too.
  const takeOver = (d: Device) => act(() => link.devices.openDevice({ deviceId: d.id, threadId }).then(() => link.devices.setDeviceControl({ deviceId: d.id, threadId, control: DeviceControl.USER })).then((st) => (setState(st), onBind(d.id))));

  return (
    <div className="flex h-full min-h-0 flex-col">
      {!window.isSecureContext && <p role="alert" className="bg-muted/60 border-b px-3 py-2 text-xs">{t("devices.insecure")}</p>}
      {state && <HubStatus link={link} state={state} />}
      {!state ? (
        <Spinner className="m-auto" />
      ) : shown ? (
        <DeviceScreen
          key={shown.id}
          link={link}
          device={shown}
          agent={agent}
          control={control}
          heldBy={shownId && otherAgent(shownId) ? titleOf(otherAgent(shownId)!) : undefined}
          onControl={(c) => void setControl(c)}
          driving={driving}
          busy={busy}
          onClose={() => void close(shown)}
          onShutdown={() => void shutdown(shown)}
        />
      ) : state.status === DeviceHubStatus.READY ? (
        <>
          <div className="flex justify-end border-b px-2 py-1">
            <Button size="icon-sm" variant="ghost" aria-label={t("devices.refresh")} title={t("devices.refresh")} disabled={busy} onClick={() => void act(() => link.devices.listDevices({}))}>
              <RefreshCwIcon className={busy ? "animate-spin" : undefined} />
            </Button>
          </div>
          {state.devices.length === 0 ? (
            <p className="text-muted-foreground m-auto max-w-sm p-4 text-center text-sm">{t("devices.none")}</p>
          ) : (
            <ul className="min-h-0 flex-1 divide-y overflow-auto">
              {state.devices.map((d) => (
                <li key={d.id} className="flex items-center gap-3 px-3 py-2">
                  <SmartphoneIcon className="text-muted-foreground size-4 shrink-0" />
                  <div className="grid min-w-0 flex-1">
                    <span className="truncate text-sm font-medium">{d.name}</span>
                    <span className="text-muted-foreground truncate text-xs">
                      {[d.version, t(d.physical ? "devices.physical" : d.booted ? "devices.running" : "devices.off")].filter(Boolean).join(" · ")}
                    </span>
                    {(otherAgent(d.id) || otherOpen(d.id)) && (
                      <span className="text-warning flex min-w-0 items-center gap-1 text-xs">
                        <BotIcon className="size-3 shrink-0" />
                        <span className="truncate">
                          {otherAgent(d.id) ? t("devices.agentOf", { title: titleOf(otherAgent(d.id)!) }) : t("devices.openIn", { title: titleOf(otherOpen(d.id)!) })}
                        </span>
                      </span>
                    )}
                  </div>
                  {otherAgent(d.id) ? (
                    <Button size="sm" disabled={!driving || busy} onClick={() => void takeOver(d)}>
                      <HandIcon data-icon="inline-start" />
                      {t("devices.takeOver")}
                    </Button>
                  ) : (
                    <Button size="sm" variant="outline" disabled={!driving || busy} onClick={() => void open(d)}>
                      {t("devices.open")}
                    </Button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </>
      ) : (
        state.status !== DeviceHubStatus.FAILED && <Spinner className="m-auto" />
      )}
    </div>
  );
}

const statusText: Partial<Record<DeviceHubStatus, MessageKey>> = {
  [DeviceHubStatus.INSTALLING]: "devices.installing",
  [DeviceHubStatus.STARTING]: "devices.starting",
  [DeviceHubStatus.FAILED]: "devices.failed",
};

/** What the host's device hub is doing while it is not ready, and a way to try again when it failed. */
function HubStatus({ link, state }: { link: HostLink; state: DeviceState }) {
  const { t } = useI18n();
  const [retrying, setRetrying] = useState(false);
  const text = statusText[state.status];
  if (!text) return null;
  const failed = state.status === DeviceHubStatus.FAILED;
  return (
    <div role={failed ? "alert" : "status"} className="flex items-start gap-3 border-b px-3 py-2 text-xs">
      {!failed && <Spinner className="mt-0.5 shrink-0" />}
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="font-medium">{t(text)}</span>
        {state.detail && <span className="text-muted-foreground break-words whitespace-pre-wrap">{state.detail}</span>}
      </div>
      {failed && (
        <Button
          size="xs"
          variant="outline"
          disabled={retrying}
          onClick={() => {
            setRetrying(true);
            link.devices
              .listDevices({ retry: true })
              .catch(showError)
              .finally(() => setRetrying(false));
          }}
        >
          {t("common.retry")}
        </Button>
      )}
    </div>
  );
}

// The screen's shape as shown: turned devices are wide.
function aspectOf(platform: Platform, screen?: ScreenSize) {
  if (!screen) return platform === "ios" ? 9 / 19.5 : 9 / 20;
  const long = Math.max(screen.width, screen.height);
  const short = Math.min(screen.width, screen.height);
  return screen.orientation.startsWith("landscape") ? long / short : short / long;
}

// serve-sim sends the raw portrait framebuffer when iOS is turned; the picture is turned to match.
function rotationOf(platform: Platform, screen?: ScreenSize) {
  if (platform !== "ios" || !screen || screen.width > screen.height) return 0;
  return { landscape_left: 90, landscape_right: -90, portrait_upside_down: 180, portrait: 0 }[screen.orientation];
}

/** One open device's screen, streamed while the panel is in sight, with its buttons beside it. */
function DeviceScreen({
  link,
  device,
  agent,
  control,
  heldBy,
  onControl,
  driving,
  busy,
  onClose,
  onShutdown,
}: {
  link: HostLink;
  device: Device;
  agent?: DeviceSession;
  control: DeviceControl;
  /** The other thread whose agent has the device, by title; undefined when it is this thread's or no agent's. */
  heldBy?: string;
  onControl: (control: DeviceControl) => void;
  driving: boolean;
  busy: boolean;
  onClose: () => void;
  onShutdown: () => void;
}) {
  const { t } = useI18n();
  const platform: Platform = device.platform === "ios" ? "ios" : "android";
  const host = useRef<HTMLDivElement>(null);
  const holder = useRef<HTMLDivElement>(null);
  const stream = useRef<DeviceStream>(undefined);
  const [area, setArea] = useState({ width: 0, height: 0 });
  const [status, setStatus] = useState<{ status: StreamStatus; detail?: MessageKey }>({ status: "connecting" });
  const [screen, setScreen] = useState<ScreenSize>();
  const [input, setInput] = useState(false);
  const [run, setRun] = useState(0);

  useEffect(() => {
    const el = host.current!;
    const observer = new ResizeObserver(() => setArea({ width: el.clientWidth, height: el.clientHeight }));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);
  // Behind another tab the panel has no size, and the stream, the costly part, stops; so it does with the browser tab hidden.
  const pageShown = usePageShown();
  const seen = area.width > 0 && pageShown;
  useEffect(() => {
    if (!seen) return;
    const canvas = document.createElement("canvas");
    canvas.className = "block size-full";
    holder.current!.append(canvas);
    const s = createStream({ platform, deviceId: device.id, link }, canvas, {
      onStatus: (status, detail) => setStatus({ status, detail }),
      onScreen: setScreen,
      onInput: setInput,
    });
    stream.current = s;
    setStatus({ status: "connecting" });
    s.start();
    return () => {
      s.stop();
      stream.current = undefined;
      canvas.remove();
    };
  }, [seen, platform, device.id, link.hostId, run]);

  // The largest frame of the screen's shape that fits.
  const aspect = aspectOf(platform, screen);
  const frame = area.height * aspect <= area.width ? { width: area.height * aspect, height: area.height } : { width: area.width, height: area.width / aspect };
  const rotation = rotationOf(platform, screen);
  const sideways = rotation === 90 || rotation === -90;
  const media = sideways
    ? { width: frame.height, height: frame.width, left: (frame.width - frame.height) / 2, top: (frame.height - frame.width) / 2, transform: `rotate(${rotation}deg)` }
    : { width: frame.width, height: frame.height, transform: rotation ? `rotate(${rotation}deg)` : undefined };

  const agentHas = control === DeviceControl.AGENT;
  const mine = control === DeviceControl.USER;
  // While an agent has the device, people watch until they take it.
  const using = driving && input && !agentHas;
  // Where the agent last touched, as parts of the picture as shown.
  const touchAt = agent?.touch && touchPoint(agent.touch, platform, screen);
  const finger = useRef<{ id: number; x: number; y: number }>(undefined);
  const at = (e: PointerEvent<HTMLElement>) => {
    const box = e.currentTarget.getBoundingClientRect();
    return { x: Math.min(1, Math.max(0, (e.clientX - box.left) / box.width)), y: Math.min(1, Math.max(0, (e.clientY - box.top) / box.height)) };
  };
  const lift = (e: PointerEvent<HTMLElement>) => {
    const f = finger.current;
    if (f?.id !== e.pointerId) return;
    finger.current = undefined;
    const { x, y } = e.type === "lostpointercapture" ? f : at(e);
    stream.current?.sendTouch("end", x, y);
  };

  const buttons: { label: MessageKey; icon: typeof HomeIcon; press: () => void; show: boolean }[] = [
    { label: "devices.home", icon: HomeIcon, press: () => stream.current?.pressButton("home"), show: true },
    { label: "devices.back", icon: ChevronLeftIcon, press: () => stream.current?.pressButton("back"), show: platform === "android" },
    { label: "devices.recents", icon: SquareIcon, press: () => stream.current?.pressButton("recents"), show: platform === "android" },
    { label: "devices.rotate", icon: RotateCcwIcon, press: () => stream.current?.rotate(), show: platform === "ios" },
  ];

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex h-10 shrink-0 items-center gap-1 border-b px-2">
        <span className="min-w-0 flex-1 truncate px-1 text-sm font-medium">{device.name}</span>
        {agentHas && (
          <span className="text-muted-foreground flex shrink-0 items-center gap-1 px-1 text-xs">
            <BotIcon className="size-3.5" />
            {heldBy ? t("devices.agentOf", { title: heldBy }) : t("devices.agentUsing")}
          </span>
        )}
        {(agentHas || mine) && (
          <Button size="sm" variant={mine ? "secondary" : "ghost"} disabled={!driving} onClick={() => onControl(mine ? DeviceControl.UNSPECIFIED : DeviceControl.USER)}>
            <HandIcon data-icon="inline-start" />
            {t(mine ? "devices.giveBack" : "devices.take")}
          </Button>
        )}
        {buttons
          .filter((b) => b.show)
          .map(({ label, icon: Icon, press }) => (
            <Button key={label} size="icon-sm" variant="ghost" disabled={!using} aria-label={t(label)} title={t(label)} onClick={press}>
              <Icon />
            </Button>
          ))}
        <Button size="icon-sm" variant="ghost" disabled={!driving || busy} aria-label={t("devices.shutdown")} title={t("devices.shutdown")} onClick={onShutdown}>
          <PowerIcon />
        </Button>
        <Button size="icon-sm" variant="ghost" disabled={!driving || busy} aria-label={t("devices.close")} title={t("devices.close")} onClick={onClose}>
          <XIcon />
        </Button>
      </header>
      <div
        ref={host}
        className="bg-muted/40 focus-visible:ring-ring relative flex min-h-0 flex-1 items-center justify-center overflow-hidden outline-none focus-visible:ring-2 focus-visible:ring-inset"
        tabIndex={0}
        role="application"
        aria-label={t("devices.screen", { name: device.name })}
        onKeyDown={(e) => {
          // Tab is left to move focus, so the keyboard can leave the screen.
          if (!using || e.target !== e.currentTarget || e.metaKey || e.key === "Tab") return;
          // Paste chords are left to make the paste event.
          if ((e.ctrlKey && e.key.toLowerCase() === "v") || (e.shiftKey && e.key === "Insert")) return;
          e.preventDefault();
          stream.current?.sendKey(e.nativeEvent, "down");
        }}
        onKeyUp={(e) => using && e.target === e.currentTarget && e.key !== "Tab" && stream.current?.sendKey(e.nativeEvent, "up")}
        onPaste={(e) => {
          if (!using) return;
          e.preventDefault();
          stream.current?.sendText(e.clipboardData.getData("text/plain"));
        }}
      >
        <div
          className="relative touch-none select-none"
          style={{ width: frame.width, height: frame.height }}
          onPointerDown={(e) => {
            if (!using || e.button !== 0 || finger.current) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            host.current?.focus();
            const { x, y } = at(e);
            finger.current = { id: e.pointerId, x, y };
            stream.current?.sendTouch("begin", x, y);
          }}
          onPointerMove={(e) => {
            if (finger.current?.id !== e.pointerId) return;
            const { x, y } = at(e);
            finger.current = { id: e.pointerId, x, y };
            stream.current?.sendTouch("move", x, y);
          }}
          onPointerUp={lift}
          onPointerCancel={lift}
          onLostPointerCapture={lift}
        >
          <div ref={holder} className="absolute top-0 left-0" style={media} />
          {touchAt && (
            // Where the agent touched, each time it touches: a dot and a ring, gone a moment later, as a finger lifts.
            <div
              key={String(agent?.touch?.seq)}
              aria-hidden
              className="animate-out fade-out-0 fill-mode-forwards pointer-events-none absolute z-10 delay-700 duration-300"
              style={{ left: touchAt.x * frame.width, top: touchAt.y * frame.height }}
            >
              <span className="bg-primary/40 absolute -top-4 -left-4 size-8 animate-ping rounded-full [animation-iteration-count:1]" />
              <span className="bg-primary ring-background absolute -top-1.5 -left-1.5 size-3 rounded-full ring-2" />
            </div>
          )}
        </div>
        {status.status === "streaming" && !input && (
          <span className="bg-background/85 text-muted-foreground pointer-events-none absolute bottom-2 rounded-md px-2 py-1 text-xs">{t("devices.inputLost")}</span>
        )}
        {status.status !== "streaming" && (
          <div className="bg-background/80 absolute inset-0 grid place-content-center justify-items-center gap-2 p-4 text-center">
            {status.status === "error" ? (
              <>
                <p className="text-destructive max-w-sm text-sm">{t(status.detail ?? "devices.noVideo")}</p>
                <Button size="sm" variant="outline" onClick={() => setRun((n) => n + 1)}>
                  {t("devices.reconnect")}
                </Button>
              </>
            ) : (
              <>
                <Spinner />
                <p className="text-muted-foreground text-sm">{t(status.detail ?? "devices.connecting")}</p>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
