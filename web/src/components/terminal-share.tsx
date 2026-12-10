import { Code, ConnectError } from "@connectrpc/connect";
import { BotIcon, EyeIcon, HandIcon, SquareTerminalIcon, Undo2Icon, XIcon } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { useLocation } from "wouter";
import type { HostLink } from "@/api";
import { Picker } from "@/components/picker";
import { usePeople } from "@/components/presence";
import { threadName } from "@/components/project-tree";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Spinner } from "@/components/ui/spinner";
import { type TerminalShare, TerminalHolder, type Thread, ThreadMode } from "@/gen/inaba/v1/host_pb";
import type { HostTerminal } from "@/gen/inaba/v1/terminal_pb";
import { errorText, showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { poll } from "@/lib/poll";
import { terminalFontSize } from "@/lib/settings";
import { type TerminalIO, TerminalView } from "@/Terminal";

/** What a shared terminal's owner does to its share; the host's calls for a host terminal or a thread's shell. */
export type ShareActions = {
  /** Takes it back from the agent, keeping it shared. */
  hold: () => Promise<unknown>;
  /** Gives it back to the agent it is shared with. */
  giveBack: () => Promise<unknown>;
  stop: () => Promise<unknown>;
};

/** Who has a terminal, for its banner: its agent acting, its agent between turns, or the person who took it back. */
export function shareMode(share: TerminalShare | undefined): "agent" | "idle" | "person" | undefined {
  if (!share?.threadId) return undefined;
  return share.holder === TerminalHolder.PERSON ? "person" : share.holder === TerminalHolder.AGENT ? "agent" : "idle";
}

// What a watch window has around the terminal: its header and the view's padding.
const WATCH_HEADER = 44;
const WATCH_PADDING = 16;

/**
 * The size of a window showing a terminal of cols by rows whole at the terminal font size, in CSS pixels, no
 * larger than the screen: a monospace cell is about 0.6 of the font size wide and 1.2 high.
 */
export function watchWindowSize(cols: number, rows: number, fontSize: number, screen: { width: number; height: number }) {
  const width = Math.ceil(cols * fontSize * 0.6) + WATCH_PADDING;
  const height = Math.ceil(rows * fontSize * 1.2) + WATCH_PADDING + WATCH_HEADER;
  return { width: Math.min(width, screen.width), height: Math.min(height, screen.height) };
}

/** Opens a window watching someone's host terminal shared with thread, the shape its owner sees it. */
export function openWatchWindow(hostId: string, term: HostTerminal, threadId: string) {
  const { width, height } = watchWindowSize(term.cols || 80, term.rows || 24, terminalFontSize(), { width: screen.availWidth, height: screen.availHeight });
  const url = `${import.meta.env.BASE_URL.replace(/\/$/, "")}/hosts/${hostId}/terminals/${term.id}?watch=${encodeURIComponent(threadId)}`;
  window.open(url, `inaba-watch-${term.id}`, `popup,width=${width},height=${height}`);
}

/** Over a terminal shared with an agent: who has it, what the agent last did, and, for one who may, taking it back. */
export function ShareBanner({ hostId, share, actions }: { hostId: string; share: TerminalShare | undefined; actions?: ShareActions }) {
  const { t } = useI18n();
  const [, navigate] = useLocation();
  const [busy, setBusy] = useState(false);
  const mode = shareMode(share);
  if (!mode || !share) return null;
  const run = (act: () => Promise<unknown>) => {
    setBusy(true);
    void act()
      .catch(showError)
      .finally(() => setBusy(false));
  };
  const thread = share.threadTitle || t("termShare.thisThread");
  return (
    <div role="status" className="bg-primary/10 text-foreground flex min-h-9 shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-b px-2 py-1 text-xs">
      {mode === "person" ? <HandIcon className="size-3.5 shrink-0" /> : <BotIcon className="size-3.5 shrink-0" />}
      {/* The thread it is shared with is a way to it. */}
      <button type="button" className="min-w-0 text-left underline-offset-2 hover:underline" onClick={() => navigate(`/hosts/${hostId}/threads/${share.threadId}`)}>
        {t(mode === "person" ? "termShare.youHaveIt" : mode === "agent" ? "termShare.agentHas" : "termShare.sharedWith", { thread })}
      </button>
      {mode !== "person" && share.agentAction && <code className="text-muted-foreground min-w-0 truncate font-mono">{share.agentAction}</code>}
      {actions && (
        <span className="ml-auto flex shrink-0 gap-1">
          {mode === "person" ? (
            <Button size="xs" variant="outline" disabled={busy} onClick={() => run(actions.giveBack)}>
              <Undo2Icon data-icon="inline-start" />
              {t("termShare.giveBack")}
            </Button>
          ) : (
            <Button size="xs" variant="outline" disabled={busy} onClick={() => run(actions.hold)}>
              <HandIcon data-icon="inline-start" />
              {t("termShare.takeBack")}
            </Button>
          )}
          <Button size="xs" variant="ghost" disabled={busy} onClick={() => run(actions.stop)}>
            <XIcon data-icon="inline-start" />
            {t("termShare.stop")}
          </Button>
        </span>
      )}
    </div>
  );
}

/** How many of a host's threads are offered to share with, the latest first. */
const MAX_THREADS = 50;

/**
 * Picks a thread on the host to share a terminal with: one whose agent holds a conversation, as the tools are
 * its. One someone else drives is refused by the host, which says so.
 */
export function ShareWithThreadDialog({ link, except, onShare, onClose }: { link: HostLink; /** A thread not to offer, as the shell's own. */ except?: string; onShare: (threadId: string) => Promise<unknown>; onClose: () => void }) {
  const { t } = useI18n();
  const [threads, setThreads] = useState<Thread[]>();
  const [error, setError] = useState("");
  const [picked, setPicked] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    link.threads.listThreads({}).then(
      (r) => {
        // shortcut: the latest threads only, in a plain list, as the send dialog offers them.
        const latest = r.threads
          .filter((x) => !x.labels.archived && x.mode === ThreadMode.STRUCTURED && x.id !== except)
          .sort((a, b) => Number((b.updatedAt?.seconds ?? 0n) - (a.updatedAt?.seconds ?? 0n)))
          .slice(0, MAX_THREADS);
        setThreads(latest);
        setPicked(latest[0]?.id ?? "");
      },
      (e) => setError(errorText(e)),
    );
  }, [link, except]);
  const share = () => {
    if (!picked || busy) return;
    setBusy(true);
    onShare(picked)
      .then(onClose, showError)
      .finally(() => setBusy(false));
  };
  return (
    <Dialog open onOpenChange={(open) => !open && !busy && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("termShare.pickTitle")}</DialogTitle>
          <DialogDescription>{t("termShare.pickHelp")}</DialogDescription>
        </DialogHeader>
        {error ? (
          <p className="text-destructive text-sm">{error}</p>
        ) : !threads ? (
          <Spinner className="mx-auto my-2" />
        ) : threads.length === 0 ? (
          <p className="text-muted-foreground text-sm">{t("termShare.noThreads")}</p>
        ) : (
          <Picker value={picked} onChange={setPicked} options={threads.map((x) => ({ value: x.id, label: threadName(x) }))} label={t("termShare.pickTitle")} disabled={busy} className="w-full" />
        )}
        <DialogFooter>
          <Button variant="outline" disabled={busy} onClick={onClose}>
            {t("send.cancel")}
          </Button>
          <Button disabled={busy || !picked} onClick={share}>
            {busy && <Spinner data-icon="inline-start" />}
            {t("termShare.share")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** A host's terminal shared with the thread, and whether it is the caller's own. */
type Shared = { term: HostTerminal; mine: boolean };

/**
 * The host terminals shared with the thread's agent. They are their owners' own windows, outside the thread's
 * docks, so the thread says they are there: their owner opens or stops one, anyone else watches it.
 */
export function SharedTerminals({ link, threadId }: { link: HostLink; threadId: string }) {
  const { t } = useI18n();
  const [, navigate] = useLocation();
  const people = usePeople();
  const [shared, setShared] = useState<Shared[]>([]);
  useEffect(() => {
    setShared([]);
    // A host without the terminal module, or from before sharing, lists none for the thread.
    return poll(
      () =>
        Promise.all([link.hostTerminals.listHostTerminals({ threadId }), link.hostTerminals.listHostTerminals({}).catch(() => ({ terminals: [] }))]).then(
          ([withThread, own]) => setShared(withThread.terminals.map((term) => ({ term, mine: own.terminals.some((x) => x.id === term.id) }))),
          () => setShared([]),
        ),
      10_000,
    );
  }, [link, threadId]);
  if (shared.length === 0) return null;
  return (
    <div className="flex flex-col gap-1 border-b px-3 py-1.5">
      {shared.map(({ term, mine }) => {
        const name = term.name || term.title || term.cwd;
        const owner = people.find((p) => p.userId === term.share?.ownerId)?.name;
        return (
          <div key={term.id} className="flex min-w-0 items-center gap-2 text-xs">
            <SquareTerminalIcon className="text-muted-foreground size-3.5 shrink-0" />
            <span className="min-w-0 flex-1 truncate">
              {mine ? t("termShare.yourShared", { name }) : owner ? t("termShare.theirShared", { owner, name }) : t("termShare.someoneShared", { name })}
            </span>
            {mine ? (
              <>
                <Button size="xs" variant="outline" onClick={() => navigate(`/hosts/${link.hostId}/terminals/${term.id}`)}>
                  {t("termShare.open")}
                </Button>
                <Button
                  size="xs"
                  variant="ghost"
                  onClick={() =>
                    link.hostTerminals
                      .shareHostTerminal({ id: term.id })
                      .then(() => setShared((all) => all.filter((x) => x.term.id !== term.id)), showError)
                  }
                >
                  {t("termShare.stop")}
                </Button>
              </>
            ) : (
              <Button size="xs" variant="outline" onClick={() => openWatchWindow(link.hostId, term, threadId)}>
                <EyeIcon data-icon="inline-start" />
                {t("termShare.watch")}
              </Button>
            )}
          </div>
        );
      })}
    </div>
  );
}

/**
 * Someone's host terminal shared with a thread, watched in a window of its own: at its owner's size, never typed
 * into or resized, until they stop sharing it.
 */
export function WatchTerminalPage({ link, id, threadId }: { link: HostLink; id: string; threadId: string }) {
  const { t } = useI18n();
  const [term, setTerm] = useState<HostTerminal>();
  const [ended, setEnded] = useState(false);
  const [share, setShare] = useState<TerminalShare>();
  useEffect(() => {
    link.hostTerminals.listHostTerminals({ threadId }).then((r) => setTerm(r.terminals.find((x) => x.id === id)), showError);
  }, [link, id, threadId]);
  const io = useMemo<TerminalIO>(
    () => ({
      // Not found once it is no longer shared (or gone): the stream ends, so the window says so rather than retrying.
      attach: async function* (_size, signal) {
        try {
          yield* link.hostTerminals.attachHostTerminal({ id }, { signal });
        } catch (e) {
          if (ConnectError.from(e).code !== Code.NotFound) throw e;
        }
      },
      write: async () => {},
      resize: async () => {},
    }),
    [link, id],
  );
  const name = term ? term.name || term.title || term.cwd : "";
  useEffect(() => {
    document.title = name ? `${name} · ${t("termShare.watching")}` : t("termShare.watching");
  }, [name, t]);
  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex h-11 shrink-0 items-center gap-2 border-b px-3 text-sm">
        <EyeIcon className="text-muted-foreground size-4 shrink-0" />
        <span className="min-w-0 truncate font-medium">{name}</span>
        <span className="text-muted-foreground ml-auto shrink-0 text-xs">{t("termShare.watching")}</span>
      </header>
      <ShareBanner hostId={link.hostId} share={share} />
      {ended ? (
        <p className="text-muted-foreground p-6 text-sm">{t("termShare.ended")}</p>
      ) : (
        <TerminalView link={link} io={io} driving={false} onShare={setShare} onExit={() => setEnded(true)} />
      )}
    </div>
  );
}
