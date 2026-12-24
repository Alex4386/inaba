import { LayoutListIcon, SquarePenIcon,  } from "lucide-react";
import { type ReactNode, type RefObject, useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { HostLink } from "./api";
import { NewThreadView } from "./NewThread";
import { PaneGroup, TabPane } from "./PaneGroup";
import { ThreadView } from "./Thread";
import { ChangesPanel } from "@/components/changes-panel";
import { FilesPanel } from "@/components/files-panel";
import { ProjectsPage, ProjectThreadsPage } from "@/components/projects-pages";
import { HostTerminalTab } from "@/components/terminals";
import { Logo } from "@/components/logo";
import { Spinner } from "@/components/ui/spinner";
import { type GitStatus, type Project, ProjectSchema } from "@/gen/inaba/v1/host_pb";
import type { Host } from "@/gen/inaba/v1/server_pb";
import { useIsMobile } from "@/hooks/use-mobile";
import { foldPopouts, readLayout } from "@/lib/dock";
import { showError } from "@/lib/errors";
import { cached } from "@/lib/host-cache";
import { useI18n } from "@/lib/i18n";
import { useTabFace } from "@/lib/in-tab";
import { PaneGroupProvider, type PaneGroupState, usePaneGroup, usePanes } from "@/lib/pane-group";
import { useOwnTabs } from "@/lib/settings";
import { addressOf, bindTab, HOME, isSurface, localOf, ownerOf, type Surface, surfaceOf, surfaces, type TabId, tabOf, threadOf } from "@/lib/tabs";
import { AutomationsView } from "@/modules/automations/AutomationsView";
import { DesktopPanel } from "@/modules/desktop/DesktopPanel";
import { DevicesPanel } from "@/modules/devices/DevicesPanel";

type HostPanesProps = {
  link: HostLink;
  host?: Host;
  /** What is open, as the page's address has it under the host: threads/{id}, projects/{id}, …; empty for the start page. */
  address: string;
  /** Goes to an address of the host. */
  open: (address: string, opts?: { replace?: boolean }) => void;
  modules: Set<string>;
  takesSeats: boolean;
  stealth: boolean;
  canManage: boolean;
  /** Opens the folder picker that adds a project; absent when the account may not. */
  onAddProject?: () => void;
  onProjectSettings?: (project: Project) => void;
  /** What the start page shows. */
  home: ReactNode;
  /** The group shown, for the sidebar's Open in New Tab. */
  group: RefObject<PaneGroupState | undefined>;
};

/**
 * A host's page beside the sidebar: always a pane group, whatever is open. With Only the Opened Thread's Tabs on, each
 * address has a group of its own, changed whole; off, one group takes everything as tabs. Nothing else asks which it is.
 */
export function HostPanes(props: HostPanesProps) {
  const own = useOwnTabs();
  return <Group key={own ? props.address : "all"} name={own ? props.address : "all"} follow={!own} {...props} />;
}

function Group({ name, follow, link, host, address, open, modules, takesSeats, stealth, home, group, ...actions }: HostPanesProps & { name: string; /** The address goes with the tab in front. */ follow: boolean }) {
  const mobile = useIsMobile();
  const panes = usePaneGroup({
    mobile,
    onClosed: (tabs, pages) => {
      for (const tab of tabs) {
        const threadId = threadOf(tab);
        if (!threadId) continue;
        // A browser tab's page closes with it; a device stays open, for the thread's other tabs and its agent.
        if (surfaceOf(tab) === "browser" && pages[tab]) link.browser.navigate({ threadId, pageId: pages[tab], action: "close" }).catch(() => {});
        if (surfaceOf(tab) === "shell") link.shell.closeShell({ threadId, shellId: localOf(tab) }).catch(() => {});
      }
    },
  });
  group.current = panes;
  const kept = `inaba.panes.${link.hostId}.${name}`;
  const tab = tabOf(address);
  // The group as this browser tab last had it, other threads' tabs opened beside included, which no thread keeps.
  const restored = useRef(false);
  useEffect(() => {
    const first = !restored.current;
    if (first) {
      restored.current = true;
      const was = readLayout(sessionStorage.getItem(kept) ?? "");
      if (was) panes.restore({ ...was, dock: foldPopouts(was.dock) });
    }
    // Come here by a tab of it brought to the front, or as the group was kept, that tab stays there; but a thread is
    // never shown without its conversation, whatever was kept.
    const now = panes.api.current?.activePanel?.id;
    const here = !!now && addressOf(now) === address;
    if (!here || !panes.api.current?.getPanel(tab)) panes.openTab(tab, { behind: here && !first });
    // The start page is where nothing is open yet.
    if (tab !== HOME) panes.close([HOME]);
  }, [tab]); // eslint-disable-line react-hooks/exhaustive-deps
  const front = panes.api.current?.activePanel?.id;
  useEffect(() => {
    if (!restored.current || !panes.api.current) return;
    const now = panes.layout();
    try {
      if (now) sessionStorage.setItem(kept, JSON.stringify(now));
    } catch {
      // Full or refused: only a reload would have read it.
    }
    if (panes.api.current.panels.length === 0) open("", { replace: true });
    else if (follow && front && addressOf(front) !== address) open(addressOf(front), { replace: true });
  }, [panes.rev, panes.pages]); // eslint-disable-line react-hooks/exhaustive-deps
  // The thread addressed is read before it has a tab; any other, once it has one.
  const threads = [...new Set([tab, ...panes.tabs].flatMap((x) => threadOf(x) ?? []))];
  const projects = [...new Set(panes.tabs.flatMap((x) => (threadOf(x) ? [] : (ownerOf(x) ?? []))))];
  return (
    <>
      <div ref={panes.setStrip} className="shrink-0" />
      <PaneGroup panes={panes} host={{ link, modules, open }}>
        {threads.map((id) => (
          <ThreadView key={id} link={link} host={host} threadId={id} onEnded={() => panes.forget(id)} open={open} modules={modules} takesSeats={takesSeats} stealth={stealth} />
        ))}
        {projects.map((x) => (
          <ProjectPanes key={x} link={link} owner={x} modules={modules} stealth={stealth} />
        ))}
        {panes.tabs
          .filter((x) => !threadOf(x) && !isSurface(x))
          .map((x) => (
            <TabPane key={x} tab={x}>
              <HostPage {...{ link, host, open, modules, stealth, home, ...actions }} address={addressOf(x)} onDone={() => panes.close([x])} onThread={(id) => {
                // The thread started takes this tab's place.
                panes.openTab(tabOf(`threads/${id}`), { into: panes.api.current?.getPanel(x)?.group.id });
                panes.close([x]);
                open(`threads/${id}`);
              }} />
            </TabPane>
          ))}
      </PaneGroup>
    </>
  );
}

/** What an address of the host that is no thread shows, in its tab. */
function HostPage({ link, host, address, open, modules, stealth, home, canManage, onAddProject, onProjectSettings, onDone, onThread }: Omit<HostPanesProps, "group" | "takesSeats"> & { onDone: () => void; onThread: (id: string) => void }) {
  const [at, id, sub] = address.split("/");
  const onNewThread = (p: Project) => open(`projects/${p.id}`);
  const actions = { link, onNewThread, onProjectSettings, canManage };
  if (at === "projects" && !id) return <ProjectsPage {...actions} onOpen={(p) => open(`projects/${p.id}/threads`)} onAddProject={onAddProject} />;
  if (at === "projects" && sub === "threads")
    return <ProjectThreadsPage {...actions} projectId={id} onProjects={() => open("projects")} onOpen={(th) => open(`threads/${th}`)} onThreadSettings={(th) => open(`threads/${th}?settings`)} />;
  if (at === "projects") return <NewThread link={link} host={host} projectId={id} onCreated={onThread} />;
  if (at === "terminals") return <HostTerminalTab link={link} id={id} onClosed={onDone} stealth={stealth} />;
  if (at === "automations") return modules.has("automations") ? <Automations link={link} onOpenThread={(th) => open(`threads/${th}`)} /> : null;
  return <Start>{home}</Start>;
}

function Start({ children }: { children: ReactNode }) {
  useTabFace("inaba", Logo);
  return children;
}

function Automations(props: { link: HostLink; onOpenThread: (id: string) => void }) {
  const { t } = useI18n();
  useTabFace(t("auto.title"), LayoutListIcon);
  return <AutomationsView {...props} />;
}

/** A project, as this browser last read it and else from the host. */
function useProject(link: HostLink, projectId: string) {
  const [project, setProject] = useState(() => cached(link.hostId, "projects", ProjectSchema)?.find((p) => p.id === projectId));
  useEffect(() => {
    if (!project) link.projects.listProjects({}).then((r) => setProject(r.projects.find((p) => p.id === projectId)), showError);
  }, [link, projectId]); // eslint-disable-line react-hooks/exhaustive-deps
  return project;
}

/**
 * What a project's new thread page offers beside it, and those of them open: the project's folder and the host's own
 * screens. No browser: that is a thread's.
 */
function ProjectPanes({ link, owner, modules, stealth }: { link: HostLink; /** The project's address, as its tabs name it. */ owner: string; modules: Set<string>; stealth: boolean }) {
  const { t } = useI18n();
  const panes = usePanes();
  const projectId = owner.split("/")[1];
  const of = useMemo(() => ({ projectId }), [projectId]);
  const project = useProject(link, projectId);
  const [git, setGit] = useState<GitStatus>();
  const loadGit = useCallback((known?: GitStatus) => (known ? setGit(known) : void link.git.getStatus(of).then(setGit, showError)), [link, of]);
  // Asked rather than assumed: a host of before files by project refuses them, as any does its terminals without the permission.
  const [files, setFiles] = useState(false);
  const [terminals, setTerminals] = useState(false);
  const filesOn = modules.has("files");
  useEffect(() => {
    link.git.getStatus(of).then(setGit, () => {});
    link.hostTerminals.listHostTerminals({}).then(() => setTerminals(true), () => setTerminals(false));
  }, [link, of]);
  useEffect(() => {
    if (filesOn) link.files.listFolder({ ...of, path: "" }).then(() => setFiles(true), () => setFiles(false));
  }, [link, of, filesOn]);
  const offered: Record<Surface, boolean> = { changes: !!git?.repository, files: filesOn && files, browser: false, devices: modules.has("devices"), desktop: modules.has("desktop"), shell: terminals };
  const { setPart } = panes;
  useEffect(() => {
    if (project) setPart(owner, { name: project.name, available: surfaces.filter((x) => offered[x]), driving: true, agentBrowsing: false });
  }); // Kept as it was when nothing in it changed.
  useEffect(() => () => setPart(owner, undefined), [setPart, owner]);
  // What agents changed meanwhile, as the tab comes to the front.
  const front = panes.front && ownerOf(panes.front) === owner && surfaceOf(panes.front) === "changes";
  useEffect(() => {
    if (front) loadGit();
  }, [front, loadGit]);
  const tabs = panes.tabs.filter((x) => isSurface(x) && ownerOf(x) === owner);
  const pane = (tab: TabId) => {
    const onClose = () => panes.close([tab]);
    const onTitle = (title: string | undefined) => panes.setFace(tab, { title });
    switch (surfaceOf(tab)) {
      case "changes":
        if (!git) return <Spinner className="text-muted-foreground m-auto" />;
        if (!git.repository) return <p className="text-muted-foreground m-auto p-4 text-center text-sm">{t("git.noRepository")}</p>;
        return <ChangesPanel link={link} of={of} status={git} onStatus={loadGit} onClose={onClose} />;
      case "files":
        return project && <FilesPanel link={link} of={of} root={project.name} cwd={project.cwd} onClose={onClose} onDirty={(d) => void (d ? panes.unsaved.current.add(tab) : panes.unsaved.current.delete(tab))} onActive={onTitle} />;
      case "devices": {
        const kin = tabs.filter((x) => x !== tab && surfaceOf(x) === "devices");
        return <DevicesPanel link={link} threadId="" device={panes.pages[tab]} taken={kin.flatMap((x) => panes.pages[x] ?? [])} onBind={(id, free) => panes.setPages((b) => bindTab(b, tab, id, kin, free))} onDevices={() => {}} onTitle={onTitle} />;
      }
      case "desktop":
        return <DesktopPanel link={link} threadId="" />;
      case "shell":
        return project && <ProjectTerminal link={link} tab={tab} cwd={project.cwd} stealth={stealth} />;
    }
  };
  return tabs.map((x) => (
    <TabPane key={x} tab={x}>
      {pane(x)}
    </TabPane>
  ));
}

/** A terminal of the host's started in a project's folder. Its tab closed, it stays among the sidebar's, as any of them does. */
function ProjectTerminal({ link, tab, cwd, stealth }: { link: HostLink; tab: TabId; cwd: string; stealth: boolean }) {
  const panes = usePanes();
  const id = panes.pages[tab];
  const asked = useRef(false);
  useEffect(() => {
    if (id || asked.current) return;
    asked.current = true;
    link.hostTerminals.openHostTerminal({ cwd }).then(
      (term) => panes.bind(tab, term.id),
      (e) => (showError(e), panes.gone(tab)),
    );
  }, [id]); // eslint-disable-line react-hooks/exhaustive-deps
  return id ? <HostTerminalTab link={link} id={id} onClosed={() => panes.gone(tab)} stealth={stealth} /> : <Spinner className="text-muted-foreground m-auto" />;
}

/** A project's new thread, the project read from the host first. */
function NewThread({ link, host, projectId, onCreated }: { link: HostLink; host?: Host; projectId: string; onCreated: (id: string) => void }) {
  const { t } = useI18n();
  const project = useProject(link, projectId);
  useTabFace(project && `${t("thread.new")} · ${project.name}`, SquarePenIcon);
  return project ? <NewThreadView link={link} host={host} project={project} onCreated={onCreated} /> : <Spinner className="text-muted-foreground m-auto" />;
}

/** A thread's tab alone, in a window of its own, for someone watching a tab the driver popped out. */
export function ThreadWindow({ tab, ...props }: { link: HostLink; host?: Host; threadId: string; modules: Set<string>; tab: string }) {
  const panes = usePaneGroup({ mobile: false, onClosed: () => {} });
  return (
    <PaneGroupProvider value={panes}>
      <ThreadView {...props} onlyTab={tab} onEnded={() => {}} open={() => {}} />
    </PaneGroupProvider>
  );
}
