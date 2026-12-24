import {
  ArrowDownIcon,
  BotIcon,
  CheckIcon,
  ChevronDownIcon,
  FoldVerticalIcon,
  ChevronUpIcon,
  DownloadIcon,
  ExternalLinkIcon,
  QuoteIcon,
  CircleDashedIcon,
  CircleDotIcon,
  FolderTreeIcon,
  ListChecksIcon,
  SplitIcon,
  BrainIcon,
  FileDiffIcon,
  Undo2Icon,
  GitBranchIcon,
  XIcon,
  ArrowRightToLineIcon,
  ArrowDownToLineIcon,
  ListXIcon,
  HandIcon,
  UsersIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  SquarePenIcon,
  LayoutListIcon,
  EllipsisVerticalIcon,
  EyeOffIcon,
  CircleAlertIcon,
  CircleHelpIcon,
  CircleStopIcon,
  ClockIcon,
  CopyIcon,
  FilePenLineIcon,
  FileTextIcon,
  GlobeIcon,
  MonitorIcon,
  SmartphoneIcon,
  SearchIcon,
  ShieldQuestionIcon,
  MoreHorizontalIcon,
  PlusIcon,
  RotateCwIcon,
  SquareTerminalIcon,
  WrenchIcon,
  WorkflowIcon,
  EllipsisIcon,
  CrosshairIcon,
  ScrollTextIcon,
  OctagonXIcon,
  FileIcon,
  InfoIcon,
  TriangleAlertIcon,
  Columns2Icon,
} from "lucide-react";
import { BackgroundIcon } from "@/components/active-icons";
import { CompactingIcon } from "@/components/compacting-icon";
import { pageTitle, useHead } from "@/lib/head";
import { timestampMs } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { bytes } from "@/components/metrics";
import { attachedBytes } from "@/lib/composer-input";
import { DockviewReact, type DockviewApi, type DockviewTheme, type IDockviewHeaderActionsProps, type IDockviewPanelHeaderProps, type IDockviewPanelProps, type IWatermarkPanelProps } from "dockview-react";
import { createPortal } from "react-dom";
import "dockview-react/dist/styles/dockview.css";
import { createContext, type FormEvent, memo, type ReactNode, type RefObject, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Link, useLocation, useSearch } from "wouter";
import { toast } from "sonner";
import { copyText } from "@/lib/clipboard";
import { useMarkSeen } from "@/lib/seen";
import { type HostLink, presence } from "./api";
import {
  type Attachment,
  type Event,
  type GitStatus,
  type Plan_Entry,
  type Project,
  type Provider,
  type Thread,
  type WorkflowStep,
  GitStatusSchema,
  ProjectSchema,
  ProviderSchema,
  ThreadMode,
  ThreadSchema,
  ThreadStatus,
} from "./gen/inaba/v1/host_pb";
import { create, equals, type JsonObject } from "@bufbuild/protobuf";
import { cached, keep } from "@/lib/host-cache";
import { loadDraft, saveDraft } from "@/lib/drafts";
import { TerminalView } from "./Terminal";
import { type ShareActions, ShareBanner } from "@/components/terminal-share";
import { HostTerminalTab } from "@/components/terminals";
import { BrowserControl, type BrowserState, BrowserStateSchema } from "@/gen/inaba/v1/browser_pb";
import { type FindFileLinksResponse_Link, type FindFileLinksResponse_Text, FindFileLinksResponse_TextSchema } from "@/gen/inaba/v1/files_pb";
import type { TerminalShare } from "@/gen/inaba/v1/host_pb";
import { ChangesPanel, LineCounts, type TurnScope, useBranches } from "@/components/changes-panel";

import { WhereCard } from "@/components/where-card";
import { agentTookBrowser, bindTab, isBrowserTool, isDeviceOpenTool, localOf, newTabId, ownerOf, shellIdOf, type Surface, surfaceOf, surfaces, HOST_TERMINAL_TAB, NEW_THREAD_TAB, PAGE_TAB, THREAD_TAB, type TabId } from "@/lib/tabs";
import { NewThreadView } from "./NewThread";
import { NewTabIcon, TabsIcon } from "@/components/tabs-icon";
import { InTab, TabActions, TabMenu, type TabMenuItem, TabSlot } from "@/lib/in-tab";
import { CONVERSATION, foldPopouts, type Layout, MAIN_GROUP, type Popouts, popoutsOf, readLayout, withMain } from "@/lib/dock";
import { CLIENT, heldByOther, PeopleStack, usePresent, WatchingBanner } from "@/components/presence";
import type { Host } from "./gen/inaba/v1/server_pb";
import { FilesPanel, rawUrl } from "@/components/files-panel";
import { BrowserPanel } from "@/modules/browser/BrowserPanel";
import { DesktopPanel } from "@/modules/desktop/DesktopPanel";
import { DevicesPanel } from "@/modules/devices/DevicesPanel";
import { AttachmentImage, Composer, type Draft } from "@/components/composer";
import { ChatMap, type Exchange } from "@/components/chat-map";
import { QueueList } from "@/components/queue-list";
import { ConfirmDialog } from "@/components/dialogs";
import { Logo } from "@/components/logo";
import { type AnswerLinks, AnswerLinksContext, Markdown } from "@/components/markdown";
import { Badge } from "@/components/reui/badge";
import { landed, newest, ProjectIcon, threadFailed, threadName, threadWorking } from "@/components/project-tree";
import { Button } from "@/components/ui/button";
import { FormRequestView } from "@/components/form-request";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandSeparator } from "@/components/ui/command";
import { ownTabsOnly, pickedThread, reducedMotion } from "@/lib/settings";
import { arrivals, newArrivals } from "@/lib/arrivals";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Spinner } from "@/components/ui/spinner";
import { Progress } from "@/components/ui/progress";
import { uploadAttachments } from "@/lib/upload";
import { useIsMobile } from "@/hooks/use-mobile";
import { errorText, showError } from "@/lib/errors";
import { type MessageKey, useI18n } from "@/lib/i18n";
import { ThreadMenuItems, useThreadDialogs } from "@/components/entity-menus";
import { ThreadSettingsDialog, type ThreadSection } from "@/components/thread-settings-dialog";
import { bindingOf, formatBinding, matches, useKeybindings } from "@/lib/keybindings";
import { cn, formatDuration, pathNames } from "@/lib/utils";
import { type AgentFrom, type AgentGroup, type BackgroundTask, BackgroundTask_Kind, BackgroundTask_Stop, type PermissionRequest_Option, type ReachAsk, type SentTo, WorkflowAgentSchema } from "@/gen/inaba/v1/host_pb";
import { backgroundTasks, opensTranscript, revealCall, runningSummary, stopChoice, withGroups } from "@/lib/background";
import { inFolder } from "@/lib/host-path";
import { matchOffsets, planMarkdown, quoteMarkdown } from "@/lib/thread-text";
import { applyDelta, emptyLog, type Item, laidOut, type Log, type Turn } from "@/lib/thread-log";


export function ThreadView({
  link,
  host,
  threadId,
  onEnded,
  onOpen,
  onProject,
  modules,
  takesSeats = false,
  stealth = false,
  onlyTab,
  openTab,
  focusTab,
  onTerminal,
  onNewThread,
  renderPage,
  pageNames,
  onPage,
}: {
  link: HostLink;
  /** The host the thread runs on, for the info card. */
  host?: Host;
  threadId: string;
  onEnded: () => void;
  /** Shows another thread, such as a fork of this one. */
  onOpen: (threadId: string) => void;
  /** Shows the thread's project: every thread in it. */
  onProject?: (project: Project) => void;
  /** The host's modules that are on, whose parts the thread shows. */
  modules: Set<string>;
  /** May take the driver seat from anyone, and hand it to anyone: an administrator, or the host's owner where its
   * settings let them (Host.takesSeats). */
  takesSeats?: boolean;
  /** An administrator in stealth mode: never takes a free seat by itself. */
  stealth?: boolean;
  /** Shows this tab alone, in a window of its own, watching: never takes the seat, never changes the layout. */
  onlyTab?: TabId;
  /** A thread the sidebar opens in a new tab while this one shows, a host terminal as hostterm-{id} or a project's new
   * thread as newthread-{project id}, asked anew each time n changes. */
  openTab?: { id: string; n: number; /** Every other tab hidden, the view moving to it. */ alone?: boolean };
  /** Set to bring a thread, or a host terminal (its tab id), already open as a tab here to the front, false when it is not: the sidebar asks it first. */
  focusTab?: { current?: (id: string) => boolean };
  /** Shows a host terminal on its own page, for a sidebar's ask this browser may not lay out. */
  onTerminal?: (id: string) => void;
  /** Shows a project's new thread on its own page, likewise. */
  onNewThread?: (projectId: string) => void;
  /** One of the app's pages as a tab, page-{name}: what it draws, given a way to close its tab. */
  renderPage?: (tab: TabId, close: () => void) => ReactNode;
  /** The pages' tabs' names. */
  pageNames?: Record<TabId, string>;
  /** Shows a page on its own, for a sidebar's ask this browser may not lay out. */
  onPage?: (tab: TabId) => void;
}) {
  const { t } = useI18n();
  const { people, clients, seat, take, release, give, refresh: askSeat } = usePresent();
  // The one browser whose size the thread's terminals and pages take, and whose hands are on them;
  // everyone else watches until they take over. Part of the shared layout, so a takeover reaches all at once.
  const [driver, setDriver] = useState<string>();
  // Not before the server has answered for this thread: a duplicated tab learns its own id only then.
  const driving = seat !== undefined && driver === CLIENT;
  // Not yet known to drive or watch: the server has not answered, or the seat is free and about to be taken by itself.
  // The composer takes typing meanwhile; what is sent waits for the answer.
  // The seat is read before the driver state follows it, so the server naming this browser counts as pending too.
  const pending = !driving && (seat === undefined || seat.driver === CLIENT || (!seat.driver && !driver && !stealth && clients?.length === 0));
  // The server settles who drives (so of two asking at once, the first wins), and the layout carries its
  // answer to everyone at once. When this browser last learned who drives, so an answer the server gave
  // before that does not undo it.
  const learned = useRef(0);
  const now$ = useRef({ driver, driving });
  now$.current = { driver, driving };
  // Takes in what the server settled after this browser asked something of the seat.
  const settled = (s: { driver: string } | undefined) => {
    if (!s) return s;
    learned.current = performance.now();
    setDriver(s.driver || undefined);
    return s;
  };
  const grab = (from: string) => take(from).then(settled);
  // The strip above the tabs, which a terminal's tab puts its own in, and the Take Overs its terminals follow.
  const [strip, setStrip] = useState<HTMLDivElement | null>(null);
  const [took, setTook] = useState(0);
  const askToTake = (from: string) =>
    grab(from).then((s) => {
      if (!s) return;
      if (s.driver === CLIENT) setTook((n) => n + 1);
      else toast.error(t("drive.denied"));
    });
  const threadDialogs = useThreadDialogs({ link, onChanged: () => refresh(), onEnded });
  // The thread's settings, open at this section.
  const [settingsAt, setSettingsAt] = useState<ThreadSection>();
  // Asked for from elsewhere, as the sidebar's menu does, by ?settings on the thread's address.
  const search = useSearch();
  const [path, navigate] = useLocation();
  useEffect(() => {
    if (!new URLSearchParams(search).has("settings")) return;
    setSettingsAt("general");
    navigate(path, { replace: true });
  }, [search, path, navigate]);
  // The card saying where the thread runs, shown over the conversation's corner.
  const [info, setInfo] = useState(false);
  // Whether the card's list of what runs in the background is unfolded, as the chip over the composer opens it.
  const [agentsOpen, setAgentsOpen] = useState(false);
  // The turns that changed files, and the one the changes panel shows; none shows what is not committed.
  const [turns, setTurns] = useState<TurnScope[]>([]);
  // The background workflows the conversation shows, with their agents, for the card saying where the thread runs.
  const [workflows, setWorkflows] = useState<Workflow[]>([]);
  // Brings a tool call of the conversation into view, as the chat sets it.
  const goTo = useRef<(callId: string, seq: bigint) => void>(undefined);
  const [diffScope, setDiffScope] = useState<string>();
  // A file an answer's link asked a Files tab to show.
  const [fileRequest, setFileRequest] = useState<{ tab: TabId; path: string; line?: number; folder?: boolean; outside?: boolean }>();
  // The dock around the conversation: dockview's groups of tabs, which the driver splits, drags between and pops
  // out into windows of their own, and everyone sees as the driver has it (lib/dock.ts).
  const dock = useRef<DockviewApi>(undefined);
  // Every tab in it, from its panels, so each pane is drawn once here and only shown inside the dock.
  const [tabs, setTabs] = useState<TabId[]>([]);
  // The tabs the driver uses in windows of their own, as the layout says; a watcher shows them as such.
  const [popouts, setPopouts] = useState<Popouts>({});
  // Each tab's place in the page: a node of its own, which the dock's panel only takes in, so a pane is never drawn
  // again when the dock is laid out anew, a tab is dragged or it goes to a window of its own.
  const nodes = useRef(new Map<string, HTMLElement>());
  const nodeOf = (id: string) => {
    let node = nodes.current.get(id);
    if (!node) {
      node = document.createElement("div");
      // As wide as where it is put: on a phone that is a row, where it would otherwise be only as wide as its text.
      node.className = "relative flex h-full w-full min-h-0 min-w-0 flex-col";
      nodes.current.set(id, node);
    }
    return node;
  };
  // Bumped at each change to the dock, which the driver sends.
  const [dockRev, setDockRev] = useState(0);
  const dockTabs = () => (dock.current?.panels ?? []).map((p) => p.id).filter((id) => id !== CONVERSATION);
  // Whether a tab is of the thread viewed: the dock also holds other threads' conversations and surfaces.
  const mine = (tab: TabId) => ownerOf(tab, threadId) === threadId;
  // The viewed thread's own tab of a surface, the first in the dock.
  const ownTab = (surface: Surface) => dockTabs().find((x) => surfaceOf(x) === surface && mine(x));
  const groupById = (id: string) => dock.current?.groups.find((g) => g.id === id);
  // Files tabs with unsaved edits: closing one loses them, so that asks first.
  const unsaved = useRef(new Set<TabId>());
  // The file each files tab shows, to name the tab by it.
  const [fileOf, setFileOf] = useState<Record<TabId, string | undefined>>({});
  // The title of the page each browser tab shows, as its tab's name.
  const [titleOf, setTitleOf] = useState<Record<TabId, string | undefined>>({});
  // Each tab's place for its own buttons beside its group's …, there while it is in front (TabActions).
  const [slots, setSlots] = useState<Record<TabId, HTMLElement | null>>({});
  const setSlot = useCallback((tab: TabId, el: HTMLElement | null) => setSlots((s) => (s[tab] === el ? s : { ...s, [tab]: el })), []);
  // Each tab's own items for its group's … (useTabMenu), kept aside and read when the menu opens; one setter a tab, kept.
  const menus = useRef(new Map<TabId, TabMenuItem[]>());
  const menuSetters = useRef(new Map<TabId, (items: TabMenuItem[]) => void>());
  const menuSetter = (tab: TabId) => {
    let set = menuSetters.current.get(tab);
    if (!set) {
      set = (items) => void menus.current.set(tab, items);
      menuSetters.current.set(tab, set);
    }
    return set;
  };
  // The tabs unchecked in Open Tabs: out of the dock, what they show kept (a terminal runs on, a page stays open), and
  // back where their kind is when checked again. Part of the layout everyone sees.
  const [hidden, setHidden] = useState<TabId[]>([]);
  // Whether the docks beside and below the conversation show, for the header's buttons.
  const [discarding, setDiscarding] = useState<() => void>();
  const guard = (list: TabId[], go: () => void) => {
    if (!list.some((x) => unsaved.current.has(x))) return go();
    setDiscarding(() => () => {
      for (const x of list) unsaved.current.delete(x);
      go();
    });
  };
  const isMobile = useIsMobile();
  // What opens a tab shows it: the dock is the page, on a phone too.
  const reveal = () => {};
  // Where a tab opens when no group is asked for: the active group, as an editor opens one where one is working (not
  // a window of its own), else the conversation's. There is no side or bottom panel to open it in out of sight.
  const activeGroup = () => {
    const api = dock.current!;
    const active = api.activeGroup?.api.location.type === "grid" ? api.activeGroup : undefined;
    return active ?? api.getPanel(CONVERSATION)?.group ?? api.groups.find((g) => g.api.location.type === "grid") ?? api.addGroup();
  };
  // Where a new tab opens wider than a phone: always to the conversation's right, in a group there (the active one if
  // any is), made if none is, so a tab never takes the conversation's place. On a phone, or with the conversation not
  // in the dock, where activeGroup says.
  const sideGroup = () => {
    const api = dock.current!;
    const own = api.getPanel(CONVERSATION)?.group;
    if (isMobile || !own || own.api.location.type !== "grid") return activeGroup();
    const edge = own.element.getBoundingClientRect().right;
    const beside = api.groups.filter((g) => g !== own && g.api.location.type === "grid" && g.element.getBoundingClientRect().left >= edge - 1);
    return beside.find((g) => g === api.activeGroup) ?? beside[0] ?? api.addGroup({ referenceGroup: own, direction: "right" });
  };
  // The group a new tab asked into goes to: that one, but for the conversation's wider than a phone, which sends it to
  // its right.
  const intoGroup = (into?: string) => {
    const asked = into ? groupById(into) : undefined;
    return asked && (isMobile || !asked.panels.some((p) => p.id === CONVERSATION)) ? asked : sideGroup();
  };
  // Every tab's id, those hidden too, so a new tab never takes a hidden one's (and its terminal or page).
  const taken = () => [...dockTabs(), ...now.current.hidden];
  // A tab already open comes to the front, its group shown.
  const show = (tab: TabId) => {
    const panel = dock.current?.getPanel(tab);
    if (!panel) return false;
    if (!panel.group.api.isVisible) panel.group.api.setVisible(true);
    panel.api.setActive();
    reveal();
    return true;
  };
  // A hidden tab back in the dock, beside the tabs of its kind, in front.
  const unhide = (tab: TabId) => {
    const api = dock.current;
    if (!api || show(tab)) return;
    if (tab === CONVERSATION) {
      // Back beside the other threads' conversations, else where it was: the group named for it, if any is left.
      const near = api.panels.find((p) => isThreadTab(p.id))?.group ?? groupById(MAIN_GROUP) ?? api.groups.find((g) => g.api.location.type === "grid");
      api.addPanel({ id: CONVERSATION, component: CONVERSATION, ...(near && { position: { referenceGroup: near } }) });
      return;
    }
    api.addPanel({ id: tab, component: "pane", position: { referenceGroup: groupFor(surfaceOf(tab)) } });
    reveal();
  };
  // Unchecked in Open Tabs: out of the dock, what they show kept. A files tab's unsaved edits go with it, so that asks first, once for all.
  const hideTabs = (list: TabId[]) =>
    guard(list, () => {
      // The conversation, when it is all the dock holds: hidden, nothing would be left to show it again from.
      if (list.includes(CONVERSATION) && dock.current?.panels.every((p) => list.includes(p.id))) list = list.filter((x) => x !== CONVERSATION);
      setHidden((h) => [...h, ...list.filter((x) => !h.includes(x))]);
      for (const tab of list) dock.current?.getPanel(tab)?.api.close();
    });
  // The group a new tab of a surface goes to: the one with that surface's tabs already, else the right dock.
  const groupFor = (surface: Surface) => {
    const kin = dock.current?.panels.find((p) => p.id !== CONVERSATION && surfaceOf(p.id) === surface && p.group.api.location.type === "grid")?.group;
    return kin ? intoGroup(kin.id) : sideGroup();
  };
  // Opens a surface of the thread: another terminal, file tree or page each time, and the one diff brought to the
  // front, in the dock beside or below. What this browser opens, it shows: on a phone too.
  const openSurface = (where: string | undefined, surface: Surface) => {
    const api = dock.current;
    if (!api) return;
    const tab = newTabId(surface, taken());
    if (show(tab)) return;
    api.addPanel({ id: tab, component: "pane", position: { referenceGroup: where ? intoGroup(where) : groupFor(surface) } });
    reveal();
  };
  // Another thread of the host opened here as a tab, from the sidebar or a tab bar's +: brought to the front if open
  // already, else in the active group.
  const openThreadTab = (id: string, into?: string) => {
    const api = dock.current;
    const tab = id === threadId ? CONVERSATION : isHostTerminalTab(id) || isNewThreadTab(id) || isPageTab(id) ? id : THREAD_TAB + id;
    if (!api) return;
    if (hidden.includes(tab)) return unhide(tab);
    if (show(tab)) return;
    const group = intoGroup(into);
    api.addPanel({ id: tab, component: "pane", position: { referenceGroup: group } });
    reveal();
  };
  const focusing = useRef<(id: string) => boolean>(undefined);
  focusing.current = (id) => {
    if (!now$.current.driving) return false;
    const tab = id === threadId ? CONVERSATION : isHostTerminalTab(id) ? id : THREAD_TAB + id;
    // A hidden one comes back: the sidebar is where one goes for it once a host terminal opened alone hid the rest.
    if (hidden.includes(tab)) {
      unhide(tab);
      return true;
    }
    return show(tab);
  };
  if (focusTab) focusTab.current = focusing.current;
  // Gone, it brings nothing to the front; the next thread's, set while this one unmounts, is kept.
  useEffect(() => () => void (focusTab && focusTab.current === focusing.current && (focusTab.current = undefined)), []); // eslint-disable-line react-hooks/exhaustive-deps
  // Only the driver lays out the dock; anyone else is taken to the thread instead. One asked before this thread showed
  // was for another.
  const askedTab = useRef(openTab?.n);
  useEffect(() => {
    if (!openTab || openTab.n === askedTab.current) return;
    askedTab.current = openTab.n;
    if (now$.current.driving) {
      openThreadTab(openTab.id);
      if (openTab.alone) hideTabs((dock.current?.panels ?? []).map((p) => p.id).filter((x) => x !== openTab.id));
    } else if (isHostTerminalTab(openTab.id)) onTerminal?.(openTab.id.slice(HOST_TERMINAL_TAB.length));
    else if (isNewThreadTab(openTab.id)) onNewThread?.(openTab.id.slice(NEW_THREAD_TAB.length));
    else if (isPageTab(openTab.id)) onPage?.(openTab.id);
    else onOpen(openTab.id);
  }, [openTab?.n]); // eslint-disable-line react-hooks/exhaustive-deps
  // A turn's changes show in the changes panel beside the conversation, opening it if the driver may.
  const showTurn = (turn: TurnScope) => {
    setDiffScope(turn.after);
    if (!now$.current.driving) return;
    const tab = ownTab("changes");
    if (!tab || !show(tab)) openSurface(undefined, "changes");
  };
  // The page of the thread's browser each browser tab shows, and the device each devices tab shows, shared with the layout.
  const [pageOf, setPageOf] = useState<Record<TabId, string>>({});
  // The pages as they are now, for the browser's answers, which come between renders.
  const now = useRef({ pageOf, hidden });
  now.current = { pageOf, hidden };
  // Every page, and every device the thread has open, has a tab: one the agent opens gets a tab beside the
  // tabs of its kind already open, once no tab of them is still looking for one of its own.
  const showIn = useCallback((surface: "browser" | "devices", ids: string[]) => {
    const api = dock.current;
    const { pageOf: bound, hidden: away } = now.current;
    // The thread's own: another thread's pages are not this one's to tab.
    const kin = (api?.panels ?? []).filter((p) => p.id !== CONVERSATION && surfaceOf(p.id) === surface && localOf(p.id) === p.id);
    if (!api || kin.length === 0 || kin.some((p) => !bound[p.id])) return;
    // A page whose tab is hidden has its tab still.
    const shown = new Set([...kin.map((p) => p.id), ...away.filter((x) => surfaceOf(x) === surface && localOf(x) === x)].map((x) => bound[x]));
    const free = ids.filter((id) => !shown.has(id));
    if (free.length === 0) return;
    const ties: Record<TabId, string> = {};
    for (const id of free) {
      const tab = newTabId(surface, [...api.panels.map((p) => p.id), ...away]);
      ties[tab] = id;
      api.addPanel({ id: tab, component: "pane", position: { referenceGroup: kin[0].group }, inactive: true });
    }
    // Kept here at once too, so the next answer before a render does not add them again.
    now.current = { pageOf: { ...bound, ...ties }, hidden: away };
    setPageOf((b) => ({ ...b, ...ties }));
  }, []);
  // An address from the conversation opens in a page of the thread's browser on the host, in a tab of its own
  // beside the browser tabs already open.
  const openOnHost = (url: string) => {
    link.browser
      .navigate({ threadId, url, newPage: true })
      .then((state) => {
        const api = dock.current;
        const { pageOf: bound, hidden: away } = now.current;
        if (!state.opened || !api) return;
        // A browser panel reading the pages may have given it a tab already, behind the one in front.
        const had = [...dockTabs(), ...away].find((other) => mine(other) && bound[other] === state.opened);
        if (had) return void unhide(had);
        const tab = newTabId("browser", taken());
        now.current = { pageOf: { ...bound, [tab]: state.opened }, hidden: away };
        setPageOf((b) => ({ ...b, [tab]: state.opened }));
        api.addPanel({ id: tab, component: "pane", position: { referenceGroup: groupFor("browser") } });
        reveal();
      })
      .catch(showError);
  };
  // Asked once for all of them when any has unsaved changes, as closing others or those to the right does.
  const closeTabs = (all: TabId[]) => {
    // The conversation is not closed but hidden: Open Tabs shows it again.
    if (all.includes(CONVERSATION)) hideTabs([CONVERSATION]);
    closeOthers(all.filter((x) => x !== CONVERSATION));
  };
  const closeOthers = (list: TabId[]) => guard(list, () => {
    setHidden((h) => h.filter((x) => !list.includes(x)));
    for (const tab of list) {
      dock.current?.getPanel(tab)?.api.close();
      // What it shows is its own thread's, which may be another than the one viewed.
      const owner = ownerOf(tab, threadId);
      // A browser tab's page closes with it; a device stays open, for the thread's other tabs and its agent.
      const page = pageOf[tab];
      if (page) {
        if (surfaceOf(tab) === "browser") link.browser.navigate({ threadId: owner, pageId: page, action: "close" }).catch(() => {});
        setPageOf(({ [tab]: _, ...rest }) => rest);
      }
      // A terminal's process ends with its tab.
      if (surfaceOf(tab) === "shell") link.shell.closeShell({ threadId: owner, shellId: shellIdOf(tab, threadId) }).catch(() => {});
    }
  });
  const closeTab = (tab: TabId) => closeTabs([tab]);
  // A tab in a window of its own, as big as its group is here. The window closing brings it back where it was.
  const popOut = (tab: TabId) => {
    const panel = dock.current?.getPanel(tab);
    if (!panel) return;
    const box = panel.group.element.getBoundingClientRect();
    void dock.current!.addPopoutGroup(panel, {
      popoutUrl: `${import.meta.env.BASE_URL}popout.html`,
      position: { left: Math.round(window.screenX + box.left), top: Math.round(window.screenY + box.top), width: Math.round(box.width), height: Math.round(box.height) },
      onDidOpen: ({ window: w }) => mirrorRoot(w),
    });
  };
  // Every provider the host offers, for moving the thread to another between turns.
  const [providers, setProviders] = useState<Provider[]>(() => cached(link.hostId, "providers", ProviderSchema) ?? []);
  const [confirming, setConfirming] = useState(false);
  // Set while the thread moves between its chat and its terminal, which can take a while to start.
  const [switching, setSwitching] = useState(false);
  // The side chat shown beside the conversation, 
  // shortcut: kept in this browser, not the shared layout, so watchers do not see it; add it to the layout if they should.
  const [side, setSide] = useState<{ id: string }>();
  useEffect(() => setSide(undefined), [threadId]);
  // Counts terminal restarts, so the view attaches to the new process.
  const [terminalRun, setTerminalRun] = useState(0);
  const [exited, setExited] = useState(false);
  const direct = link.direct;

  // Why the thread could not be read, and how many reads in a row failed: one shown from the sidebar's copy is
  // read again until it is, as without that read it never takes the seat and held messages never go.
  const [loadError, setLoadError] = useState<string>();
  const [failures, setFailures] = useState(0);
  const { thread, fresh, take: setThread, refresh, onEvents } = useThread(link, threadId, (e) => {
    // One toast, not one per retry.
    if (!failures) showError(e);
    setLoadError(errorText(e));
    setFailures((n) => n + 1);
  });
  useEffect(() => {
    setLoadError(undefined);
    void refresh();
  }, [refresh]);
  useEffect(() => {
    if (!failures || fresh) return;
    const timer = setTimeout(() => void refresh(), Math.min(1500 * 2 ** (failures - 1), 30_000));
    return () => clearTimeout(timer);
  }, [failures, fresh, refresh]);
  const retry = () => (setLoadError(undefined), setFailures(0), void refresh());
  // A read that failed for want of the host goes again as soon as the host is back, not at the next step of its wait.
  useEffect(() => link.onReachable(() => link.reachable && failures > 0 && !fresh && void refresh()), [link, failures, fresh, refresh]);
  // Opening the thread marks it read; the conversation marks newer events as they arrive.
  useMarkSeen(link.hostId, threadId, thread?.lastSeq);
  // The thread's project, for the header's path and the file tree's first step: the sidebar's, read only when it has none.
  const projectId = thread?.projectId;
  const listed = projectId ? cached(link.hostId, "projects", ProjectSchema)?.find((p) => p.id === projectId) : undefined;
  const [fetched, setFetched] = useState<Project>();
  useEffect(() => {
    if (projectId && !listed) link.projects.listProjects({}).then((r) => setFetched(r.projects.find((p) => p.id === projectId)), () => setFetched(undefined));
  }, [link, projectId, Boolean(listed)]); // eslint-disable-line react-hooks/exhaustive-deps
  const project = listed ?? fetched;
  const projectName = project?.name;
  useHead(pageTitle(thread && threadName(thread), projectName), project);
  // Read beside the thread, not after it: the provider is found in the list by id once both are in.
  useEffect(() => {
    link.threads.listProviders({}).then((r) => {
      keep(link.hostId, "providers", ProviderSchema, r.providers);
      setProviders(r.providers);
    }, showError);
  }, [link]);
  const provider = providers.find((p) => p.id === thread?.provider);

  const [git, loadGit] = useGit(link, threadId, thread?.status);

  // The dock is the thread's, not this browser's: everyone in it sees the same screen.
  // The layout last sent or taken, so neither side echoes the other.
  const synced = useRef("");
  const layout = thread?.layout;
  // The layout read but not yet laid out, while the dock is still being made.
  const unplaced = useRef<Layout>(undefined);
  // The tabs the layout has, for a tab's own window, which has no dock.
  const [inLayout, setInLayout] = useState<TabId[]>();
  // Lays a layout out in the dock, its popped-out tabs back in their groups: no browser opens windows from a layout.
  const place = (l: Layout) => {
    const api = dock.current;
    if (!api) return void (unplaced.current = l);
    unplaced.current = undefined;
    try {
      api.fromJSON(foldPopouts(l.dock), { reuseExistingPanels: true });
    } catch {
      // A dock this version cannot lay out leaves the screen as it is.
    }
    // The conversation is a tab like the others: its group has a tab bar and takes tabs dropped in, whatever an
    // older layout said.
    // A layout from when the side and bottom panels could be hidden: their tabs show, and an empty one goes.
    for (const g of [...api.groups]) {
      if (g.api.location.type !== "grid" || g.api.isVisible) continue;
      if (g.panels.length) g.api.setVisible(true);
      else api.removeGroup(g);
    }
    const own = api.getPanel(CONVERSATION)?.group;
    if (own) {
      own.header.hidden = false;
      own.locked = false;
      own.api.setVisible(true);
    }
  };
  useEffect(() => {
    if (!layout || layout === synced.current) return;
    // A layout this version cannot read leaves the screen as it is.
    const l = readLayout(layout);
    if (!l) return;
    // The driver's own layout read back late, older than what it has sent since: laying it out would close its windows.
    if (fresh && now$.current.driving && synced.current && l.driver === CLIENT) return;
    // The sidebar's copy shows the dock at once; who drives is taken from the host's own.
    if (fresh) synced.current = layout;
    if (fresh) setPlaced(true);
    place(l);
    setPageOf(l.pages);
    setPopouts(l.popouts);
    setHidden(l.hidden);
    setInLayout(Object.keys(l.dock.panels));
    if (!fresh) return;
    if (l.driver !== now$.current.driver) {
      learned.current = performance.now();
      // Ask at once whatever the layout says: the server decides, and a layout saved by a tab since closed can
      // name a driver no longer there, or someone took the seat; either way not until the next beat.
      askSeat();
    }
    setDriver(l.driver);
  }, [layout, fresh]); // eslint-disable-line react-hooks/exhaustive-deps
  // The layout as this browser has it, to send. The conversation's group is always shown in it, whatever a phone does.
  const layoutNow = (d: string | undefined) => {
    const api = dock.current;
    if (!api) return;
    const laid = withMain(api.toJSON());
    // A phone's one group filling the screen is its own: everyone else keeps the split.
    delete (laid.grid as { maximizedNode?: unknown }).maximizedNode;
    // Only what lays a panel out: tabs are named here, from what they show, so the host keeps less.
    laid.panels = Object.fromEntries(Object.entries(laid.panels).map(([id, p]) => [id, { id, contentComponent: p.contentComponent }]));
    // A hidden tab the dock has again (another browser's layout, or added since) is no longer hidden.
    return JSON.stringify({ dock: laid, pages: pageOf, popouts: popoutsOf(laid), hidden: hidden.filter((x) => !laid.panels[x]), driver: d });
  };
  // A layout past what the host keeps is refused: said, as everyone else stops following until it is smaller.
  const saveLayout = (next: string) => link.threads.setLayout({ threadId, layout: next }).catch((e) => ConnectError.from(e).code === Code.InvalidArgument && showError(e));
  // Only the driver changes the screen everyone sees; a watcher follows it.
  const sendLayout = (d: string | undefined) => {
    const next = layoutNow(d);
    if (!next) return;
    synced.current = next;
    void saveLayout(next);
  };
  useEffect(() => {
    // Not from what the sidebar last saw either: that layout may be old, or left out, and would undo everyone's.
    if (!fresh || !driving || onlyTab) return;
    const timer = setTimeout(() => {
      const next = layoutNow(driver);
      // Before the thread's own layout arrives, the empty one in hand is not a change to send.
      if (!next || next === synced.current || (!synced.current && !driver && dockTabs().length === 0)) return;
      synced.current = next;
      void saveLayout(next);
    }, 200);
    return () => clearTimeout(timer);
  }, [dockRev, pageOf, hidden, driver, driving, link, threadId, fresh]); // eslint-disable-line react-hooks/exhaustive-deps
  // What the server says goes, unless this browser has heard newer since asking. A driver who left the
  // thread, closed the page or went quiet long enough for presence to forget them (half a minute) holds nothing.
  useEffect(() => {
    if (seat && seat.sentAt >= learned.current) setDriver(seat.driver || undefined);
  }, [seat]);
  // A free seat goes by itself only to a browser alone on the thread; with others watching, the first to ask gets it.
  // Only once the host has said who drove last, so its layout does not undo the seat just taken.
  // A tab's own window never takes it: it only shows the tab.
  const loaded = fresh;
  useEffect(() => {
    if (!stealth && !onlyTab && loaded && seat && clients && seat.sentAt >= learned.current && !seat.driver && clients.length === 0) void grab("");
  }, [loaded, seat, clients, stealth]); // eslint-disable-line react-hooks/exhaustive-deps
  // Leaving the thread lets the seat go at once for everyone, not at their next beat.
  useEffect(
    () => () => {
      if (!now$.current.driving || !synced.current) return;
      try {
        // Its windows close with it: their tabs are back in the dock.
        const { driver: _, popouts: __, ...rest } = JSON.parse(synced.current);
        link.threads.setLayout({ threadId, layout: JSON.stringify(rest) }).catch(() => {});
      } catch {
        // Nothing readable to change; presence frees the seat soon enough.
      }
    },
    [link, threadId],
  );

  // A thread in its terminal shows no conversation, so nothing else follows its events: without this, a
  // seat taken in another tab or by someone else reaches this one only at the next heartbeat, and it goes on
  // typing into a terminal that is no longer its to drive.
  const inTerminal = thread?.mode === ThreadMode.TERMINAL;
  const followedFrom = useRef(0n);
  followedFrom.current = thread?.lastSeq ?? 0n;
  useEffect(() => {
    // A tab's own window has no conversation either, and follows the layout to say when its tab is gone.
    if (!inTerminal && !onlyTab) return;
    const abort = new AbortController();
    void (async () => {
      while (!abort.signal.aborted) {
        try {
          for await (const event of link.threads.subscribe({ threadId, afterSeq: followedFrom.current }, { signal: abort.signal })) {
            followedFrom.current = event.seq;
            // A seat or mode change is read at once: this tab may be about to type into a terminal no longer its own.
            onEvents(event.payload.case === "layoutChanged" || event.payload.case === "modeChanged");
            // The terminal was started again, here or in another tab: the one shown has ended.
            if (event.payload.case === "modeChanged" && event.payload.value.mode === ThreadMode.TERMINAL) {
              setExited(false);
              setTerminalRun((n) => n + 1);
            }
          }
        } catch {
          // Retried below.
        }
        await link.settle(abort.signal);
      }
    })();
    return () => abort.abort();
  }, [inTerminal, onlyTab, link, threadId, onEvents]);
  // Before the return below, as every hook must be: whether the agent's browser, and a device it opened, have been shown this visit.
  const browserShown = useRef(false);
  const devicesShown = useRef(false);
  useEffect(() => {
    browserShown.current = false;
    devicesShown.current = false;
  }, [threadId]);
  // The thread's browser's pages and who has it, as the host tells them the moment they change, for everyone in the
  // thread: each page gets a tab, and the browser tab comes up as this thread's agent takes the browser.
  const [browserState, setBrowserState] = useState<BrowserState>();
  // Set below, after the early return: brings the browser tab up for the driver.
  const agentBrowses = useRef(() => {});
  const browserOn = modules.has("browser");
  useEffect(() => {
    if (!browserOn || onlyTab) return;
    const abort = new AbortController();
    void (async () => {
      let prev: BrowserState | undefined;
      while (!abort.signal.aborted) {
        try {
          for await (const st of link.browser.watchBrowser({ threadId }, { signal: abort.signal })) {
            if (prev && equals(BrowserStateSchema, prev, st)) continue;
            if (agentTookBrowser(prev, st, threadId)) agentBrowses.current();
            prev = st;
            setBrowserState(st);
            showIn("browser", st.pages.map((p) => p.id));
          }
        } catch (e) {
          // A host before WatchBrowser: the browser tab's own looking, and the agent's tool calls, still do.
          if (ConnectError.from(e).code === Code.Unimplemented) return;
        }
        await link.settle(abort.signal);
      }
    })();
    return () => abort.abort();
  }, [browserOn, onlyTab, link, threadId, showIn]);
  // Presence can make this client the driver only after the host said the agent took the browser: seen then.
  useEffect(() => {
    if (driving && browserState && agentTookBrowser(undefined, browserState, threadId)) agentBrowses.current();
  }, [driving]); // eslint-disable-line react-hooks/exhaustive-deps
  const branches = useBranches(link, threadId, git?.branch, loadGit);
  const readWorkflowAgent = useCallback(
    (toolCallId: string, agentId: string, signal: AbortSignal) => link.threads.watchWorkflowAgent({ threadId, toolCallId, agentId }, { signal }),
    [link, threadId],
  );
  // The thread's background agents as the host reads them from its agent (ListAgentGroups): watched while something
  // runs, in a turn (a subagent in the foreground) or in the background, read once otherwise, as a turn ends too. A
  // host older than them answers Unimplemented, and the conversation's own (ToolCall.agents) stand alone.
  const [groups, setGroups] = useState<AgentGroup[]>([]);
  const working = (thread?.backgroundTasks.length ?? 0) > 0 || (thread !== undefined && thread.status !== ThreadStatus.IDLE);
  useEffect(() => {
    const abort = new AbortController();
    void (async () => {
      while (!abort.signal.aborted) {
        try {
          if (!working) return setGroups((await link.threads.listAgentGroups({ threadId }, { signal: abort.signal })).groups);
          for await (const res of link.threads.watchAgentGroups({ threadId }, { signal: abort.signal })) setGroups(res.groups);
        } catch (e) {
          if (ConnectError.from(e).code === Code.Unimplemented) return;
        }
        await link.settle(abort.signal);
      }
    })();
    return () => abort.abort();
  }, [link, threadId, working]);
  const agentGroups = withGroups(workflows, groups);
  const running = thread ? backgroundTasks(thread, agentGroups) : [];
  // One task stops alone, through the agent, or, where nothing stops it alone, with all the background work.
  const stopTask = (b: BackgroundTask) =>
    void (b.stop === BackgroundTask_Stop.ALL_ONLY
      ? link.threads.interrupt({ threadId, background: true })
      : link.threads.stopBackground({ threadId, toolCallId: b.toolCallId }).then(() => toast.success(t("bg.asked")))
    ).catch(showError);
  // The files each answer names, as the host linked them, by thread and text; kept once found, so a text is asked once.
  const found = useRef(new Map<string, FindFileLinksResponse_Text>());
  const findLinks = async (id: string, markdown: string, signal: AbortSignal) => {
    const key = `${id}\0${markdown}`;
    const known = found.current.get(key);
    if (known) return known;
    const r = await link.files.findFileLinks({ threadId: id, texts: [markdown] }, { signal });
    // A streaming answer leaves a text at each pause: past this many, they are let go, to be asked again if shown.
    if (found.current.size >= 500) found.current.clear();
    const text = r.texts[0] ?? create(FindFileLinksResponse_TextSchema);
    found.current.set(key, text);
    return text;
  };
  // Above the return for a thread not read yet: hooks are called in the same order at every render.
  // With Settings' own-tabs option (on unless turned off), opening the thread hides the other threads' tabs its dock
  // holds, once its own layout is in and this browser drives; the sidebar's Open in New Tab brings one back after.
  const [placed, setPlaced] = useState(false);
  const ownDone = useRef(false);
  useEffect(() => {
    if (ownDone.current || !placed || !driving || onlyTab) return;
    ownDone.current = true;
    // placed only once the thread is in, so bulk is this render's.
    if (pickedThread(threadId) && ownTabsOnly()) bulk.hideOthers();
  }, [placed, driving]); // eslint-disable-line react-hooks/exhaustive-deps
  // A phone has no room for a split: it shows the group in front alone, filling the screen, and the split again when wide.
  useEffect(() => {
    const api = dock.current;
    if (!api) return;
    const group = api.activeGroup;
    const split = api.groups.filter((g) => g.api.location.type === "grid").length > 1;
    if (isMobile && split && group?.api.location.type === "grid" && !group.api.isMaximized()) group.api.maximize();
    else if ((!isMobile || !split) && api.hasMaximizedGroup()) api.exitMaximizedGroup();
  }, [isMobile, dockRev]);
  if (!thread)
    return loadError ? (
      <div className="m-auto grid justify-items-center gap-2 p-4 text-center">
        <p className="text-destructive text-sm">{loadError}</p>
        <Button size="sm" variant="outline" onClick={retry}>
          {t("common.retry")}
        </Button>
      </div>
    ) : (
      <Spinner className="text-muted-foreground m-auto" />
    );
  const terminal = thread.mode === ThreadMode.TERMINAL;
  // A file an answer links to opens in the first Files tab, or a new one.
  const openFile = ({ path, line, folder, outside }: FindFileLinksResponse_Link) => {
    const tab = ownTab("files") ?? newTabId("files", taken());
    setFileRequest({ tab, path, line: line || undefined, folder, outside });
    if (!show(tab)) openSurface(undefined, "files");
  };
  // What the agent's answers point at on the host: its pictures through the files module, its links in this
  // browser or, for the one driving, the thread's own on the host. Made each render: it is read on a click.
  // A side chat's files are read as its own thread's; what it opens on the host goes to this thread's browser, the one shown.
  const answerLinksOf = (id: string): AnswerLinks => ({
    cwd: thread.cwd,
    ...(modules.has("files") && {
      picture: (path) => rawUrl(link, id, path, true),
      file: (path) => (inFolder(path, thread.cwd) ? rawUrl(link, id, path) : undefined),
      findLinks: (markdown, signal) => findLinks(id, markdown, signal),
      // A watcher has the Files tab only where the driver has one open.
      ...((driving || tabs.some((x) => surfaceOf(x) === "files" && mine(x))) && { openFile }),
    }),
    ...(modules.has("browser") && driving && { onHost: openOnHost }),
  });
  const answerLinks = answerLinksOf(threadId);
  const offered: Record<Surface, boolean> = { changes: Boolean(git?.repository), files: modules.has("files"), browser: modules.has("browser"), devices: modules.has("devices"), desktop: modules.has("desktop"), shell: modules.has("shell") };
  // Whether a tab's pane is drawn: not a surface whose module was turned off, nor one a newer client named. The
  // changes pane says itself whether its thread has a repository, as another thread's may not.
  const drawn = (tab: TabId) => isThreadTab(tab) || isHostTerminalTab(tab) || isNewThreadTab(tab) || (isPageTab(tab) && !!renderPage) || surfaceOf(tab) === "changes" || modules.has(surfaceOf(tab));
  // A tab's surface as its own thread has it, the one viewed or another: read as that thread, with that thread's seat.
  const surfacePane = (tab: TabId, o: Owner) => {
    const own = o.id === threadId;
    // The thread's other tabs of a surface: the pages and devices they show are not this one's to take.
    const kin = (surface: Surface) => tabs.filter((x) => x !== tab && surfaceOf(x) === surface && ownerOf(x, threadId) === o.id);
    const onTitle = (title: string | undefined) => setTitleOf((n) => (n[tab] === title ? n : { ...n, [tab]: title }));
    switch (surfaceOf(tab)) {
      case "changes":
        if (!o.git) return <Spinner className="text-muted-foreground m-auto" />;
        if (!o.git.repository) return <p className="text-muted-foreground m-auto p-4 text-center text-sm">{t("git.noRepository")}</p>;
        return <ChangesPanel
            link={link}
            threadId={o.id}
            status={o.git}
            onStatus={o.loadGit}
            onClose={() => closeTab(tab)}
            readOnly={!o.driving}
            // Its turns are known only from the conversation shown.
            {...(own && { turns, scope: diffScope, onScope: setDiffScope })}
            restorable={o.thread.worktree && o.thread.status === ThreadStatus.IDLE}
            running={o.thread.status !== ThreadStatus.IDLE}
          />;
      case "files":
        return <FilesPanel link={link} threadId={o.id} root={fileRoot(o.thread, o.projectName)} cwd={o.thread.cwd} onClose={() => closeTab(tab)} onDirty={(d) => void (d ? unsaved.current.add(tab) : unsaved.current.delete(tab))} onActive={(path) => setFileOf((f) => (f[tab] === path ? f : { ...f, [tab]: path }))} readOnly={!o.driving} request={own && fileRequest?.tab === tab ? fileRequest : undefined} />;
      case "browser":
        return (
          <BrowserPanel
            link={link}
            threadId={o.id}
            page={pageOf[tab]}
            taken={Object.entries(pageOf).flatMap(([x, id]) => (x === tab || ownerOf(x, threadId) !== o.id ? [] : [id]))}
            onBind={(id) => setPageOf((b) => ({ ...b, [tab]: id }))}
            onGone={() => {
              dock.current?.getPanel(tab)?.api.close();
              setPageOf(({ [tab]: _, ...rest }) => rest);
            }}
            // Only the thread viewed gives the pages its agent opens tabs of their own.
            onPages={(ids) => own && showIn("browser", ids)}
            // shortcut: another thread's browser is not watched here, so its tab looks again every 3 s rather than at
            // once; move ThreadView's watchBrowser loop into a hook both use if that lag shows.
            listed={own ? browserState : undefined}
            // Another thread's page is opened for this tab alone: one it has may be its own tab's or its agent's, and
            // closing this tab closes its page.
            fresh={!own}
            onOpened={(id) => {
              const opened = dockTabs().find((x) => ownerOf(x, threadId) === o.id && now.current.pageOf[x] === id);
              if (opened) show(opened);
            }}
            onTitle={onTitle}
            driving={o.driving}
          />
        );
      case "devices":
        return (
          <DevicesPanel
            link={link}
            threadId={o.id}
            device={pageOf[tab]}
            taken={kin("devices").flatMap((x) => (pageOf[x] ? [pageOf[x]] : []))}
            onBind={(id, free) => setPageOf((b) => bindTab(b, tab, id, kin("devices"), free))}
            onDevices={(ids) => own && showIn("devices", ids)}
            onTitle={onTitle}
            driving={o.driving}
          />
        );
      case "desktop":
        return <DesktopPanel link={link} threadId={o.id} driving={o.driving} />;
      case "shell":
        return <ShellPane link={link} threadId={o.id} shellId={shellIdOf(tab, threadId)} driving={o.driving} />;
    }
  };
  // The surfaces the thread offers: not one whose module was turned off, nor changes without a repository.
  const available = surfaces.filter((surface) => offered[surface]);
  const pane = (tab: TabId) => {
    // Another thread of the host, opened here as a tab: its own conversation, with its own seat.
    if (isThreadTab(tab)) {
      const id = tab.slice(THREAD_TAB.length);
      return (
        <SideChat
          bare
          key={id}
          link={link}
          threadId={id}
          providers={providers}
          mentions={modules.has("files")}
          stealth={stealth}
          onOpen={onOpen}
          onSide={(sideId) => setSide({ id: sideId })}
          onClose={() => closeTab(tab)}
          onThread={(th) => {
            const title = threadName(th);
            setTitleOf((n) => (n[tab] === title ? n : { ...n, [tab]: title }));
          }}
        />
      );
    }
    if (isPageTab(tab)) {
      const page = renderPage?.(tab, () => closeTab(tab));
      return page && <InTab.Provider value>{page}</InTab.Provider>;
    }
    if (isHostTerminalTab(tab))
      return (
        <InTab.Provider value>
          <HostTerminalTab
            link={link}
            id={tab.slice(HOST_TERMINAL_TAB.length)}
            stealth={stealth}
            onClosed={() => closeTab(tab)}
            inThread={{ strip, said: !!seat && !driving && !other, took }}
            onTitle={(title) => setTitleOf((n) => (n[tab] === title ? n : { ...n, [tab]: title }))}
          />
        </InTab.Provider>
      );
    if (isNewThreadTab(tab))
      return (
        <InTab.Provider value>
        <NewThreadTab
          link={link}
          host={host}
          projectId={tab.slice(NEW_THREAD_TAB.length)}
          onProject={(p) => {
            const title = `${t("thread.new")} · ${p.name}`;
            setTitleOf((n) => (n[tab] === title ? n : { ...n, [tab]: title }));
          }}
          // The thread started takes this tab's place.
          onCreated={(id) => {
            const group = dock.current?.getPanel(tab)?.group.id;
            openThreadTab(id, group);
            closeTab(tab);
          }}
        />
        </InTab.Provider>
      );
    const owner = ownerOf(tab, threadId);
    if (owner === threadId) return surfacePane(tab, { id: threadId, thread, driving, git, loadGit, projectName });
    return (
      <Foreign link={link} threadId={owner} stealth={stealth}>
        {(o) => surfacePane(tab, o)}
      </Foreign>
    );
  };
  // The tabs of each thread the dock holds, for the tab bars' menus: the one viewed first, then the others as they
  // come; each one's conversation first, then its tabs in the dock group by group, then those hidden. A change to the
  // dock draws them again.
  const shown = (dock.current?.groups ?? []).flatMap((g) => g.panels.map((p) => p.id));
  const all = [...shown, ...hidden.filter((x) => !shown.includes(x))];
  // Another thread's name before its tab has read it: the sidebar's copy of the list, else its id.
  const nameOf = (id: string) => {
    const th = cached(link.hostId, "threads", ThreadSchema)?.find((x) => x.id === id);
    return th ? threadName(th) : id;
  };
  const conversationOf = (id: string) => (id === threadId ? CONVERSATION : THREAD_TAB + id);
  const threads: TabThread[] = [...new Set([threadId, ...all.map((x) => ownerOf(x, threadId))])].map((id) => ({
    id,
    name: id === threadId ? threadName(thread) : (titleOf[THREAD_TAB + id] ?? nameOf(id)),
    tabs: all
      .filter((x) => ownerOf(x, threadId) === id)
      .sort((a, b) => Number(b === conversationOf(id)) - Number(a === conversationOf(id)) || Number(!shown.includes(a)) - Number(!shown.includes(b)))
      .map((tab) => ({ tab, on: shown.includes(tab) })),
  }));
  // A thread's bulk actions: every other thread's tabs out of the dock, or its own, or its own closed.
  const ofThread = (id: string) => (x: TabId) => ownerOf(x, threadId) === id;
  // Tabs taken out of the view in bulk: the viewed thread's closed, ending what they show, and other threads' only
  // hidden, as their terminals and pages are those threads' own.
  const dropTabs = (list: TabId[]) => {
    hideTabs(list.filter((x) => !ofThread(threadId)(x)));
    closeTabs(list.filter(ofThread(threadId)));
  };
  const bulkOf = (id: string) => ({
    hideOthers: () => hideTabs([...shown].filter((x) => !ofThread(id)(x))),
    hideOwn: () => hideTabs(shown.filter(ofThread(id))),
    closeOwn: () => dropTabs(all.filter(ofThread(id))),
  });
  const bulk = bulkOf(threadId);
  // The top left tab bar's first place is the sidebar's toggle, as the conversation's header no longer has it.
  const corner = (dock.current?.groups ?? [])
    .filter((g) => g.api.location.type === "grid" && g.api.isVisible)
    .map((g) => ({ id: g.id, at: g.element.getBoundingClientRect() }))
    .sort((a, b) => a.at.top - b.at.top || a.at.left - b.at.left)[0]?.id;
  // The header's branch button shows the changes, or hides the first changes tab when one is open.
  const changesTab = tabs.find((x) => surfaceOf(x) === "changes" && mine(x));
  const toggleChanges = () => {
    // A hidden tab is shown first, not closed unseen: in a hidden group, behind another, or on a phone with its dock away.
    const panel = changesTab ? dock.current?.getPanel(changesTab) : undefined;
    if (panel && (!panel.group.api.isVisible || !panel.api.isActive)) show(panel.id);
    else if (changesTab) closeTab(changesTab);
    else openSurface(undefined, "changes");
  };
  const here = people.filter((p) => p.threadId === threadId);
  const other = !!driver && !driving && heldByOther(driver, clients, here);
  // A free seat is anyone's; one's own other tab hands over; someone else's only takesSeats takes.
  const mayTake = !driver || !other || takesSeats;
  const busy = thread.status !== ThreadStatus.IDLE;
  // An agent can move between its structured view and its own terminal; a plain terminal cannot.
  const canSwitch = provider?.structured && provider.terminal;
  const setMode = (mode: ThreadMode) => {
    if (switching) return;
    setSwitching(true);
    return link.threads
      .setMode({ threadId, mode })
      .then(() => {
        setExited(false);
        setTerminalRun((n) => n + 1);
      }, showError)
      .then(refresh)
      .finally(() => setSwitching(false));
  };

  // The agent's browser or device gets a tab once it uses it, where none is open, behind the tab in front: nothing the
  // agent does moves the focus. Only a call made just now, not one replayed as the thread opens, and once a visit, so a
  // tab closed on purpose stays closed.
  const openUnseen = (surface: Surface) => {
    const api = dock.current;
    if (!api || ownTab(surface)) return;
    api.addPanel({ id: newTabId(surface, taken()), component: "pane", position: { referenceGroup: groupFor(surface) }, inactive: true });
  };
  const showBrowser = () => {
    if (browserShown.current || !now$.current.driving || !modules.has("browser")) return;
    browserShown.current = true;
    openUnseen("browser");
  };
  // The host saying this thread's agent took the browser is the sure sign, made by a workflow's agents and before
  // this visit too; the tool calls below still cover the MCP sign-in, which is no agent command, and older hosts.
  agentBrowses.current = showBrowser;
  const agentTools = (titles: string[]) => {
    if (!now$.current.driving) return;
    const called = (is: (title: string) => boolean) => titles.some(is);
    if (called(isBrowserTool)) showBrowser();
    if (!devicesShown.current && modules.has("devices") && called(isDeviceOpenTool)) {
      devicesShown.current = true;
      openUnseen("devices");
    }
  };
  const sideChat = side && (
    <AnswerLinksContext value={answerLinksOf(side.id)}>
      <SideChat key={side.id} link={link} threadId={side.id} providers={providers} mentions={modules.has("files")} stealth={stealth} onOpen={onOpen} onSide={(id) => setSide({ id })} onClose={() => setSide(undefined)} />
    </AnswerLinksContext>
  );
  // The thread's actions, in its tab bar's … (and, on a phone, its header's): where it is, its changes, the docks and
  // the info card, then the thread's own menu.
  // The thread's view of itself, at the top of the …: its changes, a restart and the info card.
  // None when it has nothing: the … then starts at Thread, with no line above it.
  const viewMenu = (git?.repository || (terminal && exited && !switching)) && (
    <DropdownMenuGroup>
            {git?.repository && (
              <DropdownMenuCheckboxItem checked={Boolean(changesTab)} disabled={!driving} onCheckedChange={toggleChanges}>
                <GitBranchIcon />
                <span className="max-w-48 truncate">{git.branch || t("git.changes")}</span>
                {git.files.length > 0 && <LineCounts additions={git.additions} deletions={git.deletions} />}
              </DropdownMenuCheckboxItem>
            )}
            {terminal && exited && !switching && (
              <DropdownMenuItem disabled={!driving || switching} onClick={() => void setMode(ThreadMode.TERMINAL)}>
                <RotateCwIcon />
                {t("thread.restart")}
              </DropdownMenuItem>
            )}
    </DropdownMenuGroup>
  );
  const threadMenu = (
    <ThreadMenuItems
      link={link}
      thread={thread}
      shown
      locked={!driving}
      onChanged={refresh}
      onOpen={onOpen}
      onRename={() => threadDialogs.rename(thread)}
      onSend={() => threadDialogs.send(thread)}
      onEnd={() => threadDialogs.end(thread)}
      onSettings={() => setSettingsAt("general")}
      top={
        project && (
          <>
                <DropdownMenuItem onClick={() => onProject?.(project)}>
                  <ProjectIcon project={project} className="size-4 rounded text-[0.55rem]" />
                  {project.name}
                </DropdownMenuItem>
            <DropdownMenuSeparator />
          </>
        )
      }
      extra={
        <>
    {/* The driver hands back control for someone watching to take. */}
    {driving && (clients?.length ?? 0) > 0 && (
      <DropdownMenuItem onClick={() => void release().then((s) => s && (settled(s), sendLayout(undefined)))}>
        <HandIcon />
        {t("drive.release")}
      </DropdownMenuItem>
    )}
    {takesSeats && here.length > 0 && (
      <DropdownMenuSub>
        <DropdownMenuSubTrigger openOnHover={false}>
          <UsersIcon />
          {t("drive.giveTo")}
        </DropdownMenuSubTrigger>
        <DropdownMenuSubContent>
          {here.map((p) => (
            <DropdownMenuItem key={p.userId} disabled={p.clients.includes(driver ?? "")} onClick={() => void give(p.clients[0], driver ?? "").then((s) => s && (settled(s), sendLayout(s.driver || undefined)))}>
              {p.name}
            </DropdownMenuItem>
          ))}
        </DropdownMenuSubContent>
      </DropdownMenuSub>
    )}
    {canSwitch && (
      <DropdownMenuItem disabled={busy || !driving || switching} title={busy ? t("thread.busyHelp") : undefined} onClick={() => (terminal ? void setMode(ThreadMode.STRUCTURED) : setConfirming(true))}>
        {terminal ? <BotIcon /> : <SquareTerminalIcon />}
        {t(terminal ? "thread.backToChat" : "thread.openInTerminal")}
      </DropdownMenuItem>
    )}
        </>
      }
    />
  );
  // What the dock's tabs read and do.
  const dockCtx: DockCtx = {
    mobile: isMobile,
    name: threadName(thread),
    corner,
    menu: threadMenu,
    view: viewMenu,
    setSlot,
    menuOf: (tab) => menus.current.get(tab) ?? [],
    people: <PeopleStack people={here} label={driving ? t("drive.watchers") : undefined} />,
    state: threadWorking(thread) || switching ? "working" : threadFailed(thread) ? "failed" : undefined,
    agentBrowsing: browserState?.control === BrowserControl.AGENT && browserState.agentThread === threadId,
    threads,
    toggle: (tab, on) => (on ? unhide(tab) : hideTabs([tab])),
    bulkOf,
    openThread: openThreadTab,
    listThreads: () => link.threads.listThreads({}).then((r) => newest(r.threads).filter((x) => !x.labels.archived)),
    pageNames: pageNames ?? {},
    // The host's projects for a new thread, this thread's first.
    listProjects: () =>
      link.projects.listProjects({}).then((r) => {
        const open = r.projects.filter((p) => !p.archived);
        return [...open.filter((p) => p.id === thread?.projectId), ...open.filter((p) => p.id !== thread?.projectId)];
      }),
    // A thread's surface opened in a group: the viewed thread's as its own tabs are, another's as its tabs are named.
    openFor: (owner, surface, into) => {
      if (owner === threadId) return openSurface(into, surface);
      dock.current?.addPanel({ id: newTabId(surface, taken(), owner), component: "pane", position: { referenceGroup: intoGroup(into) } });
    },
    offerFor: (owner) => (owner === threadId ? available : surfaces.filter((x) => x === "changes" || modules.has(x))),
    locked: !driving,
    nodeOf,
    fileOf,
    titleOf,
    available: driving ? available : [],
    open: openSurface,
    close: closeTabs,
    hide: hideTabs,
    drop: dropTabs,
    // Not on a phone, which opens a tab for a window anyway.
    popOut: isMobile ? undefined : popOut,
  };
  const main = (
      <div className="@container relative flex h-full min-h-0 min-w-0 flex-1 flex-col">
        <TabActions>
          <Button size="icon-sm" variant={info ? "secondary" : "ghost"} aria-pressed={info} aria-label={t("thread.info")} title={t("thread.info")} onClick={() => setInfo((v) => !v)}>
            <InfoIcon />
          </Button>
        </TabActions>
        {info && (
          <WhereCard
            host={host}
            cwd={thread.cwd}
            git={git}
            connection={direct ? "direct" : "relayed"}
            provider={provider?.displayName || thread.provider}
            onChanges={git?.repository && driving ? () => openSurface(undefined, "changes") : undefined}
            branches={driving ? { list: branches.branches, switching: branches.switching, onSwitch: branches.checkout } : undefined}
            // Right under the tab bar, whose … opens it: the conversation has no header of its own.
            className="animate-in fade-in-0 zoom-in-95 slide-in-from-top-2 duration-100 absolute top-2 right-3 z-10"
          >
            <WorkflowReader value={readWorkflowAgent}>
              <RunningAgents tasks={running} open={agentsOpen} onOpenChange={setAgentsOpen} workflows={agentGroups} onStop={driving ? stopTask : undefined} onGoTo={(b) => goTo.current?.(b.toolCallId, b.callSeq)} />
            </WorkflowReader>
          </WhereCard>
        )}

        {/* The sidebar's copy is shown, but the host keeps failing to say more. */}
        {!fresh && failures > 1 && loadError && (
          <div className="bg-destructive/10 flex items-center gap-2 border-b px-3 py-1.5 text-sm" role="alert">
            <p className="text-destructive min-w-0 flex-1 truncate">{loadError}</p>
            <Button size="sm" variant="outline" onClick={retry}>
              {t("common.retry")}
            </Button>
          </div>
        )}
        {terminal && switching ? (
          // Its end, as the host closes it for the switch, is no exit to report.
          <Spinner className="text-muted-foreground m-auto" />
        ) : terminal ? (
          <TerminalView key={terminalRun} link={link} threadId={threadId} driving={driving} onExit={() => setExited(true)} />
        ) : (
          // A wrapper that is always there, so opening the side chat never remounts the conversation.
          <div className="flex min-h-0 flex-1">
            <div className="flex min-w-0 flex-1 flex-col">
              <AnswerLinksContext value={answerLinks}>
                <AgentGroups value={groups}>
                  <Chat link={link} thread={thread} busy={busy} refresh={refresh} onStatus={loadGit} onOpen={onOpen} mentions={modules.has("files")} provider={provider} providers={providers} locked={!driving} pending={pending} onThread={setThread} onTools={agentTools} onTurns={setTurns} onWorkflows={setWorkflows} background={running} onBackground={() => (setInfo(true), setAgentsOpen(true))} goTo={goTo} onTurnChanges={showTurn} onSide={(id) => setSide({ id })} />
                </AgentGroups>
              </AnswerLinksContext>
            </div>
            {sideChat && !isMobile && <div className="flex w-[min(32rem,45%)] shrink-0 flex-col border-l">{sideChat}</div>}
          </div>
        )}
        <Sheet open={Boolean(side) && isMobile} onOpenChange={(open) => !open && setSide(undefined)}>
          <SheetContent side="right" className="gap-0 p-0 data-[side=right]:w-full sm:max-w-md" showCloseButton={false}>
            <SheetTitle className="sr-only">{t("side.title")}</SheetTitle>
            {isMobile && sideChat}
          </SheetContent>
        </Sheet>
        <ConfirmDialog
          open={confirming}
          onClose={() => setConfirming(false)}
          title={t("thread.switchTitle")}
          description={t("thread.switchDescription")}
          cancel={t("thread.stayInChat")}
          confirm={t("thread.openInTerminal")}
          onConfirm={() => setMode(ThreadMode.TERMINAL)}
        />
        <ThreadSettingsDialog
          link={link}
          thread={thread}
          section={settingsAt}
          onSection={setSettingsAt}
          onClose={() => setSettingsAt(undefined)}
          driving={driving}
          onThread={setThread}
          providerName={provider?.displayName || thread.provider}
        />
        {threadDialogs.dialogs}
        <ConfirmDialog
          open={discarding !== undefined}
          onClose={() => setDiscarding(undefined)}
          title={t("files.discard")}
          description={t("files.discardHelp")}
          cancel={t("files.keepEditing")}
          confirm={t("files.discardConfirm")}
          destructive
          onConfirm={() => {
            discarding?.();
            setDiscarding(undefined);
          }}
        />
      </div>
  );
  // A tab's own window, opened by someone watching a tab the driver uses in a window of theirs: the tab alone, watched.
  if (onlyTab)
    return (
      <div className="bg-background fixed inset-0 flex flex-col">
        {inLayout && !inLayout.includes(onlyTab) ? (
          <p className="text-muted-foreground m-auto p-4 text-center text-sm">{t("dock.tabGone")}</p>
        ) : inLayout && drawn(onlyTab) ? (
          pane(onlyTab)
        ) : (
          <Spinner className="text-muted-foreground m-auto" />
        )}
      </div>
    );
  // One dock around the conversation, whatever is open in it: the conversation and every pane are drawn here once,
  // into nodes of their own the dock only shows, so none is drawn again and nothing typed is lost.
  const tabUrl = (tab: TabId) => `${import.meta.env.BASE_URL}hosts/${link.hostId}/threads/${threadId}/tabs/${tab}`;
  return (
    <DockContext value={dockCtx}>
      <div className="flex min-h-0 min-w-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          {/* Watching rather than driving: said above the tabs, with the way in when there is one. */}
          {seat && !driving && <WatchingBanner driver={driver} other={other} onTake={mayTake ? () => askToTake(driver ?? "") : undefined} />}
          <div ref={setStrip} className="shrink-0" />
          <DockviewReact
            className="min-h-0 flex-1"
            theme={inabaTheme}
            components={dockParts}
            defaultTabComponent={DockTab}
            prefixHeaderActionsComponent={DockCorner}
            leftHeaderActionsComponent={DockAdd}
            rightHeaderActionsComponent={DockMore}
            // Its own list of the tabs that do not fit is not the app's menu: DockMore has one (DockOverflow).
            disableTabsOverflowList
            // The browser's own scrolling, so a tab brought to the front can be scrolled into the strip.
            scrollbars="native"
            watermarkComponent={DockEmpty}
            locked={!driving}
            disableDnd={!driving}
            popoutUrl={`${import.meta.env.BASE_URL}popout.html`}
            onReady={({ api }) => {
              dock.current = api;
              const tabsNow = () => setTabs(api.panels.map((p) => p.id).filter((id) => id !== CONVERSATION));
              const changed = () => {
                setDockRev((n) => n + 1);
              };
              api.onDidAddPanel((panel) => {
                tabsNow();
                setHidden((h) => (h.includes(panel.id) ? h.filter((x) => x !== panel.id) : h));
              });
              api.onDidRemovePanel((panel) => {
                tabsNow();
                unsaved.current.delete(panel.id);
              });
              api.onDidLayoutChange(changed);
              // The tab in front gives its group's … its actions.
              api.onDidActivePanelChange(changed);
              // The window's size is part of the layout, for those who open the tab in a window of their own.
              api.onDidPopoutGroupSizeChange(changed);
              api.onDidOpenPopoutWindowFail(() => toast.error(t("dock.windowBlocked")));
              place(unplaced.current ?? readLayout("{}")!);
              changed();
            }}
          />
        </div>
      </div>
      {createPortal(<TabSlot.Provider value={slots[CONVERSATION]}>{main}</TabSlot.Provider>, nodeOf(CONVERSATION))}
      {tabs.map((tab) =>
        createPortal(
          <TabSlot.Provider value={slots[tab]}>
            <TabMenu.Provider value={menuSetter(tab)}>
            {drawn(tab) && pane(tab)}
            </TabMenu.Provider>
            {/* The driver's own window shows it; everyone else is told, and may open one of their own. A driver gone
                without saving (the browser closed) leaves its popouts in the layout: with the seat free, they are not. */}
            {!driving && !!driver && popouts[tab] && <PoppedOut own={!!driver && !other} url={tabUrl(tab)} name={`inaba-${threadId}-${tab}`} size={popouts[tab]} />}
          </TabSlot.Provider>,
          nodeOf(tab),
          tab,
        ),
      )}
    </DockContext>
  );
}

// Events read at a time going back; a thread opens at its last OPEN, back to where that turn began, so the newest turn shows sooner.
const PAGE = 1000;
const OPEN = 300;

/** What the chat map says of a message of the user's: its text, or what it attached. */
const exchangeText = (it: Extract<Item, { type: "user" }>) => it.text || it.attachments.map((a) => a.name || a.path).join(", ");

/**
 * The user's messages from ListEvents' messages, as the map lists them: a rewind takes back those from the one it
 * went to. Not the conversation, which the host folds: only which messages stand.
 */
function messagesOf(events: Event[]): Extract<Item, { type: "user" }>[] {
  let out: Extract<Item, { type: "user" }>[] = [];
  for (const e of events) {
    const p = e.payload;
    if (p.case === "userMessage" && !p.value.resume) out.push({ type: "user", text: p.value.text, at: 0, seq: e.seq, attachments: p.value.attachments });
    else if (p.case === "rewound") out = out.filter((m) => m.seq < p.value.toSeq);
  }
  return out;
}
const isThreadTab = (tab: TabId) => tab.startsWith(THREAD_TAB);
const isHostTerminalTab = (tab: TabId) => tab.startsWith(HOST_TERMINAL_TAB);
const isNewThreadTab = (tab: TabId) => tab.startsWith(NEW_THREAD_TAB);
const isPageTab = (tab: TabId) => tab.startsWith(PAGE_TAB);
// Tabs of no thread: the host's terminals and pages, and a new thread, which say nothing of the thread viewed.
const isThreadless = (tab: TabId) => isHostTerminalTab(tab) || isNewThreadTab(tab) || isPageTab(tab);

/** A project's new thread as a tab: the project read from the host, then the page that starts it. */
function NewThreadTab({ link, host, projectId, onProject, onCreated }: { link: HostLink; host?: Host; projectId: string; onProject: (p: Project) => void; onCreated: (id: string) => void }) {
  const [project, setProject] = useState(() => cached(link.hostId, "projects", ProjectSchema)?.find((p) => p.id === projectId));
  useEffect(() => {
    if (!project) link.projects.listProjects({}).then((r) => setProject(r.projects.find((p) => p.id === projectId)), showError);
  }, [link, projectId]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (project) onProject(project);
  }, [project?.name]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!project) return <Spinner className="text-muted-foreground m-auto" />;
  return <NewThreadView link={link} host={host} project={project} onCreated={onCreated} />;
}
// The file tree's first step: the project's name, with the worktree's own folder after it when the thread has one;
// a thread outside any project, its folder's name.
const fileRoot = (thread: Thread, project?: string) => {
  const folder = pathNames(thread.cwd).at(-1) ?? "";
  return !project ? folder : thread.worktree ? `${project} (${folder})` : project;
};
const tabNumber = (tab: TabId) => localOf(tab).split("-")[1];
const sideTabTitle = { changes: "git.changes", files: "files.title", browser: "browser.title", devices: "devices.title", desktop: "desktop.title", shell: "shell.title" } as const;
const sideTabIcon = { changes: GitBranchIcon, files: FolderTreeIcon, browser: GlobeIcon, devices: SmartphoneIcon, desktop: MonitorIcon, shell: SquareTerminalIcon };

/** A terminal in the thread's folder, one of as many as the user opens; it can start again once its shell exits. */
function ShellPane({ link, threadId, shellId, driving }: { link: HostLink; threadId: string; shellId: string; driving: boolean }) {
  const { t } = useI18n();
  // Counts restarts, so the view attaches to the new process.
  const [run, setRun] = useState(0);
  const [exited, setExited] = useState(false);
  // Whether it is handed to an agent, as its stream says; unset for a host from before sharing.
  const [share, setShare] = useState<TerminalShare>();
  // Only ever to this thread's own agent: the host refuses any other.
  const shareTo = (req: { agentThreadId?: string; hold?: boolean }) => link.shell.shareShell({ threadId, shellId, ...req }).then((r) => setShare(r.share));
  const actions: ShareActions = { hold: () => shareTo({ hold: true }), giveBack: () => shareTo({ agentThreadId: threadId }), stop: () => shareTo({}) };
  return (
    <section className="relative flex h-full min-h-0 flex-col" aria-label={t("shell.title")}>
      {/* Only the driver hands the shell over or takes it back; everyone watching sees who has it. */}
      <ShareBanner share={share} actions={driving ? actions : undefined} />
      <TerminalView key={run} link={link} threadId={threadId} shell={shellId} driving={driving} onShare={setShare} onExit={() => (setExited(true), setShare(undefined))} />
      {driving && share && !share.threadId && !exited && (
        <Button className="absolute right-2 bottom-2 opacity-60 hover:opacity-100" size="xs" variant="secondary" onClick={() => void shareTo({ agentThreadId: threadId }).catch(showError)}>
          <BotIcon data-icon="inline-start" />
          {t("termShare.hand")}
        </Button>
      )}
      {exited && (
        <Button
          className="absolute top-2 right-2"
          size="sm"
          variant="secondary"
          disabled={!driving}
          onClick={() => {
            setExited(false);
            setRun((n) => n + 1);
          }}
        >
          <RotateCwIcon data-icon="inline-start" />
          {t("shell.restart")}
        </Button>
      )}
    </section>
  );
}


/** What the dock's parts, which dockview draws, read from the thread and do in it. */
type DockCtx = {
  mobile: boolean;
  /** The thread's name, its conversation tab's. */
  name: string;
  /** The group whose tab bar is top left, which starts with the sidebar's toggle. */
  corner?: string;
  /** The thread's actions, at the top of the … of the tab bar whose tab in front is the conversation. */
  menu: ReactNode;
  /** The thread's view toggles, at the top of that same …. */
  view: ReactNode;
  /** Who else has the thread open, beside that same …. */
  people: ReactNode;
  /** Where a tab's own buttons go, set by its group's header while it is in front. */
  setSlot: (tab: TabId, el: HTMLElement | null) => void;
  /** A tab's own … items (useTabMenu). */
  menuOf: (tab: TabId) => TabMenuItem[];
  /** The conversation's tab says the thread is at work, or failed. */
  state?: "working" | "failed";
  /** Whether this thread's agent is at work in its browser: the browser tabs' icons say so, the tab in front staying. */
  agentBrowsing: boolean;
  /** Each thread with tabs in the dock, and its tabs: in the dock or hidden. */
  threads: TabThread[];
  /** Puts a tab in the dock, or hides it, what it shows kept. */
  toggle: (tab: TabId, on: boolean) => void;
  bulkOf: (thread: string) => { hideOthers: () => void; hideOwn: () => void; closeOwn: () => void };
  /** Opens a thread's conversation as a tab, in a group. */
  openThread: (id: string, group: string) => void;
  /** The host's threads, for the + after the tabs. */
  listThreads: () => Promise<Thread[]>;
  /** The app's pages' tabs' names. */
  pageNames: Record<TabId, string>;
  /** The host's projects, for a new thread from the + after the tabs: the viewed thread's first. */
  listProjects: () => Promise<Project[]>;
  /** Opens a surface of a thread in a group, and which a thread offers. */
  openFor: (thread: string, surface: Surface, group: string) => void;
  offerFor: (thread: string) => Surface[];
  /** Watching someone else drive: the dock shows what they show, and nothing here changes it. */
  locked: boolean;
  nodeOf: (id: string) => HTMLElement;
  /** The file a files tab shows, to name it by. */
  fileOf: Record<TabId, string | undefined>;
  /** The page title of each browser tab. */
  titleOf: Record<TabId, string | undefined>;
  /** The surfaces a group offers to open. */
  available: Surface[];
  /** Opens a surface in a group, by its id. */
  open: (group: string, surface: Surface) => void;
  close: (tabs: TabId[]) => void;
  /** Takes tabs out of the view, what they show kept. */
  hide: (tabs: TabId[]) => void;
  /** Takes tabs out in bulk: the viewed thread's closed, other threads' hidden, never ending another thread's terminal or page. */
  drop: (tabs: TabId[]) => void;
  popOut?: (tab: TabId) => void;
};
const DockContext = createContext<DockCtx | undefined>(undefined);
const useDock = () => useContext(DockContext)!;
// The dock in the app's own colours, light and dark (index.css).
const inabaTheme: DockviewTheme = { name: "inaba", className: "dockview-theme-inaba" };

/** Puts a node of the page here, and leaves it be once this goes: another place may have taken it already. */
function Mount({ node, className }: { node: HTMLElement; className?: string }) {
  const ref = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = ref.current!;
    el.appendChild(node);
    return () => {
      if (node.parentNode === el) el.removeChild(node);
    };
  }, [node]);
  return <div ref={ref} className={className} />;
}

/** A panel of the dock: it only shows the node its tab, or the conversation, is drawn in. */
function DockSlot({ api }: IDockviewPanelProps) {
  const { nodeOf } = useDock();
  return <Mount node={nodeOf(api.id)} className="h-full" />;
}
const dockParts = { [CONVERSATION]: DockSlot, pane: DockSlot };

/** A tab in the dock: what it shows, a close button and a right-click menu for the driver. dockview drags it. */
function DockTab({ api }: IDockviewPanelHeaderProps) {
  const { t } = useI18n();
  const dock = useDock();
  // Its right-click menu, open.
  const [menu, setMenu] = useState(false);
  const tab = api.id;
  // shortcut: no menu in a popped-out window, as menus open in the main window's page; give them that window's body if it is missed.
  const inWindow = api.location.type === "popout";
  // The thread it is of, by name, for a tab that is not a conversation.
  const viewed = dock.threads[0]?.id ?? "";
  const owner = tab === CONVERSATION || isThreadTab(tab) || isHostTerminalTab(tab) || isNewThreadTab(tab) || isPageTab(tab) ? undefined : dock.threads.find((x) => x.id === ownerOf(tab, viewed))?.name;
  return (
    <div
      className="relative flex h-full items-center gap-1.5 px-3 text-sm"
      onContextMenu={(e) => {
        e.preventDefault();
        if (!dock.locked && !inWindow) setMenu(true);
      }}
    >
      <TabLabel tab={tab} />
      <DropdownMenu open={menu} onOpenChange={setMenu}>
        <DropdownMenuTrigger render={<span aria-hidden className="pointer-events-none absolute inset-0" />} />
        <DropdownMenuContent align="start" className="w-auto whitespace-nowrap">
          {/* A terminal, page or file tree says whose it is: the dock can hold several threads'. */}
          {owner && (
            <>
              <DropdownMenuGroup>
                <DropdownMenuLabel className="flex items-center gap-1.5">
                  <BotIcon className="size-4 shrink-0" />
                  <span className="max-w-60 truncate">{owner}</span>
                </DropdownMenuLabel>
              </DropdownMenuGroup>
              <DropdownMenuSeparator />
            </>
          )}
          <TabMenuItems tab={tab} group={api.group.id} out={inWindow} list={api.group.panels.map((p) => p.id).filter((x) => x !== CONVERSATION)} after="dock.closeRight" />
        </DropdownMenuContent>
      </DropdownMenu>
      {/* A phone has no right-click: the same menu, from a button of its own beside the close. */}
      {!dock.locked && !inWindow && dock.mobile && (
        <span
          role="button"
          tabIndex={-1}
          aria-label={t("tabs.tabMenu")}
          className="hover:bg-muted rounded-sm opacity-60 hover:opacity-100"
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => {
            e.stopPropagation();
            setMenu(true);
          }}
        >
          <EllipsisVerticalIcon className="size-3.5" />
        </span>
      )}
      {!dock.locked && (
        <span
          role="button"
          tabIndex={-1}
          aria-label={t("palette.close")}
          className="hover:bg-muted rounded-sm opacity-60 hover:opacity-100"
          // Not the start of a drag, nor a click that brings the tab to the front.
          onPointerDown={(e) => e.stopPropagation()}
          onClick={(e) => {
            e.stopPropagation();
            dock.close([tab]);
          }}
        >
          <XIcon className="size-3.5" />
        </span>
      )}
    </div>
  );
}

/** A tab's icon and name: the file it shows, its page's title, or its surface's with its number. */
function TabLabel({ tab }: { tab: TabId }) {
  const { t } = useI18n();
  const dock = useDock();
  const Icon = isThreadTab(tab) || tab === CONVERSATION ? BotIcon : isHostTerminalTab(tab) ? SquareTerminalIcon : isNewThreadTab(tab) ? SquarePenIcon : isPageTab(tab) ? LayoutListIcon : (sideTabIcon[surfaceOf(tab)] ?? FileIcon);
  const state = tab === CONVERSATION ? dock.state : undefined;
  const viewed = dock.threads[0]?.id ?? "";
  const browsing = dock.agentBrowsing && surfaceOf(tab) === "browser" && ownerOf(tab, viewed) === viewed;
  const name = tab === CONVERSATION ? dock.name : (dock.fileOf[tab] ?? dock.titleOf[tab] ?? dock.pageNames[tab]);
  // A thread's tab is named once its thread is read.
  if (!name && (isThreadTab(tab) || isHostTerminalTab(tab) || isNewThreadTab(tab) || isPageTab(tab))) return <Icon className="size-4 shrink-0" />;
  // A surface this build does not know (from a newer client's layout) shows its id.
  const title: MessageKey | undefined = sideTabTitle[surfaceOf(tab)];
  return (
    <>
      {state === "working" ? <Spinner className="text-muted-foreground size-4 shrink-0" /> : state === "failed" ? <CircleAlertIcon className="text-destructive size-4 shrink-0" /> : <Icon className={cn("size-4 shrink-0", browsing && "text-warning")} />}
      {name ? (
        <span className="max-w-40 truncate" title={name}>
          {dock.fileOf[tab] ? name.split("/").at(-1) : name}
        </span>
      ) : (
        <span className="whitespace-nowrap">
          {title ? t(title) : tab}
          {tabNumber(tab) && tabNumber(tab) !== "1" && <span className="text-muted-foreground ml-1 tabular-nums">{tabNumber(tab)}</span>}
        </span>
      )}
    </>
  );
}

/**
 * A tab's menu, on its right-click and in Open Tabs: where it goes, and closing it and the tabs around it.
 * `list` is the tabs it is among, in order, and `after` names those after it.
 */
function TabMenuItems({ tab, group, out, hidden = false, list, after }: { tab: TabId; group: string; out: boolean; hidden?: boolean; list: TabId[]; after: MessageKey }) {
  const { t } = useI18n();
  const dock = useDock();
  return (
    <>
      {/* Not another thread's surface, whose window (tabUrl) would read it as this thread's, nor a new tab, which only the driver picks in. */}
      {/* The conversation stays in this window: the page around it is the thread's. */}
      {dock.popOut && !out && !hidden && localOf(tab) === tab && tab !== CONVERSATION && (
        <DropdownMenuItem onClick={() => dock.popOut!(tab)}>
          <ExternalLinkIcon />
          {t("dock.popOut")}
        </DropdownMenuItem>
      )}
      {/* The tabs of the thread this tab is of, or of every other: the dock can hold several threads'. */}
      {!hidden && !out && !isThreadless(tab) && (
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>
            <BotIcon />
            {t("tabs.threads")}
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="w-auto whitespace-nowrap">
            <DropdownMenuItem variant="destructive" onClick={() => dock.bulkOf(ownerOf(tab, dock.threads[0]?.id ?? "")).closeOwn()}>
              {t("tabs.closeThread")}
            </DropdownMenuItem>
            <DropdownMenuItem disabled={dock.threads.length < 2} onClick={() => dock.bulkOf(ownerOf(tab, dock.threads[0]?.id ?? "")).hideOthers()}>
              {t("tabs.hideOtherThreads")}
            </DropdownMenuItem>
          </DropdownMenuSubContent>
        </DropdownMenuSub>
      )}
      <DropdownMenuItem variant="destructive" onClick={() => dock.close([tab])}>
        <XIcon />
        {t("palette.close")}
      </DropdownMenuItem>
      <DropdownMenuItem variant="destructive" disabled={list.length < 2} onClick={() => dock.drop(list.filter((x) => x !== tab))}>
        <ListXIcon />
        {t("dock.closeOthers")}
      </DropdownMenuItem>
      <DropdownMenuItem variant="destructive" disabled={list.at(-1) === tab} onClick={() => dock.drop(list.slice(list.indexOf(tab) + 1))}>
        {after === "tabs.closeBelow" ? <ArrowDownToLineIcon /> : <ArrowRightToLineIcon />}
        {t(after)}
      </DropdownMenuItem>
    </>
  );
}

/** A tab as Open Tabs lists it: whether it is in the dock, its group there, and whether in a window of its own. */
/** A thread with tabs in the dock, as the tab bars' menus list it: its tabs, each in the dock or hidden. */
type TabThread = { id: string; name: string; tabs: { tab: TabId; on: boolean }[] };

/** What a tab of a thread's surface reads of its thread: the thread, whether this browser drives it, and its git status. */
type Owner = { id: string; thread: Thread; driving: boolean; git?: GitStatus; loadGit: (known?: GitStatus) => unknown; projectName?: string };

/**
 * Another thread's surface in this one's dock: that thread read and followed, and its own seat held, as a side chat
 * holds its fork's. Followed, so its changes read again and offer no restore while it runs a turn.
 * shortcut: each such tab, and that thread's conversation tab, beats for the same seat and follows the thread apart, so
 * one closing lets the seat go until the others' next beat; hold one seat and stream per thread if that shows.
 */
function Foreign({ link, threadId, stealth, children }: { link: HostLink; threadId: string; stealth: boolean; children: (owner: Owner) => ReactNode }) {
  const { t } = useI18n();
  const driving = useSideSeat(link.hostId, threadId, stealth) === true;
  // A thread deleted since its tab was opened says so here, rather than a spinner and a toast for each of its tabs.
  const [gone, setGone] = useState(false);
  const { thread, fresh, refresh, onEvents } = useThread(link, threadId, (e) => setGone(ConnectError.from(e).code === Code.NotFound));
  useEffect(() => {
    void refresh();
  }, [refresh]);
  // Its events, from where the host's read left off, each asking for a read of the thread, as its own screen does in a terminal.
  const known = fresh && !gone;
  const followed = useRef(0n);
  followed.current = thread?.lastSeq ?? 0n;
  useEffect(() => {
    if (!known) return;
    const abort = new AbortController();
    void (async () => {
      while (!abort.signal.aborted) {
        try {
          for await (const event of link.threads.subscribe({ threadId, afterSeq: followed.current }, { signal: abort.signal })) {
            followed.current = event.seq;
            onEvents();
          }
        } catch (e) {
          if (ConnectError.from(e).code === Code.NotFound) return setGone(true);
        }
        await link.settle(abort.signal);
      }
    })();
    return () => abort.abort();
  }, [known, link, threadId, onEvents]);
  const [git, loadGit] = useGit(link, threadId, thread?.status);
  if (gone) return <p className="text-muted-foreground m-auto p-4 text-center text-sm">{t("dock.threadGone")}</p>;
  if (!thread) return <Spinner className="text-muted-foreground m-auto" />;
  const projectName = thread.projectId ? cached(link.hostId, "projects", ProjectSchema)?.find((p) => p.id === thread.projectId)?.name : undefined;
  return children({ id: threadId, thread, driving, git, loadGit, projectName });
}

/** Before the top left group's tabs: the sidebar's toggle. No other group has anything there. */
function DockCorner({ group }: IDockviewHeaderActionsProps) {
  const dock = useDock();
  if (dock.corner !== group.id) return null;
  return (
    <div className="flex h-full items-center px-1">
      <SidebarTrigger />
    </div>
  );
}

/**
 * Right after a group's last tab, as a browser's: for the driver, a search of the host's threads, the few latest shown
 * until something is typed; the one picked opens here as a tab.
 */
function DockAdd({ group, newTab }: Pick<IDockviewHeaderActionsProps, "group"> & { newTab?: boolean }) {
  const { t } = useI18n();
  const dock = useDock();
  const [open, setOpen] = useState(false);
  const [threads, setThreads] = useState<Thread[]>();
  const [query, setQuery] = useState("");
  // The thread picked first, whose conversation or surfaces are offered next.
  const [picked, setPicked] = useState<Thread>();
  // Picking a project for a new thread, once its projects are read.
  const [projects, setProjects] = useState<Project[]>();
  if (dock.locked || group.api.location.type === "popout") return null;
  // Untyped, the viewed thread first under its own heading, then the latest others.
  const here = query ? undefined : threads?.find((x) => x.id === dock.threads[0]?.id);
  const listed = query ? threads : threads?.filter((x) => x !== here).slice(0, 8);
  const done = () => setOpen(false);
  const row = (th: Thread) => (
    <CommandItem key={th.id} value={`${threadName(th)} ${th.id}`} onSelect={() => setPicked(th)}>
      <BotIcon />
      <span className="truncate">{threadName(th)}</span>
      <ChevronRightIcon className="text-muted-foreground ml-auto" />
    </CommandItem>
  );
  return (
    <div className="flex h-full items-center px-1">
      <Popover
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          setQuery("");
          setPicked(undefined);
          setProjects(undefined);
          if (next) dock.listThreads().then(setThreads, showError);
        }}
      >
        <PopoverTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t(newTab ? "tabs.new" : "thread.openInNewTab")} title={t(newTab ? "tabs.new" : "thread.openInNewTab")} />}>
          {newTab ? <NewTabIcon /> : <PlusIcon />}
        </PopoverTrigger>
        <PopoverContent className="w-72 p-0" align={newTab ? "end" : "start"}>
          <Command key={picked?.id ?? (projects ? "projects" : "")}>
            {!picked && !projects && <CommandInput placeholder={t("tabs.findThread")} value={query} onValueChange={setQuery} />}
            <CommandList>
              {projects ? (
                <CommandGroup>
                  <CommandItem value="back" onSelect={() => setProjects(undefined)}>
                    <ChevronLeftIcon />
                    <span className="text-muted-foreground truncate">{t("thread.new")}</span>
                  </CommandItem>
                  {projects.map((p) => (
                    <CommandItem
                      key={p.id}
                      value={`${p.name} ${p.id}`}
                      onSelect={() => {
                        dock.openThread(NEW_THREAD_TAB + p.id, group.id);
                        done();
                      }}
                    >
                      <ProjectIcon project={p} />
                      <span className="truncate">{p.name}</span>
                    </CommandItem>
                  ))}
                </CommandGroup>
              ) : picked ? (
                <CommandGroup>
                  <CommandItem value="back" onSelect={() => setPicked(undefined)}>
                    <ChevronLeftIcon />
                    <span className="text-muted-foreground truncate">{threadName(picked)}</span>
                  </CommandItem>
                  <CommandItem
                    value="thread"
                    onSelect={() => {
                      dock.openThread(picked.id, group.id);
                      done();
                    }}
                  >
                    <BotIcon />
                    {t("tabs.threadMenu")}
                  </CommandItem>
                  {dock.offerFor(picked.id).map((surface) => {
                    const Icon = sideTabIcon[surface];
                    return (
                      <CommandItem
                        key={surface}
                        value={surface}
                        onSelect={() => {
                          dock.openFor(picked.id, surface, group.id);
                          done();
                        }}
                      >
                        <Icon />
                        {t(sideTabTitle[surface])}
                      </CommandItem>
                    );
                  })}
                </CommandGroup>
              ) : threads === undefined ? (
                <Spinner className="text-muted-foreground mx-auto my-3" />
              ) : (
                <>
                  <CommandEmpty>{t("search.none")}</CommandEmpty>
                  {here && (
                    <>
                      <CommandGroup heading={t("tabs.thisThread")}>{row(here)}</CommandGroup>
                      <CommandSeparator />
                    </>
                  )}
                  <CommandGroup heading={here ? t("tabs.threads") : undefined}>{listed?.map(row)}</CommandGroup>
                  <CommandSeparator />
                  <CommandGroup forceMount>
                    <CommandItem value="new-thread" forceMount onSelect={() => dock.listProjects().then(setProjects, showError)}>
                      <SquarePenIcon />
                      {t("thread.new")}
                      <ChevronRightIcon className="text-muted-foreground ml-auto" />
                    </CommandItem>
                  </CommandGroup>
                </>
              )}
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
    </div>
  );
}

/**
 * After a group's tabs, as an editor's: a menu of the threads with tabs in the dock, each with its tabs, checked while
 * in the dock and hidden when unchecked (what they show kept), and the thread's bulk actions. Only the driver changes them.
 */
function DockMore({ group, activePanel, containerApi }: IDockviewHeaderActionsProps) {
  const { t } = useI18n();
  const dock = useDock();
  // shortcut: none in a popped-out window, as menus open in the main window's page.
  if (group.api.location.type === "popout") return null;
  // The tab in front gives its actions to its group's …: the conversation the thread's, every tab its own tab's.
  const front = activePanel?.id;
  const thread = front === CONVERSATION;
  // Open Tabs is the current thread's: the one whose tab is in front here, else the one viewed (listed first).
  const viewed = dock.threads[0]?.id ?? "";
  const current = dock.threads.find((x) => x.id === (front ? ownerOf(front, viewed) : viewed)) ?? dock.threads[0];
  const bulk = dock.bulkOf(current?.id ?? viewed);
  const listed = current?.tabs.filter((x) => !(x.on && (x.tab === CONVERSATION || isThreadTab(x.tab)))) ?? [];
  const offer = current ? dock.offerFor(current.id) : [];
  const panes = containerApi.groups.filter((g) => g.api.location.type === "grid" && g.activePanel);
  return (
    <div className="flex h-full items-center gap-2 px-1">
      {thread && dock.people}
      {/* The tab in front's own buttons (TabActions), keyed so the slot moves with it. */}
      <DockOverflow group={group} />
      {front && <TabSlotHost key={front} tab={front} />}
      {/* With nothing open beside the conversation, a new tab from beside it: it opens to the conversation's right. */}
      {thread && !dock.threads.some((x) => x.tabs.some((tab) => tab.on && tab.tab !== CONVERSATION)) && <DockAdd group={group} newTab />}
      {/* This thread's tabs, from a button of their own: not for a tab of no thread. */}
      {!(front && isThreadless(front)) && (
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("tabs.open")} title={t("tabs.open")} />}>
            <TabsIcon />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-auto whitespace-nowrap">
            {current && (
              <>
                {/* Whose tabs these are: the dock can hold several threads'. */}
                <DropdownMenuGroup>
                  <DropdownMenuLabel className="flex items-center gap-1.5">
                    <BotIcon className="size-4 shrink-0" />
                    <span className="max-w-60 truncate">{current.name}</span>
                  </DropdownMenuLabel>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                {/* Its conversation only while hidden: shown, it is the page itself. */}
                {listed.length === 0 && <DropdownMenuItem disabled>{t("tabs.none")}</DropdownMenuItem>}
                {listed.map(({ tab, on }) => (
                  <DropdownMenuCheckboxItem key={tab} checked={on} disabled={dock.locked} onCheckedChange={(next) => dock.toggle(tab, next)}>
                    <TabLabel tab={tab} />
                  </DropdownMenuCheckboxItem>
                ))}
                {/* Every action under the one line, closing last. */}
                {!dock.locked && (offer.length > 0 || listed.length > 0) && (
                  <>
                    <DropdownMenuSeparator />
                    {offer.length > 0 && (
                      <DropdownMenuSub>
                        <DropdownMenuSubTrigger>
                          <PlusIcon />
                          {t("tabs.new")}
                        </DropdownMenuSubTrigger>
                        <DropdownMenuSubContent>
                          {offer.map((surface) => {
                            const Icon = sideTabIcon[surface];
                            return (
                              <DropdownMenuItem key={surface} onClick={() => dock.openFor(current.id, surface, group.id)}>
                                <Icon />
                                {t(sideTabTitle[surface])}
                              </DropdownMenuItem>
                            );
                          })}
                        </DropdownMenuSubContent>
                      </DropdownMenuSub>
                    )}
                    {listed.length > 0 && (
                      <>
                        <DropdownMenuSub>
                          <DropdownMenuSubTrigger>
                            <EyeOffIcon />
                            {t("tabs.hide")}
                          </DropdownMenuSubTrigger>
                          <DropdownMenuSubContent>
                            <DropdownMenuItem onClick={bulk.hideOthers}>{t("tabs.hideOthers")}</DropdownMenuItem>
                            <DropdownMenuItem onClick={bulk.hideOwn}>{t("tabs.hideThis")}</DropdownMenuItem>
                          </DropdownMenuSubContent>
                        </DropdownMenuSub>
                        <DropdownMenuItem variant="destructive" onClick={bulk.closeOwn}>
                          <XIcon />
                          {t("tabs.closeThis")}
                        </DropdownMenuItem>
                      </>
                    )}
                  </>
                )}
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("browser.more")} title={t("browser.more")} />}>
          <MoreHorizontalIcon />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto whitespace-nowrap">
          {thread && (
            <>
              {dock.view && (
                <>
                  {dock.view}
                  <DropdownMenuSeparator />
                </>
              )}
              <DropdownMenuSub>
                <DropdownMenuSubTrigger>
                  <BotIcon />
                  {t("tabs.threadMenu")}
                </DropdownMenuSubTrigger>
                <DropdownMenuSubContent className="w-auto whitespace-nowrap">{dock.menu}</DropdownMenuSubContent>
              </DropdownMenuSub>
            </>
          )}
          {front &&
            dock.menuOf(front).map((item) => (
              <DropdownMenuItem key={item.label} disabled={item.disabled} onClick={item.onSelect}>
                {item.icon}
                {item.label}
              </DropdownMenuItem>
            ))}
          {/* A phone shows one group of a split at a time (the one in front): the others are reached from here. */}
          {dock.mobile && panes.length > 1 && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Columns2Icon />
                {t("tabs.panes")}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent className="w-auto whitespace-nowrap">
                {panes.map((g) => (
                  <DropdownMenuItem key={g.id} className={cn(g === group && "bg-primary/10 font-medium")} aria-current={g === group || undefined} onClick={() => g.activePanel?.api.setActive()}>
                    {g.activePanel && <TabLabel tab={g.activePanel.id} />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
          {/* This group's own, under the tab's: emptied, it goes. Closing ends the viewed thread's tabs and only hides other threads' (drop). */}
          {!dock.locked && (
            <>
              {(thread || (front && dock.menuOf(front).length > 0)) && <DropdownMenuSeparator />}
              <DropdownMenuSub>
                {/* Red as a closing item is (variant destructive), its submenu holding the closing itself. */}
                <DropdownMenuSubTrigger data-variant="destructive" className="text-destructive focus:bg-destructive/10 focus:text-destructive data-popup-open:bg-destructive/10 data-popup-open:text-destructive dark:focus:bg-destructive/20 dark:data-popup-open:bg-destructive/20 *:[svg]:text-destructive">
                  <XIcon />
                  {t("tabs.closePane")}
                </DropdownMenuSubTrigger>
                <DropdownMenuSubContent className="w-auto whitespace-nowrap">
                  <DropdownMenuItem onClick={() => dock.hide(group.panels.map((p) => p.id))}>
                    <EyeOffIcon />
                    {t("tabs.hideAll")}
                  </DropdownMenuItem>
                  <DropdownMenuItem variant="destructive" onClick={() => dock.drop(group.panels.map((p) => p.id))}>
                    <XIcon />
                    {t("tabs.closeThis")}
                  </DropdownMenuItem>
                </DropdownMenuSubContent>
              </DropdownMenuSub>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}

/** Whether a group's tab strip has more tabs than it shows, watched as it is resized and tabs come and go. */
function useOverflowing(group: IDockviewHeaderActionsProps["group"]) {
  const [over, setOver] = useState(false);
  useEffect(() => {
    const strip = group.element.querySelector<HTMLElement>(".dv-tabs-container");
    if (!strip) return;
    const check = () => setOver(strip.scrollWidth > strip.clientWidth + 1);
    const resized = new ResizeObserver(check);
    resized.observe(strip);
    const changed = new MutationObserver(check);
    changed.observe(strip, { childList: true, subtree: true });
    check();
    // The tab brought to the front is scrolled wholly into the strip, picked from the list or opened anew.
    const front = group.api.onDidActivePanelChange(() =>
      requestAnimationFrame(() => strip.querySelector(".dv-active-tab")?.scrollIntoView({ block: "nearest", inline: "nearest" })),
    );
    return () => {
      resized.disconnect();
      changed.disconnect();
      front.dispose();
    };
  }, [group]);
  return over;
}

/** A group's tabs, from a chevron while they do not all fit its strip: the app's menu, the one in front shaded. */
function DockOverflow({ group }: { group: IDockviewHeaderActionsProps["group"] }) {
  const { t } = useI18n();
  const dock = useDock();
  const over = useOverflowing(group);
  if (!over) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("dock.allTabs")} title={t("dock.allTabs")} />}>
        <ChevronDownIcon />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto max-w-80 whitespace-nowrap">
        {group.panels.map((p) => (
          // The one in front shaded, as a picked row is: a tint of the theme's primary, so it reads apart from the hover in light and dark.
          <DropdownMenuItem key={p.id} className={cn(group.activePanel?.id === p.id && "bg-primary/10 font-medium")} aria-current={group.activePanel?.id === p.id || undefined} onClick={() => p.api.setActive()}>
            <TabLabel tab={p.id} />
            {/* Closes it as its tab's × does, the menu left open for the next. */}
            {!dock.locked && (
              <span
                role="button"
                tabIndex={-1}
                aria-label={t("palette.close")}
                title={t("palette.close")}
                className="hover:bg-muted ml-auto rounded-sm p-0.5 opacity-60 hover:opacity-100"
                onPointerDown={(e) => e.stopPropagation()}
                onClick={(e) => {
                  e.preventDefault();
                  e.stopPropagation();
                  dock.close([p.id]);
                }}
              >
                <XIcon className="size-3.5" />
              </span>
            )}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The place beside a group's … where the tab in front puts its own buttons (TabActions). */
function TabSlotHost({ tab }: { tab: TabId }) {
  const { setSlot } = useDock();
  // Stable, so the slot is set once and not cleared and set again at each draw.
  const ref = useCallback((el: HTMLSpanElement | null) => setSlot(tab, el), [setSlot, tab]);
  return <span className="flex items-center gap-1 empty:hidden" ref={ref} />;
}

/** An empty group: the surfaces to open in it, each with its key. */
function DockEmpty({ group }: IWatermarkPanelProps) {
  const { t } = useI18n();
  const dock = useDock();
  useKeybindings();
  if (!group || dock.available.length === 0) return null;
  return (
    <div
      className="flex h-full items-center justify-center outline-none"
      tabIndex={0}
      onKeyDown={(e) => {
        const surface = dock.available.find((x) => matches(e.nativeEvent, `dock.${x}`));
        if (surface) {
          e.preventDefault();
          dock.open(group.id, surface);
        }
      }}
    >
      <div className="grid w-56 gap-1">
        <p className="mb-2 text-center text-sm font-medium">{t("dock.openSurface")}</p>
        {dock.available.map((surface) => {
          const Icon = sideTabIcon[surface];
          return (
            <Button key={surface} variant="ghost" className="justify-start" onClick={() => dock.open(group.id, surface)}>
              <Icon data-icon="inline-start" />
              {t(sideTabTitle[surface])}
              <kbd className="text-muted-foreground bg-muted ml-auto rounded px-1.5 font-sans text-xs">{formatBinding(bindingOf(`dock.${surface}`))}</kbd>
            </Button>
          );
        })}
      </div>
    </div>
  );
}


/**
 * Over a tab the driver uses in a window of their own, for everyone else: says so, and opens the same tab in a window
 * of one's own, as big as theirs where the browser lets it (it may open a tab instead, or keep the window on screen).
 */
function PoppedOut({ own, url, name, size }: { /** The driver is this person, in another tab. */ own: boolean; url: string; name: string; size: { width: number; height: number } }) {
  const { t } = useI18n();
  return (
    <div className="bg-background absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 p-6 text-center">
      <ExternalLinkIcon className="text-muted-foreground size-6" />
      <p className="text-muted-foreground max-w-xs text-sm">{t(own ? "dock.poppedOwn" : "dock.poppedOther")}</p>
      <Button
        size="sm"
        variant="outline"
        onClick={() => {
          const w = window.open(url, name, size.width > 0 && size.height > 0 ? `popup,width=${size.width},height=${size.height}` : "popup");
          if (!w) return void toast.error(t("dock.windowBlocked"));
          // Its own page, apart from this one: it signs in and watches on its own.
          w.opener = null;
        }}
      >
        <ExternalLinkIcon data-icon="inline-start" />
        {t("dock.openWindow")}
      </Button>
    </div>
  );
}

/** A popped-out tab's window in the page's theme and font, now and as they change: dockview copies the styles, not these. */
function mirrorRoot(w: Window) {
  const copy = () => {
    const from = document.documentElement;
    const to = w.document.documentElement;
    to.className = from.className;
    to.style.cssText = from.style.cssText;
    to.lang = from.lang;
  };
  // Its own page replaces the blank one it opens on.
  w.addEventListener("load", copy);
  copy();
  const watch = new MutationObserver(copy);
  watch.observe(document.documentElement, { attributes: true, attributeFilter: ["class", "style", "lang"] });
  w.addEventListener("pagehide", () => watch.disconnect());
}

/**
 * Whether the side chat holds the driver seat of its own thread. It is there under a client id of its own, so
 * presence sees the pane like any browser on the fork: whoever else opens the fork finds it there and watches.
 */
function useSideSeat(hostId: string, threadId: string, stealth: boolean) {
  // Undefined until presence first answers.
  const [driving, setDriving] = useState<boolean>();
  useEffect(() => {
    let live = true;
    // Read at each beat: a duplicated tab may take a new CLIENT just after start.
    const client = () => `${CLIENT}.side`;
    const beat = (ask: { take?: boolean; release?: boolean } = {}) =>
      presence.heartbeat({ clientId: client(), hostId, threadId, projectId: "", visible: document.visibilityState === "visible", ...ask });
    const tick = () =>
      beat()
        .then(async (r) => {
          // A free seat goes by itself only to a pane alone on the thread, the same rule ThreadView follows.
          if (!r.driver && r.clients.length === 0 && !stealth) r = await beat({ take: true });
          if (live) setDriving(r.driver === client());
        })
        .catch(() => live && setDriving(false));
    void tick();
    const timer = setInterval(() => void tick(), 10_000);
    return () => {
      live = false;
      clearInterval(timer);
      // Lets the seat go at once, so someone alone on the fork takes it without waiting for presence to forget the pane.
      beat({ release: true }).catch(() => {});
    };
  }, [hostId, threadId, stealth]);
  return driving;
}

/** A thread's git status, read as it opens and again whenever its status changes: what changed in its folder is worth another look as it comes to rest. */
function useGit(link: HostLink, threadId: string, status: ThreadStatus | undefined) {
  const [git, setGit] = useState<GitStatus>();
  // A call made while the direct connection is still forming can fail once; one more try covers it.
  // A status like the one shown is kept as it is, so the changes panel does not read the whole diff again.
  const loadGit = useCallback(
    (known?: GitStatus) => {
      const set = (next?: GitStatus) => setGit((was) => (was && next && equals(GitStatusSchema, was, next) ? was : next));
      if (known) return set(known);
      const get = () => link.git.getStatus({ threadId });
      return get().then(set, () => new Promise((r) => setTimeout(r, 1500)).then(get).then(set, () => set(undefined)));
    },
    [link, threadId],
  );
  useEffect(() => void loadGit(), [loadGit]);
  const gitFor = useRef(status);
  useEffect(() => {
    const was = gitFor.current;
    gitFor.current = status;
    if (was !== undefined && was !== status) void loadGit();
  }, [loadGit, status]);
  return [git, loadGit] as const;
}

/**
 * A thread as the host last said, first as the sidebar last saw it, kept current by its conversation's stream,
 * which sends it whenever it changes; a terminal's events ask for one read a second later rather than one each.
 */
function useThread(link: HostLink, threadId: string, failed: (e: unknown) => void) {
  const [thread, setThread] = useState(() => cached(link.hostId, "threads", ThreadSchema)?.find((t) => t.id === threadId));
  // Whether the host has been read, not only the sidebar's copy.
  const [fresh, setFresh] = useState(false);
  const failed$ = useRef(failed);
  failed$.current = failed;
  // The newest read, so an older one that lands late is dropped.
  const read = useRef(0n);
  const take = useCallback((got: Thread) => {
    if (got.lastSeq < read.current) return;
    read.current = got.lastSeq;
    setThread(got);
    setFresh(true);
  }, []);
  const reading = useRef(0);
  const refresh = useCallback(() => {
    reading.current++;
    return link.threads
      .getThread({ threadId })
      .then(take, (e) => failed$.current(e))
      .finally(() => reading.current--);
  }, [link, threadId, take]);
  // The timer of the read events ask for: one read at a time, a second after.
  const soon = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(soon.current), []);
  const onEvents = useCallback((now = false) => {
    if (now && !reading.current) return void refresh();
    const go = () => {
      soon.current = undefined;
      // A read still on its way may have left before the event; look again once it is back.
      if (reading.current) soon.current = setTimeout(go, 1_000);
      else void refresh();
    };
    soon.current ??= setTimeout(go, 1_000);
  }, [refresh]);
  return { thread, fresh, take, refresh, onEvents };
}

/** A side chat (a fork of the thread made by /side), shown beside the conversation it came from. */
function SideChat({
  link,
  threadId,
  providers,
  mentions,
  stealth,
  onOpen,
  onSide,
  onClose,
  bare = false,
  onThread,
}: {
  link: HostLink;
  threadId: string;
  providers: Provider[];
  mentions: boolean;
  stealth: boolean;
  onOpen: (threadId: string) => void;
  onSide: (threadId: string) => void;
  onClose: () => void;
  /** In a tab of the dock, which names it and closes it: no header of its own. */
  bare?: boolean;
  /** Told the thread as it is read, for the tab's name. */
  onThread?: (thread: Thread) => void;
}) {
  const { t } = useI18n();
  // The fork's own seat, not the parent's: a watcher there cannot act through this pane.
  const seated = useSideSeat(link.hostId, threadId, stealth);
  // A side chat deleted elsewhere closes instead of showing an error forever.
  const { thread, refresh, take } = useThread(link, threadId, (e) => (showError(e), onClose()));
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const title = thread && threadName(thread);
  useEffect(() => {
    if (thread) onThread?.(thread);
  }, [thread]); // eslint-disable-line react-hooks/exhaustive-deps
  const label = bare ? (title ?? "") : t("side.title");
  return (
    <section aria-label={label} className="flex h-full min-h-0 flex-col">
      {!bare && <header className="flex h-10 shrink-0 items-center gap-2 border-b px-3">
        <SplitIcon className="text-muted-foreground size-4 shrink-0" />
        <span className="text-sm font-medium">{label}</span>
        {thread && <span className="text-muted-foreground min-w-0 truncate text-xs">{threadName(thread)}</span>}
        <div className="ml-auto flex shrink-0 items-center gap-1">
          <Button size="icon-sm" variant="ghost" aria-label={t("side.openThread")} title={t("side.openThread")} onClick={() => onOpen(threadId)}>
            <ExternalLinkIcon />
          </Button>
          <Button size="icon-sm" variant="ghost" aria-label={t("side.close")} title={t("side.close")} onClick={onClose}>
            <XIcon />
          </Button>
        </div>
      </header>}
      {thread ? (
        <Chat
          link={link}
          thread={thread}
          busy={thread.status !== ThreadStatus.IDLE}
          refresh={refresh}
          onStatus={() => {}}
          onOpen={onOpen}
          mentions={mentions}
          provider={providers.find((p) => p.id === thread.provider)}
          providers={providers}
          locked={!seated}
          pending={seated === undefined}
          onThread={take}
          onSide={onSide}
        />
      ) : (
        <Spinner className="text-muted-foreground m-auto" />
      )}
    </section>
  );
}

function Chat({
  link,
  thread,
  busy,
  refresh,
  onStatus,
  onOpen,
  mentions,
  provider,
  providers,
  locked,
  pending = false,
  onThread,
  onTools,
  onTurns,
  onWorkflows,
  background = [],
  onBackground,
  goTo,
  onTurnChanges,
  onSide,
}: {
  providers: Provider[];
  link: HostLink;
  thread: Thread;
  busy: boolean;
  refresh: () => Promise<void>;
  onStatus: (known?: GitStatus) => void;
  onOpen: (threadId: string) => void;
  mentions: boolean;
  provider?: Provider;
  /** The turns that changed files, oldest first, whenever they change. */
  onTurns?: (turns: TurnScope[]) => void;
  /** The background workflows in the conversation, with their agents as they stand. */
  onWorkflows?: (workflows: Workflow[]) => void;
  /** What runs in the background, said over the composer while any does, and what tapping that opens. */
  background?: BackgroundTask[];
  onBackground?: () => void;
  /** Set to what brings a tool call into view, by its id and the event that first carried it. */
  goTo?: RefObject<((callId: string, seq: bigint) => void) | undefined>;
  /** Shows one turn's changes beside the conversation. */
  onTurnChanges?: (turn: TurnScope) => void;
  /** Shows a side chat (a fork started by /side) beside the conversation. */
  onSide: (threadId: string) => void;
  /** Watching someone else drive: the conversation is read, and only the driver answers, sends or rewinds. */
  locked: boolean;
  /** Not yet known whether this browser drives: the composer takes typing, and what is sent waits to be known. */
  pending?: boolean;
  /** The thread as the host sends it with the conversation, whenever it changes. */
  onThread?: (thread: Thread) => void;
  /** The titles of tool calls the agent makes as they come, not those of the conversation as it opens. */
  onTools?: (titles: string[]) => void;
}) {
  const { t, locale } = useI18n();
  const threadId = thread.id;
  const names = useMemo(() => Object.fromEntries(providers.map((p) => [p.id, p.displayName || p.id])), [providers]);
  // The message the user asked to rewind to, while they confirm it.
  const [rewinding, setRewinding] = useState<Extract<Item, { type: "user" }>>();
  // What a rewind hands back to the composer.
  const [draft, setDraft] = useState<Draft>();
  // The conversation as the host folds it, kept current by the deltas it streams.
  const [log, setLog] = useState<Log>(emptyLog);
  // The log as last applied, which the next delta goes onto.
  const log$ = useRef(log);
  // Whether the first of those is in, and whether the host is too old to send them.
  const [loaded, setLoaded] = useState(false);
  const [outdated, setOutdated] = useState(false);
  const first = loaded ? log.firstSeq : undefined;
  // The user's messages over the whole thread, for the map to show all of the conversation and not only what is read in.
  const [whole, setWhole] = useState<Extract<Item, { type: "user" }>[]>([]);
  const [rewinds, setRewinds] = useState(0);
  useEffect(() => {
    let live = true;
    link.threads.listEvents({ threadId, messages: true }).then(
      ({ events }) => live && setWhole(messagesOf(events)),
      // Without it the map shows what is read in.
      () => {},
    );
    return () => {
      live = false;
    };
  }, [link, threadId, rewinds]);
  // Messages on their way to the host, shown at once rather than when the host has them: one
  // with a screenshot can take a while over the relay.
  // Each with the bytes of its files the host has, by their places, as they are uploaded.
  const [sending, setSending] = useState<{ key: number; text: string; attachments: Attachment[]; sent?: number[] }[]>([]);
  const sendKey = useRef(0);
  // Messages sent before the seat is known, waiting for it.
  const [held, setHeld] = useState<{ key: number; text: string; attachments: Attachment[]; interrupt: boolean }[]>([]);
  // The turns that changed files, for the changes panel to offer; only a change in them is news.
  const turnKey = log.items.filter((it) => it.type === "changes").map((it) => (it as TurnScope).after).join();
  useEffect(() => {
    onTurns?.(log.items.filter((it): it is Extract<Item, { type: "changes" }> => it.type === "changes"));
  }, [turnKey]); // eslint-disable-line react-hooks/exhaustive-deps
  // Only a change in the agents is news.
  const tools = log.items.filter((it): it is Extract<Item, { type: "tool" }> => it.type === "tool" && it.agents.length > 0);
  const workflowKey = tools.map((it) => it.id + ":" + it.agents.map((a) => `${a.id}${a.done}${a.stopped}${a.error}${a.activity}`).join()).join("|");
  useEffect(() => {
    onWorkflows?.(tools.map((it) => ({ toolCallId: it.id, agents: it.agents })));
  }, [workflowKey]); // eslint-disable-line react-hooks/exhaustive-deps
  useMarkSeen(link.hostId, threadId, log.lastSeq);
  const readWorkflowAgent = useCallback(
    (toolCallId: string, agentId: string, signal: AbortSignal) => link.threads.watchWorkflowAgent({ threadId, toolCallId, agentId }, { signal }),
    [link, threadId],
  );
  const thread$ = useRef(onThread);
  thread$.current = onThread;
  const tools$ = useRef(onTools);
  tools$.current = onTools;

  // How much of the thread to read: the last OPEN events, or, once the reader went further up, from further back.
  // Reading further back is a new subscription, whose first message is the whole log from there; it takes the
  // place of the old one once that message is in.
  const [span, setSpan] = useState({ tail: OPEN, beforeSeq: 0n });
  // Follow the log, starting again whenever the stream breaks. The link moving to the direct connection is no
  // reason to start again: the stream keeps going where it began.
  useEffect(() => {
    const abort = new AbortController();
    void (async () => {
      while (!abort.signal.aborted) {
        let snapshot = true;
        try {
          for await (const res of link.threads.subscribeLog({ threadId, tail: span.tail, beforeSeq: span.beforeSeq }, { signal: abort.signal })) {
            if (res.thread) thread$.current?.(res.thread);
            const delta = res.log;
            if (!delta) continue;
            const was = log$.current;
            const next = (log$.current = applyDelta(snapshot ? emptyLog : was, delta));
            if (snapshot) {
              // Older turns read in above keep what the reader was looking at in place; a snapshot after a
              // reconnect, which adds below, does not move it.
              const el = scroller.current;
              if (el && was.items.length && next.firstSeq < was.firstSeq) anchor.current = { height: el.scrollHeight, top: el.scrollTop };
            } else {
              // Tool calls new since the last message, or just given their title, are ones the agent makes now.
              // By id, not place: a plan taken out moves every later item up one.
              const titled = new Set(was.items.flatMap((o) => (o.type === "tool" && o.title ? [o.id] : [])));
              const titles = delta.items.flatMap((e) => {
                const it = next.items[e.index];
                return it?.type === "tool" && it.title && !titled.has(it.id) ? [it.title] : [];
              });
              if (titles.length) tools$.current?.(titles);
              // A rewind can take back messages not read in yet: the map reads them again.
              if (delta.itemCount < was.items.length) setRewinds((n) => n + 1);
            }
            setLog(next);
            if (snapshot) {
              snapshot = false;
              reading.current = false;
              setLoaded(true);
            }
          }
        } catch (e) {
          // A host from before SubscribeLog cannot show the conversation; asking again will not change that.
          if (ConnectError.from(e).code === Code.Unimplemented) {
            setOutdated(true);
            return;
          }
          // Otherwise retried below.
        }
        // Longer while the host is away, as while it restarts, and at once when it is back.
        await link.settle(abort.signal);
      }
    })();
    return () => abort.abort();
  }, [link, threadId, span]);

  // Older turns, read in when the reader nears the top. One read at a time.
  const reading = useRef(false);
  const anchor = useRef<{ height: number; top: number }>(undefined);
  // to: read back as far as this event at least, as the map asks to jump to a message above what is read.
  const loadOlder = (to?: bigint): Promise<void> => {
    // Found text is counted from the top: what comes in above would move it.
    if (reading.current || find !== undefined || !loaded || log.firstSeq <= 1n) return Promise.resolve();
    reading.current = true;
    setSpan({ tail: to === undefined ? PAGE : Math.max(PAGE, Number(log.firstSeq - to)), beforeSeq: log.firstSeq });
    return Promise.resolve();
  };
  if (goTo) goTo.current = (callId, seq) => scroller.current && revealCall(scroller.current, callId, seq, loadOlder);
  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const was = anchor.current;
    anchor.current = undefined;
    if (was) el.scrollTop = was.top + el.scrollHeight - was.height;
    // Too little to scroll yet: read further back until there is.
    if (loaded && el.scrollHeight <= el.clientHeight) loadOlder();
  }, [log]); // eslint-disable-line react-hooks/exhaustive-deps

  const scroller = useRef<HTMLDivElement>(null);
  // Follow new events only while the user is at the bottom; scrolled up, they are reading, and offered a way back.
  const near = useRef(true);
  const [away, setAway] = useState(false);
  // Where it was last scrolled to, as only going up leaves the bottom.
  const lastTop = useRef(0);
  const toEnd = (behavior: ScrollBehavior = "instant") => scroller.current?.scrollTo({ top: scroller.current.scrollHeight, behavior });
  useEffect(() => {
    if (near.current) toEnd();
  }, [log, sending, held]);

  // A message shows as sending until the host has it; if it never gets there, it goes back to the composer.
  // One sent before the seat is known waits for it: it goes once this browser drives, and back to the composer if it watches.
  useEffect(() => {
    if (pending || !held.length) return;
    setHeld([]);
    if (!locked) for (const m of held) send(m.text, m.attachments, m.interrupt);
    else setDraft({ text: held.map((m) => m.text).join("\n\n"), images: held.flatMap((m) => m.attachments.filter((a) => attachedBytes(a) > 0)), restore: true });
  }, [pending, locked, held]); // eslint-disable-line react-hooks/exhaustive-deps
  // Leaving before the seat is known keeps what waited for it as the thread's draft, ahead of what the composer
  // saves as it goes, which is why it waits a moment. shortcut: held images are lost, as drafts keep only text.
  const held$ = useRef(held);
  held$.current = held;
  useEffect(
    () => () => {
      const text = held$.current.map((m) => m.text).join("\n\n");
      if (text) queueMicrotask(() => saveDraft(threadId, [text, loadDraft(threadId)].filter(Boolean).join("\n\n")));
    },
    [threadId],
  );
  const submit = (text: string, attachments: Attachment[], interrupt: boolean) => {
    if (!pending) return send(text, attachments, interrupt);
    near.current = true;
    setHeld((now) => [...now, { key: ++sendKey.current, text, attachments, interrupt }]);
  };
  const send = (text: string, attachments: Attachment[], interrupt: boolean) => {
    const key = ++sendKey.current;
    near.current = true;
    setSending((now) => [...now, { key, text, attachments }]);
    const sent = (index: number, bytes: number) =>
      setSending((now) => now.map((m) => (m.key === key ? { ...m, sent: (m.sent ?? attachments.map(() => 0)).with(index, bytes) } : m)));
    void uploadAttachments(link.threads, threadId, attachments, sent)
      .then((ready) => link.threads.startTurn({ threadId, text, attachments: ready, interrupt }))
      // Sent once the host says so; the read after it does not hold the message as "Sending".
      .then(() => void refresh(), (e) => {
        showError(e);
        setDraft({ text, images: attachments.filter((a) => attachedBytes(a) > 0), restore: true });
      })
      .finally(() => setSending((now) => now.filter((m) => m.key !== key)));
  };

  const chat = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  // What grows after it is drawn (an image fetched, code highlighted, a diagram) keeps a reader at the bottom there.
  useEffect(() => {
    const el = content.current;
    if (!el) return;
    const keep = new ResizeObserver(() => {
      if (near.current) toEnd();
    });
    keep.observe(el);
    // Less of it seen too: a phone's keyboard, a taller composer.
    if (scroller.current) keep.observe(scroller.current);
    return () => keep.disconnect();
  }, []);
  const composer = useRef<HTMLFieldSetElement>(null);
  const findBox = useRef<HTMLInputElement>(null);
  // Cmd/Ctrl+F belongs to the conversation only while the pointer or focus is in it; elsewhere the browser's own find runs.
  const hovered = useRef(false);
  // The find bar's text, or undefined while it is closed.
  const [find, setFind] = useState<string>();
  const [hit, setHit] = useState(0);
  const [hits, setHits] = useState(0);
  // Bumped whenever the user moves to a match, so only that, not new events, scrolls the view.
  const [step, setStep] = useState(0);
  const scrolledStep = useRef(-1);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.defaultPrevented || !matches(e, "find")) return;
      // Hover counts only when nothing else holds focus, so another panel or a dialog keeps its own Cmd+F.
      const focus = document.activeElement;
      const inChat = !!focus && !!chat.current?.contains(focus) && !focus.closest("[role=dialog]");
      if (!inChat && !(hovered.current && (!focus || focus === document.body))) return;
      e.preventDefault();
      setFind((q) => q ?? "");
      findBox.current?.select();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  useEffect(() => {
    const root = content.current;
    const query = find?.toLowerCase();
    const found: Range[] = [];
    if (root && query) {
      const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      for (let node = walk.nextNode() as Text | null; node; node = walk.nextNode() as Text | null) {
        // shortcut: matches are found per text node, so a phrase split by inline formatting (code, bold, links) is missed; join text across nodes if users hit it.
      for (const at of matchOffsets(node.data, query)) {
          const range = new Range();
          range.setStart(node, at);
          // Lowercasing can change a few characters' length, so never reach past the node.
          range.setEnd(node, Math.min(at + query.length, node.length));
          found.push(range);
        }
      }
    }
    setHits(found.length);
    const current = found[Math.min(hit, found.length - 1)];
    // shortcut: without the CSS Custom Highlight API (older Firefox) matches are not painted, only scrolled to; mark them with spans if that matters.
    // Untouched while find is closed: the highlight names are page-wide, and a side chat's updates would wipe the main chat's matches.
    const paint = find === undefined || typeof Highlight === "undefined" ? undefined : CSS.highlights;
    paint?.set("inaba-find", new Highlight(...found));
    if (current) paint?.set("inaba-find-current", new Highlight(current));
    if (current && scrolledStep.current !== step) {
      scrolledStep.current = step;
      // A match folded away in a finished turn's work log is opened so it can be seen.
      for (let el = current.startContainer.parentElement?.closest("details"); el; el = el.parentElement?.closest("details")) el.open = true;
      // Centre the match itself, not its element, which can be taller than the view (a long message or <pre>).
      // shortcut: only vertical; a match far right in a wide horizontally scrolled <pre> can stay off to the side.
      const scroller = chat.current?.querySelector<HTMLElement>("[data-chat-scroll]");
      if (scroller) {
        const at = current.getBoundingClientRect();
        const view = scroller.getBoundingClientRect();
        scroller.scrollTop += at.top + at.height / 2 - (view.top + view.height / 2);
      }
    }
    return () => {
      paint?.delete("inaba-find");
      paint?.delete("inaba-find-current");
    };
  }, [find, log, hit, step]);
  const go = (by: number) => {
    if (!hits) return;
    setHit((h) => (Math.min(h, hits - 1) + by + hits) % hits);
    setStep((s) => s + 1);
  };
  const closeFind = () => {
    setFind(undefined);
    chat.current?.querySelector<HTMLElement>("[data-chat-scroll]")?.focus();
  };

  // Selected text in an answer, and where to float the button that quotes it.
  const [quoting, setQuoting] = useState<{ text: string; x: number; y: number }>();
  useEffect(() => {
    setQuoting(undefined);
    if (locked) return;
    const onSelect = () => {
      const sel = document.getSelection();
      const text = sel?.toString().trim();
      const message = (node: Node | null) => (node instanceof Element ? node : node?.parentElement)?.closest("[data-quotable]");
      const from = sel && message(sel.anchorNode);
      if (!sel || !text || !from || from !== message(sel.focusNode) || !content.current?.contains(from)) return setQuoting(undefined);
      const rect = sel.getRangeAt(0).getBoundingClientRect();
      // Kept on screen when the selection starts above the view; the button sits above y, hence the margin.
      setQuoting({ text, x: rect.left + rect.width / 2, y: Math.max(rect.top, 40) });
    };
    document.addEventListener("selectionchange", onSelect);
    return () => document.removeEventListener("selectionchange", onSelect);
  }, [locked]);
  const quote = (text: string) => {
    setQuoting(undefined);
    document.getSelection()?.removeAllRanges();
    // The composer's box is the last one: a queued message open for editing comes before it.
    const box = [...(composer.current?.querySelectorAll("textarea") ?? [])].at(-1);
    if (!box) return;
    const block = (box.value && !box.value.endsWith("\n\n") ? (box.value.endsWith("\n") ? "\n" : "\n\n") : "") + quoteMarkdown(text);
    box.focus();
    box.setSelectionRange(box.value.length, box.value.length);
    // Typed in through the textarea's own input event, so the composer keeps its attached images and undo history.
    // shortcut: the draft fallback, for a browser without insertText, drops attached images; give Composer an append prop if one turns up.
    if (!document.execCommand("insertText", false, block)) setDraft({ text: box.value + block, images: [] });
  };

  const run =(call: Promise<unknown>) => call.catch(showError).then(refresh);
  // Which rewind button was pressed (with files or not), while it runs.
  const [rewindBusy, setRewindBusy] = useState<boolean>();
  const rewind = (restoreFiles: boolean) => {
    if (!rewinding || rewindBusy !== undefined) return;
    setRewindBusy(restoreFiles);
    link.threads
      .rewind({ threadId, seq: rewinding.seq, restoreFiles })
      .then((res) => {
        setRewinding(undefined);
        setDraft({ text: res.message?.text ?? "", images: res.message?.attachments.filter((a) => a.data.length > 0) ?? [] });
        if (restoreFiles) onStatus();
        void refresh();
      }, showError)
      .finally(() => setRewindBusy(undefined));
  };

  // A new thread beside this one: same project, agent and settings, none of the conversation.
  // shortcut: a worktree thread's fresh one works in the project folder, not a worktree; pass a Worktree if that matters.
  const fresh = (title = "") =>
    link.threads.createThread({
      provider: thread.provider,
      projectId: thread.projectId,
      cwd: thread.projectId ? "" : thread.cwd,
      title,
      options: Object.fromEntries(thread.options.map((o) => [o.id, o.value])),
      language: thread.language,
    });
  // Set while a side chat, fork or fresh thread is being made, so a second press does not make two.
  const starting = useRef(false);
  // Making a thread takes a while over the relay, so it is said while it runs; a failure gives back what was typed.
  const makeThread = (loading: string, make: () => Promise<unknown>, giveBack: () => unknown = () => {}) => {
    if (starting.current) return void giveBack();
    starting.current = true;
    const made = make().catch((e) => {
      giveBack();
      throw e;
    });
    toast.promise(made.finally(() => (starting.current = false)), { loading, error: errorText });
  };
  // The composer's own commands, which the agent never sees.
  const command = (name: "side" | "clear" | "model" | "compact", arg: string) => {
    const text = arg.trim();
    // A command that fails puts what was typed back; one with nothing after it (/clear) left the
    // rest of the draft in the composer already, and attachments are never taken, so both stay.
    const giveBack = () => arg && setDraft({ text: `/${name} ${arg}` });
    switch (name) {
      case "side": {
        // Forked through the last turn that ended, so a side chat works while the agent is still on the current one.
        const seq = log.sideForkSeq;
        if (!seq) {
          toast.error(t("side.notYet"));
          return giveBack();
        }
        const title = t("side.name", { text: text.slice(0, 40) || threadName(thread) });
        return makeThread(t("side.starting"), () =>
          link.threads.forkThread({ threadId, seq, title }).then(async (side) => {
            if (text) {
              try {
                await link.threads.startTurn({ threadId: side.id, text });
              } catch (e) {
                // Drops the side chat that never got its message.
                link.threads.deleteThread({ threadId: side.id }).catch(() => {});
                throw e;
              }
            }
            onSide(side.id);
          }),
          giveBack,
        );
      }
      case "clear":
        // shortcut: Th*o's stuff starts a fresh agent session in the same thread; the host has no such call, so this opens a new thread instead.
        return makeThread(t("clear.starting"), () =>
          fresh().then(async (next) => {
            if (text) {
              try {
                await link.threads.startTurn({ threadId: next.id, text });
              } catch (e) {
                // Drops the new thread that never got its message.
                link.threads.deleteThread({ threadId: next.id }).catch(() => {});
                throw e;
              }
            }
            onOpen(next.id);
          }),
          giveBack,
        );
      case "model":
        // shortcut: the model picker is the composer's first popover and has no open prop; give OptionsBar one if that stops holding.
        composer.current?.querySelector<HTMLElement>("[data-slot=popover-trigger]")?.click();
        return;
      case "compact":
        // shortcut: only agents with their own /compact compact; a handoff into a summarized fresh session needs host support.
        if (!thread.commands.some((c) => c.name === "compact")) return void toast.error(t("compact.unsupported"));
        void link.threads.startTurn({ threadId, text: text ? `/compact ${text}` : "/compact" }).then(refresh, (e) => (showError(e), giveBack()));
        return;
    }
  };

  // Transcript rows are memoized, so what they are handed stays the same and reaches this render's state through a ref.
  const row = useRef({ respond: (_requestId: string, _optionId: string, _content?: JsonObject): unknown => undefined, fork: (_seq: bigint) => {}, changes: onTurnChanges });
  row.current = {
    respond: (requestId, optionId, content) => run(link.threads.respond({ threadId, requestId, optionId, content })),
    fork: (seq) =>
      makeThread(t("fork.working"), () =>
        link.threads.forkThread({ threadId, seq, title: t("fork.name", { name: threadName(thread) }) }).then((fork) => {
          toast.success(t("fork.done"));
          onOpen(fork.id);
        }),
      ),
    changes: onTurnChanges,
  };
  const respond = useCallback((requestId: string, optionId: string, content?: JsonObject) => row.current.respond(requestId, optionId, content), []);
  const fork = useCallback((seq: bigint) => row.current.fork(seq), []);
  const changes = useCallback((c: TurnScope) => row.current.changes?.(c), []);
  const loadAttachment = useCallback(
    (seq: bigint, index: number) => {
      const key = `${link.hostId}/${threadId}/${seq}/${index}`;
      let got = attachments.get(key);
      if (!got) {
        got = link.threads.getAttachment({ threadId, seq, index });
        attachments.set(key, got);
        // A failed fetch is tried again the next time the image is shown.
        got.catch(() => attachments.delete(key));
      }
      return got;
    },
    [link, threadId],
  );

  // One per message of the user's, with the answer shown under it, for the chat map: blocks() shows a turn's last assistant item and folds earlier ones.
  // Those above what is read in come from the thread's list of messages, without their answers.
  const exchanges = useMemo(() => {
    const out: Exchange[] = [];
    const above = first ?? 0n;
    for (const it of whole) if (it.type === "user" && it.seq < above) out.push({ seq: String(it.seq), text: exchangeText(it), answer: "" });
    for (const it of log.items) {
      if (it.type === "user") out.push({ seq: String(it.seq), text: exchangeText(it), answer: "" });
      else if (it.type === "assistant" && out.length) out[out.length - 1].answer = it.text;
    }
    return out;
  }, [log.items, whole, first]);
  const blocks = useMemo(() => laidOut(log), [log]);
  const seenRows = useRef(newArrivals());
  const arrived = arrivals(
    seenRows.current,
    blocks.map((b) => b.key),
    loaded,
  );
  const compacting = log.items.some((it) => it.type === "compaction" && it.status === "in_progress");
  // A turn at work or asking, or the last one failed: said in the status pill. Background work has its own button there.
  const failed = threadFailed(thread);
  const asking = thread.status === ThreadStatus.WAITING;
  const stateShown = thread.status === ThreadStatus.RUNNING || asking || failed;
  // When the host sends "continue" by itself, the agent's usage limit having reset: today's time, or a day's.
  const resumeAt = thread.resumeAt && new Date(timestampMs(thread.resumeAt));
  const resumeTime =
    resumeAt &&
    resumeAt.toLocaleString(locale, resumeAt.toDateString() === new Date().toDateString() ? { hour: "numeric", minute: "2-digit" } : { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" });
  // When the host sends the agent's first suggestion by itself (auto-continue), counted down each second.
  const continueAt = thread.continueAt && timestampMs(thread.continueAt);
  const now = useNow(!!continueAt);
  const continueIn = continueAt ? formatDuration(Math.max(0, Math.ceil((continueAt - now) / 1000)), locale) : "";
  // Floating over the conversation's foot, so the conversation ends that much higher: its last line is never under it.
  const pill = stateShown || !!resumeTime || !!continueAt || compacting || (background.length > 0 && !!onBackground);

  return (
    <div ref={chat} className="contents" onPointerEnter={() => (hovered.current = true)} onPointerLeave={() => (hovered.current = false)}>
      <style>{`::highlight(inaba-find){background-color:color-mix(in oklab,var(--warning) 35%,transparent)}::highlight(inaba-find-current){background-color:var(--warning);color:var(--warning-foreground)}.dark ::highlight(inaba-find-current){color:var(--background)}`}</style>
      {/* --warning is bright yellow in both themes, but dark's --warning-foreground is yellow too, so the current match takes dark's near-black background as its text. */}
      <div className="@container/chat relative flex min-h-0 flex-1 flex-col">
      <ChatMap exchanges={exchanges} scroller={scroller} reach={(seq) => loadOlder(BigInt(seq))} />
      {find !== undefined && (
        <div
          role="search"
          className="bg-popover text-popover-foreground absolute top-2 right-4 z-10 flex items-center gap-0.5 rounded-lg border p-1 shadow-sm"
          onKeyDown={(e) => {
            // Escape while composing Korean cancels the syllable, not the bar.
            if (e.key === "Escape" && !e.nativeEvent.isComposing) {
              e.preventDefault();
              closeFind();
            }
          }}
        >
          <Input
            ref={findBox}
            autoFocus
            value={find}
            aria-label={t("find.label")}
            placeholder={t("find.label")}
            className="h-7 w-44"
            onChange={(e) => {
              setFind(e.target.value);
              setHit(0);
              setStep((s) => s + 1);
            }}
            onKeyDown={(e) => {
              // Enter that commits an IME syllable is not a step to the next match.
              if (e.key !== "Enter" || e.nativeEvent.isComposing) return;
              e.preventDefault();
              go(e.shiftKey ? -1 : 1);
            }}
          />
          <span className="text-muted-foreground min-w-10 px-1 text-center text-xs tabular-nums" aria-live="polite">
            {find && `${hits ? Math.min(hit, hits - 1) + 1 : 0}/${hits}`}
          </span>
          <Button size="icon-xs" variant="ghost" aria-label={t("find.previous")} title={t("find.previous")} disabled={!hits} onClick={() => go(-1)}>
            <ChevronUpIcon />
          </Button>
          <Button size="icon-xs" variant="ghost" aria-label={t("find.next")} title={t("find.next")} disabled={!hits} onClick={() => go(1)}>
            <ChevronDownIcon />
          </Button>
          <Button size="icon-xs" variant="ghost" aria-label={t("find.close")} title={t("find.close")} onClick={closeFind}>
            <XIcon />
          </Button>
        </div>
      )}
      <div
        ref={scroller}
        data-chat-scroll
        tabIndex={-1}
        className="min-h-0 flex-1 overflow-y-auto outline-none [overflow-anchor:none]"
        onScroll={(e) => {
          const el = e.currentTarget;
          // What comes in below while it scrolls down to the end does not leave the reader behind: only going up does.
          near.current = el.scrollHeight - el.scrollTop - el.clientHeight < 80 || (near.current && el.scrollTop >= lastTop.current);
          lastTop.current = el.scrollTop;
          setAway(!near.current);
          if (el.scrollTop < 600) loadOlder();
          setQuoting(undefined);
        }}
      >
        <WorkflowReader value={readWorkflowAgent}>
          <div ref={content} className="mx-auto flex max-w-3xl flex-col gap-3 px-4 py-6">
            {outdated ? (
              <p className="text-muted-foreground py-16 text-center text-sm">{t("chat.hostOutdated")}</p>
            ) : (
              log.items.length === 0 &&
              (!loaded || log.firstSeq > 1n ? (
                <div className="text-muted-foreground mx-auto my-16 flex flex-col items-center gap-2 text-sm" role="status">
                  <Spinner className="size-6" />
                  {t("chat.loading")}
                </div>
              ) : (
                <p className="text-muted-foreground py-16 text-center text-sm">{t("chat.empty")}</p>
              ))
            )}
            {log.firstSeq > 1n && log.items.length > 0 && (
              <div className="text-muted-foreground flex justify-center py-2" role="status">
                <Spinner className="size-4" />
                <span className="sr-only">{t("chat.loading")}</span>
              </div>
            )}
            {blocks.map((block) => {
              const row =
              "work" in block ? (
                <WorkLog key={block.key} turn={block.turn} work={block.work} loadAttachment={loadAttachment} />
              ) : (
                <ItemView
                  key={block.key}
                  item={block.item}
                  names={names}
                  respond={locked ? undefined : respond}
                  onChanges={changes}
                  onRewind={busy || locked ? undefined : setRewinding}
                  onFork={fork}
                  loadAttachment={loadAttachment}
                />
              );
              // What comes in at the foot while the thread is open slides in; the user's own message already did, as it was sent.
              return arrived.has(block.key) && !("item" in block && block.item.type === "user") ? (
                <div key={block.key} className="animate-in fade-in-0 slide-in-from-bottom-2 flex flex-col duration-200">
                  {row}
                </div>
              ) : (
                row
              );
            })}
            {[...sending, ...held].map((m) => (
              <SendingMessage key={m.key} text={m.text} attachments={m.attachments} sent={"sent" in m ? m.sent : undefined} />
            ))}
            {/* Room for the status pill, when one floats over its foot. */}
            {pill && <div className="h-8" />}
          </div>
        </WorkflowReader>
      </div>
      </div>
      {quoting && !locked && (
        <Button
          size="xs"
          variant="secondary"
          className="fixed z-20 -translate-x-1/2 -translate-y-full border shadow-md"
          style={{ left: quoting.x, top: quoting.y - 6 }}
          // Keeps the selection while the button is pressed.
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => quote(quoting.text)}
        >
          <QuoteIcon />
          {t("chat.quote")}
        </Button>
      )}
      <Dialog open={rewinding !== undefined} onOpenChange={(open) => !open && setRewinding(undefined)}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("rewind.title")}</DialogTitle>
            <DialogDescription>{t(thread.worktree ? "rewind.helpWorktree" : "rewind.help")}</DialogDescription>
          </DialogHeader>
          <DialogFooter>
            {thread.worktree && (
              <Button variant="outline" disabled={rewindBusy !== undefined} onClick={() => rewind(true)}>
                {rewindBusy === true && <Spinner data-icon="inline-start" />}
                {t("rewind.withFiles")}
              </Button>
            )}
            <Button disabled={rewindBusy !== undefined} onClick={() => rewind(false)}>
              {rewindBusy === false && <Spinner data-icon="inline-start" />}
              {t("rewind.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <div className="relative mx-auto grid w-full max-w-3xl grid-cols-1 gap-2 px-4 pt-2 pb-4">
        {/* What is queued, and the composer, are the driver's to change; the composer takes typing before that is known. */}
        <fieldset disabled={locked} className="contents">
        <QueueList
          queue={thread.queue}
          paused={thread.queuePaused}
          locked={locked}
          onEdit={async (queuedId, text, attachments) => {
            const add = attachments && (await uploadAttachments(link.threads, threadId, attachments.add, () => {}));
            await link.threads.editQueued({ threadId, queuedId, text, attachments: attachments && { ...attachments, add } });
            await refresh();
          }}
          onMove={(queuedId, toIndex) => run(link.threads.moveQueued({ threadId, queuedId, toIndex }))}
          onSendNow={(queuedId) => run(link.threads.sendQueuedNow({ threadId, queuedId }))}
          onRemove={(queuedId) => run(link.threads.cancelQueued({ threadId, queuedId }))}
          onResume={() => run(link.threads.resumeQueue({ threadId }))}
        />
        </fieldset>
        {/* The thread's status, floating over the conversation's foot and taking no room of its own (the thread has no
            header to say it): what the turn is doing or that it failed, a compaction under way (not a line in the
            conversation, threadlog.Blocks), when it goes on by itself after a usage limit, and the background work, which
            opens the agents. */}
        {/* Back to the foot, as chat apps have it: a round glass button at the right end of the status pill's line. */}
        {away && (
          <Button
            size="icon"
            variant="ghost"
            aria-label={t("chat.jumpLatest")}
            title={t("chat.jumpLatest")}
            className="animate-in fade-in-0 slide-in-from-bottom-1 bg-background/60 hover:bg-background/80 absolute right-4 bottom-full z-10 size-7.5 rounded-full border shadow-md backdrop-blur-md backdrop-saturate-150 duration-150"
            onClick={() => {
              near.current = true;
              setAway(false);
              // iOS drops a scroll asked for while it still glides from a flick: held a moment, the glide ends.
              const el = scroller.current;
              if (el) {
                el.style.overflowY = "hidden";
                void el.offsetHeight;
                el.style.overflowY = "";
              }
              toEnd(reducedMotion() ? "instant" : "smooth");
            }}
          >
            <ArrowDownIcon />
          </Button>
        )}
        {pill && (
          <div className={cn("animate-in fade-in-0 slide-in-from-bottom-1 bg-background/90 absolute bottom-full left-4 z-10 flex min-w-0 items-center gap-1 rounded-full border p-0.5 shadow-sm backdrop-blur duration-150", away ? "max-w-[calc(100%-4.5rem)]" : "max-w-[calc(100%-2rem)]")} role="status">
            {stateShown && (
              <span className={cn("flex h-6 min-w-0 items-center gap-1 px-2 text-xs", failed ? "text-destructive" : "text-muted-foreground")}>
                {failed ? <CircleAlertIcon className="size-3.5 shrink-0" /> : asking ? <CircleHelpIcon className="text-info size-3.5 shrink-0" /> : <Spinner aria-hidden className="shrink-0" />}
                <span className="truncate">{t(failed ? "thread.failed" : asking ? "thread.asks" : "thread.working")}</span>
              </span>
            )}
            {resumeTime && (
              <span className="text-muted-foreground flex h-6 min-w-0 items-center gap-1 pl-2 text-xs">
                <ClockIcon className="size-3.5 shrink-0" />
                <span className="truncate">{t("chat.continuesAt", { time: resumeTime })}</span>
                {/* Calling it off is the driver's, as the host holds it to the seat. */}
                {!locked && (
                  <Button type="button" variant="ghost" size="xs" className="shrink-0 rounded-full" onClick={() => run(link.threads.cancelResume({ threadId }))}>
                    {t("common.cancel")}
                  </Button>
                )}
              </span>
            )}
            {continueAt && (
              <span className="text-muted-foreground flex h-6 min-w-0 items-center gap-1 pl-2 text-xs" title={thread.continueText}>
                <ClockIcon className="size-3.5 shrink-0" />
                <span className="truncate">{t("autoContinue.sendsIn", { duration: continueIn, text: thread.continueText })}</span>
                {/* Sending or calling it off is the driver's, as the host holds both to the seat. */}
                {!locked && (
                  <>
                    <Button type="button" variant="ghost" size="xs" className="shrink-0 rounded-full" onClick={() => run(link.threads.sendContinueNow({ threadId }))}>
                      {t("autoContinue.sendNow")}
                    </Button>
                    <Button type="button" variant="ghost" size="xs" className="shrink-0 rounded-full" onClick={() => run(link.threads.cancelContinue({ threadId }))}>
                      {t("common.cancel")}
                    </Button>
                  </>
                )}
              </span>
            )}
            {compacting && (
              <span className="text-muted-foreground flex h-6 min-w-0 items-center gap-1 px-2 text-xs">
                <CompactingIcon aria-hidden />
                <span className="truncate">{t("compact.running")}</span>
              </span>
            )}
            {background.length > 0 && onBackground && (
              <Button type="button" variant="ghost" size="xs" className="text-muted-foreground shrink-0 rounded-full" onClick={onBackground}>
                <BackgroundIcon aria-hidden />
                {runningSummary(background, t)}
              </Button>
            )}
          </div>
        )}
        <fieldset ref={composer} disabled={locked && !pending} className="contents">
        <Composer
          link={link}
          thread={thread}
          busy={busy}
          draft={draft}
          onSend={submit}
          predicted={!busy && !locked ? log.suggestions : undefined}
          onStop={(force, background) => run(link.threads.interrupt({ threadId, force, background }))}
          onSetOption={(optionId, value) => run(link.threads.setOption({ threadId, optionId, value }))}
          mentions={mentions}
          provider={provider && { id: provider.id, name: provider.displayName || provider.id, icon: provider.icon }}
          providers={providers.filter((p) => p.structured).map((p) => ({ id: p.id, name: p.displayName || p.id, icon: p.icon }))}
          onProvider={(id) => run(link.threads.updateThread({ threadId, provider: id }))}
          pastPrompts={log.items.flatMap((it) => (it.type === "user" ? [it.text] : [])).reverse()}
          onCommand={command}
        />
        </fieldset>
      </div>
    </div>
  );
}

// Images the event stream leaves out, by host, thread, message and place, shared by every view of them.
// shortcut: kept for the page's life; drop entries with their thread if memory ever matters.
const attachments = new Map<string, Promise<Attachment>>();



/** How long a span of milliseconds took, at least a second: 42s, 3m 5s, 1h 2m. */
const spent = (ms: number, locale: string) => formatDuration(Math.max(1, ms / 1000), locale);

/** The current time, ticking each second while on; for durations that are still growing. */
function useNow(on: boolean) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!on) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1_000);
    return () => clearInterval(timer);
  }, [on]);
  return now;
}

/** How long a workflow agent ran, or has run so far; "" when the host did not say when it started. */
function agentDuration(a: WorkflowAgentItem, now: number, locale: string) {
  if (!a.startedAt) return "";
  const end = a.endedAt ? timestampMs(a.endedAt) : a.done || a.stopped ? undefined : now;
  return end === undefined ? "" : spent(end - timestampMs(a.startedAt), locale);
}

const agentRunning = (a: WorkflowAgentItem) => !a.done && !a.stopped;

/** A workflow agent's state as an icon: done, stopped before it finished (red when it says why), or running. */
function AgentIcon({ agent, className }: { agent: WorkflowAgentItem; className: string }) {
  if (agent.done) return <CheckIcon className={cn("text-success", className)} />;
  if (agent.stopped) return <CircleStopIcon className={cn(agent.error ? "text-destructive" : "text-muted-foreground", className)} />;
  return <Spinner className={className} />;
}

// laidOut() makes a new work list each render; the same steps in it need no new render.
const WorkLog = memo(
  function WorkLog({ turn, work, loadAttachment }: { turn: Turn; work: Item[]; loadAttachment: (seq: bigint, index: number) => Promise<Attachment> }) {
    const { t, locale } = useI18n();
    const running = turn.endedAt === undefined;
    // What the turn left running in the background once it answered: commands and workflow agents.
    const background = running ? 0 : work.reduce((n, it) => n + (it.type === "tool" ? it.agents.filter(agentRunning).length : 0), 0);
    const duration = spent((turn.endedAt ?? Date.now()) - turn.startedAt, locale);
    return (
      // Open while the agent works, so its steps show as they happen; folded once it has answered.
      <details className="group/work border-border/60 border-b pb-2" open={running}>
        <summary className="text-muted-foreground flex cursor-pointer list-none items-center gap-1.5 text-sm tabular-nums [&::-webkit-details-marker]:hidden">
          {running && <Spinner />}
          {running ? t("chat.working") : turn.endedAt !== undefined && t("chat.workedFor", { duration })}
          {background > 0 && (
            <span className="flex items-center gap-1 text-xs">
              <BackgroundIcon className="size-3" />
              {t("chat.backgroundRunning", { count: String(background) })}
            </span>
          )}
          {work.length > 0 && <span className="text-xs">{turn.endedAt !== undefined || running ? "· " : ""}{t("chat.steps", { count: String(work.length) })}</span>}
          <ChevronRightIcon className="size-3.5 transition-transform group-open/work:rotate-90" />
          <Clock at={turn.startedAt} className="ml-auto" />
        </summary>
        <div className="flex flex-col gap-1 pt-2">
          {work.map((item, i) => (
            <ItemView key={i} item={item} inWorkLog loadAttachment={loadAttachment} />
          ))}
        </div>
      </details>
    );
  },
  (a, b) => a.turn === b.turn && a.loadAttachment === b.loadAttachment && a.work.length === b.work.length && a.work.every((it, i) => it === b.work[i]),
);

/** A time of day, with the full date on hover. */
function Clock({ at, className, label }: { at: number; className?: string; label?: (time: string) => string }) {
  const { locale } = useI18n();
  const date = new Date(at);
  const time = date.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
  return (
    <time dateTime={date.toISOString()} title={date.toLocaleString(locale)} className={cn("text-muted-foreground text-xs", className)}>
      {label ? label(time) : time}
    </time>
  );
}

// A time shown only while its line is hovered or focused, keeping its place so the line does not move. A line
// inside another (a subagent's in its call's) has a group of its own, so hovering the outer shows only the outer's.
const hoverTime = "shrink-0 opacity-0 transition-opacity group-hover/row:opacity-100 group-has-[:focus-visible]/row:opacity-100";

/** What can be done with a message. Out of the way until the message is hovered or focused. */
function MessageActions({ text, at, onRewind, onFork }: { text: string; at: number; onRewind?: () => void; onFork?: () => void }) {
  const { t } = useI18n();
  return (
    <div className="flex items-center gap-1.5 opacity-0 transition-opacity group-focus-within/message:opacity-100 group-hover/message:opacity-100 pointer-coarse:opacity-100">
      {onFork && (
        <Button size="icon-xs" variant="ghost" aria-label={t("fork.action")} title={t("fork.action")} onClick={onFork}>
          <SplitIcon />
        </Button>
      )}
      {onRewind && (
        <Button size="icon-xs" variant="ghost" aria-label={t("rewind.action")} title={t("rewind.action")} onClick={onRewind}>
          <Undo2Icon />
        </Button>
      )}
      <Button
        size="icon-xs"
        variant="ghost"
        aria-label={t("chat.copy")}
        title={t("chat.copy")}
        onClick={() => copyText(text)}
      >
        <CopyIcon />
      </Button>
      <Clock at={at} />
    </div>
  );
}

/** One flat line of the work log: a small icon and what happened. No box around it. */
/** A tool call, opened to show what it was given and what it gave back. */
function ToolRow({ item, loadAttachment }: { item: Extract<Item, { type: "tool" }>; loadAttachment?: (seq: bigint, index: number) => Promise<Attachment> }) {
  const { t, locale } = useI18n();
  const [open, setOpen] = useState(false);
  // The host's group for this row, a subagent's too, or, where it lists none, the agents the log carries.
  const agents = useContext(AgentGroups).find((g) => g.toolCallId === item.id)?.agents ?? item.agents;
  const more = Boolean(item.output || item.images.length || (item.input && item.input !== item.title));
  const title = (
    <>
      <span className={cn("wrap-anywhere", item.kind === "execute" && "font-mono text-xs", open && item.kind === "execute" && "whitespace-pre-wrap")}>{item.title || item.kind || "tool"}</span>
      {/* Only a failure is worth a word; the rest is the normal course of things. */}
      {item.status === "failed" && <span className="text-destructive ml-2 text-xs">{t("chat.toolFailed")}</span>}
    </>
  );
  return (
    // Opened, the time it began is under what it gave back instead of at the end of the line.
    <Row icon={toolIcons[item.kind] ?? <WrenchIcon />} call={item.id} at={open ? undefined : item.at}>
      {more ? (
        <button type="button" className="hover:text-foreground inline-flex max-w-full items-start gap-1 text-left" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {/* One line until opened, however long the command. */}
          <span className={cn("min-w-0", !open && "truncate")}>{title}</span>
          <ChevronRightIcon className={cn("mt-1 size-3.5 shrink-0 transition-transform", open && "rotate-90")} />
        </button>
      ) : (
        // One line too before there is anything to open: a call starts with neither input nor output, and wrapped it would jump to one line as they come.
        <span className="block min-w-0 truncate">{title}</span>
      )}
      {/* Images alone, as a picture the agent read, open to the images without an empty box above them. */}
      {open && ((item.input && item.input !== item.title) || item.output || !item.images.length) && (
        <div className="bg-muted/50 mt-1 mb-2 max-h-80 overflow-auto rounded-md border font-mono text-xs leading-5">
          {item.input && item.input !== item.title && <pre className="text-foreground border-b px-3 py-2 break-all whitespace-pre-wrap">{item.kind === "execute" ? `$ ${item.input}` : item.input}</pre>}
          {(item.output || !item.images.length) && <pre className="px-3 py-2 break-all whitespace-pre-wrap">{item.output || t("chat.noOutput")}</pre>}
        </div>
      )}
      {open && item.images.length > 0 && (
        <div className="mb-2 flex flex-wrap gap-1.5">
          {item.images.map((a, i) => (
            <SentImage key={i} attachment={a} load={loadAttachment && (() => loadAttachment(item.imagesSeq, i))} at={`${item.imagesSeq}/${i}`} />
          ))}
        </div>
      )}
      {open && item.at !== undefined && (
        <Clock
          at={item.at}
          className="-mt-1 mb-2 block"
          label={(time) => (item.endedAt !== undefined ? t("chat.toolStartedTook", { time, duration: spent(item.endedAt - (item.at ?? item.endedAt), locale) }) : t("chat.toolStarted", { time }))}
        />
      )}
      {agents.length > 0 && <WorkflowAgents toolCallId={item.id} agents={agents} />}
    </Row>
  );
}

type WorkflowAgentItem = Extract<Item, { type: "tool" }>["agents"][number];
type Workflow = { toolCallId: string; agents: WorkflowAgentItem[] };
/** The thread's background agents by the row each belongs to, as the host lists them (ListAgentGroups). */
const AgentGroups = createContext<AgentGroup[]>([]);

/** A kind of background work as an icon. */
const taskIcons: Record<BackgroundTask_Kind, ReactNode> = {
  [BackgroundTask_Kind.UNSPECIFIED]: <WrenchIcon />,
  [BackgroundTask_Kind.COMMAND]: <SquareTerminalIcon />,
  [BackgroundTask_Kind.SUBAGENT]: <BotIcon />,
  [BackgroundTask_Kind.WORKFLOW_AGENT]: <WorkflowIcon />,
};
const taskKinds: Record<BackgroundTask_Kind, MessageKey> = {
  [BackgroundTask_Kind.UNSPECIFIED]: "bg.kindCommand",
  [BackgroundTask_Kind.COMMAND]: "bg.kindCommand",
  [BackgroundTask_Kind.SUBAGENT]: "bg.kindSubagent",
  [BackgroundTask_Kind.WORKFLOW_AGENT]: "bg.kindWorkflowAgent",
};

/**
 * The background work running now, as the host lists it, folded under how many: a row each, whose menu stops it
 * or finds it in the conversation; an agent, of a workflow or a subagent, opens on its own conversation too. None, nothing.
 */
function RunningAgents({
  tasks,
  open,
  onOpenChange: setOpen,
  workflows,
  onStop,
  onGoTo,
}: {
  tasks: BackgroundTask[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
  workflows: Workflow[];
  onStop?: (task: BackgroundTask) => void;
  onGoTo: (task: BackgroundTask) => void;
}) {
  const { t, locale } = useI18n();
  const [shown, setShown] = useState<{ toolCallId: string; id: string; as: WorkflowAgentItem }>();
  // A task nothing stops alone, waiting on the person's word to restart the agent for it.
  const [confirming, setConfirming] = useState<BackgroundTask>();
  const now = useNow(tasks.length > 0);
  // The one open stays open as it finishes, read from the workflows as they now stand (a subagent, by its call, is
  // its group's one agent), or as the host listed it when its call is above what is read in.
  const agent = shown && (workflows.find((w) => w.toolCallId === shown.toolCallId)?.agents.find((a) => a.id === shown.id || shown.id === shown.toolCallId) ?? shown.as);
  if (!tasks.length && !agent) return null;
  const transcript = (b: BackgroundTask) =>
    setShown({ toolCallId: b.toolCallId, id: b.agentId, as: create(WorkflowAgentSchema, { id: b.agentId, label: b.what, activity: b.activity, startedAt: b.startedAt }) });
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="p-1.5">
      <CollapsibleTrigger className="hover:bg-muted flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left">
        {tasks.length ? <BackgroundIcon /> : <CheckIcon className="text-success size-4 shrink-0" />}
        <span className="flex-1">{t("chat.backgroundRunning", { count: String(tasks.length) })}</span>
        <ChevronDownIcon className={cn("text-muted-foreground size-3.5 shrink-0 transition-transform", open && "rotate-180")} />
      </CollapsibleTrigger>
      <CollapsibleContent className="grid max-h-64 gap-0.5 overflow-y-auto pt-0.5">
        {tasks.map((b) => {
          const isAgent = opensTranscript(b);
          const stop = stopChoice(b, tasks);
          const what = b.what || b.agentId || t(taskKinds[b.kind]);
          return (
            <div key={b.toolCallId + "/" + b.agentId} className="hover:bg-muted flex min-w-0 items-center rounded-md text-xs">
              {/* Only an agent, of a workflow or a subagent, has a conversation of its own to open. */}
              <button type="button" disabled={!isAgent} className="flex min-w-0 flex-1 items-center gap-2 py-1 pl-2 text-left" onClick={() => transcript(b)}>
                <span className="text-muted-foreground shrink-0 [&>svg]:size-3.5" title={t(taskKinds[b.kind])}>
                  {taskIcons[b.kind]}
                </span>
                <span className="text-foreground min-w-0 shrink truncate">{what}</span>
                {b.activity ? <span className="text-muted-foreground min-w-0 flex-1 truncate font-mono">{b.activity}</span> : <span className="flex-1" />}
                <span className="text-muted-foreground shrink-0 tabular-nums">{b.startedAt ? spent(now - timestampMs(b.startedAt), locale) : ""}</span>
              </button>
              <DropdownMenu>
                <DropdownMenuTrigger render={<Button size="icon-xs" variant="ghost" className="mx-0.5 shrink-0" aria-label={t("bg.more", { what })} title={t("bg.more", { what })} />}>
                  <EllipsisIcon />
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-auto max-w-72">
                  {/* A host older than StopBackground says nothing of how its tasks stop, and stops none alone. */}
                  {onStop && b.stop !== BackgroundTask_Stop.UNSPECIFIED && (
                    <DropdownMenuItem variant={stop.all ? "destructive" : "default"} disabled={b.stopAsked} onClick={() => (stop.all ? setConfirming(b) : onStop(b))}>
                      {stop.all ? <OctagonXIcon /> : <CircleStopIcon />}
                      <span className="grid">
                        {b.stopAsked ? t("bg.stopAsked") : t(stop.key, stop.values)}
                        {stop.all && "…"}
                        {stop.all && <span className="text-muted-foreground text-xs">{t("stop.allHelp")}</span>}
                      </span>
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuItem onClick={() => onGoTo(b)}>
                    <CrosshairIcon />
                    {t("bg.goTo")}
                  </DropdownMenuItem>
                  {isAgent && (
                    <DropdownMenuItem onClick={() => transcript(b)}>
                      <ScrollTextIcon />
                      {t("bg.openTranscript")}
                    </DropdownMenuItem>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          );
        })}
      </CollapsibleContent>
      <ConfirmDialog
        open={confirming !== undefined}
        onClose={() => setConfirming(undefined)}
        title={t("stop.allBackground")}
        description={t("stop.allHelp")}
        cancel={t("bg.keepRunning")}
        confirm={t("stop.allBackground")}
        destructive
        onConfirm={() => {
          if (confirming) onStop?.(confirming);
          setConfirming(undefined);
        }}
      />
      <Sheet open={agent !== undefined} onOpenChange={(o) => !o && setShown(undefined)}>
        <SheetContent side="right" className="gap-0 p-0 data-[side=right]:w-full sm:max-w-xl">{agent && shown && <AgentTranscript toolCallId={shown.toolCallId} agent={agent} />}</SheetContent>
      </Sheet>
    </Collapsible>
  );
}

/** Reads what one agent of a workflow did, for the thread on screen. */
const WorkflowReader = createContext<((toolCallId: string, agentId: string, signal: AbortSignal) => AsyncIterable<{ steps: WorkflowStep[] }>) | undefined>(undefined);

/**
 * The agents a background workflow spawned: one folded line saying how many and how far
 * along, opened to a line per agent; each agent's own conversation opens on its own.
 */
function WorkflowAgents({ toolCallId, agents }: { toolCallId: string; agents: WorkflowAgentItem[] }) {
  const { t, locale } = useI18n();
  const [open, setOpen] = useState(false);
  const [shown, setShown] = useState<string>();
  const done = agents.filter((a) => a.done).length;
  const running = agents.filter(agentRunning).length;
  const stopped = agents.length - done - running;
  const now = useNow(running > 0);
  const agent = agents.find((a) => a.id === shown);
  return (
    <Collapsible open={open} onOpenChange={setOpen} className="mt-1 mb-2 rounded-md border">
      <CollapsibleTrigger className="hover:bg-muted/50 flex w-full items-center gap-2 px-3 py-2 text-left text-xs">
        {running > 0 ? <BackgroundIcon className="size-3.5" /> : stopped > 0 ? <CircleStopIcon className="text-muted-foreground size-3.5" /> : <CheckIcon className="text-success size-3.5" />}
        <span className="text-foreground font-medium">{t(agents.every((a) => a.command) ? "chat.backgroundCommandCount" : "chat.workflowAgentCount", { count: String(agents.length) })}</span>
        <span className="min-w-0 flex-1 truncate">
          {running > 0
            ? t("chat.workflowRunning", { running: String(running), done: String(done) })
            : stopped > 0
              ? t("chat.workflowStopped", { stopped: String(stopped), done: String(done) })
              : t("chat.workflowDone")}
        </span>
        <ChevronDownIcon className={cn("size-3.5 shrink-0 transition-transform", open && "rotate-180")} />
      </CollapsibleTrigger>
      <CollapsibleContent className="grid gap-0.5 border-t p-1">
        {agents.map((a) => (
          // A command has no conversation of its own to open.
          <button key={a.id} type="button" disabled={a.command} className="group/agent enabled:hover:bg-muted flex min-w-0 items-center gap-2 rounded-sm px-2 py-1 text-left text-xs" onClick={() => setShown(a.id)}>
            <AgentIcon agent={a} className="size-3.5 shrink-0" />
            <span className="text-foreground shrink-0">{a.label || a.id}</span>
            {a.phase && <span className="shrink-0">{a.phase}</span>}
            {agentRunning(a) && a.activity && <span className="min-w-0 flex-1 truncate font-mono">{a.activity}</span>}
            {a.stopped && (a.error ? <span className="text-destructive min-w-0 flex-1 truncate" title={a.error}>{a.error}</span> : <span className="shrink-0">{t("chat.workflowAgentStopped")}</span>)}
            <span className="ml-auto shrink-0 tabular-nums">{agentDuration(a, now, locale)}</span>
            {a.startedAt && <Clock at={timestampMs(a.startedAt)} className="shrink-0 opacity-0 transition-opacity group-focus-visible/agent:opacity-100 group-hover/agent:opacity-100" />}
            {!a.command && <ChevronRightIcon className="size-3.5 shrink-0" />}
          </button>
        ))}
      </CollapsibleContent>
      <Sheet open={agent !== undefined} onOpenChange={(o) => !o && setShown(undefined)}>
        <SheetContent side="right" className="gap-0 p-0 data-[side=right]:w-full sm:max-w-xl">{agent && <AgentTranscript toolCallId={toolCallId} agent={agent} />}</SheetContent>
      </Sheet>
    </Collapsible>
  );
}

/** One workflow agent's own conversation, read only, kept current while it runs. */
function AgentTranscript({ toolCallId, agent }: { toolCallId: string; agent: WorkflowAgentItem }) {
  const { t, locale } = useI18n();
  const now = useNow(agentRunning(agent));
  const read = useContext(WorkflowReader);
  const [steps, setSteps] = useState<WorkflowStep[]>();
  const [error, setError] = useState<string>();
  useEffect(() => {
    if (!read) return;
    // Another agent: none of the last one's steps while its own are on their way.
    setSteps(undefined);
    setError(undefined);
    // The host sends the conversation again whenever it grows, and ends the stream once the agent is done. A broken
    // stream is opened again, as the log's is: said from the second break in a row, so it does not just freeze.
    const abort = new AbortController();
    void (async () => {
      let wait = 1_000;
      while (!abort.signal.aborted) {
        try {
          for await (const res of read(toolCallId, agent.id, abort.signal)) {
            setSteps(res.steps);
            setError(undefined);
            wait = 1_000;
          }
          return;
        } catch (e) {
          if (abort.signal.aborted) return;
          // A host before WatchWorkflowAgent will not have it on a second try.
          const older = ConnectError.from(e).code === Code.Unimplemented;
          if (wait > 1_000 || older) setError(errorText(e));
          if (older) return;
        }
        await new Promise((resolve) => setTimeout(resolve, wait));
        wait = Math.min(wait * 2, 30_000);
      }
    })();
    return () => abort.abort();
  }, [read, toolCallId, agent.id]);
  return (
    <>
      <div className="grid gap-0.5 border-b px-4 py-3 pr-12">
        <SheetTitle className="flex items-center gap-2">
          <AgentIcon agent={agent} className="size-4" />
          {agent.label || agent.id}
        </SheetTitle>
        <p className="text-muted-foreground text-xs tabular-nums">
          {[agent.phase, t(agent.done ? "chat.workflowAgentDone" : agent.stopped ? "chat.workflowAgentStopped" : "chat.workflowAgentRunning"), agentDuration(agent, now, locale)].filter(Boolean).join(" · ")}
        </p>
        {agent.stopped && agent.error && <p className="text-destructive text-xs">{agent.error}</p>}
      </div>
      {/* A column whose steps keep their height, so an opened tool output pushes what follows down. */}
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-4 *:shrink-0">
        {error && <p className="text-destructive text-sm">{error}</p>}
        {!steps && !error && <Spinner />}
        {steps?.map((s, i) =>
          s.kind === "prompt" ? (
            <div key={i} className="bg-muted/50 rounded-md border px-3 py-2 text-xs whitespace-pre-wrap">
              {s.text}
            </div>
          ) : s.kind === "tool" ? (
            <ToolRow key={i} item={{ type: "tool", id: String(i), title: s.input ? `${s.tool}: ${s.input}` : s.tool, kind: s.toolKind, status: s.failed ? "failed" : "", input: "", output: s.output, agents: [], images: [], imagesSeq: 0n }} />
          ) : (
            <Markdown key={i}>{s.text}</Markdown>
          ),
        )}
      </div>
    </>
  );
}

/** Where the thread's conversation was sent, in the reader's words, with the way there. */
function SentNote({ to }: { to: SentTo }) {
  const { t } = useI18n();
  // The thread's name goes where the language puts it. One the agent sent says so, and whether it was only a message.
  const key = to.byAgent
    ? to.messageOnly
      ? to.hostName ? "send.agentMessagedOn" : "send.agentMessaged"
      : to.hostName ? "send.agentNotedOn" : "send.agentNoted"
    : to.hostName ? "send.notedOn" : "send.noted";
  const [before, after = ""] = t(key, { thread: "\u0000", host: to.hostName }).split("\u0000");
  return (
    <span className="font-medium">
      {before}
      <Link href={`/hosts/${to.hostId}/threads/${to.threadId}`} className="underline underline-offset-2">
        {to.threadTitle || t("thread.new")}
      </Link>
      {after}
    </span>
  );
}

/** Where a message another thread's agent sent came from, and on whose behalf, with the way there. */
function FromNote({ from }: { from: AgentFrom }) {
  const { t } = useI18n();
  const [before, after = ""] = t("reach.from", { thread: "\u0000", host: from.hostName || from.hostId, user: from.userName || from.userId }).split("\u0000");
  return (
    <span className="text-muted-foreground text-xs">
      {before}
      <Link href={`/hosts/${from.hostId}/threads/${from.threadId}`} className="underline underline-offset-2">
        {from.threadTitle || t("thread.new")}
      </Link>
      {after}
    </span>
  );
}

/** inaba's own question whether its agent tools may reach another thread, in the reader's words. */
function reachTitle(t: ReturnType<typeof useI18n>["t"], r: ReachAsk) {
  const at = { thread: r.threadTitle || t("thread.new"), project: r.projectName, host: r.hostName || r.hostId };
  if (r.act === "create") return t("reach.askCreate", at);
  if (r.act === "hand_over") return t(r.threadId ? "reach.askHandOver" : "reach.askHandOverNew", at);
  return t("reach.askSend", at);
}

/** A permission option's name: for inaba's own questions, in the reader's words by its kind. */
function optionName(t: ReturnType<typeof useI18n>["t"], o: PermissionRequest_Option, reach?: ReachAsk) {
  if (!reach) return o.name;
  if (o.kind === "allow_once") return t("reach.allowOnce");
  if (o.kind === "allow_always") return t("reach.allowAlways");
  if (o.kind === "reject_once") return t("reach.deny");
  return o.name;
}

/** A line of the conversation; call is the tool call it shows, which Go to finds it by. */
/** A step of the agent's work; at, when given, is when it ran, shown at the end of the line while it is hovered. */
function Row({ icon, children, className, call, at }: { icon: ReactNode; children: ReactNode; className?: string; call?: string; at?: number }) {
  return (
    <div data-call={call} className={cn("group/row text-muted-foreground flex min-h-6 items-start gap-2 text-sm leading-6", className)}>
      <span className="flex h-6 w-4 shrink-0 items-center justify-center [&>svg]:size-4">{icon}</span>
      <div className="min-w-0 flex-1">{children}</div>
      {at !== undefined && <Clock at={at} className={cn(hoverTime, "leading-6")} />}
    </div>
  );
}

// What kind of thing a tool call does, as the agent reports it.
const toolIcons: Record<string, ReactNode> = {
  execute: <SquareTerminalIcon />,
  read: <FileTextIcon />,
  edit: <FilePenLineIcon />,
  delete: <FilePenLineIcon />,
  move: <FilePenLineIcon />,
  search: <SearchIcon />,
  fetch: <GlobeIcon />,
  think: <BrainIcon />,
};

/** A message of the user's still on its way to the host, dimmed, with how much it is carrying and, as its files go up, how far each has got. */
function SendingMessage({ text, attachments, sent }: { text: string; attachments: Attachment[]; sent?: number[] }) {
  const { t } = useI18n();
  const size = attachments.reduce((n, a) => n + attachedBytes(a), 0);
  // A bar for each file once the first goes up; the images the message carries itself are shown instead.
  const uploads = sent ? attachments.flatMap((a, i) => (sent[i] > 0 || !a.mimeType.startsWith("image/") ? [{ a, sent: sent[i] }] : [])) : [];
  return (
    <div className="animate-in fade-in-0 slide-in-from-bottom-2 flex max-w-[85%] flex-col items-end gap-1 self-end duration-200" aria-busy="true">
      {uploads.length > 0 && (
        <ul className="flex w-60 flex-col gap-1.5" aria-label={t("chat.uploading")}>
          {uploads.map(({ a, sent }) => (
            <li key={a.name + attachedBytes(a)}>
              <Progress value={(100 * sent) / attachedBytes(a)} aria-label={a.name} className="gap-1">
                <span className="text-muted-foreground flex w-full justify-between gap-2 text-xs tabular-nums">
                  <span className="truncate">{a.name}</span>
                  <span className="shrink-0">
                    {bytes(sent)} / {bytes(attachedBytes(a))}
                  </span>
                </span>
              </Progress>
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-col items-end gap-1 opacity-60">
        {attachments.some((a) => a.data.length > 0 && a.mimeType.startsWith("image/")) && (
          <div className="flex flex-wrap justify-end gap-1.5">
            {attachments.map((a, i) => a.data.length > 0 && a.mimeType.startsWith("image/") && <AttachmentImage key={i} attachment={a} className="max-h-40 max-w-60" />)}
          </div>
        )}
        {text && <div className="bg-muted rounded-2xl px-3.5 py-2 wrap-anywhere whitespace-pre-wrap">{text}</div>}
      </div>
      <span className="text-muted-foreground flex items-center gap-1.5 text-xs tabular-nums">
        <Spinner className="size-3" />
        {size > 0 ? t("chat.sendingSize", { size: bytes(size) }) : t("chat.sending")}
      </span>
    </div>
  );
}

const ItemView = memo(function ItemView({
  item,
  respond,
  inWorkLog,
  onChanges,
  onRewind,
  onFork,
  names,
  loadAttachment,
}: {
  /** Providers' names by id, for notes that name them. */
  names?: Record<string, string>;
  item: Item;
  /** Answers the agent's questions; without it, as for a watcher, they are shown but not answered. */
  respond?: (requestId: string, optionId: string, content?: JsonObject) => unknown;
  /** A step inside a turn's work log, shown without message actions. */
  inWorkLog?: boolean;
  /** Opens the diff of a turn's changes. */
  onChanges?: (changes: Extract<Item, { type: "changes" }>) => void;
  /** Takes the conversation back to before a message of the user's; absent while a turn runs. */
  onRewind?: (message: Extract<Item, { type: "user" }>) => void;
  /** Starts a new thread from the conversation through this answer's turn. */
  onFork?: (seq: bigint) => void;
  /** Fetches an image the event stream left out, by its message or tool call and place. */
  loadAttachment?: (seq: bigint, index: number) => Promise<Attachment>;
}) {
  const { t } = useI18n();
  // The answer being sent, so a second press does not answer twice.
  const [chosen, setChosen] = useState<string>();
  switch (item.type) {
    case "user":
      return (
        <div data-seq={inWorkLog ? undefined : String(item.seq)} className="group/message flex max-w-[85%] flex-col items-end gap-1 self-end">
          {item.attachments.length > 0 && (
            <div className="flex flex-wrap justify-end gap-1.5">
              {item.attachments.map((a, i) =>
                a.mimeType.startsWith("image/") && !a.path ? (
                  <SentImage key={i} attachment={a} load={loadAttachment && (() => loadAttachment(item.seq, i))} at={`${item.seq}/${i}`} />
                ) : (
                  // A file the host saved for the agent (or one pointed at by path): its name, and size when known.
                  <span key={i} className="bg-muted text-muted-foreground flex max-w-60 items-center gap-1.5 rounded-lg border px-2 py-1 text-xs" title={a.path}>
                    <FileIcon className="size-3.5 shrink-0" />
                    <span className="truncate">{a.name || a.path}</span>
                    {a.size !== undefined && a.size > 0n && <span className="shrink-0 tabular-nums">{bytes(a.size)}</span>}
                  </span>
                ),
              )}
            </div>
          )}
          {item.text && <div className="bg-muted rounded-2xl px-3.5 py-2 wrap-anywhere whitespace-pre-wrap">{item.text}</div>}
          {item.from && <FromNote from={item.from} />}
          <MessageActions text={item.text} at={item.at} onRewind={onRewind && (() => onRewind(item))} />
        </div>
      );
    case "assistant":
      // data-quotable marks the text a selection can be quoted from.
      if (inWorkLog)
        return (
          <div data-quotable>
            <Markdown>{item.text}</Markdown>
          </div>
        );
      return (
        <div className="group/message flex flex-col gap-1">
          <div data-quotable>
            <Markdown>{item.text}</Markdown>
          </div>
          <MessageActions text={item.text} at={item.at} onFork={onFork && (() => onFork(item.seq))} />
        </div>
      );
    case "thought":
      return (
        <Row icon={<BrainIcon />}>
          <span className="line-clamp-4 wrap-anywhere whitespace-pre-wrap">{item.text}</span>
        </Row>
      );
    case "note":
      return (
        <div className="text-muted-foreground py-1 text-center text-xs">
          {t(item.key, item.values && Object.fromEntries(Object.entries(item.values).map(([k, v]) => [k, (item.key === "chat.providerChanged" && names?.[v]) || v])))}
        </div>
      );
    case "restarted":
      return (
        <div role="status" className="text-muted-foreground flex items-center justify-center gap-1.5 py-1 text-xs">
          <Logo className="size-4" />
          {t("chat.restarted")}
        </div>
      );
    case "error":
      return (
        <Row icon={<CircleAlertIcon />} className="text-destructive">
          <span className="font-medium">{t("chat.turnFailed")}</span> <span className="wrap-anywhere">{item.text}</span>
        </Row>
      );
    case "tool":
      return <ToolRow item={item} loadAttachment={loadAttachment} />;
    case "permission":
      return (
        <Row icon={<ShieldQuestionIcon />} className={item.answer ? undefined : "text-foreground"}>
          <span className="wrap-anywhere">{item.reach ? reachTitle(t, item.reach) : t("chat.asks", { title: item.title })}</span>
          {item.reach?.textPreview && <span className="text-muted-foreground block max-h-60 overflow-y-auto text-xs wrap-anywhere whitespace-pre-wrap">{item.reach.textPreview}</span>}
          {item.answer ? (
            <span className="ml-2 text-xs">· {(() => { const o = item.options.find((o) => o.id === item.answer); return o ? optionName(t, o, item.reach) : t("chat.cancelled"); })()}</span>
          ) : (
            <div className="flex flex-wrap gap-1.5 py-1.5">
              {item.options.map((o) => (
                <Button
                  key={o.id}
                  size="sm"
                  variant={o.kind.startsWith("allow") ? "default" : "outline"}
                  disabled={!respond || chosen !== undefined}
                  onClick={() => {
                    setChosen(o.id);
                    void Promise.resolve(respond?.(item.requestId, o.id)).finally(() => setChosen(undefined));
                  }}
                >
                  {chosen === o.id && <Spinner data-icon="inline-start" />}
                  {optionName(t, o, item.reach)}
                </Button>
              ))}
            </div>
          )}
        </Row>
      );
    case "form":
      return <FormRequestView item={item} respond={respond} />;
    case "changes":
      return (
        <button type="button" className="hover:bg-muted -mx-2 rounded-md px-2 text-left" onClick={() => onChanges?.(item)}>
          <Row icon={<FileDiffIcon />}>
            {t("changes.files", { count: String(item.files) })} <LineCounts additions={item.additions} deletions={item.deletions} className="ml-1" />
          </Row>
        </button>
      );
    case "plan":
      return item.markdown !== undefined ? (
        <section className="bg-card grid gap-1.5 rounded-xl border px-3.5 py-3" aria-label={t("plan.approved")}>
          <header className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
            <ListChecksIcon className="size-3.5" />
            {t("plan.approved")}
          </header>
          <Markdown>{item.markdown}</Markdown>
        </section>
      ) : (
        <PlanCard entries={item.entries} />
      );
    case "notice":
      return (
        <Row
          icon={item.severity === "error" ? <CircleAlertIcon /> : item.severity === "warning" ? <TriangleAlertIcon /> : <InfoIcon />}
          className={item.severity === "error" ? "text-destructive" : item.severity === "warning" ? "text-warning" : undefined}
        >
          {item.sentTo ? <SentNote to={item.sentTo} /> : <span className="font-medium">{item.title}</span>} {item.description && <span className="wrap-anywhere">{item.description}</span>}
        </Row>
      );
    case "compaction": {
      const label =
        item.status === "in_progress"
          ? t("compact.running")
          : item.status === "completed"
            ? t("compact.done")
            : item.status === "failed"
              ? item.error
                ? t("compact.failedWhy", { error: item.error })
                : t("compact.failed")
              : t("compact.cancelled");
      return (
        <Row icon={item.status === "in_progress" ? <CompactingIcon /> : <FoldVerticalIcon />} className={item.status === "failed" ? "text-destructive" : undefined}>
          {item.summary ? (
            <details>
              <summary className="cursor-pointer">{label}</summary>
              <div className="text-foreground mt-1">
                <Markdown>{item.summary}</Markdown>
              </div>
            </details>
          ) : (
            <span className="wrap-anywhere">{label}</span>
          )}
        </Row>
      );
    }
    case "turn":
      return null;
    case "raw":
      return (
        <details className="text-muted-foreground font-mono text-xs">
          <summary className="cursor-pointer leading-6">{item.method}</summary>
          <pre className="bg-muted mt-1 overflow-x-auto rounded-md p-2">{item.json}</pre>
        </details>
      );
  }
});

/** The agent's plan: its steps, each marked done, under way or waiting. */
function PlanCard({ entries }: { entries: Plan_Entry[] }) {
  const { t } = useI18n();
  const done = entries.filter((e) => e.status === "completed").length;
  return (
    <section className="bg-card grid gap-1.5 rounded-xl border px-3.5 py-3" aria-label={t("plan.title")}>
      <header className="text-muted-foreground flex items-center gap-1.5 text-xs font-medium">
        <ListChecksIcon className="size-3.5" />
        {t("plan.title")}
        <span className="ml-auto tabular-nums">
          {done}/{entries.length}
        </span>
        <Button
          size="icon-xs"
          variant="ghost"
          aria-label={t("plan.copy")}
          title={t("plan.copy")}
          onClick={() => copyText(planMarkdown(entries))}
        >
          <CopyIcon />
        </Button>
      </header>
      <ol className="grid gap-1">
        {entries.map((e, i) => (
          <li key={i} className={cn("flex items-start gap-2 text-sm", e.status === "completed" && "text-muted-foreground line-through")}>
            <span className="flex h-5 w-4 shrink-0 items-center justify-center">
              {e.status === "completed" ? (
                <CheckIcon className="text-success size-4" />
              ) : e.status === "in_progress" ? (
                <CircleDotIcon className="text-info size-3.5" />
              ) : (
                <CircleDashedIcon className="text-muted-foreground size-3.5" />
              )}
            </span>
            <span className="min-w-0 wrap-anywhere">{e.content}</span>
          </li>
        ))}
      </ol>
    </section>
  );
}

/**
 * An image the user sent, opened large on click, with a way to save it. The event stream
 * leaves its bytes out, so load fetches them; at names which image, for when to fetch again.
 */
function SentImage({ attachment: sent, load, at }: { attachment: Attachment; load?: () => Promise<Attachment>; at: string }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [loaded, setLoaded] = useState<{ at: string; attachment?: Attachment; error?: string }>();
  const missing = sent.data.length === 0;
  useEffect(() => {
    if (!missing || !load) return;
    let live = true;
    load().then(
      (attachment) => live && setLoaded({ at, attachment }),
      (e) => live && setLoaded({ at, error: errorText(e) }),
    );
    return () => void (live = false);
  }, [missing, at]); // eslint-disable-line react-hooks/exhaustive-deps
  const attachment = missing ? (loaded?.at === at ? loaded.attachment : undefined) : sent;
  const name = sent.name || t("image.title");
  if (!attachment) {
    if (loaded?.at === at && loaded.error)
      return (
        <span className="text-destructive flex max-w-60 items-center gap-1.5 rounded-lg border px-2 py-1 text-xs" title={loaded.error}>
          <CircleAlertIcon className="size-3.5 shrink-0" />
          <span className="truncate">{name}</span>
        </span>
      );
    // The size of a shown image at most, so the conversation does not jump as it arrives.
    return (
      <span className="bg-muted flex size-40 items-center justify-center rounded-lg border" aria-busy="true" aria-label={name}>
        <Spinner className="text-muted-foreground" />
      </span>
    );
  }
  const download = () => {
    const url = URL.createObjectURL(new Blob([attachment.data as BlobPart], { type: attachment.mimeType }));
    const a = document.createElement("a");
    a.href = url;
    // An unnamed image still gets an extension so it opens once saved.
    a.download = attachment.name || `${name}.${attachment.mimeType.split("/")[1]?.split("+")[0] || "png"}`;
    a.click();
    // Safari starts the download after click returns, so the URL has to outlive it a little.
    setTimeout(() => URL.revokeObjectURL(url), 1_000);
  };
  return (
    <>
      <button type="button" aria-label={t("image.open", { name })} className="focus-visible:ring-ring rounded-lg outline-none focus-visible:ring-2" onClick={() => setOpen(true)}>
        <AttachmentImage attachment={attachment} className="max-h-40 max-w-60" />
      </button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="sm:max-w-[min(90vw,64rem)]">
          <DialogHeader>
            <DialogTitle className="truncate pr-8">{name}</DialogTitle>
          </DialogHeader>
          <AttachmentImage attachment={attachment} className="mx-auto max-h-[75vh] max-w-full object-contain" />
          <DialogFooter>
            <Button variant="outline" onClick={download}>
              <DownloadIcon />
              {t("image.download")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
