import { Code, ConnectError } from "@connectrpc/connect";
import { CaseSensitiveIcon, ChevronRightIcon, CopyIcon, DownloadIcon, FileIcon, FilePlusIcon, FilesIcon, FolderIcon, FolderPlusIcon, MoreHorizontalIcon, PencilIcon, RefreshCwIcon, RegexIcon, SearchIcon, Trash2Icon, WholeWordIcon, XIcon } from "lucide-react";
import { Fragment, lazy, type ReactNode, type Ref, Suspense, useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import { useSavedLayout } from "@/hooks/use-saved-layout";
import { ConfirmDialog } from "@/components/dialogs";
import type { HostLink } from "@/api";
import { FilePreview, ImageView, previewKind } from "@/components/file-preview";
import { bytes } from "@/components/metrics";
import { Button } from "@/components/ui/button";
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { ContextMenu, ContextMenuContent, ContextMenuItem, ContextMenuSeparator, ContextMenuTrigger } from "@/components/ui/context-menu";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from "@/components/ui/resizable";
import { Spinner } from "@/components/ui/spinner";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import type { Reveal } from "@/components/code-editor";
import type { GrepFilesResponse_Match, ListFolderResponse_Entry, ReadFileResponse } from "@/gen/inaba/v1/files_pb";
import { useIsMobile } from "@/hooks/use-mobile";
import { copyText } from "@/lib/clipboard";
import { errorText, showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { cn } from "@/lib/utils";

const TREE_KEY = "inaba.files.tree";

/** Whose folder is shown: a thread's, or a project's own where there is no thread yet. */
export type FolderOf = { threadId: string } | { projectId: string };

/** A file of that folder whole, through the server: saved as a download, or a picture shown with inline. */
export const rawUrl = (link: HostLink, of: FolderOf, path: string, inline = false) => link.relayed(rawPath(of, path, inline));
const rawPath = (of: FolderOf, path: string, inline = false) => `/v1/${"threadId" in of ? `threads/${of.threadId}` : `projects/${of.projectId}`}/raw?${new URLSearchParams({ path, ...(inline && { inline: "1" }) })}`;
// Pictures the host's raw route shows inline, by name; it still checks the bytes before it does.
const RASTER = /\.(png|jpe?g|gif|webp|bmp|ico|avif)$/i;
// Audio and video up to this size are fetched whole to play; larger ones are only downloaded (Android's SHOWN_MAX).
const MEDIA_MAX = 32 * 1024 * 1024;
const loadCodeEditor = () => import("@/components/code-editor");
// Narrower than this, the tree floats over the editor instead of sitting beside it.
const NARROW = 480;

/** The files of a thread's folder: a tree beside them, and the files open in tabs, each kept as it was left. */
export function FilesPanel({ link, of, root, cwd, onClose, onDirty: onAnyDirty, onActive, readOnly = false, request }: { link: HostLink; of: FolderOf; /** What the path's first step is called: the project, or the folder. */ root: string; /** The thread's folder on the host, for copying a full path. */ cwd: string; onClose: () => void; /** Says whether any open file has unsaved edits, so whoever closes or moves the panel can ask first. */ onDirty: (dirty: boolean) => void; /** Says which file is shown, if any. */ onActive?: (path?: string) => void; /** Watching a thread someone else drives: files are read, not changed. */ readOnly?: boolean; /** A file to show, at a line, from a link in an answer: a new one each time it is asked. */ request?: { path: string; line?: number; folder?: boolean; outside?: boolean } }) {
  const { t } = useI18n();
  // Each folder's entries once read, or why it could not be; "" is the root.
  const [folders, setFolders] = useState<Record<string, ListFolderResponse_Entry[] | string>>({});
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const [tabs, setTabs] = useState<string[]>([]);
  const [active, setActive] = useState<string>();
  // Which open files have unsaved edits, so closing them asks first.
  const [dirty, setDirtyOf] = useState<Record<string, boolean>>({});
  const onDirty = useCallback((path: string, d: boolean) => setDirtyOf((x) => (x[path] === d ? x : { ...x, [path]: d })), []);
  const anyDirty = Object.values(dirty).some(Boolean);
  useEffect(() => {
    onAnyDirty(anyDirty);
  }, [anyDirty, onAnyDirty]);
  // Closing with unsaved edits waits for a yes; then holds what to do.
  const [leaving, setLeaving] = useState<() => void>();
  const [refreshing, setRefreshing] = useState(false);
  const [treeHidden, setTreeHidden] = useState(() => localStorage.getItem(TREE_KEY) === "hidden");
  const [narrowBox, setNarrow] = useState(false);
  // On a phone the tree and the search take the whole panel, and step aside once something is picked.
  const mobile = useIsMobile();
  const narrow = narrowBox || mobile;
  // The search floating over the editor: 0 when closed, counting each time it is asked for so it takes the focus again.
  const [search, setSearch] = useState(0);
  // Where each file was asked to be shown from a search result.
  const [revealOf, setRevealOf] = useState<Record<string, Reveal>>({});
  // On a narrow panel the tree is an overlay, shown at first and gone once a file is picked.
  const [overlay, setOverlay] = useState(() => localStorage.getItem(TREE_KEY) !== "hidden");
  const box = useRef<HTMLDivElement>(null);
  const strip = useRef<HTMLDivElement>(null);
  // The editor loads while the tree does, not after the first file opened.
  useEffect(() => void loadCodeEditor(), []);
  useEffect(() => {
    onActive?.(active);
  }, [active, onActive]);
  useEffect(() => {
    strip.current?.querySelector("[aria-current]")?.scrollIntoView({ inline: "nearest", block: "nearest" });
  }, [active]);
  useEffect(() => {
    const ro = new ResizeObserver(([e]) => e.contentRect.width > 0 && setNarrow(e.contentRect.width < NARROW));
    ro.observe(box.current!);
    return () => ro.disconnect();
  }, []);
  const besideTree = !narrow && !treeHidden;
  // Its own for each Files tab: two groups under one id take each other's panels.
  const groupId = useId();
  const layout = useSavedLayout("inaba-files", besideTree ? ["tree", "editor"] : ["editor"]);

  const loadFolder = useCallback(
    (path: string) =>
      link.files
        .listFolder({ ...of, path })
        .then((r) => r.entries, (e) => errorText(e))
        .then((v) => setFolders((f) => ({ ...f, [path]: v }))),
    [link, of],
  );
  useEffect(() => {
    setFolders({});
    void loadFolder("");
  }, [loadFolder]);
  // Lists a folder again, with the folders open under it; "" is the whole tree.
  const refresh = (under = "") => {
    setRefreshing(true);
    // The folder itself even when closed, so Refresh on it is never a no-op.
    void Promise.all([...new Set(["", under, ...expanded])].filter((p) => !under || p === under || p.startsWith(`${under}/`)).map(loadFolder)).finally(() => setRefreshing(false));
  };
  const toggleFolder = (path: string) => {
    const next = new Set(expanded);
    if (!next.delete(path)) {
      next.add(path);
      // Read again each time it opens, so a refresh while it was closed does not leave it stale.
      void loadFolder(path);
    }
    setExpanded(next);
  };
  const toggleTree = () => {
    if (narrow) {
      setSearch(0);
      return setOverlay((o) => !o);
    }
    localStorage.setItem(TREE_KEY, treeHidden ? "shown" : "hidden");
    setTreeHidden(!treeHidden);
  };

  const open = (path: string) => {
    setTabs((ts) => (ts.includes(path) ? ts : [...ts, path]));
    setActive(path);
    setOverlay(false);
  };
  // A link from a preview opens its file, with its folders opened in the tree to show where it is.
  const reveal = (path: string, { folder = false, outside = false } = {}) => {
    // A file outside the thread's folder, as the host says, is in no folder of the tree; a folder is opened itself.
    const steps = outside ? [] : path.split("/").slice(0, folder ? undefined : -1).map((_, i, a) => a.slice(0, i + 1).join("/"));
    setExpanded((s) => new Set([...s, ...steps]));
    for (const f of steps) if (folders[f] === undefined) void loadFolder(f);
    if (!folder) open(path);
  };
  const pick = (path: string, at?: Reveal, outside = false) => {
    if (at) setRevealOf((r) => ({ ...r, [path]: at }));
    reveal(path, { outside });
    if (narrow) setSearch(0);
  };
  useEffect(() => {
    if (request?.folder) reveal(request.path, { folder: true });
    else if (request) pick(request.path, request.line ? { line: request.line, column: 1, length: 0 } : undefined, request.outside);
  }, [request]); // eslint-disable-line react-hooks/exhaustive-deps
  // Back into the panel, so ⌘⇧F still reaches it once the search is gone.
  const closeSearch = () => {
    setSearch(0);
    box.current?.focus();
  };
  const openSearch = () => {
    setSearch((n) => n + 1);
    if (narrow) setOverlay(false);
  };
  const close = (path: string) => {
    const go = () => {
      const next = tabs.filter((p) => p !== path);
      if (active === path) setActive(next[Math.min(tabs.indexOf(path), next.length - 1)]);
      setTabs(next);
      setDirtyOf(({ [path]: _, ...rest }) => rest);
      setRevealOf(({ [path]: _, ...rest }) => rest);
    };
    if (dirty[path]) setLeaving(() => go);
    else go();
  };

  // What was right-clicked in the tree: a file, a folder, or the tree's background, the root.
  const [target, setTarget] = useState({ path: "", folder: true });
  const targetFolder = target.folder ? target.path : parentOf(target.path);
  // A name being typed for a new file or folder, in the folder it goes in, as VS Code does.
  const [creating, setCreating] = useState<{ in: string; folder: boolean }>();
  // The menu hands the focus back once closed, unless it closed for a name to be typed.
  const naming = useRef(false);
  const startCreate = (folder: boolean) => {
    naming.current = true;
    if (targetFolder && !expanded.has(targetFolder)) toggleFolder(targetFolder);
    setCreating({ in: targetFolder, folder });
  };
  // The file or folder whose name is being typed over, in its row, as VS Code does.
  const [renaming, setRenaming] = useState<string>();
  // A file or folder waiting for a yes to be deleted.
  const [deleting, setDeleting] = useState<{ path: string; folder: boolean }>();
  // What the delete dialog names, kept while it closes after deleting is cleared.
  const [deleteShown, setDeleteShown] = useState(deleting);
  if (deleting && deleting !== deleteShown) setDeleteShown(deleting);
  // The rename field, which the unsaved-edits dialog hands the focus to as it closes.
  const nameInput = useRef<HTMLInputElement>(null);
  // Open files with unsaved edits under path are lost once it moves, as they reopen from the new path: that is asked first.
  const startRename = (path: string) => {
    const go = () => setRenaming(path);
    if (tabs.some((p) => dirty[p] && movedPath(p, path) !== p)) setLeaving(() => go);
    else go();
  };
  // Tabs and open folders under a path that moved to `to`, or was deleted, follow it; a deleted file's tab closes.
  const relocate = (from: string, to?: string) => {
    const move = (p: string) => movedPath(p, from, to);
    const next = tabs.flatMap((p) => move(p) ?? []);
    if (active !== undefined && move(active) !== active) setActive(move(active) ?? next[Math.min(tabs.indexOf(active), next.length - 1)]);
    setTabs(next);
    const drop = <T,>(x: Record<string, T>) => Object.fromEntries(Object.entries(x).filter(([p]) => move(p) === p));
    setDirtyOf(drop);
    setRevealOf(drop);
    const opened = [...expanded].flatMap((p) => move(p) ?? []);
    setExpanded(new Set(opened));
    for (const f of new Set([parentOf(from), ...(to === undefined ? [] : [parentOf(to), ...opened.filter((p) => movedPath(p, to) !== p)])])) void loadFolder(f);
  };
  const rename = (name: string) => {
    if (renaming === undefined) return Promise.resolve(false);
    const from = renaming;
    const to = parentOf(from) ? `${parentOf(from)}/${name}` : name;
    return link.files.renameFile({ ...of, path: from, newPath: to }).then(
      () => {
        setRenaming(undefined);
        relocate(from, to);
        return true;
      },
      (e) => (showError(e), false),
    );
  };
  const create = (name: string) => {
    if (!creating) return Promise.resolve(false);
    const path = creating.in ? `${creating.in}/${name}` : name;
    return link.files.createFile({ ...of, path, folder: creating.folder }).then(
      () => {
        setCreating(undefined);
        // Every folder it went in or made is read again and opened, down to the new one.
        const shown = shownFolders(path, creating.folder);
        setExpanded((s) => new Set([...s, ...shown.filter(Boolean)]));
        for (const f of shown) void loadFolder(f);
        if (!creating.folder) open(path);
        return true;
      },
      (e) => (showError(e), false),
    );
  };

  const rows = (folder: string, depth: number): ReactNode => {
    const list = folders[folder];
    const pad = { paddingLeft: 8 + depth * 12 };
    const draft = creating?.in === folder && <NameEntry folder={creating.folder} label={creating.folder ? t("files.newFolderName") : t("files.newFileName")} style={pad} onSubmit={create} onCancel={() => setCreating(undefined)} />;
    return (
      <>
        {draft}
        {list === undefined ? (
          <Spinner className="my-1" style={{ marginLeft: pad.paddingLeft + 20 }} />
        ) : typeof list === "string" ? (
          <p className="text-destructive px-3 py-1 text-xs" style={pad}>
            {list}
          </p>
        ) : list.length === 0 ? (
          !draft && (
            <p className="text-muted-foreground py-1 text-xs" style={{ paddingLeft: pad.paddingLeft + 20 }}>
              {t("files.empty")}
            </p>
          )
        ) : (
          entries(list, folder, depth, pad)
        )}
      </>
    );
  };
  const entries = (list: ListFolderResponse_Entry[], folder: string, depth: number, pad: { paddingLeft: number }) =>
    list.map((e) => {
      const path = folder ? `${folder}/${e.name}` : e.name;
      const isOpen = e.folder && expanded.has(path);
      return (
        <Fragment key={path}>
          {path === renaming ? (
            <NameEntry inputRef={nameInput} folder={e.folder} name={e.name} label={t("files.newName")} style={pad} onSubmit={rename} onCancel={() => setRenaming(undefined)} />
          ) : (
            <button
              type="button"
              className={cn("hover:bg-sidebar-accent/60 flex w-full items-center gap-1 py-0.5 pr-2 text-left", path === active && "bg-sidebar-accent text-sidebar-accent-foreground font-medium")}
              style={pad}
              title={path}
              data-path={path}
              data-folder={e.folder || undefined}
              aria-expanded={e.folder ? isOpen : undefined}
              aria-current={path === active || undefined}
              onClick={() => (e.folder ? toggleFolder(path) : open(path))}
            >
              {e.folder ? <ChevronRightIcon className={cn("text-muted-foreground size-4 shrink-0 transition-transform", isOpen && "rotate-90")} /> : <span className="size-4 shrink-0" />}
              {e.folder ? <FolderIcon className="text-muted-foreground size-4 shrink-0" /> : <FileIcon className="text-muted-foreground size-4 shrink-0" />}
              <span className="min-w-0 flex-1 truncate">{e.name}</span>
            </button>
          )}
          {isOpen && rows(path, depth + 1)}
        </Fragment>
      );
    });
  const tree = (
    <ContextMenu>
      <ContextMenuTrigger
        render={<nav />}
        className="bg-sidebar text-sidebar-foreground h-full overflow-y-auto py-1 text-sm"
        aria-label={t("files.title")}
        onContextMenu={(e) => {
          const row = (e.target as Element).closest<HTMLElement>("[data-path]");
          setTarget(row ? { path: row.dataset.path!, folder: row.dataset.folder !== undefined } : { path: "", folder: true });
        }}
        // F2 renames and Delete (⌘⌫ on a Mac) deletes the focused row, as in VS Code.
        onKeyDown={(e) => {
          const row = e.target as HTMLElement;
          if (readOnly || row.dataset.path === undefined) return;
          if (e.key === "F2") startRename(row.dataset.path);
          else if (e.key === "Delete" || (e.key === "Backspace" && e.metaKey)) setDeleting({ path: row.dataset.path, folder: row.dataset.folder !== undefined });
          else return;
          e.preventDefault();
        }}
      >
        {rows("", 0)}
      </ContextMenuTrigger>
      <ContextMenuContent
        className="w-auto whitespace-nowrap"
        finalFocus={() => {
          const back = !naming.current;
          naming.current = false;
          return back;
        }}
      >
        {!target.folder && (
          <>
            <ContextMenuItem onClick={() => open(target.path)}>
              <FileIcon />
              {t("files.open")}
            </ContextMenuItem>
            <ContextMenuItem render={<a href={rawUrl(link, of, target.path)} download />}>
              <DownloadIcon />
              {t("files.download")}
            </ContextMenuItem>
            <ContextMenuSeparator />
          </>
        )}
        {!readOnly && (
          <>
            <ContextMenuItem onClick={() => startCreate(false)}>
              <FilePlusIcon />
              {t("files.newFile")}
            </ContextMenuItem>
            <ContextMenuItem onClick={() => startCreate(true)}>
              <FolderPlusIcon />
              {t("files.newFolder")}
            </ContextMenuItem>
          </>
        )}
        <ContextMenuItem onClick={() => refresh(targetFolder)}>
          <RefreshCwIcon />
          {t("git.refresh")}
        </ContextMenuItem>
        <ContextMenuSeparator />
        <ContextMenuItem onClick={() => copyText(hostPath(cwd, target.path))}>
          <CopyIcon />
          {t("files.copyPath")}
        </ContextMenuItem>
        {target.path && (
          <ContextMenuItem onClick={() => copyText(target.path)}>
            <CopyIcon />
            {t("files.copyRelativePath")}
          </ContextMenuItem>
        )}
        {target.path && !readOnly && (
          <>
            <ContextMenuSeparator />
            <ContextMenuItem onClick={() => ((naming.current = true), startRename(target.path))}>
              <PencilIcon />
              {t("files.rename")}
            </ContextMenuItem>
            <ContextMenuItem variant="destructive" onClick={() => setDeleting(target)}>
              <Trash2Icon />
              {t("files.delete")}
            </ContextMenuItem>
          </>
        )}
      </ContextMenuContent>
    </ContextMenu>
  );

  return (
    <div
      ref={box}
      tabIndex={-1}
      className="flex h-full min-h-0 flex-col outline-none"
      onKeyDown={(e) => {
        if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === "f") {
          e.preventDefault();
          openSearch();
        }
      }}
    >
      <header className="flex h-12 shrink-0 items-center gap-1 border-b px-3">
        <Button size="icon-sm" variant="ghost" aria-label={t("files.tree")} title={t("files.tree")} aria-pressed={narrow ? overlay : !treeHidden} onClick={toggleTree}>
          <FilesIcon />
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label={t("files.search")} title={`${t("files.search")} (⇧⌘F)`} aria-pressed={search > 0} onClick={() => (search ? setSearch(0) : openSearch())}>
          <SearchIcon />
        </Button>
        <span className="min-w-0 flex-1 truncate px-1 text-sm font-medium" title={active ?? root}>
          {root || t("files.root")}
          {active !== undefined && <span className="text-muted-foreground font-normal"> / {active}</span>}
        </span>
        <Button size="icon-sm" variant="ghost" aria-label={t("git.refresh")} title={t("git.refresh")} disabled={refreshing} onClick={() => refresh()}>
          {refreshing ? <Spinner /> : <RefreshCwIcon />}
        </Button>
        <DropdownMenu>
          <DropdownMenuTrigger render={<Button size="icon-sm" variant="ghost" aria-label={t("files.more")} title={t("files.more")} />}>
            <MoreHorizontalIcon />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-auto whitespace-nowrap">
            <DropdownMenuItem disabled={active === undefined} render={<a href={active && rawUrl(link, of, active)} download />}>
              <DownloadIcon />
              {t("files.download")}
            </DropdownMenuItem>
            <DropdownMenuItem disabled={active === undefined} onClick={() => active && copyText(active)}>
              <CopyIcon />
              {t("files.copyRelativePath")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        <Button size="icon-sm" variant="ghost" aria-label={t("palette.close")} title={t("palette.close")} onClick={onClose}>
          <XIcon />
        </Button>
      </header>
      <ResizablePanelGroup id={groupId} orientation="horizontal" className="min-h-0 flex-1" defaultLayout={layout.defaultLayout} onLayoutChanged={layout.onLayoutChanged}>
        {besideTree && (
          <>
            <ResizablePanel id="tree" defaultSize={220} minSize={140} maxSize="70" groupResizeBehavior="preserve-pixel-size">
              {tree}
            </ResizablePanel>
            <ResizableHandle />
          </>
        )}
        <ResizablePanel id="editor" minSize={200}>
          <div className="relative flex h-full min-h-0 flex-col">
            {tabs.length > 0 && (
              <div ref={strip} className="bg-muted/40 flex h-8 shrink-0 overflow-x-auto border-b">
                {tabs.map((p) => (
                  <div
                    key={p}
                    className={cn("group flex shrink-0 items-center border-r text-xs", p === active ? "bg-background text-foreground" : "text-muted-foreground hover:text-foreground")}
                    onAuxClick={(e) => e.button === 1 && (e.preventDefault(), close(p))}
                  >
                    <button type="button" aria-current={p === active || undefined} className="h-full max-w-48 truncate pr-1 pl-3" title={p} onClick={() => setActive(p)}>
                      {p.split(/[\\/]/).at(-1)}
                    </button>
                    <button type="button" className="hover:bg-muted mr-1 grid size-5 place-items-center rounded" aria-label={dirty[p] ? `${t("palette.close")} (${t("files.unsaved")})` : t("palette.close")} title={t("palette.close")} onClick={() => close(p)}>
                      {dirty[p] && <span className="size-2 rounded-full bg-current group-hover:hidden" />}
                      <XIcon className={cn("size-3.5", dirty[p] && "hidden group-hover:block")} />
                    </button>
                  </div>
                ))}
              </div>
            )}
            <div className="relative min-h-0 flex-1">
              {/* Every open file stays mounted, hidden when not shown, so its edits, undo, view and scroll wait for it. */}
              {tabs.map((p) => (
                <div key={p} className={cn("absolute inset-0 flex flex-col", p !== active && "invisible")}>
                  <FileView link={link} of={of} path={p} size={listedSize(folders[parentOf(p)], p)} onDirty={onDirty} readOnly={readOnly} onOpen={(path, outside) => reveal(path, { outside })} at={revealOf[p]} active={p === active} />
                </div>
              ))}
              {tabs.length === 0 && (
                <div className="text-muted-foreground absolute inset-0 flex flex-col items-center justify-center gap-2 p-4 text-center text-sm">
                  <p>{t("files.pick")}</p>
                  {!besideTree && !(narrow && overlay) && (
                    <Button size="sm" variant="outline" onClick={toggleTree}>
                      <FilesIcon data-icon="inline-start" />
                      {t("files.tree")}
                    </Button>
                  )}
                </div>
              )}
            </div>
            {narrow && overlay && <div className="absolute inset-0 z-20">{tree}</div>}
            {/* Mounted while closed, so the query and its results wait for the next look. */}
            <SearchPanel link={link} of={of} focus={search} full={narrow} onPick={pick} onClose={closeSearch} />
          </div>
        </ResizablePanel>
      </ResizablePanelGroup>
      <ConfirmDialog
        open={leaving !== undefined}
        onClose={() => setLeaving(undefined)}
        title={t("files.discard")}
        description={t("files.discardHelp")}
        cancel={t("files.keepEditing")}
        confirm={t("files.discardConfirm")}
        destructive
        finalFocus={() => nameInput.current ?? true}
        onConfirm={() => {
          leaving?.();
          setLeaving(undefined);
        }}
      />
      <ConfirmDialog
        open={deleting !== undefined}
        onClose={() => setDeleting(undefined)}
        title={t("files.deleteTitle", { name: deleteShown?.path.split("/").at(-1) ?? "" })}
        description={deleteShown?.folder ? t("files.deleteFolderHelp") : t("files.deleteFileHelp")}
        cancel={t("project.keep")}
        confirm={t("files.deleteConfirm")}
        destructive
        onConfirm={() => deleting && link.files.deleteFile({ ...of, path: deleting.path }).then(() => relocate(deleting.path))}
      />
    </div>
  );
}

/** A path in the thread's folder, as the host writes it: under cwd, with the host's separator ("\\" when cwd is a Windows path). */
export function hostPath(cwd: string, path: string) {
  if (!path) return cwd;
  const sep = cwd.includes("\\") && !cwd.includes("/") ? "\\" : "/";
  return `${cwd.replace(/[\\/]+$/, "")}${sep}${path.replaceAll("/", sep)}`;
}

/** The folders to list again and open once path is made: the root, every folder above it, and itself if it is a folder. */
export function shownFolders(path: string, folder: boolean) {
  const steps = path.split("/").map((_, i, a) => a.slice(0, i).join("/"));
  return folder ? [...steps, path] : steps;
}

/** Where path is once from moved to `to`: there if it was from or under it, gone if from was deleted. */
export function movedPath(path: string, from: string, to?: string) {
  if (path !== from && !path.startsWith(`${from}/`)) return path;
  return to === undefined ? undefined : to + path.slice(from.length);
}

/** A file's size from its folder's listing, if that folder was listed. */
const listedSize = (list: ListFolderResponse_Entry[] | string | undefined, path: string) => (typeof list === "object" ? list.find((e) => e.name === path.split("/").at(-1))?.size : undefined);

/** The folder a path is in; "" is the root. */
const parentOf = (path: string) => path.split("/").slice(0, -1).join("/");

/** A name typed in the tree, for a new file or folder where it goes or over one being renamed: Enter or leaving takes it, Escape lets it go. */
function NameEntry({ inputRef, folder, name: was = "", label, style, onSubmit, onCancel }: { inputRef?: Ref<HTMLInputElement>; folder: boolean; /** The name being renamed, if any. */ name?: string; label: string; style: { paddingLeft: number }; /** Takes the name; false when that failed, to leave the name to fix. */ onSubmit: (name: string) => Promise<boolean>; onCancel: () => void }) {
  const [name, setName] = useState(was);
  const busy = useRef(false);
  const submit = () => {
    const n = name.trim();
    if (!n || n === was) return onCancel();
    if (busy.current) return;
    busy.current = true;
    void onSubmit(n).finally(() => (busy.current = false));
  };
  return (
    <div className="flex items-center gap-1 py-0.5 pr-2" style={style}>
      <span className="size-4 shrink-0" />
      {folder ? <FolderIcon className="text-muted-foreground size-4 shrink-0" /> : <FileIcon className="text-muted-foreground size-4 shrink-0" />}
      <input
        ref={inputRef}
        autoFocus
        value={name}
        // A file's name is selected up to its extension, as VS Code does.
        onFocus={(e) => e.target.setSelectionRange(0, !folder && name.lastIndexOf(".") > 0 ? name.lastIndexOf(".") : name.length)}
        onChange={(e) => setName(e.target.value)}
        // The browser's own menu, to cut and paste the name, not the tree's.
        onContextMenu={(e) => e.stopPropagation()}
        onBlur={submit}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            submit();
          } else if (e.key === "Escape") {
            e.stopPropagation();
            onCancel();
          }
        }}
        aria-label={label}
        className="bg-background focus-visible:ring-ring min-w-0 flex-1 rounded-sm select-text border px-1 outline-none focus-visible:ring-1"
      />
    </div>
  );
}

/** A file's content: text with line numbers, an image as itself, anything else described. */
const CodeEditor = lazy(loadCodeEditor);

function FileView({ link, of, path, size, onDirty, readOnly: watching, onOpen, at, active }: { link: HostLink; of: FolderOf; path: string; /** The size the tree listed, for a picture shown before it is read. */ size?: bigint; onDirty: (path: string, dirty: boolean) => void; readOnly: boolean; /** Opens another file, from a link in a preview of one outside the thread's folder or not. */ onOpen: (path: string, outside: boolean) => void; /** A line to show, from a search result. */ at?: Reveal; /** Its tab is the one shown. */ active: boolean }) {
  const { t } = useI18n();
  const [file, setFile] = useState<ReadFileResponse>();
  // A file outside the thread's folder, as the host says, is only viewed.
  const readOnly = watching || Boolean(file?.outside);
  const [error, setError] = useState("");
  // What the editor holds, and the version of the file it started from.
  const [draft, setDraft] = useState<string>();
  const [version, setVersion] = useState("");
  const [saving, setSaving] = useState(false);
  const [stale, setStale] = useState(false);
  // Reloading over unsaved edits waits for a yes.
  const [reloading, setReloading] = useState(false);
  // A binary file opened as text anyway: shown read-only, since a lossy decoding must not be written back.
  const [forceText, setForceText] = useState(false);
  // Markdown and tables open rendered; the source view is the editor. Bytes forced to text are only source.
  const kind = forceText ? undefined : previewKind(path);
  const [source, setSource] = useState(false);
  // The editor stays mounted once shown, so toggling back keeps its undo history, cursor and scroll.
  const [editorShown, setEditorShown] = useState(!kind);
  const previewing = kind !== undefined && !source;
  // A picture by its name goes straight to the raw route, which streams it, instead of through readFile first;
  // one that turns out not to be a picture is read as any other file. The mount time keeps a reopened one fresh.
  const [notPicture, setNotPicture] = useState(false);
  const pictured = !notPicture && RASTER.test(path);
  const [opened] = useState(Date.now);
  // A search result is a line of the source, so it shows the source.
  useEffect(() => {
    if (at && kind) {
      setSource(true);
      setEditorShown(true);
    }
  }, [at, kind]);
  const load = useCallback(() => {
    if (pictured) return;
    setFile(undefined);
    setError("");
    setStale(false);
    setForceText(false);
    link.files.readFile({ ...of, path }).then(
      (f) => {
        setFile(f);
        setVersion(f.version);
        setDraft(undefined);
      },
      (e) => setError(errorText(e)),
    );
  }, [link, of, path, pictured]);
  useEffect(load, [load]);
  // From the host whole, as a picture can be larger than what readFile sends; the version keeps a changed one fresh.
  const image = file?.mimeType.startsWith("image/") ? `${rawUrl(link, of, path, true)}&v=${file.version}` : undefined;
  const text = useMemo(() => (file && (forceText || file.mimeType.startsWith("text/") || file.mimeType.includes("json")) ? new TextDecoder().decode(file.data) : undefined), [file, forceText]);
  const media = file && /^(audio|video)\/|^application\/ogg$/.test(file.mimeType) && file.size <= MEDIA_MAX ? file.mimeType : undefined;
  const dirty = draft !== undefined && draft !== text;
  useEffect(() => {
    onDirty(path, dirty);
  }, [path, dirty, onDirty]);
  const save = () => {
    if (!dirty || saving || file?.truncated || forceText) return;
    setSaving(true);
    // What was written; anything typed while it was being written stays in the editor.
    const saved = draft;
    const data = new TextEncoder().encode(saved);
    link.files
      .writeFile({ ...of, path, data, baseVersion: version })
      .then(
        (r) => {
          setVersion(r.version);
          setFile((f) => f && { ...f, data });
          setDraft((d) => (d === saved ? undefined : d));
        },
        (e) => (ConnectError.from(e).code === Code.Aborted ? setStale(true) : showError(e)),
      )
      .finally(() => setSaving(false));
  };

  if (error) return <p className="text-destructive p-4 text-sm">{error}</p>;
  if (pictured)
    return (
      <ImageView src={`${rawUrl(link, of, path, true)}&v=${opened}`} alt={path} size={size} onError={() => setNotPicture(true)} />
    );
  if (!file) return <Spinner className="m-4" />;
  return (
    <div
      className="flex min-h-0 flex-1 flex-col outline-none"
      // Focusable so ⌘S reaches here while the preview hides the editor that otherwise binds it.
      tabIndex={-1}
      onKeyDown={(e) => {
        if (previewing && (e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
          e.preventDefault();
          if (!readOnly) save();
        }
      }}
    >
      {file.outside && <p className="text-muted-foreground border-b px-3 py-1.5 text-xs">{t("files.outside")}</p>}
      {file.truncated && <p className="text-muted-foreground border-b px-3 py-1.5 text-xs">{t("files.truncated", { size: bytes(file.size) })}</p>}
      {stale && (
        <div className="bg-warning/10 flex items-center gap-2 border-b px-3 py-1.5 text-xs">
          <span className="flex-1">{t("files.changedOnDisk")}</span>
          <Button size="xs" variant="outline" onClick={() => (dirty ? setReloading(true) : load())}>
            {t("files.reload")}
          </Button>
        </div>
      )}
      {text !== undefined && (
        <div className="flex h-8 shrink-0 items-center gap-2 border-b px-3 text-xs">
          {kind && (
            <Tabs value={source ? "source" : "preview"} onValueChange={(v) => (setSource(v === "source"), v === "source" && setEditorShown(true))}>
              <TabsList className="h-6!" aria-label={t("files.view")}>
                <TabsTrigger value="preview" className="px-2 text-xs">
                  {t("files.preview")}
                </TabsTrigger>
                <TabsTrigger value="source" className="px-2 text-xs">
                  {t("files.source")}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          )}
          <span className="text-muted-foreground flex-1">{dirty ? t("files.unsaved") : t("files.saved")}</span>
          <Button size="xs" variant={dirty ? "default" : "ghost"} disabled={!dirty || saving || file.truncated || forceText} onClick={save} title="⌘S">
            {saving && <Spinner data-icon="inline-start" />}
            {t("common.save")}
          </Button>
        </div>
      )}
      {image ? (
        <ImageView src={image} alt={path} size={file.size} />
      ) : text !== undefined ? (
        <>
          {previewing && <FilePreview kind={kind} text={draft ?? text} path={path} onOpen={(p) => onOpen(p, Boolean(file.outside))} truncated={file.truncated ? file.size : undefined} />}
          {editorShown && (
            <div className={previewing ? "hidden" : "min-h-0 flex-1"}>
              {/* The text is already here: show it plain while the editor's chunk downloads. */}
              <Suspense fallback={<pre className="h-full overflow-auto p-3 font-mono text-[13px] whitespace-pre">{draft ?? text}</pre>}>
                <CodeEditor path={path} value={draft ?? text} readOnly={file.truncated || readOnly || forceText} onChange={setDraft} onSave={() => !readOnly && save()} reveal={at} />
              </Suspense>
            </div>
          )}
        </>
      ) : media ? (
        <MediaView key={file.version} link={link} path={rawPath(of, path)} type={media} active={active} />
      ) : (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>{t("files.binaryTitle")}</EmptyTitle>
            <EmptyDescription>{t("files.binaryDetail", { size: bytes(file.size) })}</EmptyDescription>
          </EmptyHeader>
          <EmptyContent className="flex-row justify-center">
            <Button size="sm" variant="outline" onClick={() => (setForceText(true), setEditorShown(true))}>
              {t("files.openAnyway")}
            </Button>
            <Button size="sm" variant="outline" nativeButton={false} render={<a href={rawUrl(link, of, path)} download />}>
              <DownloadIcon data-icon="inline-start" />
              {t("files.download")}
            </Button>
          </EmptyContent>
        </Empty>
      )}
      <ConfirmDialog
        open={reloading}
        onClose={() => setReloading(false)}
        title={t("files.discard")}
        description={t("files.discardHelp")}
        cancel={t("files.keepEditing")}
        confirm={t("files.discardConfirm")}
        destructive
        onConfirm={load}
      />
    </div>
  );
}

/** Audio or video in the browser's own player, from the whole file fetched as a blob (the raw route only serves it as a download). */
function MediaView({ link, path, type, active }: { link: HostLink; path: string; type: string; /** Its tab is shown; a hidden one is paused. */ active: boolean }) {
  const [url, setUrl] = useState<string>();
  const [error, setError] = useState("");
  // Either player, whichever is shown.
  const player = useRef<HTMLVideoElement & HTMLAudioElement>(null);
  useEffect(() => {
    if (!active) player.current?.pause();
  }, [active]);
  useEffect(() => {
    let u: string | undefined;
    let gone = false;
    setUrl(undefined);
    setError("");
    link
      .fetch(path)
      .then(async (r) => (r.ok ? r.blob() : Promise.reject(new Error(`${r.status} ${await r.text()}`.trim()))))
      .then(
        (b) => {
          if (gone) return;
          u = URL.createObjectURL(new Blob([b], { type }));
          setUrl(u);
        },
        (e) => !gone && setError(errorText(e)),
      );
    return () => {
      gone = true;
      if (u) URL.revokeObjectURL(u);
    };
  }, [link, path, type]);
  if (error) return <p className="text-destructive p-4 text-sm">{error}</p>;
  if (!url) return <Spinner className="m-4" />;
  return type.startsWith("video/") ? <video ref={player} src={url} controls className="min-h-0 w-full flex-1 bg-black" /> : <audio ref={player} src={url} controls className="m-4 w-[calc(100%-2rem)]" />;
}

// Each half is there once its call has answered.
type Found = { files?: string[]; matches?: GrepFilesResponse_Match[]; truncated: boolean };

/** Finding files by name and lines by content, floating over the editor; it stays open to go through the results. */
function SearchPanel({ link, of, focus, full, onPick, onClose }: { link: HostLink; of: FolderOf; /** 0 while closed; changes when the search is asked for again, to take the focus. */ focus: number; /** Covers the whole panel, as on a phone. */ full: boolean; onPick: (path: string, at?: Reveal) => void; onClose: () => void }) {
  const { t } = useI18n();
  const [query, setQuery] = useState("");
  const [caseSensitive, setCaseSensitive] = useState(false);
  const [wholeWord, setWholeWord] = useState(false);
  const [regex, setRegex] = useState(false);
  // The results, or why there are none.
  const [found, setFound] = useState<Found | string>();
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (focus) input.current?.select();
  }, [focus]);
  useEffect(() => {
    if (!query.trim()) {
      setFound(undefined);
      return setBusy(false);
    }
    setBusy(true);
    const abort = new AbortController();
    const signal = abort.signal;
    const timer = setTimeout(() => {
      // Names come back at once and lines can take seconds, so each shows as it lands.
      setFound({ truncated: false });
      let left = 2;
      const settle = <T,>(call: Promise<T>, take: (r: T, f: Found) => Found) =>
        void call
          .then(
            (r) => !signal.aborted && setFound((f) => (typeof f === "object" ? take(r, f) : f)),
            (e) => !signal.aborted && setFound(errorText(e)),
          )
          .finally(() => !signal.aborted && --left === 0 && setBusy(false));
      settle(link.files.searchFiles({ ...of, query }, { signal }), (r, f) => ({ ...f, files: r.paths.slice(0, 5) }));
      settle(link.files.grepFiles({ ...of, query, caseSensitive, wholeWord, regex }, { signal }), (r, f) => ({ ...f, matches: r.matches, truncated: r.truncated }));
    }, 250);
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [link, of, query, caseSensitive, wholeWord, regex]);
  // The host sends them in path order, so each file's lines are together.
  const byFile = useMemo(() => {
    const files = new Map<string, GrepFilesResponse_Match[]>();
    for (const m of typeof found === "object" ? (found.matches ?? []) : []) files.set(m.path, [...(files.get(m.path) ?? []), m]);
    return [...files];
  }, [found]);
  const toggles = [
    { on: caseSensitive, set: setCaseSensitive, label: t("files.matchCase"), Icon: CaseSensitiveIcon },
    { on: wholeWord, set: setWholeWord, label: t("files.wholeWord"), Icon: WholeWordIcon },
    { on: regex, set: setRegex, label: t("files.regex"), Icon: RegexIcon },
  ];
  const row = "hover:bg-accent flex w-full items-baseline gap-2 px-3 py-0.5 text-left";
  return (
    <section
      className={cn("bg-popover text-popover-foreground absolute z-30 flex flex-col text-sm", !focus && "hidden", full ? "inset-0" : "top-2 right-2 bottom-2 w-80 max-w-[calc(100%-1rem)] rounded-lg border shadow-lg")}
      aria-label={t("files.search")}
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation();
          onClose();
        }
      }}
    >
      <div className="flex shrink-0 items-center gap-0.5 border-b p-1.5">
        <input
          ref={input}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t("files.searchPlaceholder")}
          aria-label={t("files.search")}
          className="placeholder:text-muted-foreground min-w-0 flex-1 bg-transparent px-1.5 py-1 outline-none"
        />
        {toggles.map(({ on, set, label, Icon }) => (
          <Button key={label} size="icon-xs" variant="ghost" className={cn(on && "bg-accent text-accent-foreground")} aria-pressed={on} aria-label={label} title={label} onClick={() => set(!on)}>
            <Icon />
          </Button>
        ))}
        <Button size="icon-xs" variant="ghost" aria-label={t("palette.close")} title={t("palette.close")} onClick={onClose}>
          <XIcon />
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto py-1">
        {busy && <Spinner className="mx-3 my-2" />}
        {typeof found === "string" && <p className="text-destructive px-3 py-2 text-xs">{found}</p>}
        {typeof found === "object" && found.files?.length === 0 && found.matches?.length === 0 && <p className="text-muted-foreground px-3 py-2 text-xs">{t("files.noResults")}</p>}
        {typeof found === "object" && found.files && found.files.length > 0 && (
          <>
            <h3 className="text-muted-foreground px-3 pt-1 text-xs font-medium">{t("files.fileNames")}</h3>
            {found.files.map((p) => (
              <button key={p} type="button" className={row} title={p} onClick={() => onPick(p)}>
                <FileIcon className="text-muted-foreground size-3.5 shrink-0 self-center" />
                <span className="min-w-0 truncate">{p}</span>
              </button>
            ))}
          </>
        )}
        {byFile.map(([path, ms]) => (
          <Fragment key={path}>
            <h3 className="text-muted-foreground mt-1 truncate px-3 pt-1 text-xs font-medium" title={path}>
              {path}
            </h3>
            {ms.map((m) => (
              <button key={m.line} type="button" className={cn(row, "font-mono text-xs")} onClick={() => onPick(path, { line: m.line, column: m.column, length: m.matchEnd - m.matchStart })}>
                <span className="text-muted-foreground w-8 shrink-0 text-right tabular-nums">{m.line}</span>
                <span className="min-w-0 truncate">
                  {m.text.slice(0, m.matchStart)}
                  <mark className="bg-yellow-300/60 text-inherit dark:bg-yellow-500/40">{m.text.slice(m.matchStart, m.matchEnd)}</mark>
                  {m.text.slice(m.matchEnd)}
                </span>
              </button>
            ))}
          </Fragment>
        ))}
        {typeof found === "object" && found.truncated && <p className="text-muted-foreground px-3 py-2 text-xs">{t("files.resultsTruncated")}</p>}
      </div>
    </section>
  );
}
