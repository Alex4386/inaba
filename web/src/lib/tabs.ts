import { BrowserControl, type BrowserState } from "@/gen/inaba/v1/browser_pb";

/** Every surface a dock can show, in the order an empty dock offers them. */
export const surfaces = ["browser", "devices", "desktop", "shell", "files", "changes"] as const;
/** What a dock tab shows. */
export type Surface = (typeof surfaces)[number];
/** A tab: its surface, and for a surface that opens many times, which one, as in shell-2. */
export type TabId = string;

/** The id a newly opened surface gets: the next number free among the open tabs. Terminals, file trees, pages and
 * devices open as many times as wanted; the changes panel shows the thread's one diff scope, so it always gets the
 * same id and opening it again only moves and focuses the one already open. */
export function newTabId(surface: Surface, open: TabId[], owner?: string): TabId {
  const at = owner ? `@${owner}` : "";
  // A layout saved before there could be only one may still hold changes-2; reuse it so no second tab appears.
  if (surface === "changes") return open.find((tab) => tab.startsWith(`${surface}-`) && atOf(tab) === at) ?? `${surface}-1${at}`;
  let n = 1;
  while (open.includes(`${surface}-${n}${at}`)) n++;
  return `${surface}-${n}${at}`;
}

/** Another thread's conversation as a tab of this one's dock: thread-{id}. */
export const THREAD_TAB = "thread-";
/** The host's start page as a tab: the tab of its empty address. */
export const HOME = "home";
const THREADS = "threads/";
const PROJECT = /^projects\/[^/]+$/;
/** The tab an address of a host opens, under /hosts/{id}/: a thread's conversation, or a tab named by the address itself. */
export const tabOf = (address: string): TabId => (address.startsWith(THREADS) ? THREAD_TAB + address.slice(THREADS.length) : address || HOME);
/** Where a tab is on its host: any tab of a thread is at the thread. */
export const addressOf = (tab: TabId): string => (threadOf(tab) ? THREADS + threadOf(tab) : tab === HOME ? "" : atOf(tab).slice(1) || tab);
/** Whether a tab is a surface, of a thread or of a project's new thread page, not a conversation or a page of the host. */
export const isSurface = (tab: TabId) => atOf(tab) !== "";
/** Whose surfaces a tab is among, as newTabId takes it: its thread's, or projects/{id} for a project's new thread page and
 * the surfaces opened beside it. Undefined for the host's other pages. */
export const ownerOf = (tab: TabId): string | undefined => threadOf(tab) ?? (PROJECT.test(addressOf(tab)) ? addressOf(tab) : undefined);
/** What a tab shows: its surface, or thread for a thread's conversation. */
export const surfaceOf = (tab: TabId) => tab.split("-")[0] as Surface;
const atOf = (tab: TabId) => (tab.includes("@") ? tab.slice(tab.indexOf("@")) : "");

/** The thread a tab in a pane group is of: its conversation (thread-{id}) or a surface of it ({surface}-{n}@{id}).
 * Undefined for a tab of no thread: a page of the host, whose id is its address there (projects/{id}, terminals/{id}), or
 * a surface of a project ({surface}-{n}@projects/{id}). */
export const threadOf = (tab: TabId): string | undefined => {
  if (tab.startsWith(THREAD_TAB)) return tab.slice(THREAD_TAB.length);
  const at = atOf(tab).slice(1);
  return at && !PROJECT.test(at) ? at : undefined;
};

/** A tab's id without the thread it is of, as its own thread's dock would name it: shell-1@T is shell-1. */
export const localOf = (tab: TabId) => tab.split("@")[0];

/** A dock of before dockview (lib/dock.ts reads them into groups): whether it shows, its tabs in order, and the one in front. */
export type DockState = { open: boolean; tabs: TabId[]; active?: TabId };
/** Every dock by name. A tab lives in one dock at a time. */
export type Docks<D extends string = string> = Record<D, DockState>;

/** Docks with a tab taken out of whichever holds it. */
export function withoutTab<D extends string>(docks: Docks<D>, tab: TabId): Docks<D> {
  const next = { ...docks };
  for (const d of Object.keys(docks) as D[]) {
    const dock = docks[d];
    if (dock.tabs.includes(tab)) next[d] = { ...dock, tabs: dock.tabs.filter((x) => x !== tab), active: dock.active === tab ? undefined : dock.active };
  }
  return next;
}

/** Every tab open in any dock. */
export const allTabs = (docks: Docks) => Object.values(docks).flatMap((d) => d.tabs);

/** Docks keeping only the first changes tab, for a layout saved before there could be only one. */
export function oneChanges<D extends string>(docks: Docks<D>): Docks<D> {
  const extra = allTabs(docks).filter((tab) => tab.startsWith("changes-")).slice(1);
  return extra.reduce((next, tab) => withoutTab(next, tab), docks);
}

/**
 * Whether a tool call's title names one of Playwright MCP's tools, which are all browser_*: Claude titles it
 * mcp__browser__browser_navigate, others browser.browser_navigate or browser_navigate (browser MCP Server). Or the
 * mcp module's sign_in_mcp_server, which opens its sign-in page in the thread's browser for the person to use.
 */
export const isBrowserTool = (title: string) => /(^|[^a-z])browser_[a-z]/i.test(title) || /(^|[^a-z])sign_in_mcp_server($|[^a-z_])/i.test(title);

/** Whether the host's word on a thread's browser says that thread's agent has just taken it: it has it now, and had not in
 * the word before; the first word heard counts, for someone who arrives while the agent browses. */
export const agentTookBrowser = (prev: BrowserState | undefined, next: BrowserState, threadId: string) => {
  const has = (st: BrowserState | undefined) => st?.control === BrowserControl.AGENT && st.agentThread === threadId;
  return has(next) && !has(prev);
};

/** Whether a tool call's title names the devices module's device_open, however a provider titles it. */
export const isDeviceOpenTool = (title: string) => /(^|[^a-z])device_open($|[^a-z_])/i.test(title);

/**
 * Ties a tab to what it shows (a device), or unties it with no id. With free, the tie is made
 * only when none of the others shows it: tabs that each take "an open device no tab shows" in
 * one render would otherwise all take the same one.
 */
export function bindTab(bound: Record<TabId, string>, tab: TabId, id: string | undefined, others: TabId[], free = false): Record<TabId, string> {
  const { [tab]: _, ...rest } = bound;
  if (!id || (free && others.some((t) => rest[t] === id))) return id ? bound : rest;
  return { ...rest, [tab]: id };
}
