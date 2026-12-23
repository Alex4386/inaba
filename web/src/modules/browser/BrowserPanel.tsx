import { WorkingIcon } from "@/components/active-icons";
import {
  ArrowLeftIcon,
  ArrowRightIcon,
  BanIcon,
  CircleHelpIcon,
  CodeXmlIcon,
  CopyIcon,
  CrosshairIcon,
  HandGrabIcon,
  HandIcon,
  HourglassIcon,
  LinkIcon,
  LoaderIcon,
  type LucideIcon,
  MonitorIcon,
  MoreHorizontalIcon,
  MousePointer2Icon,
  MoveDiagonal2Icon,
  MoveDiagonalIcon,
  MoveHorizontalIcon,
  MoveIcon,
  MoveVerticalIcon,
  PlusIcon,
  PointerIcon,
  RotateCwIcon,
  SquareMenuIcon,
  TextCursorIcon,
  Volume2Icon,
  VolumeXIcon,
  ZoomInIcon,
  ZoomOutIcon,
} from "lucide-react";
import { type MouseEvent, type TouchEvent, type WheelEvent, useCallback, useEffect, useRef, useState } from "react";
import type { HostLink } from "@/api";
import { ReconnectCard, stallGuard, useReconnect } from "@/components/reconnect";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { type AgentCursor, BrowserControl, type BrowserPage, type BrowserState, type PageDialog } from "@/gen/inaba/v1/browser_pb";
import { errorText, showError } from "@/lib/errors";
import { PcmPlayer } from "./pcm";
import { usePageShown } from "@/hooks/use-in-sight";
import { useI18n } from "@/lib/i18n";
import { type Heard, modifierBits, translator } from "./ime";
import { inputLine } from "./input-line";

const buttons = ["left", "middle", "right"];
// The agent's mouse in the shape the page gives the pointer there (PageFrame.cursor), as icons: the hand is drawn from
// its finger's tip, the rest about their middle. A keyword not here is the arrow, drawn from its tip.
const SHAPES: Record<string, [LucideIcon, "finger" | "middle"]> = {
  pointer: [PointerIcon, "finger"],
  help: [CircleHelpIcon, "middle"],
  progress: [LoaderIcon, "middle"],
  wait: [HourglassIcon, "middle"],
  text: [TextCursorIcon, "middle"],
  "vertical-text": [TextCursorIcon, "middle"],
  crosshair: [CrosshairIcon, "middle"],
  cell: [PlusIcon, "middle"],
  move: [MoveIcon, "middle"],
  "all-scroll": [MoveIcon, "middle"],
  grab: [HandIcon, "middle"],
  grabbing: [HandGrabIcon, "middle"],
  "not-allowed": [BanIcon, "middle"],
  "no-drop": [BanIcon, "middle"],
  copy: [CopyIcon, "middle"],
  alias: [LinkIcon, "middle"],
  "context-menu": [SquareMenuIcon, "middle"],
  "zoom-in": [ZoomInIcon, "middle"],
  "zoom-out": [ZoomOutIcon, "middle"],
  "ew-resize": [MoveHorizontalIcon, "middle"],
  "e-resize": [MoveHorizontalIcon, "middle"],
  "w-resize": [MoveHorizontalIcon, "middle"],
  "col-resize": [MoveHorizontalIcon, "middle"],
  "ns-resize": [MoveVerticalIcon, "middle"],
  "n-resize": [MoveVerticalIcon, "middle"],
  "s-resize": [MoveVerticalIcon, "middle"],
  "row-resize": [MoveVerticalIcon, "middle"],
  "nwse-resize": [MoveDiagonal2Icon, "middle"],
  "nw-resize": [MoveDiagonal2Icon, "middle"],
  "se-resize": [MoveDiagonal2Icon, "middle"],
  "nesw-resize": [MoveDiagonalIcon, "middle"],
  "ne-resize": [MoveDiagonalIcon, "middle"],
  "sw-resize": [MoveDiagonalIcon, "middle"],
};
// A finger on the picture: where it was last, and whether it is still deciding, scrolling, or dragging.
type Finger = { x: number; y: number; mode: "pending" | "scroll" | "drag"; timer: ReturnType<typeof setTimeout> };
// What of a mouse event, React's or the window's, goes to the page.
type Pointer = Pick<globalThis.MouseEvent, "clientX" | "clientY" | "button" | "buttons" | "detail" | "altKey" | "ctrlKey" | "metaKey" | "shiftKey">;
// What one Input call carries to the page: a mouse event, a key, text or a composition.
type PageInput = NonNullable<Parameters<HostLink["browser"]["input"]>[0]["event"]>;

// The window a desktop page expects, for pages that will not fit a narrow panel.
const desktop = { width: 1280, height: 800 };
const FIT_KEY = "inaba.browser.fit";

const readFit = () => {
  try {
    return localStorage.getItem(FIT_KEY) !== "desktop";
  } catch {
    return true;
  }
};

/** The thread's browser: what its agent sees and does, to watch and to use. */
export function BrowserPanel({
  link,
  threadId,
  page: bound,
  taken,
  onBind,
  onGone,
  onPages,
  onOpened,
  onTitle,
  driving = true,
  listed,
  fresh = false,
}: {
  link: HostLink;
  threadId: string;
  /** The page of the thread's browser this tab shows; each tab is one page. */
  page?: string;
  /** Pages other tabs show, which this one does not take. */
  taken: string[];
  /** Ties this tab to the page it took or opened. */
  onBind: (pageId: string) => void;
  /** Its page was closed, as by the agent: the tab goes with it. */
  onGone: () => void;
  /** The pages there are, so any the agent opened get tabs of their own. */
  onPages: (pageIds: string[]) => void;
  /** A page the person opened from this one, for its tab to come to the front. */
  onOpened: (pageId: string) => void;
  /** What the page shown is called now, for the tab: its title, else its address. */
  onTitle?: (title: string | undefined) => void;
  /** This browser holds the thread's driver seat: its size is the window's, and its hands are on the page. Others watch. */
  driving?: boolean;
  /** The pages as the host last told them (WatchBrowser), each change looked at at once; unset from an older host. */
  listed?: BrowserState;
  /** Opens a page of its own rather than take one no tab shows: another thread's, whose own tabs this dock cannot see. */
  fresh?: boolean;
}) {
  const { t } = useI18n();
  const [pages, setPages] = useState<BrowserPage[]>();
  // A tab already tied to its page watches it while the browser is being opened, not after.
  const [pageId, setPageId] = useState(bound ?? "");
  const shownPage = pages?.find((p) => p.id === pageId);
  const title = shownPage && (shownPage.title || shownPage.url);
  useEffect(() => {
    onTitle?.(title);
    // Only when the name changes; the callback is new each render.
  }, [title]);
  const [address, setAddress] = useState("");
  // Where the page can go in its history; undefined from a host that does not say, which leaves both on.
  const [history, setHistory] = useState<{ back?: boolean; forward?: boolean }>({});
  const editing = useRef(false);
  const [image, setImage] = useState<string>();
  const [error, setError] = useState("");
  // Who has the browser. While the agent does, this panel only watches: it sends no clicks, keys or window size.
  const [control, setControl] = useState(BrowserControl.UNSPECIFIED);
  const agentHas = control === BrowserControl.AGENT;
  // The agent's pages are out of a person's hands while it has the browser; a page's developer tools stay theirs.
  const locked = agentHas && !shownPage?.devtools;
  // Where the agent last put the mouse, in the page's CSS pixels, shown over the picture while it works.
  const [agentCursor, setAgentCursor] = useState<AgentCursor>();
  // The pointer's shape where the mouse last went on the page, as a CSS keyword; empty from a host before it.
  const [shape, setShape] = useState("");
  // The page's own dialog, which the headless browser cannot show: answered here instead.
  const [dialog, setDialog] = useState<PageDialog>();
  const [handing, setHanding] = useState(false);
  // The page's sound, off until turned on: a click is what lets a browser play it.
  const player = useRef<PcmPlayer>(undefined);
  const [sound, setSound] = useState(false);
  const toggleSound = () => {
    player.current?.close();
    player.current = sound ? undefined : new PcmPlayer();
    setSound(!sound);
  };
  useEffect(() => () => player.current?.close(), []);
  const hand = (to: BrowserControl) => {
    setHanding(true);
    link.browser
      .setBrowserControl({ threadId, control: to })
      .then((st) => setControl(st.control), showError)
      .finally(() => setHanding(false));
  };
  // The browser's window follows the panel, or stays the size of a desktop one.
  const [fit, setFit] = useState(readFit);
  const [area, setArea] = useState<{ width: number; height: number }>();
  // The page's viewport in CSS pixels, to aim input by.
  const viewport = useRef({ width: 0, height: 0 });
  const screen = useRef<HTMLDivElement>(null);
  const img = useRef<HTMLImageElement>(null);
  // Where keys are caught: put where the page was last clicked, so an input method shows its candidates there.
  const catcher = useRef<HTMLTextAreaElement>(null);
  const [caret, setCaret] = useState({ x: 0, y: 0 });
  const translate = useRef(translator());

  // The latest of what the dock says, read when the browser answers rather than when the call was made.
  const ties = useRef({ bound, taken, onBind, onGone, onPages, onOpened, driving, fresh });
  ties.current = { bound, taken, onBind, onGone, onPages, onOpened, driving, fresh };
  // A tab with no page takes one no tab shows, or opens one, once.
  const claiming = useRef(false);
  const refresh = useCallback(
    () =>
      link.browser.openBrowser({ threadId }).then(
        async (st) => {
          setError("");
          let pages = st.pages;
          const { bound, taken, onBind, onGone, onPages, driving, fresh } = ties.current;
          let mine = bound;
          if (mine && !pages.some((p) => p.id === mine)) return onGone();
          // Only the driver finds a tab its page, so watchers do not each open one.
          if (!mine && driving && !claiming.current) {
            claiming.current = true;
            mine = fresh ? undefined : pages.find((p) => !taken.includes(p.id))?.id;
            if (!mine) {
              const opened = await link.browser.navigate({ threadId, url: "about:blank", newPage: true });
              pages = opened.pages;
              mine = opened.opened;
            }
            if (mine) onBind(mine);
          }
          setPages(pages);
          setControl(st.control);
          if (mine) setPageId(mine);
          onPages(pages.map((p) => p.id));
        },
        (e) => setError(errorText(e)),
      ),
    [link, threadId],
  );
  useEffect(() => {
    // The agent opens and closes pages on its own: looked at again as the host tells of a change (listed), else now and
    // then, once the last look is answered. Out of sight it still looks, more slowly, so the dock's tabs keep following
    // the agent's pages.
    let timer: ReturnType<typeof setTimeout>;
    let live = true;
    const look = () => {
      void refresh().finally(() => {
        const seen = !document.hidden && !!screen.current?.getClientRects().length;
        if (live) timer = setTimeout(look, seen && !listed ? 3000 : 15000);
      });
    };
    look();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [refresh, listed]);

  // The space the page is shown in, settled: a resize mid-drag would restart the picture each step.
  useEffect(() => {
    const el = screen.current;
    if (!el) return;
    let timer: ReturnType<typeof setTimeout>;
    // The first size is taken at once, so the picture does not wait out a drag that never happened;
    // so is hiding (no size), to stop the picture, and the size it comes back with.
    let first = true;
    const observer = new ResizeObserver(() => {
      clearTimeout(timer);
      const take = () => setArea({ width: Math.floor(el.clientWidth), height: Math.floor(el.clientHeight) });
      if (!first && el.clientWidth) timer = setTimeout(take, 300);
      else {
        first = !el.clientWidth;
        take();
      }
    });
    observer.observe(el);
    return () => {
      clearTimeout(timer);
      observer.disconnect();
    };
  }, []);

  // Watch the chosen page at the window size wanted, coming back after the stream breaks.
  const { attempt, dropped, setDropped, reconnect, trying } = useReconnect();
  const pageShown = usePageShown();
  useEffect(() => {
    // Only while the panel is shown: behind another tab it has no size, and the picture is the costly part.
    if (!pageId || !area?.width || !pageShown) return;
    const size = fit ? area : desktop;
    const abort = new AbortController();
    let shown: string | undefined;
    void (async () => {
      while (!abort.signal.aborted) {
        const guard = stallGuard(abort.signal);
        try {
          const stream = link.browser.watchPage(
            // A watcher leaves the window at the driver's size, and everyone leaves it at the agent's while it works.
            { threadId, pageId, windowWidth: driving && !locked ? size.width : 0, windowHeight: driving && !locked ? size.height : 0, maxWidth: Math.round(area.width * devicePixelRatio), audio: sound },
            { signal: guard.signal },
          );
          for await (const frame of stream) {
            guard.heard();
            // Sound comes many times a second, and says nothing new of the rest.
            if (frame.audio) {
              player.current?.play(frame.audio);
              continue;
            }
            setDropped(false);
            setControl(frame.control);
            setAgentCursor(frame.agentCursor);
            setShape(frame.cursor);
            setDialog(frame.dialog);
            // One without a picture only says who has the browser now.
            if (frame.jpeg.length === 0) continue;
            viewport.current = { width: frame.viewportWidth, height: frame.viewportHeight };
            const next = URL.createObjectURL(new Blob([frame.jpeg as BlobPart], { type: "image/jpeg" }));
            setImage(next);
            if (shown) URL.revokeObjectURL(shown);
            shown = next;
            if (!editing.current) setAddress(frame.url);
            setHistory({ back: frame.canGoBack, forward: frame.canGoForward });
          }
        } catch {
          // Retried below.
        } finally {
          guard.stop();
        }
        if (abort.signal.aborted) break;
        setDropped(true);
        await link.settle(abort.signal);
        if (abort.signal.aborted) break;
        await refresh();
      }
    })();
    return () => {
      abort.abort();
      if (shown) URL.revokeObjectURL(shown);
      setDropped(false);
    };
  }, [link, threadId, pageId, refresh, fit, area, driving, locked, attempt, setDropped, pageShown, sound]);

  // On a touch screen the catcher raises no keyboard (inputMode none) until the host says a click left a text field
  // focused on the page, so a tap elsewhere does not cover the page with one.
  // shortcut: Safari raises no keyboard for a field already focused whose inputMode changes; the person taps again there.
  const [coarse] = useState(() => matchMedia("(pointer: coarse)").matches);
  const [typing, setTyping] = useState(false);
  // Inputs are separate calls; chained, they reach the page in the order they were made.
  const line = useRef<(event: PageInput) => Promise<unknown>>(undefined);
  line.current ??= inputLine<PageInput>(
    (event) =>
      ids.current.link.browser.input({ threadId: ids.current.threadId, pageId: ids.current.pageId, event }).then((res) => {
        if (res.editing !== undefined) setTyping(res.editing);
      }),
    // Only the latest position of a move counts; a scroll adds up.
    (a, b) =>
      a.case !== "mouse" || b.case !== "mouse" || a.value.type !== b.value.type
        ? undefined
        : b.value.type === "moved"
          ? b
          : b.value.type === "wheel"
            ? { case: "mouse", value: { ...b.value, deltaX: (a.value.deltaX ?? 0) + (b.value.deltaX ?? 0), deltaY: (a.value.deltaY ?? 0) + (b.value.deltaY ?? 0) } }
            : undefined,
    (e) => e.case === "mouse" && (e.value.type === "moved" || e.value.type === "wheel"),
  );
  // The line outlives renders; it posts to the page shown now.
  const ids = useRef({ link, threadId, pageId });
  ids.current = { link, threadId, pageId };
  const send = (event: PageInput) => (driving && !locked ? line.current!(event) : Promise.resolve());
  /** Passes what the catcher heard to the page, and says whether a key went. */
  const heard = (e: Heard) => {
    const out = translate.current(e);
    for (const i of out) void send(i);
    return out.some((i) => i.case === "key");
  };

  /** Where on the page a point of the picture is, in the page's CSS pixels. */
  const at = (e: { clientX: number; clientY: number }) => {
    const box = img.current!.getBoundingClientRect();
    return { x: ((e.clientX - box.left) / box.width) * viewport.current.width, y: ((e.clientY - box.top) / box.height) * viewport.current.height };
  };
  const mouse = (type: string, e: Pointer) => {
    const { x, y } = at(e);
    // A move with a button held is a drag, and says which button, as a real mouse does.
    const held = e.buttons & 1 ? "left" : e.buttons & 2 ? "right" : e.buttons & 4 ? "middle" : "";
    void send({ case: "mouse", value: { type, x, y, button: type === "moved" ? held : buttons[e.button], buttons: e.buttons, clicks: type === "moved" ? 0 : e.detail || 1, modifiers: modifierBits(e), deltaX: 0, deltaY: 0 } });
  };
  // Moves matter while a button is held, for dragging and selecting; otherwise a few are enough for hovering.
  const lastMove = useRef(0);
  const onMove = (e: Pointer) => {
    const now = performance.now();
    if (e.buttons === 0 && now - lastMove.current < 100) return;
    lastMove.current = now;
    mouse("moved", e);
  };
  const onWheel = (e: WheelEvent) => {
    const { x, y } = at(e);
    void send({ case: "mouse", value: { type: "wheel", x, y, button: "", clicks: 0, modifiers: modifierBits(e), deltaX: e.deltaX, deltaY: e.deltaY } });
  };
  // A finger: one that moves scrolls the page, as on a phone; one held still a moment drags, as a held mouse button
  // does; a tap clicks, through the mouse events the browser makes of it.
  const touch = useRef<Finger>(undefined);
  const finger = (t: { clientX: number; clientY: number }, buttons: number): Pointer => ({ clientX: t.clientX, clientY: t.clientY, button: 0, buttons, detail: 1, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false });
  const onTouchStart = (e: TouchEvent<HTMLImageElement>) => {
    clearTimeout(touch.current?.timer);
    touch.current = undefined;
    if (!driving || locked || e.touches.length !== 1) return;
    const t = e.touches[0];
    const held: Finger = { x: t.clientX, y: t.clientY, mode: "pending", timer: setTimeout(() => {
      if (touch.current?.mode !== "pending") return;
      touch.current.mode = "drag";
      mouse("pressed", finger({ clientX: touch.current.x, clientY: touch.current.y }, 1));
      navigator.vibrate?.(10);
    }, 400) };
    touch.current = held;
  };
  const onTouchMove = (e: TouchEvent<HTMLImageElement>) => {
    const s = touch.current;
    const t = e.touches[0];
    if (!s || !t) return;
    const dx = t.clientX - s.x;
    const dy = t.clientY - s.y;
    if (s.mode === "pending" && Math.hypot(dx, dy) > 8) {
      clearTimeout(s.timer);
      s.mode = "scroll";
    }
    if (s.mode === "scroll") {
      // The page moves with the finger: a drag down scrolls up, in the page's own pixels.
      const scale = viewport.current.width / (img.current?.clientWidth || 1);
      const { x, y } = at(t);
      void send({ case: "mouse", value: { type: "wheel", x, y, button: "", clicks: 0, modifiers: 0, deltaX: -dx * scale, deltaY: -dy * scale } });
      s.x = t.clientX;
      s.y = t.clientY;
    } else if (s.mode === "drag") {
      s.x = t.clientX;
      s.y = t.clientY;
      mouse("moved", finger(t, 1));
    }
  };
  const onTouchEnd = (e: TouchEvent<HTMLImageElement>) => {
    const s = touch.current;
    touch.current = undefined;
    if (!s) return;
    clearTimeout(s.timer);
    // A tap goes on to the mouse events the browser makes of it; a scroll or drag is not also a click.
    if (s.mode === "pending") return;
    e.preventDefault();
    if (s.mode === "drag") mouse("released", finger({ clientX: s.x, clientY: s.y }, 0));
  };
  const onPress = (e: MouseEvent<HTMLImageElement>) => {
    // Keep the keys with the catcher, and move it to where the page was clicked.
    e.preventDefault();
    const box = screen.current!.getBoundingClientRect();
    setCaret({ x: e.clientX - box.left, y: e.clientY - box.top });
    catcher.current?.focus();
    mouse("pressed", e);
    // Until the button comes up, the drag is followed wherever the pointer goes, off the picture too, and its release is
    // not lost there.
    const move = (m: globalThis.MouseEvent) => m.target !== img.current && onMove(m);
    const up = (u: globalThis.MouseEvent) => {
      window.removeEventListener("mousemove", move);
      window.removeEventListener("mouseup", up, true);
      mouse("released", u);
    };
    window.addEventListener("mousemove", move);
    window.addEventListener("mouseup", up, true);
  };

  const [navigating, setNavigating] = useState(false);
  const go = (request: { url?: string; action?: string; newPage?: boolean }) => {
    setNavigating(true);
    return link.browser
      .navigate({ threadId, pageId: request.newPage ? "" : pageId, url: request.url ?? "", action: request.action ?? "", newPage: request.newPage ?? false })
      .then((st) => {
        setPages(st.pages);
        if (request.newPage) setPageId(st.pages.at(-1)?.id ?? "");
      }, showError)
      .finally(() => setNavigating(false));
  };
  // Chrome's own developer tools for this page, in a page of their own: the dock gives it a tab, as it does one
  // the agent opened, and this one, asked for, is brought to the front.
  const openDevTools = () =>
    void link.browser.navigate({ threadId, pageId, action: "devtools" }).then((st) => refresh().then(() => ties.current.onOpened(st.opened)), showError);
  const submit = () => {
    // A bare address is https, except on this machine or a local network, where dev servers speak plain http.
    const local = /^(localhost|\[[0-9a-f:]+\]|\d{1,3}(\.\d{1,3}){3})(:\d+)?(\/|$)/i.test(address);
    const url = /^[a-z][a-z0-9+.-]*:\/\//i.test(address) || address.startsWith("about:") ? address : `${local ? "http" : "https"}://${address}`;
    editing.current = false;
    void go({ url });
  };
  const toggleFit = () =>
    setFit((now) => {
      try {
        localStorage.setItem(FIT_KEY, now ? "desktop" : "fit");
      } catch {
        // Remembered for this panel only.
      }
      return !now;
    });

  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex h-12 shrink-0 items-center gap-1 border-b px-2">
        {/* A watcher sees the controls but cannot use them until they take over. */}
        <fieldset disabled={!driving || locked} className="contents">
        <Button size="icon-sm" variant="ghost" aria-label={t("browser.back")} title={t("browser.back")} disabled={history.back === false} onClick={() => void go({ action: "back" })}>
          <ArrowLeftIcon />
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label={t("browser.forward")} title={t("browser.forward")} disabled={history.forward === false} onClick={() => void go({ action: "forward" })}>
          <ArrowRightIcon />
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label={t("browser.reload")} title={t("browser.reload")} onClick={() => void go({ action: "reload" })}>
          {navigating ? <Spinner /> : <RotateCwIcon />}
        </Button>
        <form
          className="min-w-0 flex-1"
          onSubmit={(e) => {
            e.preventDefault();
            submit();
          }}
        >
          <Input
            className="h-8 font-mono text-xs"
            value={address}
            aria-label={t("browser.address")}
            placeholder={t("browser.addressHint")}
            onFocus={(e) => ((editing.current = true), e.currentTarget.select())}
            onBlur={() => (editing.current = false)}
            onChange={(e) => setAddress(e.target.value)}
          />
        </form>
        </fieldset>
        {/* A watcher hears the page too. */}
        <Button size="icon-sm" variant="ghost" aria-label={t(sound ? "browser.mute" : "browser.unmute")} title={t(sound ? "browser.mute" : "browser.unmute")} aria-pressed={sound} onClick={toggleSound}>
          {sound ? <Volume2Icon /> : <VolumeXIcon />}
        </Button>
        {/* How the page is shown, out of the way of the address: more ways go here as they come. Past the
            fieldset: a page's developer tools are opened while the agent has the browser too. */}
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" disabled={!driving} aria-label={t("browser.more")} title={t("browser.more")} />}>
            <MoreHorizontalIcon />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-auto whitespace-nowrap">
            <DropdownMenuCheckboxItem checked={!fit} disabled={locked} onCheckedChange={toggleFit}>
              <MonitorIcon />
              {t("browser.desktopView")}
            </DropdownMenuCheckboxItem>
            <DropdownMenuItem disabled={!pageId} onClick={openDevTools}>
              <CodeXmlIcon />
              {t("browser.devtools")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </header>
      {/* Who has the browser, and the way to take it from the agent or give it back. */}
      {control !== BrowserControl.UNSPECIFIED && (
        <div role="status" className="bg-muted/60 flex h-9 shrink-0 items-center gap-2 border-b px-3 text-xs">
          {agentHas ? <WorkingIcon className="text-primary size-3.5" /> : <HandIcon className="size-3.5 shrink-0" />}
          <span className="min-w-0 flex-1 truncate">{t(agentHas ? "browser.agentUsing" : "browser.youHaveControl")}</span>
          {driving && (
            <Button size="xs" variant={agentHas ? "default" : "outline"} disabled={handing} onClick={() => hand(agentHas ? BrowserControl.USER : BrowserControl.UNSPECIFIED)}>
              {t(agentHas ? "browser.takeControl" : "browser.giveControl")}
            </Button>
          )}
        </div>
      )}
      <div ref={screen} className="bg-muted/40 relative flex min-h-0 flex-1 items-start justify-center overflow-hidden">
        {error ? (
          <p className="text-destructive m-auto max-w-sm p-4 text-center text-sm">{error}</p>
        ) : !image ? (
          <Spinner className="m-auto" />
        ) : (
          // The page itself is not here, only its picture; the mouse acts on it here, and keys go to the catcher.
          <img
            ref={img}
            src={image}
            alt={t("browser.screen")}
            draggable={false}
            className="block max-h-full max-w-full cursor-default touch-none object-contain select-none [-webkit-touch-callout:none]"
            // The person's pointer over the picture takes the shape the page gives it there, while it is theirs to use.
            style={driving && !locked && shape ? { cursor: shape } : undefined}
            title={locked ? t("browser.agentUsing") : driving ? undefined : t("drive.spectating")}
            onMouseDown={(e) => driving && !locked && onPress(e)}
            onMouseMove={onMove}
            onTouchStart={onTouchStart}
            onTouchMove={onTouchMove}
            onTouchEnd={onTouchEnd}
            onTouchCancel={onTouchEnd}
            onWheel={onWheel}
            onContextMenu={(e) => e.preventDefault()}
          />
        )}
        {/* The agent's mouse, where it last put it on the page: placed over the picture as the picture is scaled. */}
        {agentHas && agentCursor && image && img.current && viewport.current.width > 0 && (
          <div
            aria-hidden
            className="pointer-events-none absolute z-10 transition-[left,top] duration-150 ease-out"
            style={{
              left: img.current.offsetLeft + (agentCursor.x / viewport.current.width) * img.current.clientWidth,
              top: img.current.offsetTop + (agentCursor.y / viewport.current.height) * img.current.clientHeight,
            }}
          >
            {agentCursor.pressed && <span className="bg-primary/30 absolute -top-3 -left-3 size-6 animate-ping rounded-full" />}
            <AgentShape shape={shape} />
          </div>
        )}
        {dropped && !error && <ReconnectCard onReconnect={reconnect} trying={trying} />}
        {dialog && (
          <PageDialogCard
            key={`${dialog.type}:${dialog.message}`}
            dialog={dialog}
            disabled={locked}
            answer={(accept, promptText) => link.browser.answerDialog({ threadId, pageId, accept, promptText }).then(() => setDialog(undefined), showError)}
          />
        )}
        <textarea
          ref={catcher}
          aria-label={t("browser.keyboard")}
          inputMode={coarse && !typing ? "none" : undefined}
          autoCapitalize="off"
          autoComplete="off"
          autoCorrect="off"
          spellCheck={false}
          className="pointer-events-none absolute h-5 w-px resize-none overflow-hidden border-0 p-0 opacity-0"
          style={{ left: caret.x, top: caret.y }}
          onKeyDown={(e) => {
            if (heard({ type: "keydown", key: e.key, code: e.code, keyCode: e.keyCode, isComposing: e.nativeEvent.isComposing, altKey: e.altKey, ctrlKey: e.ctrlKey, metaKey: e.metaKey, shiftKey: e.shiftKey })) e.preventDefault();
          }}
          onKeyUp={(e) => {
            heard({ type: "keyup", key: e.key, code: e.code, keyCode: e.keyCode, isComposing: e.nativeEvent.isComposing, altKey: e.altKey, ctrlKey: e.ctrlKey, metaKey: e.metaKey, shiftKey: e.shiftKey });
          }}
          onCompositionUpdate={(e) => heard({ type: "compositionupdate", data: e.data })}
          onCompositionEnd={(e) => {
            heard({ type: "compositionend", data: e.data });
            e.currentTarget.value = "";
          }}
          onInput={(e) => {
            const input = e.nativeEvent as InputEvent;
            heard({ type: "input", inputType: input.inputType, data: input.data, isComposing: input.isComposing });
            // What was typed is on the page now; the catcher only holds what is still being composed.
            if (!input.isComposing) e.currentTarget.value = "";
          }}
          onPaste={(e) => {
            e.preventDefault();
            void send({ case: "text", value: e.clipboardData.getData("text") });
          }}
        />
      </div>
    </div>
  );
}

/** The agent's mouse in the pointer's shape, its point where the mouse is. */
function AgentShape({ shape }: { shape: string }) {
  if (shape === "none") return null;
  const [Icon, at] = SHAPES[shape] ?? [MousePointer2Icon, "tip"];
  const place = { tip: "fill-primary text-primary-foreground -translate-x-0.5 -translate-y-0.5", finger: "text-primary -translate-x-[7px] -translate-y-px", middle: "text-primary -translate-x-1/2 -translate-y-1/2" };
  return <Icon className={`size-5 drop-shadow ${place[at]}`} />;
}

/** A page's alert, confirm, prompt or leave-the-page question, over its picture, as the browser would show it. */
function PageDialogCard({ dialog, disabled, answer }: { dialog: PageDialog; disabled: boolean; answer: (accept: boolean, promptText: string) => Promise<unknown> }) {
  const { t } = useI18n();
  const [text, setText] = useState(dialog.defaultPrompt);
  const [busy, setBusy] = useState(false);
  const reply = (accept: boolean) => {
    setBusy(true);
    void answer(accept, text).finally(() => setBusy(false));
  };
  const leaving = dialog.type === "beforeunload";
  // A passkey request the browser would ask about, which nothing shows headless: the one way out is to cancel.
  const passkey = dialog.type === "passkey";
  return (
    <div className="absolute inset-0 z-20 flex items-center justify-center bg-black/30 p-4">
      <form
        role="alertdialog"
        aria-label={t("browser.dialogTitle")}
        className="bg-popover text-popover-foreground grid w-full max-w-sm gap-3 rounded-xl border p-4 shadow-lg"
        onSubmit={(e) => {
          e.preventDefault();
          reply(true);
        }}
      >
        <p className="text-muted-foreground text-xs font-medium">{t("browser.dialogTitle")}</p>
        {passkey && <p className="text-sm">{t("browser.dialogPasskey")}</p>}
        {dialog.message && <p className="max-h-60 overflow-y-auto text-sm whitespace-pre-wrap">{dialog.message}</p>}
        {dialog.type === "prompt" && <Input autoFocus value={text} onChange={(e) => setText(e.target.value)} />}
        <div className="flex justify-end gap-2">
          {dialog.type !== "alert" && !passkey && (
            <Button type="button" variant="outline" disabled={disabled || busy} onClick={() => reply(false)}>
              {t(leaving ? "browser.dialogStay" : "browser.dialogCancel")}
            </Button>
          )}
          <Button type="submit" autoFocus={dialog.type !== "prompt"} disabled={disabled || busy}>
            {busy && <Spinner data-icon="inline-start" />}
            {t(leaving ? "browser.dialogLeave" : passkey ? "browser.dialogCancel" : "browser.dialogOk")}
          </Button>
        </div>
      </form>
    </div>
  );
}
