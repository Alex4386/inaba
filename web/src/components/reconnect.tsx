import { RotateCwIcon, UnplugIcon } from "lucide-react";
import { useCallback, useState } from "react";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import { useI18n } from "@/lib/i18n";

/** How long a stream may stay quiet before it is taken for dead: its host sends something every few seconds. */
export const STALL_MS = 15_000;

/**
 * One try at a stream, cut when it goes quiet: a connection that died without saying so, as one through a
 * flaky network does, throws instead of hanging, and the stream's loop opens it again. heard marks it alive;
 * stop ends the watch once the try is over.
 */
export function stallGuard(outer: AbortSignal) {
  const ctl = new AbortController();
  let last = Date.now();
  const cut = () => ctl.abort();
  outer.addEventListener("abort", cut);
  const timer = setInterval(() => Date.now() - last > STALL_MS && ctl.abort(), 1000);
  return {
    signal: ctl.signal,
    heard: () => (last = Date.now()),
    stop: () => {
      clearInterval(timer);
      outer.removeEventListener("abort", cut);
    },
  };
}

/**
 * A live picture's stream that broke or went quiet: it is opened again by itself, and meanwhile one is told
 * it is down and can try again at once. attempt goes in the stream's effect, so reconnect starts it over.
 */
export function useReconnect() {
  const [attempt, setAttempt] = useState(0);
  const [dropped, setDropped] = useState(false);
  // Trying again keeps the card up, its button busy, until the stream says how it went: hiding it at once only to
  // show it again when the try fails made it flicker.
  const [trying, setTrying] = useState(false);
  const settled = useCallback((down: boolean) => {
    setDropped(down);
    setTrying(false);
  }, []);
  const reconnect = () => {
    setTrying(true);
    setAttempt((a) => a + 1);
  };
  return { attempt, dropped, setDropped: settled, reconnect, trying };
}

/** Over the picture: the stream is down, and a button that tries again now. */
export function ReconnectCard({ onReconnect, trying }: { onReconnect: () => void; trying?: boolean }) {
  const { t } = useI18n();
  return (
    <div className="absolute inset-0 z-20 flex items-center justify-center bg-black/30 p-4">
      <div role="alert" className="bg-popover text-popover-foreground grid max-w-xs justify-items-center gap-3 rounded-xl border p-4 text-center shadow-lg">
        <UnplugIcon className="text-muted-foreground size-5" />
        <p className="text-sm">{t("stream.dropped")}</p>
        <Button size="sm" disabled={trying} onClick={onReconnect}>
          {trying ? <Spinner data-icon="inline-start" /> : <RotateCwIcon data-icon="inline-start" />}
          {t("stream.reconnect")}
        </Button>
      </div>
    </div>
  );
}
