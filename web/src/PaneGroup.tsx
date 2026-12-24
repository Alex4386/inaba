import {
  ArrowRightToLineIcon, BotIcon, ChevronDownIcon, ChevronLeftIcon, ChevronRightIcon, CircleAlertIcon, Columns2Icon,
  EllipsisVerticalIcon, ExternalLinkIcon, EyeIcon, EyeOffIcon, FileIcon, FolderIcon, FolderTreeIcon, GitBranchIcon, GlobeIcon, ListXIcon, MonitorIcon,
  MoreHorizontalIcon, PanelTopIcon, PlusIcon, SmartphoneIcon, SquarePenIcon, SquareTerminalIcon, XIcon,
} from "lucide-react";
import { DockviewReact, type DockviewTheme, type IDockviewHeaderActionsProps, type IDockviewPanelHeaderProps, type IDockviewPanelProps } from "dockview-react";
import "dockview-react/dist/styles/dockview.css";
import { createContext, type KeyboardEvent, type ReactNode, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { toast } from "sonner";
import type { HostLink } from "@/api";
import { ConfirmDialog } from "@/components/dialogs";
import { newest, ProjectIcon, threadName } from "@/components/project-tree";
import { NewTabIcon, TabsIcon } from "@/components/tabs-icon";
import { Button } from "@/components/ui/button";
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandSeparator } from "@/components/ui/command";
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuShortcut, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { SidebarTrigger } from "@/components/ui/sidebar";
import { Spinner } from "@/components/ui/spinner";
import type { Project, Thread } from "@/gen/inaba/v1/host_pb";
import { showError } from "@/lib/errors";
import { type MessageKey, useI18n } from "@/lib/i18n";
import { InTab, TabFaceSlot, TabMenu, type TabMenuItem, TabSlot } from "@/lib/in-tab";
import { bindingOf, formatBinding, matches, useKeybindings } from "@/lib/keybindings";
import { type PaneGroupState, type TabFace, PaneGroupProvider, type ThreadBar, usePanes as useGroup, useThreadBar } from "@/lib/pane-group";
import { isSurface, localOf, ownerOf, surfaceOf, surfaces, type TabId, THREAD_TAB, threadOf } from "@/lib/tabs";
import { cn } from "@/lib/utils";

/** What the tab bars do besides moving tabs: opening things of the host. */
type HostParts = { link: HostLink; modules: Set<string>; /** Opens an address of the host, as the sidebar does. */ open: (address: string) => void };
const HostContext = createContext<HostParts | undefined>(undefined);

/** The pane group a tab bar is of, and what this browser may do with a tab in it. */
function usePanes() {
  const panes = useGroup();
  const host = useContext(HostContext)!;
  // A thread's tabs are its driver's; a tab of no thread is this browser's own.
  const mayEdit = (tab: TabId) => {
    const thread = threadOf(tab);
    return !thread || !!panes.parts[thread]?.driving;
  };
  return { ...panes, ...host, mayEdit };
}

const sideTabTitle = { changes: "git.changes", files: "files.title", browser: "browser.title", devices: "devices.title", desktop: "desktop.title", shell: "shell.title" } as const;
const sideTabIcon = { changes: GitBranchIcon, files: FolderTreeIcon, browser: GlobeIcon, devices: SmartphoneIcon, desktop: MonitorIcon, shell: SquareTerminalIcon };

const tabNumber = (tab: TabId) => localOf(tab).split("-")[1];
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

/** A panel of the dock: it only shows the node its tab is drawn in. */
function DockSlot({ api }: IDockviewPanelProps) {
  return <Mount node={usePanes().nodeOf(api.id)} className="h-full" />;
}
const dockParts = { pane: DockSlot };

/** A tab's icon and name: a thread's conversation by the thread, a surface by what it shows or its number, a page as it says. */
function TabLabel({ tab }: { tab: TabId }) {
  const { t } = useI18n();
  const panes = usePanes();
  const thread = threadOf(tab);
  const part = thread ? panes.parts[thread] : undefined;
  const talk = thread !== undefined && tab === THREAD_TAB + thread;
  const face = panes.faces[tab];
  const surface = isSurface(tab) ? surfaceOf(tab) : undefined;
  const Icon = talk ? BotIcon : surface ? (sideTabIcon[surface] ?? FileIcon) : (face?.icon ?? PanelTopIcon);
  const name = talk ? part?.name : face?.title;
  const title: MessageKey | undefined = surface && sideTabTitle[surface];
  return (
    <>
      {talk && part?.state === "working" ? (
        <Spinner className="text-muted-foreground size-4 shrink-0" />
      ) : talk && part?.state === "failed" ? (
        <CircleAlertIcon className="text-destructive size-4 shrink-0" />
      ) : (
        <Icon className={cn("size-4 shrink-0", surface === "browser" && part?.agentBrowsing && "text-warning")} />
      )}
      {name ? (
        <span className="max-w-40 truncate" title={name}>
          {surface === "files" ? name.split("/").at(-1) : name}
        </span>
      ) : (
        surface && (
          <span className="whitespace-nowrap">
            {title ? t(title) : localOf(tab)}
            {tabNumber(tab) && tabNumber(tab) !== "1" && <span className="text-muted-foreground ml-1 tabular-nums">{tabNumber(tab)}</span>}
          </span>
        )
      )}
    </>
  );
}

/** In a menu whose items are the driver's alone, for someone watching: why there are none. */
function ControlNeeded() {
  const { t } = useI18n();
  return (
    <DropdownMenuItem disabled>
      <EyeIcon />
      {t("drive.needed")}
    </DropdownMenuItem>
  );
}

/** A tab in the dock: what it shows, a close button and a right-click menu. dockview drags it. */
function DockTab({ api }: IDockviewPanelHeaderProps) {
  const { t } = useI18n();
  const panes = usePanes();
  const [menu, setMenu] = useState(false);
  const tab = api.id;
  const may = panes.mayEdit(tab);
  // shortcut: no menu in a popped-out window, as menus open in the main window's page; give them that window's body if it is missed.
  const inWindow = api.location.type === "popout";
  const thread = threadOf(tab);
  const owner = isSurface(tab) ? panes.parts[ownerOf(tab)!]?.name : undefined;
  const list = api.group.panels.map((p) => p.id);
  return (
    <div
      className="relative flex h-full items-center gap-1.5 px-3 text-sm"
      onContextMenu={(e) => {
        e.preventDefault();
        if (!inWindow) setMenu(true);
      }}
    >
      <TabLabel tab={tab} />
      <DropdownMenu open={menu} onOpenChange={setMenu}>
        <DropdownMenuTrigger render={<span aria-hidden className="pointer-events-none absolute inset-0" />} />
        <DropdownMenuContent align="start" className="w-auto whitespace-nowrap">
          {/* A terminal, page or file tree says whose it is: a group can hold several threads'. */}
          {owner && (
            <>
              <DropdownMenuGroup>
                <DropdownMenuLabel className="flex items-center gap-1.5">
                  {thread ? <BotIcon className="size-4 shrink-0" /> : <FolderIcon className="size-4 shrink-0" />}
                  <span className="max-w-60 truncate">{owner}</span>
                </DropdownMenuLabel>
              </DropdownMenuGroup>
              <DropdownMenuSeparator />
            </>
          )}
          {!may && <ControlNeeded />}
          {/* A conversation stays in this window: the page around it is the thread's. */}
          {may && !panes.mobile && owner && (
            <DropdownMenuItem onClick={() => popOut(panes, tab)}>
              <ExternalLinkIcon />
              {t("dock.popOut")}
            </DropdownMenuItem>
          )}
          {may && (
            <>
              {thread && panes.tabs.some((x) => threadOf(x) !== thread) && (
                <DropdownMenuItem onClick={() => panes.hideOthers(thread)}>
                  <EyeOffIcon />
                  {t("tabs.hideOtherThreads")}
                </DropdownMenuItem>
              )}
              <DropdownMenuItem variant="destructive" onClick={() => panes.close([tab])}>
                <XIcon />
                {t("palette.close")}
              </DropdownMenuItem>
              <DropdownMenuItem variant="destructive" disabled={list.length < 2} onClick={() => panes.close(list.filter((x) => x !== tab && panes.mayEdit(x)))}>
                <ListXIcon />
                {t("dock.closeOthers")}
              </DropdownMenuItem>
              <DropdownMenuItem variant="destructive" disabled={list.at(-1) === tab} onClick={() => panes.close(list.slice(list.indexOf(tab) + 1).filter(panes.mayEdit))}>
                <ArrowRightToLineIcon />
                {t("dock.closeRight")}
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {/* A phone has no right-click: the same menu, from a button of its own beside the close. */}
      {!inWindow && panes.mobile && (
        <span role="button" tabIndex={-1} aria-label={t("tabs.tabMenu")} className="hover:bg-muted rounded-sm opacity-60 hover:opacity-100" onPointerDown={(e) => e.stopPropagation()} onClick={(e) => (e.stopPropagation(), setMenu(true))}>
          <EllipsisVerticalIcon className="size-3.5" />
        </span>
      )}
      {may && (
        // Not the start of a drag, nor a click that brings the tab to the front.
        <span role="button" tabIndex={-1} aria-label={t("palette.close")} className="hover:bg-muted rounded-sm opacity-60 hover:opacity-100" onPointerDown={(e) => e.stopPropagation()} onClick={(e) => (e.stopPropagation(), panes.close([tab]))}>
          <XIcon className="size-3.5" />
        </span>
      )}
    </div>
  );
}

/** A tab in a window of its own, as big as its group is here. The window closing brings it back where it was. */
function popOut(panes: PaneGroupState, tab: TabId) {
  const panel = panes.api.current?.getPanel(tab);
  if (!panel) return;
  const box = panel.group.element.getBoundingClientRect();
  void panes.api.current!.addPopoutGroup(panel, {
    popoutUrl: `${import.meta.env.BASE_URL}popout.html`,
    position: { left: Math.round(window.screenX + box.left), top: Math.round(window.screenY + box.top), width: Math.round(box.width), height: Math.round(box.height) },
    onDidOpen: ({ window: w }) => mirrorRoot(w),
  });
}

/** Before the top left group's tabs: the sidebar's toggle. No other group has anything there. */
function DockCorner({ group, containerApi }: IDockviewHeaderActionsProps) {
  usePanes();
  const first = containerApi.groups
    .filter((g) => g.api.location.type === "grid" && g.api.isVisible)
    .map((g) => ({ id: g.id, at: g.element.getBoundingClientRect() }))
    .sort((a, b) => a.at.top - b.at.top || a.at.left - b.at.left)[0]?.id;
  if (first !== group.id) return null;
  return (
    <div className="flex h-full items-center px-1">
      <SidebarTrigger />
    </div>
  );
}

/** In the menu SurfaceItems are in: a surface's own key picks it. Ahead of the menu, which would take a letter as a search. */
const surfaceKey = (e: KeyboardEvent<HTMLElement>) => {
  const surface = surfaces.find((x) => matches(e.nativeEvent, `dock.${x}`));
  const item = surface && e.currentTarget.querySelector<HTMLElement>(`[data-surface="${surface}"]`);
  if (!item) return;
  e.preventDefault();
  e.stopPropagation();
  item.click();
};

/** The surfaces of a thread, or of a project's new thread page, to open as a new tab, in a menu, each with its key (surfaceKey). */
function SurfaceItems({ owner, group }: { owner: string; group: string }) {
  const { t } = useI18n();
  useKeybindings();
  const panes = usePanes();
  return panes.parts[owner]?.available.map((surface) => {
    const Icon = sideTabIcon[surface];
    return (
      <DropdownMenuItem key={surface} data-surface={surface} onClick={() => panes.openSurface(owner, surface, { into: group })}>
        <Icon />
        {t(sideTabTitle[surface])}
        <DropdownMenuShortcut>{formatBinding(bindingOf(`dock.${surface}`))}</DropdownMenuShortcut>
      </DropdownMenuItem>
    );
  });
}

/**
 * Right after a group's last tab, as a browser's: a search of the host's threads, the few latest shown until something
 * is typed, each opening here as a tab, or a surface of it; and a project's new thread.
 */
function DockAdd({ group }: Pick<IDockviewHeaderActionsProps, "group">) {
  const { t } = useI18n();
  const panes = usePanes();
  const [open, setOpen] = useState(false);
  const [threads, setThreads] = useState<Thread[]>();
  const [query, setQuery] = useState("");
  const [picked, setPicked] = useState<Thread>();
  const [projects, setProjects] = useState<Project[]>();
  if (group.api.location.type === "popout") return null;
  const front = group.activePanel && threadOf(group.activePanel.id);
  // A project's new thread page in front: what it offers opens from here at once, as there is no thread to pick first.
  const project = !front && group.activePanel ? ownerOf(group.activePanel.id) : undefined;
  const part = project ? panes.parts[project] : undefined;
  const here = query ? undefined : threads?.find((x) => x.id === front);
  const listed = query ? threads : threads?.filter((x) => x !== here).slice(0, 8);
  const pick = (go: () => void) => () => (go(), setOpen(false));
  const row = (th: Thread) => (
    <CommandItem key={th.id} value={`${threadName(th)} ${th.id}`} onSelect={() => setPicked(th)}>
      <BotIcon />
      <span className="truncate">{threadName(th)}</span>
      <ChevronRightIcon className="text-muted-foreground ml-auto" />
    </CommandItem>
  );
  // One not in the group yet is read as its tab opens: until then it offers what the host does.
  const offered = picked && (panes.parts[picked.id]?.available ?? surfaces.filter((x) => x === "changes" || panes.modules.has(x)));
  return (
    <div className="flex h-full items-center px-1">
      <Popover
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          setQuery("");
          setPicked(undefined);
          setProjects(undefined);
          if (next) panes.link.threads.listThreads({}).then((r) => setThreads(newest(r.threads).filter((x) => !x.labels.archived)), showError);
        }}
      >
        <PopoverTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("thread.openInNewTab")} title={t("thread.openInNewTab")} />}>
          <PlusIcon />
        </PopoverTrigger>
        <PopoverContent className="w-72 p-0" align="start">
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
                    <CommandItem key={p.id} value={`${p.name} ${p.id}`} onSelect={pick(() => panes.open(`projects/${p.id}`))}>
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
                  <CommandItem value="thread" onSelect={pick(() => panes.openTab(THREAD_TAB + picked.id, { into: group.id }))}>
                    <BotIcon />
                    {t("tabs.threadMenu")}
                  </CommandItem>
                  {offered?.map((surface) => {
                    const Icon = sideTabIcon[surface];
                    return (
                      <CommandItem key={surface} value={surface} onSelect={pick(() => panes.openSurface(picked.id, surface, { into: group.id }))}>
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
                  {project && part && part.available.length > 0 && (
                    <>
                      <CommandGroup heading={part.name}>
                        {part.available.map((surface) => {
                          const Icon = sideTabIcon[surface];
                          return (
                            <CommandItem key={surface} value={`${surface} ${t(sideTabTitle[surface])}`} onSelect={pick(() => panes.openSurface(project, surface, { into: group.id }))}>
                              <Icon />
                              {t(sideTabTitle[surface])}
                            </CommandItem>
                          );
                        })}
                      </CommandGroup>
                      <CommandSeparator />
                    </>
                  )}
                  {here && (
                    <>
                      <CommandGroup heading={t("tabs.thisThread")}>{row(here)}</CommandGroup>
                      <CommandSeparator />
                    </>
                  )}
                  <CommandGroup heading={here || part?.available.length ? t("tabs.threads") : undefined}>{listed?.map(row)}</CommandGroup>
                  <CommandSeparator />
                  <CommandGroup forceMount>
                    <CommandItem value="new-thread" forceMount onSelect={() => panes.link.projects.listProjects({}).then((r) => {
                      const live = r.projects.filter((p) => !p.archived);
                      const own = threads.find((x) => x.id === front)?.projectId;
                      setProjects([...live.filter((p) => p.id === own), ...live.filter((p) => p.id !== own)]);
                    }, showError)}>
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
 * The tabs of the thread in front, and of no other: each checked while in the group and hidden when unchecked, what it
 * shows kept. With none to list, the same button opens a new one.
 */
function ThreadTabs({ thread, group }: { thread: string; group: string }) {
  const { t } = useI18n();
  const panes = usePanes();
  const part = panes.parts[thread];
  const talk = THREAD_TAB + thread;
  // Its conversation only while hidden: shown, it is the page itself.
  const listed = panes.tabsOf(thread).filter((x) => !(x.on && x.tab === talk));
  const fresh = listed.length === 0;
  if (!part || (fresh && !(part.driving && part.available.length))) return null;
  const label = t(fresh ? "tabs.new" : "tabs.open");
  const tabs = listed.map((x) => x.tab);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={label} title={label} />}>{fresh ? <NewTabIcon /> : <TabsIcon />}</DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto whitespace-nowrap" onKeyDownCapture={fresh ? surfaceKey : undefined}>
        {fresh ? (
          <SurfaceItems owner={thread} group={group} />
        ) : (
          <>
            <DropdownMenuGroup>
              <DropdownMenuLabel className="flex items-center gap-1.5">
                <BotIcon className="size-4 shrink-0" />
                <span className="max-w-60 truncate">{part.name}</span>
              </DropdownMenuLabel>
            </DropdownMenuGroup>
            <DropdownMenuSeparator />
            {listed.map(({ tab, on }) => (
              <DropdownMenuCheckboxItem key={tab} checked={on} disabled={!part.driving} onCheckedChange={(next) => (next ? panes.openTab(tab) : panes.hide([tab]))}>
                <TabLabel tab={tab} />
              </DropdownMenuCheckboxItem>
            ))}
            {!part.driving && (
              <>
                <DropdownMenuSeparator />
                <ControlNeeded />
              </>
            )}
            {part.driving && (
              <>
                <DropdownMenuSeparator />
                {part.available.length > 0 && (
                  <DropdownMenuSub>
                    <DropdownMenuSubTrigger>
                      <PlusIcon />
                      {t("tabs.new")}
                    </DropdownMenuSubTrigger>
                    <DropdownMenuSubContent onKeyDownCapture={surfaceKey}>
                      <SurfaceItems owner={thread} group={group} />
                    </DropdownMenuSubContent>
                  </DropdownMenuSub>
                )}
                <DropdownMenuSub>
                  <DropdownMenuSubTrigger>
                    <EyeOffIcon />
                    {t("tabs.hide")}
                  </DropdownMenuSubTrigger>
                  <DropdownMenuSubContent>
                    <DropdownMenuItem onClick={() => panes.hideOthers(thread)}>{t("tabs.hideOthers")}</DropdownMenuItem>
                    <DropdownMenuItem onClick={() => panes.hide(tabs.filter((x) => x !== talk))}>{t("tabs.hideThis")}</DropdownMenuItem>
                  </DropdownMenuSubContent>
                </DropdownMenuSub>
                <DropdownMenuItem variant="destructive" onClick={() => panes.close(tabs.filter((x) => x !== talk))}>
                  <XIcon />
                  {t("tabs.closeThis")}
                </DropdownMenuItem>
              </>
            )}
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** On a project's new thread page, which has no thread to list the tabs of: opens a new one beside it. */
function ProjectTabs({ owner, group }: { owner: string; group: string }) {
  const { t } = useI18n();
  if (!usePanes().parts[owner]?.available.length) return null;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("tabs.new")} title={t("tabs.new")} />}><NewTabIcon /></DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-auto whitespace-nowrap" onKeyDownCapture={surfaceKey}>
        <SurfaceItems owner={owner} group={group} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** What a thread draws in the bars, with a line under it where another part follows. */
function Bar({ thread, part, line = false }: { thread: string; part: keyof ThreadBar; line?: boolean }) {
  const node = useThreadBar(usePanes().bars, thread)?.[part];
  return node ? (
    <>
      {node}
      {line && <DropdownMenuSeparator />}
    </>
  ) : null;
}

/** After a group's tabs: the front tab's own buttons, its thread's tabs, and a … of its actions and the pane's. */
function DockMore({ group, activePanel, containerApi }: IDockviewHeaderActionsProps) {
  const { t } = useI18n();
  const panes = usePanes();
  // shortcut: none in a popped-out window, as menus open in the main window's page.
  if (group.api.location.type === "popout" || !activePanel) return null;
  const front = activePanel.id;
  const thread = threadOf(front);
  const owner = ownerOf(front);
  const talk = thread && front === THREAD_TAB + thread && panes.parts[thread] ? thread : undefined;
  const items = panes.menus.current.get(front) ?? [];
  const splits = containerApi.groups.filter((g) => g.api.location.type === "grid" && g.activePanel);
  const mine = group.panels.map((p) => p.id).filter(panes.mayEdit);
  return (
    <div className="flex h-full items-center gap-2 px-1">
      {talk && <Bar thread={talk} part="people" />}
      <DockOverflow group={group} />
      {/* Keyed so the slot moves with the tab in front. */}
      <TabSlotHost key={front} tab={front} />
      {thread ? <ThreadTabs thread={thread} group={group.id} /> : owner && <ProjectTabs owner={owner} group={group.id} />}
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("browser.more")} title={t("browser.more")} />}>
          <MoreHorizontalIcon />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-auto whitespace-nowrap">
          {talk && (
            <>
              <Bar thread={talk} part="view" line />
              <DropdownMenuSub>
                <DropdownMenuSubTrigger>
                  <BotIcon />
                  {t("tabs.threadMenu")}
                </DropdownMenuSubTrigger>
                <DropdownMenuSubContent className="w-auto whitespace-nowrap"><Bar thread={talk} part="menu" /></DropdownMenuSubContent>
              </DropdownMenuSub>
            </>
          )}
          {items.map((item) => (
            <DropdownMenuItem key={item.label} disabled={item.disabled} onClick={item.onSelect}>
              {item.icon}
              {item.label}
            </DropdownMenuItem>
          ))}
          {/* A phone shows one pane of a split at a time (the one in front): the others are reached from here. */}
          {panes.mobile && splits.length > 1 && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Columns2Icon />
                {t("tabs.panes")}
              </DropdownMenuSubTrigger>
              <DropdownMenuSubContent className="w-auto whitespace-nowrap">
                {splits.map((g) => (
                  <DropdownMenuItem key={g.id} className={cn(g === group && "bg-primary/10 font-medium")} aria-current={g === group || undefined} onClick={() => g.activePanel?.api.setActive()}>
                    {g.activePanel && <TabLabel tab={g.activePanel.id} />}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
          {mine.length === 0 && (
            <>
              {(talk || items.length > 0) && <DropdownMenuSeparator />}
              <ControlNeeded />
            </>
          )}
          {mine.length > 0 && (
            <>
              {(talk || items.length > 0) && <DropdownMenuSeparator />}
              <DropdownMenuItem onClick={() => panes.hide(mine)}>
                <EyeOffIcon />
                {t("tabs.hideAll")}
              </DropdownMenuItem>
              <DropdownMenuItem variant="destructive" onClick={() => panes.close(mine)}>
                <XIcon />
                {t("tabs.closePane")}
              </DropdownMenuItem>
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
  const panes = usePanes();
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
            {panes.mayEdit(p.id) && (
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
                  panes.close([p.id]);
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

/** The place beside a pane's … where the tab in front puts its own buttons (TabActions). */
function TabSlotHost({ tab }: { tab: TabId }) {
  const { setSlot } = usePanes();
  // Stable, so the slot is set once and not cleared and set again at each draw.
  const ref = useCallback((el: HTMLSpanElement | null) => setSlot(tab, el), [setSlot, tab]);
  return <span className="flex items-center gap-1 empty:hidden" ref={ref} />;
}

/** What a tab shows, drawn once into the tab's own node wherever the dock has it. */
export function TabPane({ tab, children }: { tab: TabId; children: ReactNode }) {
  const panes = useGroup();
  const menu = useCallback((items: TabMenuItem[]) => void panes.menus.current.set(tab, items), [panes.menus, tab]);
  const { setFace } = panes;
  const face = useCallback((f: TabFace) => setFace(tab, f), [setFace, tab]);
  return createPortal(
    <InTab.Provider value={panes.front === tab}>
      <TabSlot.Provider value={panes.slots[tab]}>
        <TabMenu.Provider value={menu}>
          <TabFaceSlot.Provider value={face}>{children}</TabFaceSlot.Provider>
        </TabMenu.Provider>
      </TabSlot.Provider>
    </InTab.Provider>,
    panes.nodeOf(tab),
    tab,
  );
}

/** The dock itself, filling the page beside the sidebar; its tabs' contents are the children, each in a TabPane. */
export function PaneGroup({ panes, host, children }: { panes: PaneGroupState; host: HostParts; children: ReactNode }) {
  const { t } = useI18n();
  // Someone else's screen is watched, not moved: locked while every tab here is of a thread another drives.
  // A phone has no room for a split: it shows the pane in front alone, and the split again when wide.
  const { api, mobile, rev } = panes;
  useEffect(() => {
    const dock = api.current;
    if (!dock) return;
    const group = dock.activeGroup;
    const split = dock.groups.filter((g) => g.api.location.type === "grid").length > 1;
    if (mobile && split && group?.api.location.type === "grid" && !group.api.isMaximized()) group.api.maximize();
    else if ((!mobile || !split) && dock.hasMaximizedGroup()) dock.exitMaximizedGroup();
  }, [api, mobile, rev]);
  const locked = panes.tabs.length > 0 && panes.tabs.every((x) => threadOf(x) && !panes.parts[threadOf(x)!]?.driving);
  return (
    <PaneGroupProvider value={panes}>
      <HostContext value={host}>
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
          locked={locked}
          disableDnd={locked}
          popoutUrl={`${import.meta.env.BASE_URL}popout.html`}
          onReady={({ api }) => {
            api.onDidOpenPopoutWindowFail(() => toast.error(t("dock.windowBlocked")));
            panes.ready(api);
          }}
        />
        {children}
        <ConfirmDialog
          open={panes.discarding !== undefined}
          onClose={() => panes.setDiscarding(undefined)}
          title={t("files.discard")}
          description={t("files.discardHelp")}
          cancel={t("files.keepEditing")}
          confirm={t("files.discardConfirm")}
          destructive
          onConfirm={() => {
            panes.discarding?.();
            panes.setDiscarding(undefined);
          }}
        />
      </HostContext>
    </PaneGroupProvider>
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
