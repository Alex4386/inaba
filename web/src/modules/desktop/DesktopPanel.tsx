import { BotIcon, CoffeeIcon, HandIcon, KeyboardIcon, MonitorIcon, MousePointer2Icon } from "lucide-react";
import { type FormEvent, type KeyboardEvent, type PointerEvent, type WheelEvent, useEffect, useRef, useState } from "react";
import { type HostLink } from "@/api";
import { ReconnectCard, stallGuard, useReconnect } from "@/components/reconnect";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useInSight } from "@/hooks/use-in-sight";
import { DesktopButton, DesktopControl, DesktopKey_Action, type DesktopSettings, type DesktopState } from "@/gen/inaba/v1/desktop_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

// Browser key names that are keys rather than text; anything else of one character is typed.
const namedKeys = new Set(["Enter", "Tab", "Escape", "Backspace", "Delete", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Home", "End", "PageUp", "PageDown", ...Array.from({ length: 12 }, (_, i) => `F${i + 1}`)]);
const MOVE_EVERY_MS = 50;

type SendEvent = NonNullable<NonNullable<Parameters<HostLink["desktop"]["sendDesktopInput"]>[0]["input"]>["event"]>;
const CLICK_SLOP = 4;
// The touch keyboard's field keeps one character, so a backspace on "nothing" still deletes something and is heard.
const SENTINEL = " ";

/** This machine's own screen: watched as it is, and used with the mouse and keyboard while the panel has focus. */
export function DesktopPanel({ link, driving = true }: { link: HostLink; driving?: boolean }) {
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
          for await (const s of desktop.watchDesktopState({}, { signal: abort.signal })) setState(s);
        } catch {
          // Retried below.
        }
        await new Promise((r) => setTimeout(r, 2000));
      }
    })();
    return () => abort.abort();
  }, [desktop]);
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
  const { attempt, dropped, setDropped, reconnect } = useReconnect();
  useEffect(() => {
    if (shownId === undefined || !inSight) return;
    const abort = new AbortController();
    let current: string | undefined;
    void (async () => {
      while (!abort.signal.aborted) {
        const guard = stallGuard(abort.signal);
        try {
          for await (const f of desktop.watchDisplay({ displayId: shownId }, { signal: guard.signal })) {
            guard.heard();
            setDropped(false);
            // One without a picture only says the stream is alive.
            if (f.data.length === 0) continue;
            const next = URL.createObjectURL(new Blob([f.data as BlobPart], { type: "image/jpeg" }));
            setImage(next);
            if (current) URL.revokeObjectURL(current);
            current = next;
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
      if (current) URL.revokeObjectURL(current);
      setImage(undefined);
      setDropped(false);
    };
  }, [desktop, link, shownId, inSight, attempt, setDropped]);

  const send = (input: { event: SendEvent }) => {
    // Only while it is ours: given back, the desktop is the agents', and the host refuses the rest.
    if (!shown || !driving || state?.control !== DesktopControl.USER) return;
    desktop.sendDesktopInput({ input: { ...input, displayId: shown.id } }).catch(showError);
  };
  const setControl = (control: DesktopControl) => desktop.setDesktopControl({ control }).then(setState, showError);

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

  const onPointerDown = (e: PointerEvent<HTMLImageElement>) => {
    e.preventDefault();
    e.currentTarget.focus();
    e.currentTarget.setPointerCapture(e.pointerId);
    down.current = { ...at(e), cx: e.clientX, cy: e.clientY, button: e.button };
  };
  const onPointerMove = (e: PointerEvent<HTMLImageElement>) => {
    if (down.current || Date.now() - lastMove.current < MOVE_EVERY_MS) return;
    lastMove.current = Date.now();
    send({ event: { case: "move", value: at(e) } });
  };
  const onPointerUp = (e: PointerEvent<HTMLImageElement>) => {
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

  if (!state) return <Spinner className="m-auto" />;
  if (!state.available || !shown) return <p className="text-muted-foreground m-auto max-w-sm p-4 text-center text-sm">{state.detail || t("desktop.none")}</p>;
  const agent = state.control === DesktopControl.AGENT;
  const mine = state.control === DesktopControl.USER;
  const pointer = agent && state.agentPointer?.displayId === shown.id ? state.agentPointer : undefined;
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
        {agent && (
          <span className="text-muted-foreground flex items-center gap-1 text-xs">
            <BotIcon className="size-3.5" />
            {t("desktop.agentUsing")}
          </span>
        )}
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
        <Button size="sm" variant={mine ? "secondary" : "ghost"} disabled={!driving} onClick={() => void setControl(mine ? DesktopControl.UNSPECIFIED : DesktopControl.USER)}>
          <HandIcon data-icon="inline-start" />
          {t(mine ? "desktop.giveBack" : "desktop.take")}
        </Button>
      </header>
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
            onPointerDown={onPointerDown}
            onPointerMove={onPointerMove}
            onPointerUp={onPointerUp}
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
        {dropped && <ReconnectCard onReconnect={reconnect} />}
        {/* Where the agent last acted on this display, placed over the picture as the picture is scaled. */}
        {pointer && image && img.current && (
          <div
            aria-hidden
            className="pointer-events-none absolute z-10 transition-[left,top] duration-150 ease-out"
            style={{
              left: img.current.offsetLeft + (pointer.x / shown.width) * img.current.clientWidth,
              top: img.current.offsetTop + (pointer.y / shown.height) * img.current.clientHeight,
            }}
          >
            {pointer.action !== "move" && <span key={String(pointer.seq)} className="bg-primary/30 absolute -top-3 -left-3 size-6 animate-ping rounded-full" />}
            <MousePointer2Icon className="fill-primary text-primary-foreground size-5 -translate-x-0.5 -translate-y-0.5 drop-shadow" />
          </div>
        )}
      </div>
    </div>
  );
}
