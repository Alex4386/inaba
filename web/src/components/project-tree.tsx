import {
  ArchiveIcon,
  BellOffIcon,
  BotIcon,
  ChevronRightIcon,
  CircleAlertIcon,
  CircleHelpIcon,
  FolderOpenIcon,
  MoreHorizontalIcon,
  PinIcon,
  PlusIcon,
  ArrowDownUpIcon,
  ArrowRightIcon,
  SquarePlusIcon,
  SquareTerminalIcon,
} from "lucide-react";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import type { HostLink } from "@/api";
import { ProjectMenuItems, ThreadMenuItems, useProjectDialogs, useThreadDialogs, wakeTime } from "@/components/entity-menus";
import { PeopleStack, usePeople } from "@/components/presence";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import {
  SidebarGroup,
  SidebarGroupAction,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarMenuSub,
  SidebarMenuSubButton,
  SidebarMenuSubItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { Spinner } from "@/components/ui/spinner";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { type DescMessage, type MessageShape, equals } from "@bufbuild/protobuf";
import { type Project, ProjectSchema, type Thread, ThreadMode, ThreadSchema, ThreadStatus } from "@/gen/inaba/v1/host_pb";
import { cached, keep } from "@/lib/host-cache";
import { poll } from "@/lib/poll";
import { notifyEnabled } from "@/lib/settings";
import { type Translate, useI18n } from "@/lib/i18n";
import { useSeen } from "@/lib/seen";
import { type Muted, type Snoozes, useSnoozes } from "@/lib/snooze";
import { cn } from "@/lib/utils";

const same = <D extends DescMessage>(schema: D, a: MessageShape<D>[] | undefined, b: MessageShape<D>[]) => a?.length === b.length && a.every((x, i) => equals(schema, x, b[i]));

/**
 * Keeps a list the host sent in the host's cache, for the next view or reload to show at once, and
 * returns a state update that keeps the list shown when nothing in it changed: a poll that finds
 * nothing new neither draws again nor rewrites the stored copy, project pictures and all.
 */
export function landed<D extends DescMessage>(hostId: string, key: string, schema: D, list: MessageShape<D>[]) {
  if (!same(schema, cached(hostId, key, schema), list)) keep(hostId, key, schema, list);
  return (shown: MessageShape<D>[] | undefined) => (shown && same(schema, shown, list) ? shown : list);
}

const ms = (ts?: { seconds: bigint; nanos: number }) => (ts ? Number(ts.seconds) * 1000 + ts.nanos / 1e6 : 0);

/**
 * Threads last active first, by id where that was the same moment: every thread list and the
 * cached one use this, so they all draw in one order; the host lists them by when they were made.
 */
export const newest = (threads: Thread[]) => threads.toSorted((a, b) => ms(b.updatedAt ?? b.createdAt) - ms(a.updatedAt ?? a.createdAt) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));

/** Pinned threads first, for everyone, each part keeping the order it came in. */
export const pinnedFirst = (threads: Thread[]) => [...threads.filter((th) => th.labels.pinned), ...threads.filter((th) => !th.labels.pinned)];

export type ProjectSort = "recent" | "name" | "created";
const SORT_KEY = "inaba.projectSort";
const sorts: ProjectSort[] = ["recent", "name", "created"];
const storedSort = (): ProjectSort => {
  const v = localStorage.getItem(SORT_KEY) as ProjectSort;
  return sorts.includes(v) ? v : "recent";
};

/**
 * Projects pinned first, then by the order chosen: "recent" puts the one whose threads were last
 * active first, a project with none by when it was added.
 */
export function sortProjects(projects: Project[], threads: Thread[], by: ProjectSort): Project[] {
  const last = new Map<string, number>();
  if (by === "recent") for (const th of threads) last.set(th.projectId, Math.max(last.get(th.projectId) ?? 0, ms(th.updatedAt ?? th.createdAt)));
  const key = (p: Project) => (by === "recent" ? (last.get(p.id) ?? ms(p.createdAt)) : ms(p.createdAt));
  return projects.toSorted((a, b) => Number(b.pinned) - Number(a.pinned) || (by === "name" ? a.name.localeCompare(b.name) : key(b) - key(a)) || a.name.localeCompare(b.name));
}

/** What to call a thread in lists and headers. */
export function threadName(thread: Thread): string {
  return thread.title || thread.provider;
}

/** A project's icon: its initial on a color picked from its id, so it stays the same everywhere. */
/** The color a project without a picture shows behind its initial, made from its id. */
export function projectColor(project: Project) {
  let hash = 0;
  for (const ch of project.id) hash = (hash * 31 + ch.charCodeAt(0)) % 360;
  return `oklch(0.55 0.13 ${hash})`;
}

/** The letter a project without a picture shows. */
export const projectInitial = (project: Project) => [...project.name][0]?.toUpperCase() ?? "?";

export function ProjectIcon({ project, className }: { project: Project; className?: string }) {
  return (
    <span
      aria-hidden="true"
      className={cn("flex size-5 shrink-0 items-center justify-center overflow-hidden rounded-md bg-cover bg-center text-[0.65rem] font-semibold text-white", className)}
      // A picture of its own, or a color made from its id behind its initial.
      style={project.icon ? { backgroundImage: `url("${project.icon}")` } : { backgroundColor: projectColor(project) }}
    >
      {/* Inside a project row the initial gives way to the fold arrow while the row is hovered or focused. */}
      <span className={cn("group-focus-within/project:hidden group-hover/project:hidden", project.icon && "invisible")}>{projectInitial(project)}</span>
      <ChevronRightIcon className="hidden size-3.5 transition-transform group-focus-within/project:block group-hover/project:block group-data-open/project:rotate-90" />
    </span>
  );
}

/** How long ago, in the reader's language: "3 min. ago", "3분 전". */
export function timeAgo(date: Date, locale: string, justNow: string): string {
  const seconds = Math.round((date.getTime() - Date.now()) / 1000);
  const format = new Intl.RelativeTimeFormat(locale, { numeric: "auto", style: "narrow" });
  const steps: [Intl.RelativeTimeFormatUnit, number][] = [
    ["day", 86_400],
    ["hour", 3_600],
    ["minute", 60],
  ];
  for (const [unit, size] of steps) if (Math.abs(seconds) >= size) return format.format(Math.trunc(seconds / size), unit);
  return justNow;
}

/** Whether the thread's last turn ended in an error; a new turn clears it. */
export const threadFailed = (thread: Thread) => thread.status === ThreadStatus.IDLE && thread.lastTurnFailed;

/** Whether a thread is at work: in a turn, or with agents of a background workflow or tasks it waits on still running after it. */
export const threadWorking = (thread: Thread) => thread.status === ThreadStatus.RUNNING || thread.backgroundAgents > 0 || thread.waitingFor.length > 0;

/** One line on what a thread is doing now, or how it was left. */
export function threadState(thread: Thread, t: Translate): string {
  if (thread.status === ThreadStatus.WAITING) return t("thread.asks");
  if (thread.status === ThreadStatus.RUNNING) return thread.activity || t("thread.working");
  // What it waits on rather than done: the agent goes on once the task ends.
  if (thread.waitingFor.length > 1) return t("thread.waitingForMore", { what: thread.waitingFor[0], count: String(thread.waitingFor.length - 1) });
  if (thread.waitingFor.length > 0) return t("thread.waitingFor", { what: thread.waitingFor[0] });
  if (thread.backgroundAgents > 0) return t("thread.background", { count: String(thread.backgroundAgents) });
  if (threadFailed(thread)) return t("thread.failed");
  if (thread.mode === ThreadMode.TERMINAL) return t("thread.inTerminal");
  return thread.activitySeq > 0n ? t("thread.done") : t("thread.notStarted");
}


/** A small muted bell after a snoozed name, saying until when. */
export function SnoozedMark({ muted }: { muted?: Muted }) {
  const { t, locale } = useI18n();
  if (!muted) return null;
  const label = muted.until ? t("snooze.on", { time: wakeTime(muted.until, locale) }) : t("snooze.onForever");
  return (
    <Tooltip>
      <TooltipTrigger render={<span className="text-muted-foreground flex shrink-0" aria-label={label} />}>
        <BellOffIcon className="size-3" />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}


/** What can be done to a thread, from its … or a right-click. */

function ThreadRow({
  thread,
  active,
  unread,
  onSelect,
  onOpenTab,
  menu: items,
  snoozed,
}: {
  thread: Thread;
  active: boolean;
  unread: boolean;
  onSelect: () => void;
  /** Opens it in a tab of its own: ⌘- or Ctrl-click, or a middle click, as a link opens in a new browser tab. */
  onOpenTab?: () => void;
  /** The thread's menu, as this place offers it. */
  menu: ReactNode;
  snoozed?: Muted;
}) {
  const { t, locale } = useI18n();
  const people = usePeople();
  const [menu, setMenu] = useState(false);
  const running = threadWorking(thread);
  const waiting = thread.status === ThreadStatus.WAITING;
  const failed = threadFailed(thread);
  const pinned = Boolean(thread.labels.pinned);
  const archived = Boolean(thread.labels.archived);
  return (
    <SidebarMenuSubItem
      className="group/thread relative"
      onContextMenu={(e) => {
        e.preventDefault();
        setMenu(true);
      }}
    >
      <SidebarMenuSubButton render={<button type="button" />} className="h-auto w-full items-start py-1.5 pr-7 text-left" isActive={active}
        onClick={(e) => (onOpenTab && (e.metaKey || e.ctrlKey) ? onOpenTab() : onSelect())}
        // Held down, the middle button would start the browser's autoscroll.
        onMouseDown={(e) => onOpenTab && e.button === 1 && e.preventDefault()}
        onAuxClick={(e) => {
          if (onOpenTab && e.button === 1) {
            e.preventDefault();
            onOpenTab();
          }
        }}
      >
        <span className="mt-0.5 shrink-0">
          {running ? (
            <Spinner />
          ) : waiting ? (
            <CircleHelpIcon className="text-info size-4" />
          ) : failed ? (
            <CircleAlertIcon className="text-destructive size-4" />
          ) : thread.mode === ThreadMode.TERMINAL ? (
            <SquareTerminalIcon className="size-4" />
          ) : (
            <BotIcon className="size-4" />
          )}
        </span>
        <span className="grid min-w-0 flex-1">
          <span className="flex items-center gap-1">
            <span className={cn("truncate", unread && "text-sidebar-foreground font-semibold")}>{threadName(thread)}</span>
            {unread && <span className="bg-primary size-1.5 shrink-0 rounded-full" role="img" aria-label={t("thread.unread")} />}
            {pinned && <PinIcon className="text-muted-foreground size-3 shrink-0" aria-label={t("thread.pinned")} />}
            {archived && <ArchiveIcon className="text-muted-foreground size-3 shrink-0" aria-label={t("archive.archived")} />}
            <SnoozedMark muted={snoozed} />
            <PeopleStack className="ml-auto" size="xs" people={people.filter((p) => p.threadId === thread.id)} />
          </span>
          <span className={cn("truncate text-xs", waiting ? "text-info font-medium" : failed ? "text-destructive" : "text-muted-foreground")}>
            {threadState(thread, t)}
            {!running && !waiting && thread.updatedAt && ` · ${timeAgo(new Date(Number(thread.updatedAt.seconds) * 1000), locale, t("common.justNow"))}`}
          </span>
        </span>
      </SidebarMenuSubButton>
      <DropdownMenu open={menu} onOpenChange={setMenu}>
        {/* Shown on hover, while open, or for the thread in view; a right-click opens the same menu. */}
        <DropdownMenuTrigger
          render={
            <button
              type="button"
              className={cn(
                "text-sidebar-foreground hover:bg-sidebar-accent absolute top-1.5 right-1 flex size-5 items-center justify-center rounded-md opacity-0 group-hover/thread:opacity-100 focus-visible:opacity-100 aria-expanded:opacity-100",
                active && "opacity-100",
              )}
            />
          }
        >
          <MoreHorizontalIcon className="size-4" />
          <span className="sr-only">{t("project.more", { name: threadName(thread) })}</span>
        </DropdownMenuTrigger>
        <DropdownMenuContent className="w-auto min-w-48 whitespace-nowrap" side="right" align="start">
          {items}
        </DropdownMenuContent>
      </DropdownMenu>
    </SidebarMenuSubItem>
  );
}

/** The host's projects, each with its threads under it. */
export function ProjectTree({
  link,
  selected,
  onSelect,
  onNewThread,
  onAddProject,
  canManage,
  openProject,
  onProjectSettings,
  onAllProjects,
  onProjectThreads,
  onThreadSettings,
  onOpenTab,
}: {
  /** Opens a thread in a new tab of the main pane, beside the one in front. */
  onOpenTab?: (id: string) => void;
  /** Opens the page listing every project, archived ones too. */
  onAllProjects: () => void;
  /** Opens the page listing every thread of a project, archived ones too. */
  onProjectThreads: (project: Project) => void;
  /** Opens a project's settings; absent when the account may not change them. */
  onProjectSettings?: (project: Project) => void;
  link: HostLink;
  selected?: string;
  /** The project whose own page is showing. */
  openProject?: string;
  onSelect: (id: string | undefined) => void;
  /** Opens the screen that starts a thread in the project. */
  onNewThread: (project: Project) => void;
  /** Opens a thread with its settings showing. */
  onThreadSettings: (threadId: string) => void;
  /** Opens the folder picker that adds a project. */
  onAddProject: () => void;
  /** Whether the account may add and remove projects. */
  canManage: boolean;
}) {
  const { t } = useI18n();
  const { setOpenMobile } = useSidebar();
  const people = usePeople();
  const threadDialogs = useThreadDialogs({ link, onChanged: () => refresh(), onEnded: (th) => (void refresh(), th.id === selected && onSelect(undefined)) });
  const projectDialogs = useProjectDialogs({ link, onChanged: () => refresh() });
  // A thread's menu here; a thread outside any project has no project to start another in.
  const menuFor = (th: Thread, project?: Project) => (
    <ThreadMenuItems
      link={link}
      thread={th}
      shown={th.id === selected}
      top={
        onOpenTab && (
          <DropdownMenuItem
            onClick={() => {
              setOpenMobile(false);
              onOpenTab(th.id);
            }}
          >
            <SquarePlusIcon />
            {t("thread.openInNewTab")}
          </DropdownMenuItem>
        )
      }
      onChanged={() => refresh()}
      onLabel={(label, on) => relabel(th.id, label, on)}
      onOpen={onSelect}
      onRename={() => threadDialogs.rename(th)}
      onSend={() => threadDialogs.send(th)}
      onEnd={() => threadDialogs.end(th)}
      onSettings={() => {
        setOpenMobile(false);
        onThreadSettings(th.id);
      }}
      onProjectSettings={
        project &&
        onProjectSettings &&
        (() => {
          setOpenMobile(false);
          onProjectSettings(project);
        })
      }
      onNewThread={
        project &&
        (() => {
          setOpenMobile(false);
          onNewThread(project);
        })
      }
    />
  );
  // Projects the user opened or folded by hand; the others show their threads only while one
  // works or asks, or holds what is on screen, so finished work does not crowd the sidebar.
  const [toggled, setToggled] = useState<Map<string, boolean>>(new Map());
  const toggle = (id: string, open: boolean) => setToggled((m) => new Map(m).set(id, open));
  // The whole list of projects, folded under its heading as the terminals are.
  const [listOpen, setListOpen] = useState(true);
  const [sort, setSort] = useState(storedSort);
  const selectedRef = useRef(selected);
  selectedRef.current = selected;
  // What the host had last time shows until it answers.
  const [projects, setProjects] = useState(() => cached(link.hostId, "projects", ProjectSchema));
  const [threads, setThreads] = useState(() => cached(link.hostId, "threads", ThreadSchema) ?? []);
  // Shown at once; the refresh after the call puts back what the host really has.
  const relabel = (id: string, label: "pinned" | "archived", on: boolean) =>
    setThreads((ts) =>
      ts.map((x) => {
        if (x.id !== id) return x;
        const labels = { ...x.labels };
        if (on) labels[label] = "true";
        else delete labels[label];
        return { ...x, labels };
      }),
    );
  const reproject = (id: string, change: Partial<Pick<Project, "pinned" | "archived">>) => setProjects((ps) => ps?.map((p) => (p.id === id ? { ...p, ...change } : p)));
  const statuses = useRef(new Map<string, ThreadStatus>());
  const snoozes = useSnoozes(link.hostId);
  const seen = useSeen(link.hostId);
  // Read by the poll below without restarting it.
  const snoozesRef = useRef<Snoozes>(snoozes);
  snoozesRef.current = snoozes;

  // Each list shows as it lands, so the projects do not wait for the larger thread list.
  const refresh = useCallback(
    () =>
      Promise.allSettled([
        link.threads.listThreads({}).then((th) => {
          // Say so when a thread the user is not looking at finishes or starts waiting on them.
          // The cached list is not a before: what changed while the page was closed is not news.
          for (const thread of th.threads) {
            const before = statuses.current.get(thread.id);
            statuses.current.set(thread.id, thread.status);
            if (before === undefined || before === thread.status || thread.id === selectedRef.current || !notifyEnabled()) continue;
            // A snooze quiets a finished turn; a question still gets through, as with push.
            if (thread.status === ThreadStatus.WAITING) toast.info(t("notify.asks", { name: threadName(thread) }));
            else if (thread.status === ThreadStatus.IDLE && !snoozesRef.current.muted(thread.id, thread.projectId)) toast.success(t("notify.done", { name: threadName(thread) }));
          }
          setThreads(landed(link.hostId, "threads", ThreadSchema, newest(th.threads)));
        }),
        link.projects.listProjects({}).then((pr) => setProjects(landed(link.hostId, "projects", ProjectSchema, pr.projects))),
      ]),
    [link, t],
  );
  useEffect(() => poll(refresh, 3_000), [refresh]);

  // Archived projects and threads are left out of the sidebar; the all-projects and all-threads pages list them.
  const shown = (th: Thread) => !th.labels.archived;
  const known = new Set(projects?.map((p) => p.id));
  // Threads started outside any project, or whose project was removed.
  const floating = threads.filter((th) => !known.has(th.projectId) && !th.labels.archived);
  const listed = projects && sortProjects(projects.filter((p) => !p.archived), threads, sort);

  return (
    <>
      <SidebarGroup>
        <SidebarGroupLabel render={<button type="button" onClick={() => setListOpen((o) => !o)} />} className="gap-1">
          <ChevronRightIcon className={cn("size-3.5 transition-transform", listOpen && "rotate-90")} />
          {t("project.projects")}
        </SidebarGroupLabel>
        <DropdownMenu>
          <DropdownMenuTrigger render={<SidebarGroupAction title={t("project.sort")} className={cn(canManage && "right-9")} />}>
            <ArrowDownUpIcon />
            <span className="sr-only">{t("project.sort")}</span>
          </DropdownMenuTrigger>
          <DropdownMenuContent className="w-auto whitespace-nowrap" align="end">
            <DropdownMenuRadioGroup
              value={sort}
              onValueChange={(v: ProjectSort) => {
                setSort(v);
                localStorage.setItem(SORT_KEY, v);
              }}
            >
              {sorts.map((v) => (
                <DropdownMenuRadioItem key={v} value={v}>
                  {t(`project.sort.${v}`)}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </DropdownMenuContent>
        </DropdownMenu>
        {canManage && (
          <SidebarGroupAction title={t("project.add")} onClick={() => {
              setOpenMobile(false);
              onAddProject();
            }}>
            <PlusIcon />
            <span className="sr-only">{t("project.add")}</span>
          </SidebarGroupAction>
        )}
        {listOpen && <SidebarMenu>
          {!projects && (
            <li className="flex justify-center py-2">
              <Spinner />
            </li>
          )}
          {projects?.length === 0 && <li className="text-muted-foreground px-2 py-1.5 text-sm group-data-[collapsible=icon]:hidden">{t(canManage ? "project.none" : "project.noneNoPermission")}</li>}
          {listed?.map((project) => {
            const listedThreads = threads.filter((th) => th.projectId === project.id && shown(th));
            const open =
              toggled.get(project.id) ??
              (openProject === project.id || listedThreads.some((th) => th.id === selected || threadWorking(th) || th.status === ThreadStatus.WAITING));
            return (
              <Collapsible key={project.id} open={open} className="group/project" render={<SidebarMenuItem />}>
                {/* The project's row stays at the top while its threads scroll under it. */}
                <div className="bg-sidebar sticky top-0 z-10">
                {/* A project opens its own page first; clicked again there, it folds or unfolds its threads. */}
                <CollapsibleTrigger
                  render={<SidebarMenuButton tooltip={project.name} isActive={openProject === project.id} className="pr-14" />}
                  onClick={() => {
                    if (openProject !== project.id) {
                      setOpenMobile(false);
                      onNewThread(project);
                      toggle(project.id, true);
                    } else toggle(project.id, !open);
                  }}
                >
                  <ProjectIcon project={project} />
                  <span className={cn("truncate font-medium", project.archived && "text-muted-foreground")}>{project.name}</span>
                  {project.pinned && <PinIcon className="text-muted-foreground size-3 shrink-0" aria-label={t("thread.pinned")} />}
                  {project.archived && <ArchiveIcon className="text-muted-foreground size-3 shrink-0" aria-label={t("archive.archived")} />}
                  <SnoozedMark muted={snoozes.project(project.id)} />
                  {/* Who has the project's own page open. */}
                  <PeopleStack size="xs" people={people.filter((p) => p.projectId === project.id && !p.threadId)} />
                  {listedThreads.some(threadWorking) && <Spinner className="group-data-open/project:hidden" />}
                </CollapsibleTrigger>
                {/* One menu, shown on hover or while open, holds what a project offers. */}
                <DropdownMenu>
                  <DropdownMenuTrigger render={<SidebarMenuAction showOnHover className="aria-expanded:bg-muted" />}>
                    <MoreHorizontalIcon />
                    <span className="sr-only">{t("project.more", { name: project.name })}</span>
                  </DropdownMenuTrigger>
                  {/* Sized to its items: the trigger it hangs from is only an icon wide. */}
                  <DropdownMenuContent className="w-auto whitespace-nowrap" side="right" align="start">
                    <ProjectMenuItems
                      link={link}
                      project={project}
                      canManage={canManage}
                      onChanged={() => refresh()}
                      onPatch={(change) => reproject(project.id, change)}
                      onNewThread={() => {
                        setOpenMobile(false);
                        onNewThread(project);
                      }}
                      onThreads={() => {
                        setOpenMobile(false);
                        onProjectThreads(project);
                      }}
                      onSettings={onProjectSettings && (() => onProjectSettings(project))}
                      onRemove={() => projectDialogs.remove(project)}
                    />
                  </DropdownMenuContent>
                </DropdownMenu>
                </div>
                <CollapsibleContent>
                  {/* Indented on the left only, so a thread keeps the full width to the right. */}
                  <SidebarMenuSub className="mr-0 pr-0">
                    {!threads.some((th) => th.projectId === project.id) && <li className="text-muted-foreground px-2 py-1 text-xs">{t("project.noThreads")}</li>}
                    {pinnedFirst(listedThreads).map((th) => (
                      <ThreadRow
                        key={th.id}
                        thread={th}
                        active={th.id === selected}
                        // The thread in view marks itself seen; its own row stays plain meanwhile.
                        unread={th.id !== selected && seen.unread(th)}
                        onSelect={() => {
                          setOpenMobile(false);
                          onSelect(th.id);
                        }}
                        onOpenTab={onOpenTab && (() => (setOpenMobile(false), onOpenTab(th.id)))}
                        menu={menuFor(th, project)}
                        snoozed={snoozes.thread(th.id)}
                      />
                    ))}
                    {threads.some((th) => th.projectId === project.id && !shown(th)) && (
                      <li>
                        <button
                          type="button"
                          className="text-muted-foreground hover:text-foreground flex items-center gap-1 rounded-md px-2 py-1 text-xs"
                          onClick={() => {
                            setOpenMobile(false);
                            onProjectThreads(project);
                          }}
                        >
                          {t("archive.seeArchived")}
                          <ArrowRightIcon className="size-3" />
                        </button>
                      </li>
                    )}
                  </SidebarMenuSub>
                </CollapsibleContent>
              </Collapsible>
            );
          })}
        </SidebarMenu>}
      </SidebarGroup>
      {listOpen && floating.length > 0 && (
        <SidebarGroup className="group-data-[collapsible=icon]:hidden">
          <SidebarGroupLabel>{t("thread.other")}</SidebarGroupLabel>
          <SidebarMenuSub className="mx-0 border-l-0 px-0">
            {floating.map((th) => (
              <ThreadRow
                key={th.id}
                thread={th}
                active={th.id === selected}
                unread={th.id !== selected && seen.unread(th)}
                onSelect={() => {
                  setOpenMobile(false);
                  onSelect(th.id);
                }}
                onOpenTab={onOpenTab && (() => (setOpenMobile(false), onOpenTab(th.id)))}
                menu={menuFor(th)}
                snoozed={snoozes.thread(th.id)}
              />
            ))}
          </SidebarMenuSub>
        </SidebarGroup>
      )}
      {/* At the foot of the list: every project, archived ones too, on its own page. */}
      {/* Always in view at the foot, however long the list. */}
      <SidebarGroup className="bg-sidebar sticky bottom-0 z-10 mt-auto group-data-[collapsible=icon]:hidden">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              size="sm"
              className="text-muted-foreground"
              onClick={() => {
                setOpenMobile(false);
                onAllProjects();
              }}
            >
              <FolderOpenIcon />
              <span>{t("archive.allProjects")}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroup>
      {threadDialogs.dialogs}
      {projectDialogs.dialogs}
    </>
  );
}
