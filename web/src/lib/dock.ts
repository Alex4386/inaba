import type { SerializedDockview, SerializedGridObject } from "dockview-react";
import { type Docks, localOf, oneChanges, type TabId, THREAD_TAB, threadOf } from "@/lib/tabs";

/**
 * The thread's screen as it is shared through the host (Thread.layout): dockview's layout, the page or device each
 * browser or devices tab shows, the tabs the driver uses in windows of their own and how big those are, the tabs
 * hidden from the dock (kept, unchecked in Open Tabs), and who drives.
 * popouts is derived from dock's popoutGroups by popoutsOf, for whoever cannot read dockview's format (Go's
 * rules.PoppedOut, and through it the apps); nothing else reads it back into a dock.
 */
export type Layout = { dock: SerializedDockview; pages: Record<TabId, string>; popouts: Popouts; hidden: TabId[]; driver?: string };
/** A popped-out tab's window: its inner size in CSS pixels. */
export type Popouts = Record<TabId, { width: number; height: number }>;

/** The conversation's panel and group: in the middle, never closed, never popped out. */
export const CONVERSATION = "conversation";
export const MAIN_GROUP = "main";
/**
 * The two groups beside and below the conversation: the docks of before. Their ids name them; tabs move freely between
 * them and any other group split off around them.
 */
export const EDGES = ["right", "bottom"] as const;
export type Edge = (typeof EDGES)[number];

/** A group as dockview writes it: its tabs and the one in front. */
type GroupPanelViewState = NonNullable<NonNullable<SerializedDockview["popoutGroups"]>[number]["data"]>;
type Leaf = SerializedGridObject<GroupPanelViewState>;

/** A layout from the host, in this build's shape: one from before dockview becomes the same docks as groups. Undefined when it cannot be read. */
export function readLayout(json: string): Layout | undefined {
  let raw: unknown;
  try {
    raw = JSON.parse(json);
  } catch {
    return undefined;
  }
  if (!isRecord(raw)) return undefined;
  const { dock, pages, popouts, hidden, driver, ...old } = raw as Record<string, unknown>;
  const base = {
    pages: isRecord(pages) ? (pages as Record<TabId, string>) : {},
    popouts: isRecord(popouts) ? (popouts as Popouts) : {},
    hidden: Array.isArray(hidden) ? hidden.filter((x): x is string => typeof x === "string") : [],
    driver: typeof driver === "string" ? driver : undefined,
  };
  if (dock !== undefined) {
    const d = dock as SerializedDockview;
    return isRecord(d) && isRecord(d.grid) && isRecord(d.grid.root) && isRecord(d.panels) ? { ...base, dock: d } : undefined;
  }
  // From before dockview: { right, bottom } docks, each { open, tabs, active }. A key this build does not know is ignored.
  const docks = Object.fromEntries(EDGES.map((e) => {
    const d = old[e] as { open?: unknown; tabs?: unknown; active?: unknown } | undefined;
    const tabs = Array.isArray(d?.tabs) ? d.tabs.filter((x): x is string => typeof x === "string") : [];
    return [e, { open: d?.open === true, tabs, active: typeof d?.active === "string" ? d.active : undefined }];
  })) as Docks<Edge>;
  // A layout saved when the changes panel could open twice keeps only its first.
  return { ...base, popouts: {}, dock: dockOf(oneChanges(docks)) };
}

/** A dock with the conversation in the middle, these tabs beside and below it, and each dock shown if open. */
export function dockOf(docks: Docks<Edge>): SerializedDockview {
  const panels: SerializedDockview["panels"] = { [CONVERSATION]: { id: CONVERSATION, contentComponent: CONVERSATION } };
  for (const e of EDGES) for (const tab of docks[e].tabs) panels[tab] = { id: tab, contentComponent: "pane" };
  const leaf = (e: Edge, size: number): Leaf => {
    const { open, tabs, active } = docks[e];
    return { type: "leaf", data: { id: e, views: tabs, activeView: active && tabs.includes(active) ? active : tabs.at(-1) }, size, ...(!open && { visible: false }) };
  };
  return {
    grid: {
      root: { type: "branch", size: 1000, data: [{ type: "branch", size: 600, data: [{ type: "leaf", data: mainGroup(), size: 650 }, leaf("bottom", 350)] }, leaf("right", 400)] },
      width: 1000,
      height: 1000,
      orientation: "HORIZONTAL" as SerializedDockview["grid"]["orientation"],
    },
    panels,
    activeGroup: MAIN_GROUP,
  };
}

/** The conversation's group: no header, and nothing dropped into it, only beside it. */
export const mainGroup = (): GroupPanelViewState => ({ id: MAIN_GROUP, views: [CONVERSATION], activeView: CONVERSATION });

/** Every popped-out tab of a dock, with its window's size. */
export function popoutsOf(dock: SerializedDockview): Popouts {
  const out: Popouts = {};
  for (const p of dock.popoutGroups ?? []) {
    for (const tab of viewsOf(p)) out[tab] = { width: Math.round(p.position?.width ?? 0), height: Math.round(p.position?.height ?? 0) };
  }
  return out;
}

/**
 * A dock with every popped-out tab back in the group it left, shown, and no windows: no browser opens a window from a
 * saved layout, the driver's own after a reload included, as nobody asked for it there (and browsers block it).
 * One whose group is gone goes to the right edge group.
 */
export function foldPopouts(dock: SerializedDockview): SerializedDockview {
  if (!dock.popoutGroups?.length) return dock;
  const next: SerializedDockview = structuredClone({ ...dock, popoutGroups: undefined });
  delete next.popoutGroups;
  for (const p of dock.popoutGroups) {
    const views = viewsOf(p).filter((v) => next.panels[v]);
    const into = (p.gridReferenceGroup && findGroup(next, p.gridReferenceGroup)) || rightGroup(next);
    into.views = [...into.views.filter((v) => !views.includes(v)), ...views];
    into.activeView ??= views[0];
  }
  return next;
}

/**
 * A thread's saved layout as a pane group has it: each tab named with its thread. Tabs that are not the thread's own,
 * which layouts from before pane groups could hold, are left out.
 */
export const toGroup = (l: Layout, thread: string): Layout =>
  renamed(l, (tab) => (tab === CONVERSATION ? THREAD_TAB + thread : threadOf(tab) || !SURFACE_TAB.test(tab) ? undefined : `${tab}@${thread}`));

/** What a thread keeps of a pane group: its own tabs alone, named as its layout names them, where the group has them. */
export const ofThread = (l: Layout, thread: string): Layout =>
  renamed(l, (tab) => (threadOf(tab) !== thread ? undefined : tab === THREAD_TAB + thread ? CONVERSATION : localOf(tab)));

// A thread's own surface, as shell-2; the tabs of no thread had other names (hostterm-, newthread-, page-).
const SURFACE_TAB = /^(?!hostterm-|newthread-|page-)[a-z]+-\d+$/;

/** A layout with each tab renamed, those given no name left out, and the groups that leaves empty gone. */
function renamed(l: Layout, name: (tab: TabId) => TabId | undefined): Layout {
  const names = (tabs: TabId[]) => tabs.flatMap((x) => name(x) ?? []);
  const keys = <T>(r: Record<TabId, T>) => Object.fromEntries(Object.entries(r).flatMap(([k, v]) => (name(k) ? [[name(k)!, v]] : []))) as Record<TabId, T>;
  const group = (g: GroupPanelViewState): GroupPanelViewState => {
    const views = names(g.views);
    const front = g.activeView && name(g.activeView);
    return { ...g, views, activeView: front || views[0] };
  };
  const node = (n: Leaf): Leaf | undefined => {
    if (n.type === "leaf") {
      const data = group(n.data as GroupPanelViewState);
      return data.views.length ? { ...n, data } : undefined;
    }
    const all = n.data as Leaf[];
    const kept = all.flatMap((x) => node(x) ?? []);
    if (!kept.length) return undefined;
    // What is left fills the room of what went, in the same proportions.
    const sum = (list: Leaf[]) => list.reduce((w, x) => w + (x.size ?? 0), 0);
    const grow = sum(kept) ? sum(all) / sum(kept) : 1;
    return { ...n, data: kept.map((x) => (x.size === undefined ? x : { ...x, size: x.size * grow })) } as Leaf;
  };
  const { grid, popoutGroups, activeGroup, ...rest } = l.dock;
  const root = (node(grid.root as Leaf) ?? { ...grid.root, type: "branch", data: [] }) as typeof grid.root;
  const popped = popoutGroups?.flatMap((p): NonNullable<SerializedDockview["popoutGroups"]> => {
    if (p.data) return names(p.data.views).length ? [{ ...p, data: group(p.data) }] : [];
    const inner = p.grid && node(p.grid.root as Leaf);
    return inner ? [{ ...p, grid: { ...p.grid!, root: inner as typeof grid.root } }] : [];
  });
  const groups = leaves(root as Leaf).map((g) => g.id);
  const panels = Object.fromEntries(Object.entries(l.dock.panels).flatMap(([id, p]) => (name(id) ? [[name(id)!, { ...p, id: name(id)! }]] : [])));
  return {
    ...l,
    dock: { ...rest, grid: { ...grid, root }, panels, ...(popped?.length && { popoutGroups: popped }), ...(activeGroup && groups.includes(activeGroup) && { activeGroup }) },
    pages: keys(l.pages),
    popouts: keys(l.popouts),
    hidden: names(l.hidden),
  };
}

/** A group of the grid, by id or by what it holds, made visible with whatever holds it. */
function findGroup(dock: SerializedDockview, which: string | ((g: GroupPanelViewState) => boolean)): GroupPanelViewState | undefined {
  const is = typeof which === "string" ? (g: GroupPanelViewState) => g.id === which : which;
  const walk = (node: Leaf): GroupPanelViewState | undefined => {
    const found = node.type === "leaf" ? (is(node.data as GroupPanelViewState) ? (node.data as GroupPanelViewState) : undefined) : (node.data as Leaf[]).map(walk).find(Boolean);
    // Left hidden in its place while its tabs were away.
    if (found) delete node.visible;
    return found;
  };
  return walk(dock.grid.root as Leaf);
}

/** The right dock's group, put back beside everything else if it is gone. */
function rightGroup(dock: SerializedDockview): GroupPanelViewState {
  const found = findGroup(dock, "right");
  if (found) return found;
  const root = dock.grid.root as Leaf;
  const right: Leaf = { type: "leaf", data: { id: "right", views: [] }, size: Math.round(dock.grid.width * 0.4) };
  // The root runs across when the grid is horizontal; otherwise it goes inside a new one that does.
  if (dock.grid.orientation === "HORIZONTAL") (root.data as Leaf[]).push(right);
  else {
    dock.grid.root = { type: "branch", size: dock.grid.height, data: [{ ...root, size: dock.grid.width - right.size! }, right] } as typeof dock.grid.root;
    dock.grid.orientation = "HORIZONTAL" as SerializedDockview["grid"]["orientation"];
  }
  return right.data as GroupPanelViewState;
}

const viewsOf = (p: NonNullable<SerializedDockview["popoutGroups"]>[number]): TabId[] => (p.data ? p.data.views : p.grid ? leaves(p.grid.root as Leaf).flatMap((g) => g.views) : []);
const leaves = (node: Leaf): GroupPanelViewState[] => (node.type === "leaf" ? [node.data as GroupPanelViewState] : (node.data as Leaf[]).flatMap(leaves));
const isRecord = (x: unknown) => !!x && typeof x === "object" && !Array.isArray(x);
