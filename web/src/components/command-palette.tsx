import { Code, ConnectError } from "@connectrpc/connect";
import { ArrowLeftIcon, BotIcon, CornerLeftUpIcon, FolderCheckIcon, FolderGit2Icon, FolderIcon, FolderPlusIcon, FolderSearchIcon, GitBranchIcon, PlusIcon, SearchIcon, SettingsIcon, SquareTerminalIcon, UserIcon, XIcon } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import type { HostLink } from "@/api";
import { ProjectIcon, landed, newest, threadName, threadState } from "@/components/project-tree";
import { Button } from "@/components/ui/button";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from "@/components/ui/input-group";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { HostAvatar, hostSubtitle } from "@/components/host-icon";
import { defaultFilter } from "cmdk";
import { Command, CommandDialog, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from "@/components/ui/command";
import { type ListDirectoryResponse, type Project, ProjectSchema, type SearchHit, type Thread, ThreadMode, ThreadSchema } from "@/gen/inaba/v1/host_pb";
import type { HostTerminal } from "@/gen/inaba/v1/terminal_pb";
import type { Host } from "@/gen/inaba/v1/server_pb";
import { showError } from "@/lib/errors";
import { cached } from "@/lib/host-cache";
import { useI18n } from "@/lib/i18n";
import { inFolder, shortPath } from "@/lib/utils";

// "add" asks how a project is added: from a folder on the host, by cloning a repository into one ("clone"), or in a
// new folder ("new").
export type PalettePage = "root" | "add" | "clone" | "new" | "folder";

// The value of the row a typed or browsed path offers, kept fixed whatever the path.
const PATH_ROW = "\u0000path";
// The value of a message found on the host: it already matches, so it is not filtered again.
const HIT_ROW = "\u0000hit";
// The two ways of adding a project, shown as cards.
const ADD_LOCAL = "\u0000add-local";
const ADD_CLONE = "\u0000add-clone";
const ADD_NEW = "\u0000add-new";
// The cards in order, for the arrow keys.
const ADD_CARDS = [ADD_LOCAL, ADD_CLONE, ADD_NEW];
const CARD = "flex-col justify-center gap-2 rounded-lg border py-6 font-medium";
// What reads as a folder path rather than a search: /…, ~ or ~/…, C:\….
const PATH = /^(\/|~([\/\\]|$)|[A-Za-z]:[\/\\])/;

function Key({ children }: { children: string }) {
  return <kbd className="bg-muted rounded border px-1.5 py-0.5 font-sans text-[0.7rem]">{children}</kbd>;
}

/**
 * The one place to jump anywhere: open a thread, start one in a project, switch
 * hosts, or add a project by walking the host's folders. Opened with the search
 * button or Cmd/Ctrl+K.
 */
export function CommandPalette({
  page,
  onPage,
  onClose,
  hosts,
  activeHost,
  link,
  canManageProjects,
  onSelectHost,
  onOpenThread,
  onNewThread,
  onSettings,
  terminals: terminalsOn,
  onOpenTerminal,
}: {
  /** The page shown; the palette is open while it is set. */
  page?: PalettePage;
  onPage: (page: PalettePage) => void;
  onClose: () => void;
  hosts: Host[];
  activeHost?: Host;
  /** The active host's API; absent while no host is connected. */
  link?: HostLink;
  canManageProjects: boolean;
  onSelectHost: (host: Host) => void;
  onOpenThread: (id: string) => void;
  onNewThread: (project: Project) => void;
  onSettings: () => void;
  /** The host's terminals are offered: the account may open them and the module is on. */
  terminals: boolean;
  onOpenTerminal: (id: string) => void;
}) {
  const { t } = useI18n();
  const [search, setSearch] = useState("");
  const [threads, setThreads] = useState<Thread[]>([]);
  const [projects, setProjects] = useState<Project[]>([]);
  const [terminals, setTerminals] = useState<HostTerminal[]>([]);
  const [listing, setListing] = useState<ListDirectoryResponse>();
  // A folder being read, and a project being added.
  const [reading, setReading] = useState(false);
  const [adding, setAdding] = useState(false);
  const open = page !== undefined;
  // The row picked, held here so the arrow keys can also go sideways between the cards.
  const [selected, setSelected] = useState("");
  // The clone and new project forms as filled in, kept while a folder is browsed for on the folder page for the one
  // named by browsing.
  const [clone, setClone] = useState(noClone);
  const [fresh, setFresh] = useState(noFresh);
  const [browsing, setBrowsing] = useState<"clone" | "new">();
  // Each page starts at its first row, as cmdk picks it, and the cards at the first card.
  useEffect(() => setSelected(page === "add" ? ADD_LOCAL : ""), [page]);

  useEffect(() => {
    setSearch("");
    setTyped(undefined);
    setBrowsing(undefined);
    if (!open || !link) return;
    // What the sidebar last had shows at once; each list is replaced as the host answers.
    setThreads(cached(link.hostId, "threads", ThreadSchema) ?? []);
    setProjects(cached(link.hostId, "projects", ProjectSchema) ?? []);
    link.threads.listThreads({}).then((r) => setThreads(landed(link.hostId, "threads", ThreadSchema, newest(r.threads))), showError);
    link.projects.listProjects({}).then((r) => setProjects(landed(link.hostId, "projects", ProjectSchema, r.projects)), showError);
    setTerminals([]);
    if (terminalsOn) link.hostTerminals.listHostTerminals({}).then((r) => setTerminals(r.terminals), () => {});
  }, [open, link, terminalsOn]);

  // Messages that say what is searched for, looked up on the host; shown only for the search they answer.
  const [hits, setHits] = useState<{ query: string; hits: SearchHit[] }>();
  const [searching, setSearching] = useState(false);
  useEffect(() => {
    if (page !== "root" || !link || PATH.test(search) || search.trim().length < 2) return;
    const abort = new AbortController();
    const timer = setTimeout(() => {
      setSearching(true);
      link.threads
        .searchThreads({ query: search }, { signal: abort.signal })
        .then(
          (r) => setHits({ query: search, hits: r.hits }),
          // A host from before search answers Unimplemented, and shows no messages.
          (e) => ![Code.Unimplemented, Code.Canceled].includes(ConnectError.from(e).code) && showError(e),
        )
        .finally(() => abort.signal.aborted || setSearching(false));
    }, 200);
    return () => (clearTimeout(timer), abort.abort(), setSearching(false));
  }, [page, link, search]);
  const [opening, setOpening] = useState(false);
  const newTerminal = () => {
    if (!link || opening) return;
    setOpening(true);
    link.hostTerminals
      .openHostTerminal({})
      .then((term) => run(() => onOpenTerminal(term.id)), showError)
      .finally(() => setOpening(false));
  };

  const browse = useCallback(
    (path: string) => {
      if (!link) return;
      setSearch("");
      setReading(true);
      link.projects
        .listDirectory({ path })
        .then(setListing, showError)
        .finally(() => setReading(false));
    },
    [link],
  );
  // The folder page starts where a typed path pointed (filtered by what was typed past its last separator),
  // or else at the home folder; going back to search brings back what was typed.
  const startAt = useRef({ path: "", filter: "" });
  // What was typed in search before finding it in the filesystem; unset when the folder page was opened directly.
  const [typed, setTyped] = useState<string>();
  useEffect(() => {
    if (page === "folder") {
      const { path, filter } = startAt.current;
      setReading(true);
      link?.projects
        .listDirectory({ path })
        .then((r) => (setListing(r), setSearch(filter)), showError)
        .finally(() => setReading(false));
    } else setListing(undefined);
    startAt.current = { path: "", filter: "" };
  }, [page, link]);
  // On the folder page, typing goes like a shell: "git/" steps into git, "../" up, and a whole path (~/…, /…, C:\…) there.
  const type = (value: string) => {
    setSearch(value);
    if (page !== "folder" || !listing || !/.[\/\\]$/.test(value)) return;
    const name = value.slice(0, -1);
    if (PATH.test(value)) return browse(value);
    if (name === "..") return listing.parent && browse(listing.parent);
    const entry = listing.entries.find((e) => e.name === name) ?? listing.entries.find((e) => e.name.toLowerCase() === name.toLowerCase());
    if (entry) browse(`${listing.path.replace(/[\/\\]$/, "")}${listing.path.includes("\\") ? "\\" : "/"}${entry.name}`);
  };
  // The text brought back from the filesystem: it stays in search until changed, instead of jumping straight back.
  const returned = useRef<string | undefined>(undefined);
  const input = useRef<HTMLInputElement>(null);
  const root = useRef<HTMLDivElement>(null);
  // The cards have no search to hold the focus, so the palette keeps it: the dialog takes it back to itself when the
  // clone form's button that had it goes, after anything done here on the way in.
  useEffect(() => {
    if (page !== "add") return;
    const take = () => root.current && !root.current.contains(document.activeElement) && root.current.focus();
    requestAnimationFrame(take);
    document.addEventListener("focusin", take);
    return () => document.removeEventListener("focusin", take);
  }, [page]);
  const back = () => {
    // Browsed for from a form, the folder page goes back to it as it was.
    if (browsing) {
      setBrowsing(undefined);
      onPage(browsing);
      return;
    }
    // Opened from adding a project, the folder page goes back to the choice of how.
    if (typed === undefined) {
      setSearch("");
      onPage("add");
      return;
    }
    const text = typed ?? "";
    returned.current = text;
    setSearch(text);
    // Typing goes on from the end of what was brought back.
    requestAnimationFrame(() => (input.current?.focus(), input.current?.setSelectionRange(text.length, text.length)));
    setTyped(undefined);
    onPage("root");
  };

  // A search that reads as a folder (/…, ~/…, C:\…) is looked up on the host, which also expands ~.
  // A folder that is there exactly, or else the folder before the last separator and the rest as a filter (~/Doc).
  const [found, setFound] = useState<{ path: string; filter: string }>();
  useEffect(() => {
    setFound(undefined);
    if (page !== "root" || !link || !PATH.test(search)) return;
    const cut = Math.max(search.lastIndexOf("/"), search.lastIndexOf("\\")) + 1;
    const timer = setTimeout(
      () =>
        link.projects.listDirectory({ path: search }).then(
          (r) =>
            returned.current === search ? setFound({ path: r.path, filter: "" }) : cut === search.length ? go({ path: r.path, filter: "" }) : resolveIn(search.slice(0, cut), search.slice(cut)),
          () => resolveIn(search.slice(0, cut), search.slice(cut)),
        ),
      200,
    );
    return () => clearTimeout(timer);
    // A typed path goes straight to the filesystem, in the folder before its last separator and filtered by the rest,
    // as a shell would complete it; just back from there, it offers the way in instead.
    function go(target: { path: string; filter: string }) {
      if (returned.current === search) return setFound(target);
      setTyped(search);
      startAt.current = target;
      onPage("folder");
    }
    function resolveIn(dir: string, rest: string) {
      link!.projects.listDirectory({ path: dir }).then((r) => go({ path: r.path, filter: rest }), () => {});
    }
  }, [page, link, search, onPage]);
  const exact = found && !found.filter ? found.path : undefined;
  // shortcut: exact path match only, case-sensitive even on Windows/macOS hosts; normalize if that bites.
  const foundProject = exact ? projects.find((p) => p.cwd === exact) : undefined;
  // The project already at the folder being browsed, if any: it is opened rather than added twice.
  const here = listing ? projects.find((p) => p.cwd === listing.path) : undefined;

  const run = (action: () => void) => {
    onClose();
    action();
  };
  const addProject = async (make: (link: HostLink) => Promise<Project>) => {
    if (!link || adding) return;
    setAdding(true);
    try {
      const project = await make(link);
      toast.success(t("project.added", { name: project.name }));
      run(() => onNewThread(project));
    } catch (e) {
      showError(e);
    } finally {
      setAdding(false);
    }
  };

  return (
    <CommandDialog open={open} onOpenChange={(next) => !next && onClose()} title={t("search.open")} description={t("search.open")} className="top-1/2 -translate-y-1/2 sm:max-w-xl">
      {page === "clone" ? (
        <CloneForm
          link={link}
          draft={clone}
          onDraft={setClone}
          adding={adding}
          onBack={() => onPage("add")}
          onBrowse={() => {
            startAt.current = { path: clone.parent || clone.folder, filter: "" };
            setBrowsing("clone");
            onPage("folder");
          }}
          onClone={(url, path) => void addProject((l) => l.projects.cloneProject({ url, path }))}
        />
      ) : page === "new" ? (
        <NewProjectForm
          link={link}
          draft={fresh}
          onDraft={setFresh}
          adding={adding}
          onBack={() => onPage("add")}
          onBrowse={() => {
            startAt.current = { path: fresh.parent || fresh.folder, filter: "" };
            setBrowsing("new");
            onPage("folder");
          }}
          onCreate={(cwd, gitInit) => void addProject((l) => l.projects.createProject({ cwd, create: true, gitInit }))}
        />
      ) : (
      <Command
        ref={root}
        // With no search on the cards, the palette itself takes the keys.
        tabIndex={-1}
        className="outline-none"
        // The typed-path row always shows: its value stays fixed, as cmdk breaks when a mounted item's value changes.
        // Hits rank last, so ones arriving late do not take the selection from a thread whose name matches.
        filter={(value, query, keywords) => (value.startsWith(PATH_ROW) ? 1 : value.startsWith(HIT_ROW) ? 0.001 : defaultFilter!(value, query, keywords))}
        value={selected}
        onValueChange={setSelected}
        onKeyDown={(e) => {
          if (page === "add" && search === "" && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
            e.preventDefault();
            const step = e.key === "ArrowRight" ? 1 : ADD_CARDS.length - 1;
            setSelected((v) => ADD_CARDS[(Math.max(0, ADD_CARDS.indexOf(v)) + step) % ADD_CARDS.length]);
            return;
          }
          // On an empty search, Backspace steps back: up a folder, then out of the folder page.
          if (e.key !== "Backspace" || search !== "" || page !== "folder") return;
          e.preventDefault();
          if (page === "folder" && listing?.parent) browse(listing.parent);
          else back();
        }}
      >
        {/* The cards are picked with the arrow keys and Enter, so they have no search above them: only what they are for. */}
        {page === "add" && (
          <div className="flex items-center gap-2 px-3 pt-3 pb-1">
            <Button size="icon-sm" variant="ghost" aria-label={t("palette.back")} title={t("palette.back")} onClick={() => onPage("root")}>
              <ArrowLeftIcon />
            </Button>
            <h2 className="flex-1 text-sm font-semibold">{t("project.add")}</h2>
            <Button size="icon-sm" variant="ghost" aria-label={t("palette.close")} title={t("palette.close")} onClick={onClose}>
              <XIcon />
            </Button>
          </div>
        )}
        {page !== "add" && (
        <div className="flex items-center">
          {page === "folder" && (
            <Button className="ml-2" size="icon-sm" variant="ghost" aria-label={t("palette.back")} title={t("palette.back")} onClick={back}>
              <ArrowLeftIcon />
            </Button>
          )}
          <div className="flex-1">
            <CommandInput ref={input} autoFocus value={search} onValueChange={type} placeholder={page === "folder" ? t("palette.folderPlaceholder") : t("search.placeholder")} />
          </div>
          {page === "folder" && reading && <Spinner className="text-muted-foreground mr-3" />}
        </div>
        )}
        {/* On the folder page only its folders scroll, so the rows under them never cover any. */}
        <CommandList className={page === "folder" ? "max-h-none overflow-visible" : "max-h-[min(60vh,28rem)]"}>
          <CommandEmpty>{t("search.none")}</CommandEmpty>
          {page === "add" && (
            // Three cards side by side; the arrow keys go between them either way, and Enter picks one.
            <CommandGroup className="px-3 pt-2 pb-3 **:[[cmdk-group-items]]:grid **:[[cmdk-group-items]]:grid-cols-3 **:[[cmdk-group-items]]:gap-2">
              <CommandItem value={ADD_LOCAL} keywords={[t("palette.localDirectory")]} className={CARD} onSelect={() => onPage("folder")}>
                <FolderIcon className="size-6" />
                {t("palette.localDirectory")}
              </CommandItem>
              <CommandItem value={ADD_CLONE} keywords={[t("palette.cloneRepository")]} className={CARD} onSelect={() => (setClone(noClone), onPage("clone"))}>
                <GitBranchIcon className="size-6" />
                {t("palette.cloneRepository")}
              </CommandItem>
              <CommandItem value={ADD_NEW} keywords={[t("palette.newProject")]} className={CARD} onSelect={() => (setFresh(noFresh), onPage("new"))}>
                <FolderPlusIcon className="size-6" />
                {t("palette.newProject")}
              </CommandItem>
            </CommandGroup>
          )}
          {page === "folder" && listing && (
            <CommandGroup heading={listing.path} className="max-h-[min(50vh,24rem)] overflow-y-auto **:[[cmdk-group-heading]]:break-all">
              {listing.parent && (
                <CommandItem value=".." onSelect={() => browse(listing.parent)}>
                  <CornerLeftUpIcon />
                  ..
                </CommandItem>
              )}
              {listing.entries.map((entry) => (
                <CommandItem key={entry.name} value={entry.name} onSelect={() => browse(`${listing.path === "/" ? "" : listing.path}/${entry.name}`)}>
                  {entry.git ? <FolderGit2Icon /> : <FolderIcon />}
                  {entry.name}
                </CommandItem>
              ))}
            </CommandGroup>
          )}
          {/* Under the folders, outside their scroll, and shown whatever the search. */}
          {page === "folder" && listing && (
            <CommandGroup forceMount className="border-t">
              {typed !== undefined && (
                <CommandItem forceMount value={`${PATH_ROW}back`} onSelect={back}>
                  <SearchIcon />
                  {t("palette.returnToSearch")}
                </CommandItem>
              )}
              {browsing ? (
                <CommandItem
                  forceMount
                  value={PATH_ROW}
                  onSelect={() => {
                    if (browsing === "clone") setClone((c) => ({ ...c, parent: listing.path, edited: false }));
                    else setFresh((f) => ({ ...f, parent: listing.path }));
                    setBrowsing(undefined);
                    onPage(browsing);
                  }}
                >
                  <FolderCheckIcon />
                  <span className="font-medium">{t("palette.chooseFolder")}</span>
                </CommandItem>
              ) : here ? (
                <CommandItem forceMount value={PATH_ROW} onSelect={() => run(() => onNewThread(here))}>
                  <ProjectIcon project={here} />
                  <span className="font-medium">{t("thread.newIn", { name: here.name })}</span>
                </CommandItem>
              ) : (
                <CommandItem forceMount value={PATH_ROW} disabled={adding} onSelect={() => void addProject((l) => l.projects.createProject({ cwd: listing.path }))}>
                  {adding ? <Spinner /> : <FolderPlusIcon />}
                  <span className="font-medium">{t("palette.useFolder")}</span>
                </CommandItem>
              )}
            </CommandGroup>
          )}
          {page === "root" && found && (foundProject || canManageProjects) && (
            <CommandGroup key={`${found.path}\u0000${found.filter}`} heading={found.path}>
              {foundProject ? (
                <CommandItem value={`${PATH_ROW}open`} onSelect={() => run(() => onNewThread(foundProject))}>
                  <ProjectIcon project={foundProject} />
                  {t("thread.newIn", { name: foundProject.name })}
                </CommandItem>
              ) : (
                exact && (
                  <CommandItem value={`${PATH_ROW}add`} disabled={adding} onSelect={() => void addProject((l) => l.projects.createProject({ cwd: exact }))}>
                    {adding ? <Spinner /> : <FolderPlusIcon />}
                    {t("palette.addPath")}
                  </CommandItem>
                )
              )}
              {canManageProjects && (
                <CommandItem
                  value={`${PATH_ROW}find`}
                  onSelect={() => {
                    setTyped(search);
                    startAt.current = found;
                    onPage("folder");
                  }}
                >
                  <FolderSearchIcon />
                  {t("palette.findInFiles")}
                </CommandItem>
              )}
            </CommandGroup>
          )}
          {page === "root" && (
            <>
              {threads.length > 0 && (
                <CommandGroup heading={t("palette.threads")}>
                  {threads.map((thread) => (
                    <CommandItem key={thread.id} value={`${threadName(thread)} ${thread.id}`} onSelect={() => run(() => onOpenThread(thread.id))}>
                      {thread.mode === ThreadMode.TERMINAL ? <SquareTerminalIcon /> : <BotIcon />}
                      <span className="truncate">{threadName(thread)}</span>
                      <span className="text-muted-foreground ml-auto hidden shrink-0 text-xs sm:inline">
                        {projects.find((p) => p.id === thread.projectId)?.name} · {threadState(thread, t)}
                      </span>
                    </CommandItem>
                  ))}
                </CommandGroup>
              )}
              {(searching || hits?.query === search) && (
                <CommandGroup
                  // Its heading shows while the first search is in flight, before any message is found.
                  forceMount={searching}
                  heading={
                    <span className="flex items-center gap-1.5">
                      {t("palette.messages")}
                      {searching && <Spinner className="size-3" />}
                    </span>
                  }
                >
                  {hits?.query === search &&
                    hits.hits.map((hit) => {
                      const thread = threads.find((th) => th.id === hit.threadId);
                      return (
                        thread && (
                          <CommandItem key={`${hit.threadId} ${hit.seq}`} value={`${HIT_ROW}${hit.threadId} ${hit.seq}`} onSelect={() => run(() => onOpenThread(hit.threadId))}>
                            {hit.kind === "user" ? <UserIcon /> : <BotIcon />}
                            <span className="grid min-w-0 leading-tight">
                              <span className="truncate">{threadName(thread)}</span>
                              <span className="text-muted-foreground truncate text-xs">
                                {hit.snippet.slice(0, hit.matchStart)}
                                <mark className="bg-primary/20 text-foreground rounded-sm">{hit.snippet.slice(hit.matchStart, hit.matchEnd)}</mark>
                                {hit.snippet.slice(hit.matchEnd)}
                              </span>
                            </span>
                          </CommandItem>
                        )
                      );
                    })}
                </CommandGroup>
              )}
              {link && terminalsOn && (
                <CommandGroup heading={t("terminals.title")}>
                  {terminals.map((term) => (
                    <CommandItem key={term.id} value={`${term.title} ${term.cwd} ${term.id}`} onSelect={() => run(() => onOpenTerminal(term.id))}>
                      <SquareTerminalIcon />
                      <span className="truncate">{term.title || term.cwd}</span>
                    </CommandItem>
                  ))}
                  <CommandItem value={t("terminals.new")} disabled={opening} onSelect={newTerminal}>
                    {opening ? <Spinner /> : <PlusIcon />}
                    {t("terminals.new")}
                  </CommandItem>
                </CommandGroup>
              )}
              {link && (
                <CommandGroup heading={t("project.projects")}>
                  {projects.map((project) => (
                    <CommandItem key={project.id} value={`${t("thread.newIn", { name: project.name })} ${project.id}`} onSelect={() => run(() => onNewThread(project))}>
                      <ProjectIcon project={project} />
                      <span className="shrink-0">{t("thread.newIn", { name: project.name })}</span>
                      <span className="text-muted-foreground ml-auto shrink-0 text-xs">{shortPath(project.cwd)}</span>
                    </CommandItem>
                  ))}
                  {canManageProjects && (
                    <CommandItem value={t("project.add")} onSelect={() => (setSearch(""), onPage("add"))}>
                      <PlusIcon />
                      {t("project.add")}…
                    </CommandItem>
                  )}
                </CommandGroup>
              )}
              <CommandGroup heading={t("host.hosts")}>
                {hosts.map((host) => (
                  <CommandItem key={host.id} value={`${host.name} ${host.id}`} onSelect={() => run(() => onSelectHost(host))}>
                    <HostAvatar host={host} className="size-4" label={t(host.online ? "host.online" : "host.offline")} />
                    <span className="grid min-w-0 leading-tight">
                      <span className="truncate">{host.name}</span>
                      {hostSubtitle(host, t("host.personal")) && <span className="text-muted-foreground truncate text-xs">{hostSubtitle(host, t("host.personal"))}</span>}
                    </span>
                    {host.id === activeHost?.id && <span className="text-muted-foreground ml-auto text-xs">{t("palette.current")}</span>}
                  </CommandItem>
                ))}
                <CommandItem value={t("settings.title")} onSelect={() => run(onSettings)}>
                  <SettingsIcon />
                  {t("settings.title")}
                </CommandItem>
              </CommandGroup>
            </>
          )}
        </CommandList>
        <footer className="text-muted-foreground hidden flex-wrap items-center sm:flex gap-x-4 gap-y-1 border-t px-3 py-2 text-xs">
          <span className="flex items-center gap-1.5">
            <Key>↑</Key>
            <Key>↓</Key>
            {t("palette.navigate")}
          </span>
          <span className="flex items-center gap-1.5">
            <Key>Enter</Key>
            {t("palette.select")}
          </span>
          {page === "folder" && (
            <span className="flex items-center gap-1.5">
              <Key>Backspace</Key>
              {t("palette.back")}
            </span>
          )}
          <span className="flex items-center gap-1.5">
            <Key>Esc</Key>
            {t("palette.close")}
          </span>
        </footer>
      </Command>
      )}
    </CommandDialog>
  );
}

/** The clone form's fields; parent is a folder browsed for, in place of the host's folder for clones. */
type CloneDraft = { url: string; path: string; edited: boolean; parent: string; folder: string };
const noClone: CloneDraft = { url: "", path: "", edited: false, parent: "", folder: "" };

/**
 * Clone Repository: a git URL, and the folder the clone goes in. Until changed by hand the folder follows the URL,
 * as the host names it: its folder for clones, or one browsed for, and the repository's name.
 */
function CloneForm({
  link,
  draft,
  onDraft,
  adding,
  onBack,
  onBrowse,
  onClone,
}: {
  link?: HostLink;
  draft: CloneDraft;
  onDraft: (change: (draft: CloneDraft) => CloneDraft) => void;
  adding: boolean;
  onBack: () => void;
  onBrowse: () => void;
  onClone: (url: string, path: string) => void;
}) {
  const { t } = useI18n();
  const { url, path, edited, parent } = draft;
  useEffect(() => {
    if (!link) return;
    let stale = false;
    const timer = setTimeout(
      () =>
        link.projects.getCloneTarget({ url: url.trim(), folder: parent }).then(
          (r) => stale || onDraft((d) => ({ ...d, folder: r.folder, path: d.edited ? d.path : r.path })),
          // A host from before clones says so when the clone is asked for.
          () => {},
        ),
      200,
    );
    return () => ((stale = true), clearTimeout(timer));
  }, [link, url, edited, parent, onDraft]);
  return (
    <form
      className="grid gap-4 p-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (url.trim() && !adding) onClone(url.trim(), path.trim());
      }}
    >
      <div className="flex items-center gap-2">
        <Button type="button" size="icon-sm" variant="ghost" aria-label={t("palette.back")} title={t("palette.back")} onClick={onBack}>
          <ArrowLeftIcon />
        </Button>
        <h2 className="text-sm font-semibold">{t("palette.cloneRepository")}</h2>
      </div>
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="clone-url">{t("palette.gitUrl")}</FieldLabel>
          <Input id="clone-url" autoFocus required value={url} onChange={(e) => onDraft((d) => ({ ...d, url: e.target.value }))} placeholder={t("palette.clonePlaceholder")} autoComplete="off" spellCheck={false} />
        </Field>
        <Field>
          <FieldLabel htmlFor="clone-path">{t("palette.clonePath")}</FieldLabel>
          <InputGroup>
            <InputGroupInput id="clone-path" value={path} onChange={(e) => onDraft((d) => ({ ...d, path: e.target.value, edited: true }))} placeholder={parent || draft.folder} autoComplete="off" spellCheck={false} />
            <InputGroupAddon align="inline-end">
              <InputGroupButton size="xs" onClick={onBrowse}>
                <FolderSearchIcon />
                {t("palette.browse")}
              </InputGroupButton>
            </InputGroupAddon>
          </InputGroup>
        </Field>
      </FieldGroup>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t("common.cancel")}
        </Button>
        <Button type="submit" disabled={!url.trim() || adding}>
          {adding && <Spinner data-icon="inline-start" />}
          {t("palette.clone")}
        </Button>
      </div>
    </form>
  );
}

/** The new project form's fields; parent is a folder browsed for, in place of the host's folder for clones. */
type NewDraft = { name: string; parent: string; folder: string; git: boolean };
const noFresh: NewDraft = { name: "", parent: "", folder: "", git: true };

/**
 * New Project: a name, the folder its own new folder goes in (the host's folder for clones until another is browsed
 * for), and whether that folder starts as a git repository.
 */
function NewProjectForm({
  link,
  draft,
  onDraft,
  adding,
  onBack,
  onBrowse,
  onCreate,
}: {
  link?: HostLink;
  draft: NewDraft;
  onDraft: (change: (draft: NewDraft) => NewDraft) => void;
  adding: boolean;
  onBack: () => void;
  onBrowse: () => void;
  onCreate: (cwd: string, gitInit: boolean) => void;
}) {
  const { t } = useI18n();
  const { name, parent, folder, git } = draft;
  useEffect(() => {
    if (!link || folder) return;
    // A host from before clones says so when the project is asked for.
    link.projects.getCloneTarget({}).then((r) => onDraft((d) => ({ ...d, folder: r.folder })), () => {});
  }, [link, folder, onDraft]);
  const where = parent || folder;
  const ok = name.trim() !== "" && where !== "" && !/[/\\]/.test(name);
  return (
    <form
      className="grid gap-4 p-4"
      onSubmit={(e) => {
        e.preventDefault();
        if (ok && !adding) onCreate(inFolder(where, name.trim()), git);
      }}
    >
      <div className="flex items-center gap-2">
        <Button type="button" size="icon-sm" variant="ghost" aria-label={t("palette.back")} title={t("palette.back")} onClick={onBack}>
          <ArrowLeftIcon />
        </Button>
        <h2 className="text-sm font-semibold">{t("palette.newProject")}</h2>
      </div>
      <FieldGroup>
        <Field>
          <FieldLabel htmlFor="new-name">{t("palette.projectName")}</FieldLabel>
          <Input id="new-name" autoFocus required value={name} onChange={(e) => onDraft((d) => ({ ...d, name: e.target.value }))} autoComplete="off" spellCheck={false} />
        </Field>
        <Field>
          <FieldLabel htmlFor="new-location">{t("palette.projectLocation")}</FieldLabel>
          <InputGroup>
            <InputGroupInput id="new-location" value={where} onChange={(e) => onDraft((d) => ({ ...d, parent: e.target.value }))} autoComplete="off" spellCheck={false} />
            <InputGroupAddon align="inline-end">
              <InputGroupButton size="xs" onClick={onBrowse}>
                <FolderSearchIcon />
                {t("palette.browse")}
              </InputGroupButton>
            </InputGroupAddon>
          </InputGroup>
        </Field>
        <Field orientation="horizontal">
          <Switch id="new-git" checked={git} onCheckedChange={(on) => onDraft((d) => ({ ...d, git: on }))} />
          <FieldLabel htmlFor="new-git">{t("palette.gitInit")}</FieldLabel>
        </Field>
      </FieldGroup>
      <div className="flex justify-end gap-2">
        <Button type="button" variant="ghost" onClick={onBack}>
          {t("common.cancel")}
        </Button>
        <Button type="submit" disabled={!ok || adding}>
          {adding && <Spinner data-icon="inline-start" />}
          {t("palette.create")}
        </Button>
      </div>
    </form>
  );
}
