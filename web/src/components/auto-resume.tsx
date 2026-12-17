import { useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { Picker } from "@/components/picker";
import { Row } from "@/components/section-dialog";
import { Spinner } from "@/components/ui/spinner";
import { type AutoResumes, ThreadService } from "@/gen/inaba/v1/host_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/**
 * Whether a turn the agent's usage limit stopped goes on by itself once the limit resets, at one level: the host's,
 * a project's or a thread's. A project or thread may follow the level below, which the host resolves.
 */
export function AutoResume({ hostId, level, disabled }: { hostId: string; level: { projectId?: string; threadId?: string }; disabled?: boolean }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, ThreadService), [hostId]);
  // null when it could not be read.
  const [all, setAll] = useState<AutoResumes | null>();
  useEffect(() => {
    client.getAutoResume({}).then(setAll, () => setAll(null));
  }, [client]);
  if (all === undefined) return <Spinner />;
  if (all === null) return null;
  const own = level.threadId ? all.threads[level.threadId] : level.projectId ? all.projects[level.projectId] : all.host;
  const inherits = !!(level.threadId || level.projectId);
  const value = own === undefined ? (inherits ? "inherit" : "off") : own ? "on" : "off";
  return (
    <Row title={t("autoResume.title")} description={t("autoResume.help")}>
      <Picker
        label={t("autoResume.title")}
        value={value}
        disabled={disabled}
        onChange={(v) => void client.setAutoResume({ ...level, on: v === "inherit" ? undefined : v === "on" }).then(setAll, showError)}
        options={[
          ...(inherits ? [{ value: "inherit", label: level.threadId ? t("reach.inherit") : t("autoResume.followHost") }] : []),
          { value: "on", label: t("profile.on") },
          { value: "off", label: t("profile.off") },
        ]}
      />
    </Row>
  );
}
