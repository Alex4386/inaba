import { DownloadIcon, XIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { onHost } from "@/api";
import { Alert, AlertAction, AlertDescription } from "@/components/reui/alert";
import { Button } from "@/components/ui/button";
import { SystemService, type UpdateCheck } from "@/gen/inaba/v1/host_pb";
import type { Host } from "@/gen/inaba/v1/server_pb";
import { showError } from "@/lib/errors";
import { poll } from "@/lib/poll";
import { useI18n } from "@/lib/i18n";

/** The host checks at most hourly, so asking it more often tells nothing new. */
const every = 60 * 60 * 1000;

/**
 * Tells someone who may update the host that its automatic check found a newer build. Closing it
 * ignores that version for their account, here and in Yoke, until a newer one comes.
 */
export function UpdateBanner({ host, onOpen }: { host: Host; onOpen: () => void }) {
  const { t } = useI18n();
  const [check, setCheck] = useState<UpdateCheck>();
  useEffect(() => {
    setCheck(undefined);
    // Only those who may update are told (host.removable is the same permission); a host too
    // old to check by itself answers Unimplemented, and so tells nothing.
    if (!host.removable || !host.online) return;
    return poll(() => onHost(host.id, SystemService).getUpdateCheck({}).then(setCheck), every);
  }, [host.id, host.removable, host.online]);
  if (!check?.tell) return null;
  const ignore = () => {
    setCheck(undefined);
    onHost(host.id, SystemService).ignoreUpdate({ version: check.latest }).catch(showError);
  };
  return (
    <Alert variant="info" className="shrink-0 rounded-none border-x-0 border-t-0">
      <DownloadIcon />
      <AlertDescription className="text-foreground">{t("update.available", { name: host.name, version: check.latest })}</AlertDescription>
      <AlertAction>
        <Button size="sm" variant="outline" onClick={onOpen}>
          {t("hostAbout.upgrade")}
        </Button>
        <Button size="icon-sm" variant="ghost" aria-label={t("update.ignore")} title={t("update.ignore")} onClick={ignore}>
          <XIcon />
        </Button>
      </AlertAction>
    </Alert>
  );
}
