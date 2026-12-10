import { BotIcon, HandIcon, Undo2Icon, XIcon } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { type TerminalShare, TerminalHolder } from "@/gen/inaba/v1/host_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** What a thread's driver does to its shell handed to the thread's agent; the host's calls for the shell. */
export type ShareActions = {
  /** Takes it back from the agent, keeping it shared. */
  hold: () => Promise<unknown>;
  /** Gives it back to the thread's agent. */
  giveBack: () => Promise<unknown>;
  stop: () => Promise<unknown>;
};

/** Who has a terminal, for its banner: its agent acting, its agent between turns, or the person who took it back. */
export function shareMode(share: TerminalShare | undefined): "agent" | "idle" | "person" | undefined {
  if (!share?.threadId) return undefined;
  return share.holder === TerminalHolder.PERSON ? "person" : share.holder === TerminalHolder.AGENT ? "agent" : "idle";
}

/** Over a terminal shared with an agent: who has it, what the agent last did, and, for one who may, taking it back. */
export function ShareBanner({ share, actions }: { share: TerminalShare | undefined; actions?: ShareActions }) {
  const { t } = useI18n();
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
      <span className="min-w-0">{t(mode === "person" ? "termShare.youHaveIt" : mode === "agent" ? "termShare.agentHas" : "termShare.sharedWith", { thread })}</span>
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
