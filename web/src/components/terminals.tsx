import { Code, ConnectError } from "@connectrpc/connect";
import { pageTitle, useHead } from "@/lib/head";
import { BotIcon, ChevronRightIcon, MoreHorizontalIcon, PencilIcon, PlusIcon, SquareTerminalIcon, Trash2Icon, UndoIcon, XIcon } from "lucide-react";
import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from "react";
import { toast } from "sonner";
import type { HostLink } from "@/api";
import { ConfirmDialog, RenameDialog } from "@/components/dialogs";
import { CLIENT, usePresent, WatchingBanner } from "@/components/presence";
import { Badge } from "@/components/reui/badge";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { SidebarGroup, SidebarGroupAction, SidebarGroupLabel, SidebarMenu, SidebarMenuAction, SidebarMenuButton, SidebarMenuItem, useSidebar } from "@/components/ui/sidebar";
import { Spinner } from "@/components/ui/spinner";
import type { HostTerminal } from "@/gen/inaba/v1/terminal_pb";
import { errorText, showError, unreachable } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { poll } from "@/lib/poll";
import { cn } from "@/lib/utils";
import { type TerminalIO, TerminalView } from "@/Terminal";
import { PageHeader } from "@/components/page-header";
import { type ShareActions, ShareBanner, ShareWithThreadDialog } from "@/components/terminal-share";
import type { TerminalShare } from "@/gen/inaba/v1/host_pb";

type Listing = { terminals?: HostTerminal[]; error: "off" | string; askedAt: number };
type Shared = { now: Listing; subs: Set<() => void>; load: () => Promise<void>; stop?: () => void };
// The sidebar and the open terminal's page show the same host's terminals; one poll serves both.
const listings = new WeakMap<HostLink, Shared>();

/** The host's terminals, shared by everyone showing them; a host without the terminal module answers Unimplemented, which reads as "off". */
export function terminalListing(link: HostLink) {
  let shared = listings.get(link);
  if (shared) return shared;
  const it: Shared = {
    now: { error: "", askedAt: 0 },
    subs: new Set(),
    load: () => {
      const at = performance.now();
      return link.hostTerminals
        .listHostTerminals({})
        .then(
          (r) => ({ terminals: r.terminals, error: "" }),
          // The host being away is said once, beside its name; here the last list stays as it was.
          (e) => ({ terminals: it.now.terminals, error: ConnectError.from(e).code === Code.Unimplemented ? "off" : unreachable(e) ? "" : errorText(e) }),
        )
        .then((next) => {
          // A slower, older answer must not undo a newer one.
          if (at < it.now.askedAt) return;
          it.now = { ...next, askedAt: at };
          it.subs.forEach((f) => f());
        });
    },
  };
  listings.set(link, (shared = it));
  return shared;
}

function useTerminals(link: HostLink) {
  const shared = terminalListing(link);
  // Titles change as people work in them (cd, ssh), and names as they are set, so the list follows while anyone shows it.
  const subscribe = useCallback(
    (notify: () => void) => {
      shared.subs.add(notify);
      if (shared.subs.size === 1) shared.stop = poll(shared.load, 3_000);
      return () => {
        shared.subs.delete(notify);
        if (shared.subs.size === 0) shared.stop?.();
      };
    },
    [shared],
  );
  return { ...useSyncExternalStore(subscribe, () => shared.now), load: shared.load };
}

/** What a terminal is called: the name someone gave it, else the title its shell set, else its folder. */
const terminalName = (term: HostTerminal, title = term.title) => term.name || title || term.cwd;

/** What a host terminal's owner does to its share with an agent. */
export function hostTerminalShare(link: HostLink, id: string, threadId: string, then: () => unknown): ShareActions & { share: (threadId: string) => Promise<unknown> } {
  const call = (req: { threadId?: string; hold?: boolean }) => link.hostTerminals.shareHostTerminal({ id, ...req }).then(then);
  return { share: (to) => call({ threadId: to }), hold: () => call({ hold: true }), giveBack: () => call({ threadId }), stop: () => call({}) };
}

/** Asks before ending a terminal whose shell still runs; an exited one closes at once. */
function useClose(link: HostLink, onClosed: () => void) {
  const { t } = useI18n();
  const [asking, setAsking] = useState<HostTerminal>();
  const close = (id: string) => link.hostTerminals.closeHostTerminal({ id }).then(onClosed, showError);
  const dialog = (
    <ConfirmDialog
      open={asking !== undefined}
      onClose={() => setAsking(undefined)}
      title={t("terminals.closeTitle")}
      description={t("terminals.closeHelp")}
      cancel={t("terminals.keep")}
      confirm={t("terminals.close")}
      destructive
      onConfirm={() => asking && close(asking.id).finally(() => setAsking(undefined))}
    />
  );
  return { ask: (term: HostTerminal) => (term.exited ? void close(term.id) : setAsking(term)), dialog };
}

/** The host's terminals in the sidebar, under a heading that folds them, each by the title its shell set. */
export function TerminalTree({ link, selected, onOpen }: { link: HostLink; selected?: string; onOpen: (id: string) => void }) {
  const { t } = useI18n();
  const { setOpenMobile } = useSidebar();
  const { terminals, error, load } = useTerminals(link);
  const [open, setOpen] = useState(true);
  const [opening, setOpening] = useState(false);
  const [renaming, setRenaming] = useState<HostTerminal>();
  const [sharing, setSharing] = useState<HostTerminal>();
  const { ask, dialog } = useClose(link, () => void load());
  const rename = (id: string, name: string) => link.hostTerminals.renameHostTerminal({ id, name }).then(() => load());
  if (error === "off") return null;
  const start = () => {
    if (opening) return;
    setOpening(true);
    link.hostTerminals
      .openHostTerminal({})
      .then((term) => {
        setOpenMobile(false);
        setOpen(true);
        void load();
        onOpen(term.id);
      }, showError)
      .finally(() => setOpening(false));
  };
  return (
    <SidebarGroup>
      <SidebarGroupLabel render={<button type="button" onClick={() => setOpen((o) => !o)} />} className="gap-1">
        <ChevronRightIcon className={cn("size-3.5 transition-transform", open && "rotate-90")} />
        {t("terminals.title")}
      </SidebarGroupLabel>
      <SidebarGroupAction title={t("terminals.new")} onClick={start} disabled={opening}>
        {opening ? <Spinner /> : <PlusIcon />}
        <span className="sr-only">{t("terminals.new")}</span>
      </SidebarGroupAction>
      {open && (
        <SidebarMenu>
          {error && <li className="text-destructive px-2 py-1 text-xs">{error}</li>}
          {terminals?.map((term) => (
            <SidebarMenuItem key={term.id}>
              <SidebarMenuButton
                tooltip={terminalName(term)}
                isActive={term.id === selected}
                onClick={() => {
                  setOpenMobile(false);
                  onOpen(term.id);
                }}
              >
                <SquareTerminalIcon />
                <span className={cn("truncate", term.exited && "text-muted-foreground")}>{terminalName(term)}</span>
                {/* Shared with a thread's agent. */}
                {term.share && <BotIcon className="text-muted-foreground ml-auto size-3.5! shrink-0" aria-label={t("termShare.shared")} />}
              </SidebarMenuButton>
              <DropdownMenu>
                <DropdownMenuTrigger render={<SidebarMenuAction showOnHover className="aria-expanded:bg-muted" />}>
                  <MoreHorizontalIcon />
                  <span className="sr-only">{t("terminals.more", { name: terminalName(term) })}</span>
                </DropdownMenuTrigger>
                <DropdownMenuContent className="w-auto whitespace-nowrap" side="right" align="start">
                  <DropdownMenuItem onClick={() => setRenaming(term)}>
                    <PencilIcon />
                    {t("terminals.rename")}
                  </DropdownMenuItem>
                  {term.name && (
                    <DropdownMenuItem onClick={() => rename(term.id, "").catch(showError)}>
                      <UndoIcon />
                      {t("terminals.useShellTitle")}
                    </DropdownMenuItem>
                  )}
                  {!term.exited && (
                    <DropdownMenuItem onClick={() => setSharing(term)}>
                      <BotIcon />
                      {t("termShare.shareWith")}
                    </DropdownMenuItem>
                  )}
                  {term.share && (
                    <DropdownMenuItem onClick={() => void hostTerminalShare(link, term.id, "", load).stop().catch(showError)}>
                      <XIcon />
                      {t("termShare.stop")}
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuSeparator />
                  <DropdownMenuItem variant="destructive" onClick={() => ask(term)}>
                    <Trash2Icon />
                    {t("terminals.close")}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </SidebarMenuItem>
          ))}
        </SidebarMenu>
      )}
      <RenameDialog
        open={renaming !== undefined}
        onClose={() => setRenaming(undefined)}
        title={t("terminals.renameTitle")}
        name={renaming ? terminalName(renaming) : ""}
        onRename={(name) => rename(renaming!.id, name)}
      />
      {sharing && <ShareWithThreadDialog link={link} onShare={(to) => hostTerminalShare(link, sharing.id, to, load).share(to)} onClose={() => setSharing(undefined)} />}
      {dialog}
    </SidebarGroup>
  );
}

/** One terminal filling the main area. Leaving it leaves the shell running; coming back attaches again and replays recent output. */
export function HostTerminalPage({ link, id, onClosed, stealth }: { link: HostLink; id: string; onClosed: () => void; /** Never takes a free seat by itself. */ stealth?: boolean }) {
  const { t } = useI18n();
  // One browser tab types and sizes the terminal, as a thread's driver does; every other tab watches.
  const { clients, seat, take, refresh } = usePresent();
  // Answers asked before this terminal opened are the last place's, which the page above has not reset yet.
  const openedAt = useMemo(() => performance.now(), [id]);
  // A tab taking the seat tells this browser's other tabs at once, so the one that lost it stops typing now, not at its next beat.
  // shortcut: a tab in another browser still learns at its next beat, up to 10 s; the host checks only the account, which is the terminal's owner's in every tab.
  useEffect(() => {
    if (typeof BroadcastChannel === "undefined") return;
    const channel = new BroadcastChannel("inaba.seat");
    channel.onmessage = (e: MessageEvent<string>) => e.data === id && refresh();
    return () => channel.close();
  }, [id, refresh]);
  // Not before the server has answered for this terminal: a duplicated tab learns its own id only then.
  const driver = seat?.driver || undefined;
  const driving = seat !== undefined && driver === CLIENT;
  // The seat may yet come to this tab by itself (no answer for this terminal yet, or a free one with nobody else on it), so
  // keys typed now are held for it; someone else driving, or others watching a free seat, means this tab only watches.
  const pending = !stealth && !driving && (!seat || seat.sentAt < openedAt || (!seat.driver && !clients?.length));
  // A free seat goes by itself only to a tab alone on the terminal; with others watching, the first to ask gets it.
  useEffect(() => {
    if (!stealth && seat && seat.sentAt >= openedAt && clients && !seat.driver && clients.length === 0) void take("");
  }, [seat, clients, stealth, take, openedAt]);
  const askToTake = () =>
    take(driver ?? "").then((s) => {
      if (s && s.driver !== CLIENT) toast.error(t("drive.denied"));
      else if (s && typeof BroadcastChannel !== "undefined") {
        const channel = new BroadcastChannel("inaba.seat");
        channel.postMessage(id);
        channel.close();
      }
    });
  const { terminals, error, askedAt, load } = useTerminals(link);
  const term = terminals?.find((x) => x.id === id);
  // A list from before this id was opened may not have it yet; only one asked for since says it is gone.
  const gone = terminals !== undefined && !term && askedAt >= openedAt;
  // Live from the terminal itself, ahead of the listing; reset when another terminal opens.
  const [live, setLive] = useState<{ id: string; title: string }>();
  const liveTitle = (live?.id === id && live.title) || undefined;
  const title = term ? terminalName(term, liveTitle || term.title) : liveTitle;
  useHead(pageTitle(title, t("terminals.title")));
  const { ask, dialog } = useClose(link, onClosed);
  // Whether it is shared with an agent, as its stream says; unset for a host from before sharing.
  const [share, setShare] = useState<TerminalShare>();
  const [sharing, setSharing] = useState(false);
  const shareActions = hostTerminalShare(link, id, share?.threadId ?? "", () => void load());
  const io = useMemo<TerminalIO>(
    () => ({
      attach: (size, signal) => link.hostTerminals.attachHostTerminal({ id, ...size }, { signal }),
      write: (data) => link.hostTerminals.writeHostTerminal({ id, data }),
      resize: (size) => link.hostTerminals.resizeHostTerminal({ id, ...size }),
    }),
    [link, id],
  );
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      {/* Only the owner's own tabs share a terminal's seat, so it is always theirs to take. */}
      {seat && !driving && term && <WatchingBanner driver={driver} onTake={askToTake} />}
      <PageHeader>
        <SquareTerminalIcon className="text-muted-foreground size-4 shrink-0" />
        <h1 className="min-w-0 truncate text-sm font-medium" title={term?.cwd}>
          {title}
        </h1>
        {term?.exited && (
          <Badge size="sm" variant="outline">
            {t("terminals.exited")}
          </Badge>
        )}
        <div className="ml-auto flex shrink-0 items-center gap-2">
          {share && term && !term.exited && (
            <Button size="sm" variant="ghost" onClick={() => setSharing(true)}>
              <BotIcon data-icon="inline-start" />
              {t("termShare.shareWith")}
            </Button>
          )}
          {/* Who else has this terminal open. */}
          {term && (
            <Button size="icon-sm" variant="ghost" aria-label={t("terminals.close")} title={t("terminals.close")} disabled={!driving} onClick={() => ask(term)}>
              <XIcon />
            </Button>
          )}
        </div>
      </PageHeader>
      {/* The terminal attaches by its id at once; the list only names it, and says when it is gone. */}
      {error === "off" || gone ? (
        <p className="text-muted-foreground p-6 text-sm">{error === "off" ? t("terminals.moduleOff") : t("terminals.notFound")}</p>
      ) : (
        <>
          <ShareBanner hostId={link.hostId} share={share} actions={shareActions} />
          <TerminalView key={id} link={link} io={io} driving={driving} pending={pending} onExit={() => (setShare(undefined), void load())} onTitle={(t) => setLive({ id, title: t })} onShare={setShare} />
        </>
      )}
      {sharing && <ShareWithThreadDialog link={link} onShare={shareActions.share} onClose={() => setSharing(false)} />}
      {dialog}
    </div>
  );
}
