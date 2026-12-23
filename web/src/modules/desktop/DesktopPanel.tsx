import { WorkingIcon } from "@/components/active-icons";
import {
  CameraIcon,
  CoffeeIcon,
  CrosshairIcon,
  HandIcon,
  HourglassIcon,
  KeyboardIcon,
  type LucideIcon,
  MonitorIcon,
  MouseIcon,
  MousePointer2Icon,
  MousePointerClickIcon,
  MoveIcon,
  TouchpadIcon,
  ZoomInIcon,
} from "lucide-react";
import { type FormEvent, type KeyboardEvent, type PointerEvent, type WheelEvent, useEffect, useMemo, useRef, useState } from "react";
import { type HostLink } from "@/api";
import { ReconnectCard, stallGuard, useReconnect } from "@/components/reconnect";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useInSight } from "@/hooks/use-in-sight";
import { DesktopButton, DesktopControl, type DesktopCursor, DesktopKey_Action, type DesktopPointer, type DesktopSettings, type DesktopState } from "@/gen/inaba/v1/desktop_pb";
import { cursorImageSet, cursorPlan, cursorValue, drawCursor } from "@/lib/cursor";
import { showError } from "@/lib/errors";
import { type MessageKey, type Translate, useI18n } from "@/lib/i18n";
import { en } from "@/lib/locales/en";
import { setDesktopTrackpad, useDesktopTrackpad } from "@/lib/settings";
import { type PointerAct, Trackpad, type TouchEvent } from "@/lib/trackpad";

// Browser key names that are keys rather than text; anything else of one character is typed.
const namedKeys = new Set(["Enter", "Tab", "Escape", "Backspace", "Delete", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End", "PageUp", "PageDown", ...Array.from({ length: 12 }, (_, i) => `F${i + 1}`)]);
const MOVE_EVERY_MS = 50;

type SendEvent = NonNullable<NonNullable<Parameters<HostLink["desktop"]["sendDesktopInput"]>[0]["input"]>["event"]>;
const CLICK_SLOP = 4;
// The touch keyboard's field keeps one character, so a backspace on "nothing" still deletes something and is heard.
const SENTINEL = " ";

// The agent's acts that do not press anything where the pointer is, so it does not ping for them ("move" is an older host's mouse_move).
const STILL = new Set(["move", "mouse_move", "screenshot", "zoom", "cursor_position", "type", "key", "hold_key", "wait"]);
const ACT_ICONS: Record<string, LucideIcon> = {
  screenshot: CameraIcon,
  zoom: ZoomInIcon,
  left_click_drag: MoveIcon,
  mouse_move: MousePointer2Icon,
  cursor_position: CrosshairIcon,
  scroll: MouseIcon,
  type: KeyboardIcon,
  key: KeyboardIcon,
  hold_key: KeyboardIcon,
  wait: HourglassIcon,
};

/** What the agent is doing, in words, from its pointer's action and detail; undefined for an action this page does not know. */
function actLabel(t: Translate, p: DesktopPointer): string | undefined {
  const key = `desktop.act.${p.action}`;
  if (!(key in en)) return undefined;
  const words = p.detail.split(" ");
  // The detail's last word is the seconds for hold_key: the keys before it may hold spaces.
  const cut = p.detail.lastIndexOf(" ");
  const direction = `desktop.act.${words[0]}`;
  return t(key as MessageKey, {
    direction: direction in en ? t(direction as MessageKey) : words[0],
    amount: words[1] ?? "",
    count: p.detail,
    keys: p.action === "hold_key" ? p.detail.slice(0, cut) : p.detail,
    seconds: p.action === "hold_key" ? p.detail.slice(cut + 1) : p.detail,
  });
}

/** This machine's own screen, or the thread's headless desktop when the host has one per project or thread: watched as it is, and used with the mouse and keyboard while the panel has focus. */
export function DesktopPanel({ link, threadId, driving = true }: { link: HostLink; threadId: string; driving?: boolean }) {
  const { t } = useI18n();
  // Over the host's own link, as a thread's browser is: a direct connection when there is one.
  const desktop = link.desktop;
  const [state, setState] = useState<DesktopState>();
  const [display, setDisplay] = useState<number>();
  useEffect(() => {
    const abort = new AbortController();
    void (async () => {
      while (!abort.signal.aborted) {
        try {
          for await (const s of desktop.watchDesktopState({ threadId }, { signal: abort.signal })) setState(s);
        } catch {
          // Retried below.
        }
        await new Promise((r) => setTimeout(r, 2000));
      }
    })();
    return () => abort.abort();
  }, [desktop, threadId]);
  // The module's settings, for keeping the screen awake from here; left unset where they cannot be read.
  const [settings, setSettings] = useState<DesktopSettings>();
  useEffect(() => {
    desktop.getDesktopSettings({}).then(setSettings, () => {});
  }, [desktop]);
  const toggleAwake = () => settings && desktop.saveDesktopSettings({ ...settings, keepAwake: !settings.keepAwake }).then(setSettings, showError);
  const shown = state?.displays.find((d) => d.id === display) ?? state?.displays.find((d) => d.primary) ?? state?.displays[0];

  // The display's picture, frame by frame, as a thread's browser's is; back after the stream breaks.
  const [image, setImage] = useState<string>();
  // Only while the panel is seen: behind another tab, or with the browser tab hidden, the picture would stream for no one.
  const [root, setRoot] = useState<HTMLDivElement | null>(null);
  const inSight = useInSight(root);
  const shownId = shown?.id;
  const { attempt, dropped, setDropped, reconnect, trying } = useReconnect();
  // The pointer, sent apart from the picture so it is shown in its own shape, and its image, decoded once a serial;
  // unset from a host or desktop that draws it into the picture instead.
  const [remote, setRemote] = useState<DesktopCursor>();
  const [pointerImage, setPointerImage] = useState<{ serial: bigint; src: string; bitmap: ImageBitmap }>();
  // The picture shown, kept while the stream is opened again (a try, Reconnect, the tab out of sight and back) so the
  // last one stays up rather than a spinner flickering in its place; another display or thread starts afresh.
  const picture = useRef<string>(undefined);
  useEffect(
    () => () => {
      if (picture.current) URL.revokeObjectURL(picture.current);
      picture.current = undefined;
      setImage(undefined);
      setDropped(false);
    },
    [desktop, threadId, shownId, setDropped],
  );
  useEffect(() => {
    if (shownId === undefined || !inSight) return;
    const abort = new AbortController();
    let pointerSrc: string | undefined;
    let pointerSerial: bigint | undefined;
    void (async () => {
      while (!abort.signal.aborted) {
        const guard = stallGuard(abort.signal);
        try {
          for await (const f of desktop.watchDisplay({ displayId: shownId, threadId, cursorApart: true }, { signal: guard.signal })) {
            guard.heard();
            setDropped(false);
            const c = f.cursor;
            if (c) {
              setRemote(c);
              if (c.image.length > 0) {
                pointerSerial = c.serial;
                const blob = new Blob([c.image as BlobPart], { type: "image/png" });
                createImageBitmap(blob).then(
                  (bitmap) => {
                    // A newer image may have come meanwhile.
                    if (abort.signal.aborted || pointerSerial !== c.serial) return;
                    if (pointerSrc) URL.revokeObjectURL(pointerSrc);
                    pointerSrc = URL.createObjectURL(blob);
                    setPointerImage({ serial: c.serial, src: pointerSrc, bitmap });
                  },
                  () => {},
                );
              }
            }
            // One without a picture only says the stream is alive.
            if (f.data.length === 0) continue;
            const next = URL.createObjectURL(new Blob([f.data as BlobPart], { type: "image/jpeg" }));
            setImage(next);
            if (picture.current) URL.revokeObjectURL(picture.current);
            picture.current = next;
          }
        } catch {
          // Retried below.
        } finally {
          guard.stop();
        }
        if (abort.signal.aborted) break;
        setDropped(true);
        await link.settle(abort.signal);
      }
    })();
    return () => {
      abort.abort();
      if (pointerSrc) URL.revokeObjectURL(pointerSrc);
      setRemote(undefined);
      setPointerImage(undefined);
    };
  }, [desktop, link, threadId, shownId, inSight, attempt, setDropped]);

  const send = (input: { event: SendEvent }) => {
    // Only while it is ours: given back, the desktop is the agents', and the host refuses the rest.
    if (!shown || !driving || state?.control !== DesktopControl.USER) return;
    desktop.sendDesktopInput({ input: { ...input, displayId: shown.id }, threadId }).catch(showError);
  };
  const setControl = (control: DesktopControl) => desktop.setDesktopControl({ control, threadId }).then(setState, showError);

  // Where the pointer is on the display, in its pixels.
  const img = useRef<HTMLImageElement>(null);
  const at = (e: { clientX: number; clientY: number }) => {
    const box = img.current!.getBoundingClientRect();
    const w = shown?.width ?? 0;
    const h = shown?.height ?? 0;
    return { x: Math.max(0, Math.min(w, ((e.clientX - box.left) / box.width) * w)), y: Math.max(0, Math.min(h, ((e.clientY - box.top) / box.height) * h)) };
  };
  const down = useRef<{ x: number; y: number; cx: number; cy: number; button: number }>(undefined);
  const lastMove = useRef(0);
  const button = (b: number) => (b === 2 ? DesktopButton.RIGHT : b === 1 ? DesktopButton.MIDDLE : DesktopButton.LEFT);
  const modifiers = (e: { shiftKey: boolean; ctrlKey: boolean; altKey: boolean; metaKey: boolean }) =>
    [e.shiftKey && "Shift", e.ctrlKey && "Control", e.altKey && "Alt", e.metaKey && "Meta"].filter(Boolean) as string[];

  // A touch screen's fingers used as a trackpad, read as Go's rules read them: the fingers down, by pointer.
  const [pad] = useState(() => new Trackpad());
  const fingers = useRef(new Map<number, { x: number; y: number }>());
  const padAct = (a: PointerAct): SendEvent => {
    switch (a.act) {
      case "move":
        return { case: "move", value: { x: a.x, y: a.y } };
      case "scroll":
        return { case: "scroll", value: { x: a.x, y: a.y, dx: a.dx ?? 0, dy: a.dy ?? 0 } };
      case "down":
      case "up":
        return { case: "click", value: { x: a.x, y: a.y, button: DesktopButton.LEFT, count: 1, action: a.act === "down" ? DesktopKey_Action.DOWN : DesktopKey_Action.UP } };
      case "click":
        return { case: "click", value: { x: a.x, y: a.y, button: a.button === "right" ? DesktopButton.RIGHT : DesktopButton.LEFT, count: a.count ?? 1 } };
    }
  };
  // Where the fingers are, between them (or the one lifted, when none is left), in CSS pixels.
  const feedPad = (kind: TouchEvent["kind"], e: PointerEvent<HTMLImageElement>) => {
    const points = fingers.current.size ? [...fingers.current.values()] : [{ x: e.clientX, y: e.clientY }];
    const box = img.current!.getBoundingClientRect();
    const w = shown?.width ?? 0;
    const acts = pad.feed({
      kind,
      fingers: fingers.current.size,
      x: points.reduce((s, p) => s + p.x, 0) / points.length,
      y: points.reduce((s, p) => s + p.y, 0) / points.length,
      t: e.timeStamp / 1000,
      scale: box.width > 0 ? w / box.width : 1,
      width: w,
      height: shown?.height ?? 0,
      cursor: remote && { x: remote.x, y: remote.y },
    });
    for (const a of acts) send({ event: padAct(a) });
  };
  const padFinger = (e: PointerEvent<HTMLImageElement>) => trackpad && e.pointerType === "touch";
  const onPadLift = (e: PointerEvent<HTMLImageElement>) => {
    if (!fingers.current.delete(e.pointerId)) return;
    feedPad(e.type === "pointercancel" ? "cancel" : "up", e);
  };

  const onPointerDown = (e: PointerEvent<HTMLImageElement>) => {
    e.preventDefault();
    e.currentTarget.focus();
    e.currentTarget.setPointerCapture(e.pointerId);
    if (padFinger(e)) {
      fingers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
      return feedPad("down", e);
    }
    down.current = { ...at(e), cx: e.clientX, cy: e.clientY, button: e.button };
  };
  const onPointerMove = (e: PointerEvent<HTMLImageElement>) => {
    if (fingers.current.has(e.pointerId)) {
      fingers.current.set(e.pointerId, { x: e.clientX, y: e.clientY });
      return feedPad("move", e);
    }
    if (down.current || Date.now() - lastMove.current < MOVE_EVERY_MS) return;
    lastMove.current = Date.now();
    send({ event: { case: "move", value: at(e) } });
  };
  const onPointerUp = (e: PointerEvent<HTMLImageElement>) => {
    if (fingers.current.has(e.pointerId)) return onPadLift(e);
    const d = down.current;
    down.current = undefined;
    if (!d) return;
    const to = at(e);
    // A press that hardly moved is a click; one that moved is a drag.
    if (Math.hypot(e.clientX - d.cx, e.clientY - d.cy) < CLICK_SLOP) {
      send({ event: { case: "click", value: { x: d.x, y: d.y, button: button(d.button), count: Math.max(1, e.detail), modifiers: modifiers(e) } } });
    } else {
      send({ event: { case: "drag", value: { fromX: d.x, fromY: d.y, toX: to.x, toY: to.y, button: button(d.button) } } });
    }
  };
  const onWheel = (e: WheelEvent<HTMLImageElement>) => {
    const lines = (n: number) => Math.round(n / (e.deltaMode === 1 ? 1 : 40));
    if (lines(e.deltaY) || lines(e.deltaX)) send({ event: { case: "scroll", value: { ...at(e), dx: lines(e.deltaX), dy: lines(e.deltaY) } } });
  };
  const onKeyDown = (e: KeyboardEvent<HTMLImageElement>) => {
    // Tab with nothing held leaves the screen, so the keyboard can get out of it.
    if (e.key === "Tab" && !e.shiftKey && !e.ctrlKey && !e.altKey && !e.metaKey) return;
    e.preventDefault();
    if (["Shift", "Control", "Alt", "Meta", "CapsLock"].includes(e.key)) return;
    const held = modifiers(e).filter((m) => m !== "Shift");
    if (e.key.length === 1 && held.length === 0) return send({ event: { case: "type", value: { text: e.key } } });
    const key = e.key === " " ? "Space" : namedKeys.has(e.key) ? e.key : e.key.length === 1 ? e.key.toLowerCase() : undefined;
    if (key) send({ event: { case: "key", value: { key, modifiers: modifiers(e), action: DesktopKey_Action.PRESS } } });
  };

  // A touch screen has no keyboard until a field is focused: a hidden one takes the touch keyboard's typing.
  const [touch] = useState(() => matchMedia("(pointer: coarse)").matches);
  const trackpad = useDesktopTrackpad() && touch;
  const keys = useRef<HTMLInputElement>(null);
  const resetKeys = (el: HTMLInputElement) => {
    el.value = SENTINEL;
    el.setSelectionRange(1, 1);
  };
  const onKeysInput = (e: FormEvent<HTMLInputElement>) => {
    const ev = e.nativeEvent as InputEvent;
    // An input method's text is sent whole when it is done, in onCompositionEnd.
    if (ev.isComposing) return;
    const el = e.currentTarget;
    if (ev.inputType === "deleteContentBackward") send({ event: { case: "key", value: { key: "Backspace", modifiers: [], action: DesktopKey_Action.PRESS } } });
    else if (ev.inputType === "insertLineBreak") send({ event: { case: "key", value: { key: "Enter", modifiers: [], action: DesktopKey_Action.PRESS } } });
    else if (el.value.length > 1) send({ event: { case: "type", value: { text: el.value.slice(1) } } });
    resetKeys(el);
  };
  const onKeysKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    // A key the touch keyboard names (or a tablet's own keyboard) goes as itself; letters come through onKeysInput.
    if (!namedKeys.has(e.key) || e.key === "Tab") return;
    e.preventDefault();
    send({ event: { case: "key", value: { key: e.key, modifiers: modifiers(e), action: DesktopKey_Action.PRESS } } });
  };

  // A mouse over the picture while the person drives it: the picture's own cursor is the desktop's pointer, in its
  // shape. Otherwise, and for a finger, the pointer is drawn where it is.
  const [hover, setHover] = useState(false);
  const overPicture = hover && driving && state?.control === DesktopControl.USER;
  const shape = remote && pointerImage?.serial === remote.serial ? pointerImage : undefined;
  const plan =
    shape && remote && shown && img.current
      ? cursorPlan(shape.bitmap.width, shape.bitmap.height, remote.hotX, remote.hotY, img.current.clientWidth / shown.width, devicePixelRatio)
      : undefined;
  const planKey = plan && `${plan.width}x${plan.height}@${plan.resolution}`;
  const pictureCursor = useMemo(() => {
    if (!overPicture || !remote) return undefined;
    if (!shape || !plan) return remote.css || undefined;
    return cursorValue(drawCursor(shape.bitmap, plan, cursorImageSet()), plan, remote.css, cursorImageSet());
    // The image is drawn again only when its serial, size or density changes, not as the pointer moves.
  }, [overPicture, shape, planKey, plan?.hotX, plan?.hotY, remote?.css, remote === undefined]);

  if (!state) return <Spinner className="m-auto" />;
  if (!state.available || !shown) return <p className="text-muted-foreground m-auto max-w-sm p-4 text-center text-sm">{state.detail || t("desktop.none")}</p>;
  const agent = state.control === DesktopControl.AGENT;
  const mine = state.control === DesktopControl.USER;
  const pointer = agent && state.agentPointer?.displayId === shown.id ? state.agentPointer : undefined;
  const acting = agent && state.agentPointer ? state.agentPointer : undefined;
  const actWords = acting && actLabel(t, acting);
  const ActIcon = acting && (ACT_ICONS[acting.action] ?? MousePointerClickIcon);
  // The desktop's pointer, drawn over the picture where it is, the agent's too while it acts.
  const drawn = !overPicture && remote?.visible && shape && plan && image && img.current ? { remote, src: shape.src, plan, box: img.current } : undefined;
  return (
    <div ref={setRoot} className="flex h-full min-h-0 flex-col">
      <header className="flex h-10 shrink-0 items-center gap-2 border-b px-2">
        <MonitorIcon className="text-muted-foreground size-4" />
        {state.displays.length > 1 ? (
          <select className="bg-transparent text-sm" value={shown.id} onChange={(e) => setDisplay(Number(e.target.value))} aria-label={t("desktop.display")}>
            {state.displays.map((d) => (
              <option key={d.id} value={d.id}>{`${d.name} (${d.width}×${d.height})`}</option>
            ))}
          </select>
        ) : (
          <span className="text-sm">{shown.name}</span>
        )}
        <span className="flex-1" />
        {/* What it is doing now, read out politely as each act arrives. */}
        <span aria-live="polite" className="text-primary flex min-w-0 items-center gap-1 text-xs">
          {actWords && ActIcon && (
            <span key={String(acting.seq)} className="flex min-w-0 items-center gap-1">
              <ActIcon aria-hidden className="size-3.5 shrink-0" />
              <span className="truncate">{actWords}</span>
              {acting.held && acting.action !== "hold_key" && acting.action !== "left_mouse_down" && (
                <span className="text-muted-foreground truncate">· {t("desktop.act.holdingButton")}</span>
              )}
            </span>
          )}
        </span>
        {settings && (
          <Button
            size="icon-sm"
            variant={settings.keepAwake ? "secondary" : "ghost"}
            aria-pressed={settings.keepAwake}
            aria-label={t("desktopSettings.keepAwake")}
            title={t("desktopSettings.keepAwake")}
            disabled={!driving}
            onClick={() => void toggleAwake()}
          >
            <CoffeeIcon />
          </Button>
        )}
        {touch && (
          <Button
            size="icon-sm"
            variant={trackpad ? "secondary" : "ghost"}
            aria-pressed={trackpad}
            aria-label={t("desktop.trackpad")}
            title={t("desktop.trackpad")}
            onClick={() => setDesktopTrackpad(!trackpad)}
          >
            <TouchpadIcon />
          </Button>
        )}
        {touch && (
          <Button
            size="icon-sm"
            variant="ghost"
            aria-label={t("desktop.keyboard")}
            title={t("desktop.keyboard")}
            disabled={!driving || !mine}
            // Focused in the tap itself, or a phone does not raise its keyboard.
            onClick={() => {
              const el = keys.current!;
              resetKeys(el);
              el.focus();
            }}
          >
            <KeyboardIcon />
          </Button>
        )}
      </header>
      {/* Who has the desktop, and the way to take it or give it back, as the browser says it. */}
      <div role="status" className="bg-muted/60 flex h-9 shrink-0 items-center gap-2 border-b px-3 text-xs">
        {agent ? <WorkingIcon className="text-primary size-3.5" /> : <HandIcon className="size-3.5 shrink-0" />}
        <span className="min-w-0 flex-1 truncate">{t(agent ? "desktop.agentUsing" : mine ? "desktop.youHaveControl" : "desktop.free")}</span>
        {driving && (
          <Button size="xs" variant={mine ? "outline" : "default"} onClick={() => void setControl(mine ? DesktopControl.UNSPECIFIED : DesktopControl.USER)}>
            {t(mine ? "desktop.giveBack" : "desktop.take")}
          </Button>
        )}
      </div>
      {state.permissions?.hint && <p className="bg-muted/60 border-b px-3 py-2 text-xs">{state.permissions.hint}</p>}
      <div className="bg-muted/40 relative flex min-h-0 flex-1 items-center justify-center overflow-hidden p-2">
        {/* The picture is the input surface: its box is the display, so positions scale straight to its pixels. */}
        {!image ? (
          <Spinner />
        ) : (
          <img
            ref={img}
            src={image}
            alt={t("desktop.screen", { name: shown.name })}
            tabIndex={0}
            draggable={false}
            className="focus-visible:ring-ring max-h-full max-w-full cursor-default touch-none select-none outline-none focus-visible:ring-2"
            style={pictureCursor ? { cursor: pictureCursor } : undefined}
            onPointerEnter={(e) => setHover(e.pointerType !== "touch")}
            onPointerLeave={() => setHover(false)}
            onPointerDown={onPointerDown}
            onPointerMove={onPointerMove}
            onPointerUp={onPointerUp}
            onPointerCancel={onPadLift}
            onContextMenu={(e) => e.preventDefault()}
            onWheel={onWheel}
            onKeyDown={onKeyDown}
          />
        )}
        {touch && (
          <input
            ref={keys}
            aria-label={t("desktop.keyboard")}
            autoCapitalize="off"
            autoComplete="off"
            autoCorrect="off"
            spellCheck={false}
            enterKeyHint="send"
            // Out of sight but focusable: display none would not raise the keyboard; 16px, or iOS zooms in on focus.
            className="pointer-events-none absolute top-0 left-0 h-px w-px text-base opacity-0"
            onInput={onKeysInput}
            onKeyDown={onKeysKeyDown}
            onCompositionEnd={(e) => {
              if (e.data) send({ event: { case: "type", value: { text: e.data } } });
              resetKeys(e.currentTarget);
            }}
          />
        )}
        {dropped && <ReconnectCard onReconnect={reconnect} trying={trying} />}
        {/* The region a zoom looked at and the line of a drag, in the display's pixels, over the picture as it is scaled. */}
        {pointer && image && img.current && (pointer.region || pointer.action === "left_click_drag") && (
          <svg
            aria-hidden
            className="text-primary pointer-events-none absolute z-10"
            style={{ left: img.current.offsetLeft, top: img.current.offsetTop, width: img.current.clientWidth, height: img.current.clientHeight }}
            viewBox={`0 0 ${shown.width} ${shown.height}`}
            preserveAspectRatio="none"
          >
            {pointer.region && (
              <rect
                x={pointer.region.x}
                y={pointer.region.y}
                width={pointer.region.width}
                height={pointer.region.height}
                className="fill-primary/10 stroke-current"
                strokeWidth={2}
                vectorEffect="non-scaling-stroke"
              />
            )}
            {pointer.action === "left_click_drag" && (
              <line x1={pointer.fromX} y1={pointer.fromY} x2={pointer.x} y2={pointer.y} className="stroke-current" strokeWidth={2} strokeDasharray="6 4" vectorEffect="non-scaling-stroke" />
            )}
          </svg>
        )}
        {drawn && (
          <img
            aria-hidden
            alt=""
            src={drawn.src}
            draggable={false}
            className="pointer-events-none absolute z-10 max-w-none"
            style={{
              left: drawn.box.offsetLeft + (drawn.remote.x / shown.width) * drawn.box.clientWidth - drawn.plan.hotX,
              top: drawn.box.offsetTop + (drawn.remote.y / shown.height) * drawn.box.clientHeight - drawn.plan.hotY,
              width: drawn.plan.width,
              height: drawn.plan.height,
            }}
          />
        )}
        {/* Where the agent last acted on this display, placed over the picture as the picture is scaled. */}
        {pointer && image && img.current && (
          <div
            aria-hidden
            className="pointer-events-none absolute z-10 transition-[left,top] duration-150 ease-out motion-reduce:transition-none"
            style={{
              left: img.current.offsetLeft + (pointer.x / shown.width) * img.current.clientWidth,
              top: img.current.offsetTop + (pointer.y / shown.height) * img.current.clientHeight,
            }}
          >
            {!STILL.has(pointer.action) && <span key={String(pointer.seq)} className="bg-primary/30 absolute -top-3 -left-3 size-6 rounded-full motion-safe:animate-ping" />}
            {/* A button or keys held down: a steady ring until let go. */}
            {pointer.held && <span className="border-primary absolute -top-3 -left-3 size-6 rounded-full border-2" />}
            {/* The desktop's own pointer, drawn above, is the agent's in its real shape; without it, an arrow stands for it. */}
            {!drawn && <MousePointer2Icon className="fill-primary text-primary-foreground size-5 -translate-x-0.5 -translate-y-0.5 drop-shadow" />}
          </div>
        )}
      </div>
    </div>
  );
}
