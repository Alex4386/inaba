import type { DockviewApi, SerializedDockview } from "dockview-react";
import { type ComponentType, createContext, type ReactNode, useCallback, useContext, useRef, useState, useSyncExternalStore } from "react";
import type { TabMenuItem } from "@/lib/in-tab";
import { foldPopouts, type Layout, ofThread, popoutsOf, toGroup } from "@/lib/dock";
import { addressOf, isSurface, newTabId, type Surface, surfaceOf, type TabId, tabOf, THREAD_TAB, threadOf } from "@/lib/tabs";

/** What a tab's page says of itself, for its tab. */
export type TabFace = { title?: string; icon?: ComponentType<{ className?: string }> };

/** A thread's part in the group's tab bars, as its ThreadView says it; or a project's new thread page's, by its address. */
export type ThreadPart = {
  name: string;
  /** Its conversation's tab says it is at work, or failed. */
  state?: "working" | "failed";
  /** The surfaces it offers. */
  available: Surface[];
  /** Whether this browser drives it: only then are its tabs opened, moved and closed here. */
  driving: boolean;
  /** Its agent is at work in its browser. */
  agentBrowsing: boolean;
};

/** What a thread draws in the tab bars: its … menu, its view's toggles above that, and who else has it open. */
export type ThreadBar = { menu?: ReactNode; view?: ReactNode; people?: ReactNode };

/** The threads' ThreadBars, read by the bars alone: a thread sets its own at each draw, which must not draw it again. */
function barStore() {
  const bars = new Map<string, ThreadBar>();
  const subs = new Set<() => void>();
  return {
    set: (thread: string, bar: ThreadBar) => (bars.set(thread, bar), subs.forEach((f) => f())),
    get: (thread: string) => bars.get(thread),
    subscribe: (f: () => void) => (subs.add(f), () => void subs.delete(f)),
  };
}

/**
 * What a tab is drawn in. The browser forgets where its parts are scrolled to each time it leaves the page, moved or
 * behind another tab, so it keeps that itself and scrolls them back as it returns.
 */
function tabNode() {
  if (!customElements.get("inaba-tab"))
    customElements.define(
      "inaba-tab",
      class extends HTMLElement {
        at = new Map<Element, [left: number, top: number]>();
        constructor() {
          super();
          this.addEventListener("scroll", (e) => e.target instanceof Element && this.at.set(e.target, [e.target.scrollLeft, e.target.scrollTop]), { capture: true, passive: true });
        }
        connectedCallback() {
          for (const [el, [left, top]] of this.at) {
            if (this.contains(el)) el.scrollTo({ left, top, behavior: "instant" });
            else this.at.delete(el);
          }
        }
      },
    );
  return document.createElement("inaba-tab");
}

const same = (a: ThreadPart | undefined, b: ThreadPart) => !!a && a.name === b.name && a.state === b.state && a.driving === b.driving && a.agentBrowsing === b.agentBrowsing && a.available.join() === b.available.join();
const without = <T,>(of: Record<string, T>, keys: string[]) => Object.fromEntries(Object.entries(of).filter(([k]) => !keys.includes(k))) as Record<string, T>;
const inGrid = (g: { api: { location: { type: string } } }) => g.api.location.type === "grid";

/**
 * The tabs and splits that fill the page beside the sidebar. A tab is a thread's (its conversation, or a surface of
 * it), or an address on the host (projects/{id}, terminals/{id}); the group itself is of no thread.
 */
export function usePaneGroup({ mobile, onClosed }: { mobile: boolean; /** Told the tabs closed for good, to end what they show. */ onClosed: (tabs: TabId[], pages: Record<TabId, string>) => void }) {
  const api = useRef<DockviewApi>(undefined);
  // Bumped at each change, so what reads the dock draws again and each thread keeps its part.
  const [rev, setRev] = useState(0);
  const [tabs, setTabs] = useState<TabId[]>([]);
  // Out of the group, what they show kept: This Thread's Tabs brings them back.
  const [hidden, setHidden] = useState<TabId[]>([]);
  // The page or device each browser or devices tab shows.
  const [pages, setPages] = useState<Record<TabId, string>>({});
  const [faces, setFaces] = useState<Record<TabId, TabFace>>({});
  const [parts, setParts] = useState<Record<string, ThreadPart>>({});
  const [slots, setSlots] = useState<Record<TabId, HTMLElement | null>>({});
  // As they are now, for answers that come between renders.
  const now = useRef({ hidden, pages });
  now.current = { hidden, pages };
  // Files tabs with unsaved edits: taking one out loses them, so that asks first.
  const unsaved = useRef(new Set<TabId>());
  const [discarding, setDiscarding] = useState<() => void>();
  const guard = (list: TabId[], go: () => void) => {
    if (!list.some((x) => unsaved.current.has(x))) return go();
    setDiscarding(() => () => {
      for (const x of list) unsaved.current.delete(x);
      go();
    });
  };

  // Each tab is drawn once, into a node of its own the dock only shows, so moving it never draws it again.
  const nodes = useRef(new Map<TabId, HTMLElement>());
  const nodeOf = useCallback((tab: TabId) => {
    let node = nodes.current.get(tab);
    if (!node) {
      node = tabNode();
      node.className = "relative flex h-full w-full min-h-0 min-w-0 flex-col";
      nodes.current.set(tab, node);
    }
    return node;
  }, []);
  const setSlot = useCallback((tab: TabId, el: HTMLElement | null) => setSlots((s) => (s[tab] === el ? s : { ...s, [tab]: el })), []);
  const setFace = useCallback((tab: TabId, face: TabFace) => setFaces((f) => (f[tab]?.title === face.title && f[tab]?.icon === face.icon ? f : { ...f, [tab]: face })), []);
  const setPart = useCallback((thread: string, part: ThreadPart | undefined) => setParts((p) => (!part ? without(p, [thread]) : same(p[thread], part) ? p : { ...p, [thread]: part })), []);
  const [bars] = useState(barStore);
  const menus = useRef(new Map<TabId, TabMenuItem[]>());

  const open = () => api.current?.panels.map((p) => p.id) ?? [];
  const taken = () => [...open(), ...now.current.hidden];
  const show = (tab: TabId) => {
    const panel = api.current?.getPanel(tab);
    if (!panel) return false;
    if (!panel.group.api.isVisible) panel.group.api.setVisible(true);
    panel.api.setActive();
    return true;
  };
  // Wider than a phone, a surface opens to its conversation's right (or its new thread page's), in a group there, made if none is.
  const beside = (page: TabId | undefined) => {
    const dock = api.current!;
    const own = page ? dock.getPanel(page)?.group : undefined;
    if (mobile || !own || !inGrid(own)) return (dock.activeGroup && inGrid(dock.activeGroup) ? dock.activeGroup : undefined) ?? dock.groups.find(inGrid) ?? dock.addGroup();
    const edge = own.element.getBoundingClientRect().right;
    const right = dock.groups.filter((g) => g !== own && inGrid(g) && g.element.getBoundingClientRect().left >= edge - 1);
    return right.find((g) => g === dock.activeGroup) ?? right[0] ?? dock.addGroup({ referenceGroup: own, direction: "right" });
  };
  const placeFor = (tab: TabId, into?: string) => {
    const dock = api.current!;
    const thread = threadOf(tab);
    const asked = into ? dock.groups.find((g) => g.id === into) : undefined;
    // A conversation, or a page of the host, goes where it is asked for, else among its like: the group in front if it
    // has any, never beside a thread's files or terminal for want of looking.
    const page = (x: TabId) => !isSurface(x);
    if (page(tab)) {
      const like = dock.groups.filter((g) => inGrid(g) && g.panels.some((p) => page(p.id)));
      // Only surfaces there: a conversation goes to the left of its own, as they open to its right.
      const own = thread && !mobile ? dock.groups.find((g) => inGrid(g) && g.panels.some((p) => threadOf(p.id) === thread)) : undefined;
      return asked ?? like.find((g) => g === dock.activeGroup) ?? like[0] ?? (own ? dock.addGroup({ referenceGroup: own, direction: "left" }) : beside(undefined));
    }
    const kin = dock.panels.find((p) => isSurface(p.id) && addressOf(p.id) === addressOf(tab) && surfaceOf(p.id) === surfaceOf(tab) && inGrid(p.group))?.group;
    const to = asked ?? kin;
    // A surface never takes its conversation's place.
    const its = tabOf(addressOf(tab));
    return to && (mobile || !to.panels.some((p) => p.id === its)) ? to : beside(its);
  };
  /** Brings a tab to the front, opening it, or taking it back from the hidden ones, if it is not there. */
  const openTab = (tab: TabId, { into, behind = false }: { into?: string; /** Behind the tab in front. */ behind?: boolean } = {}) => {
    if (!api.current || (!behind && show(tab)) || api.current.getPanel(tab)) return;
    api.current.addPanel({ id: tab, component: "pane", position: { referenceGroup: placeFor(tab, into) }, inactive: behind });
  };
  const openSurface = (owner: string, surface: Surface, at?: { into?: string; behind?: boolean }) => {
    const tab = newTabId(surface, taken(), owner);
    openTab(tab, at);
    return tab;
  };
  const take = (list: TabId[]) => list.forEach((tab) => api.current?.getPanel(tab)?.api.close());
  const hide = (list: TabId[]) =>
    guard(list, () => {
      // A tab of no thread has no list to come back from: it closes.
      const kept = list.filter(threadOf);
      now.current.hidden = [...new Set([...now.current.hidden, ...kept])];
      setHidden(now.current.hidden);
      take(list);
    });
  /** Leaves a thread's tabs alone in the group: other threads' are hidden, and the host's own pages closed. */
  const hideOthers = (thread: string) => hide(open().filter((x) => threadOf(x) !== thread));
  const close = (list: TabId[]) =>
    guard(list, () => {
      // A conversation is the thread itself, never ended by its tab: it is hidden while other tabs of the thread stay.
      const stays = list.filter((x) => x === THREAD_TAB + threadOf(x) && open().some((o) => !list.includes(o) && threadOf(o) === threadOf(x)));
      now.current.hidden = [...now.current.hidden.filter((x) => !list.includes(x)), ...stays];
      setHidden(now.current.hidden);
      take(list);
      onClosed(list.filter((x) => x !== THREAD_TAB + threadOf(x)), now.current.pages);
      setPages((p) => without(p, list));
    });

  /** Ties a browser or devices tab to the page or device it shows. */
  const bind = (tab: TabId, page: string) => {
    now.current.pages = { ...now.current.pages, [tab]: page };
    setPages((p) => ({ ...p, [tab]: page }));
  };
  /** Takes out a tab whose page is gone by itself. */
  const gone = (tab: TabId) => {
    take([tab]);
    setPages((p) => without(p, [tab]));
  };

  /** The group as it is, to be kept. */
  const layout = (): Layout | undefined => {
    if (!api.current) return undefined;
    const dock = structuredClone(api.current.toJSON()) as SerializedDockview;
    // A phone's one group filling the screen is its own: everyone else keeps the split.
    delete (dock.grid as { maximizedNode?: unknown }).maximizedNode;
    dock.panels = Object.fromEntries(Object.keys(dock.panels).map((id) => [id, { id, contentComponent: "pane" }]));
    return { dock, pages: now.current.pages, popouts: popoutsOf(dock), hidden: now.current.hidden.filter((x) => !dock.panels[x]) };
  };
  /** Lays a kept group out, with a tab in front: the group kept as active may be gone, as one in a window of its own is. */
  const lay = (dock: DockviewApi, kept: SerializedDockview, reuseExistingPanels = false) => {
    try {
      dock.fromJSON(kept, { reuseExistingPanels });
    } catch {
      // A layout this version cannot lay out leaves the screen as it is.
      return false;
    }
    if (!dock.activePanel) dock.groups.find(inGrid)?.activePanel?.api.setActive();
    return true;
  };
  /**
   * Lays out a thread's own tabs as the thread keeps them. Alone in the group, as they were; beside others' tabs, its
   * conversation joins them and its other tabs wait in This Thread's Tabs.
   */
  const place = (thread: string, saved: Layout) => {
    const dock = api.current;
    const its = toGroup(saved, thread);
    // A tab's own window has no dock, but shows the tab's page.
    if (!dock) return setPages(its.pages);
    const talk = THREAD_TAB + thread;
    const talking = open().includes(talk);
    const alone = open().every((x) => threadOf(x) === thread);
    if (alone && Object.keys(its.dock.panels).length) lay(dock, foldPopouts(its.dock), true);
    // Opened, a thread shows its conversation, hidden when it was last kept or not.
    if (talking && !dock.getPanel(talk)) openTab(talk);
    const away = [...its.hidden, ...Object.keys(its.dock.panels)].filter((x) => !dock.getPanel(x));
    now.current = {
      hidden: [...now.current.hidden.filter((x) => threadOf(x) !== thread), ...new Set(away)],
      pages: { ...without(now.current.pages, Object.keys(now.current.pages).filter((x) => threadOf(x) === thread)), ...its.pages },
    };
    setHidden(now.current.hidden);
    setPages(now.current.pages);
  };
  /** What a thread keeps of the group: its own tabs alone. Nothing while it has none here. */
  const partOf = (thread: string) => {
    const all = layout();
    const its = all && ofThread(all, thread);
    return its && Object.keys(its.dock.panels).length ? its : undefined;
  };

  /** A thread's tabs, its conversation first, those hidden last. */
  const tabsOf = (thread: string) => {
    const shown = open();
    const mine = [...shown, ...hidden.filter((x) => !shown.includes(x))].filter((x) => threadOf(x) === thread);
    return mine.sort((a, b) => Number(b === THREAD_TAB + thread) - Number(a === THREAD_TAB + thread)).map((tab) => ({ tab, on: shown.includes(tab) }));
  };

  /** Whether any of a thread's tabs shows, not only waits behind another. One with no tab yet is about to. */
  const showing = (thread: string) => {
    const its = api.current?.panels.filter((p) => threadOf(p.id) === thread) ?? [];
    return its.length === 0 || its.some((p) => p.api.isVisible);
  };

  /** Takes out all of a thread that has ended, its hidden tabs too. */
  const forget = (thread: string) => {
    now.current.hidden = now.current.hidden.filter((x) => threadOf(x) !== thread);
    setHidden(now.current.hidden);
    take(open().filter((x) => threadOf(x) === thread));
  };
  /** Lays out a whole group as this browser last had it. */
  const restore = (was: Layout) => {
    if (!api.current || !lay(api.current, was.dock)) return;
    now.current = { hidden: was.hidden, pages: was.pages };
    setHidden(was.hidden);
    setPages(was.pages);
  };

  /** Follows the dock once it is made. */
  const ready = (dock: DockviewApi) => {
    api.current = dock;
    const changed = () => {
      setTabs((was) => (was.join() === open().join() ? was : open()));
      setRev((n) => n + 1);
    };
    dock.onDidAddPanel((p) => {
      now.current.hidden = now.current.hidden.filter((x) => x !== p.id);
      setHidden(now.current.hidden);
      changed();
    });
    dock.onDidRemovePanel((p) => {
      unsaved.current.delete(p.id);
      changed();
    });
    dock.onDidLayoutChange(changed);
    dock.onDidActivePanelChange(changed);
    dock.onDidPopoutGroupSizeChange(changed);
    changed();
  };
  // Above the tabs, where what is in front says it is watched, not driven.
  const [strip, setStrip] = useState<HTMLDivElement | null>(null);
  const front = api.current?.activePanel?.id;
  return { front, strip, setStrip, forget, restore, api, rev, tabs, hidden, pages, setPages, now, faces, setFace, parts, setPart, bars, slots, setSlot, menus, nodeOf, unsaved, discarding, setDiscarding, taken, show, openTab, openSurface, bind, gone, hide, hideOthers, close, layout, place, partOf, tabsOf, showing, ready, mobile };
}

export type PaneGroupState = ReturnType<typeof usePaneGroup>;
const PaneGroupContext = createContext<PaneGroupState | undefined>(undefined);
export const PaneGroupProvider = PaneGroupContext.Provider;
/** The pane group a view is drawn in. */
export const usePanes = () => useContext(PaneGroupContext)!;
/** A thread's part of the tab bars, as it last drew it. */
export const useThreadBar = (bars: PaneGroupState["bars"], thread: string) => useSyncExternalStore(bars.subscribe, () => bars.get(thread));
