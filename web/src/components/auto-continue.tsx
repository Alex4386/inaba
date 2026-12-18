import { useEffect, useMemo, useState } from "react";
import { onHost } from "@/api";
import { Picker } from "@/components/picker";
import { Row } from "@/components/section-dialog";
import { Spinner } from "@/components/ui/spinner";
import { type AutoContinues, ThreadService } from "@/gen/inaba/v1/host_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** The waits offered, in minutes. */
const waits = [1, 5, 10, 15, 30, 60];

/**
 * Whether a turn that ends offering suggestions sends the first one by itself after a wait, and how long, at one level:
 * the host's, a project's or a thread's, as AutoResume is. A project or thread may follow the level below, its wait too.
 */
export function AutoContinue({ hostId, level, disabled }: { hostId: string; level: { projectId?: string; threadId?: string }; disabled?: boolean }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, ThreadService), [hostId]);
  // null when it could not be read.
  const [all, setAll] = useState<AutoContinues | null>();
  useEffect(() => {
    client.getAutoContinue({}).then(setAll, () => setAll(null));
  }, [client]);
  if (all === undefined) return <Spinner />;
  if (all === null) return null;
  const own = level.threadId ? all.threads[level.threadId] : level.projectId ? all.projects[level.projectId] : all.host;
  const inherits = !!(level.threadId || level.projectId);
  const value = own === undefined ? (inherits ? "inherit" : "off") : own.on ? "on" : "off";
  const wait = own?.waitMinutes ?? 0;
  const set = (on: boolean | undefined, waitMinutes: number) =>
    void client.setAutoContinue({ ...level, setting: on === undefined ? undefined : { on, waitMinutes } }).then(setAll, showError);
  return (
    <>
      <Row title={t("autoContinue.title")} description={t("autoContinue.help")}>
        <Picker
          label={t("autoContinue.title")}
          value={value}
          disabled={disabled}
          onChange={(v) => set(v === "inherit" ? undefined : v === "on", wait)}
          options={[
            ...(inherits ? [{ value: "inherit", label: level.threadId ? t("reach.inherit") : t("autoResume.followHost") }] : []),
            { value: "on", label: t("profile.on") },
            { value: "off", label: t("profile.off") },
          ]}
        />
      </Row>
      <Row title={t("autoContinue.wait")} description={t("autoContinue.waitHelp")}>
        <Picker
          label={t("autoContinue.wait")}
          // The host's own 0 is the default, ten minutes.
          value={String(wait || (inherits ? 0 : 10))}
          // A wait is kept with the level's own setting: one that follows the level below follows its wait too.
          disabled={disabled || (inherits && own === undefined)}
          onChange={(v) => set(own?.on ?? false, Number(v))}
          options={[
            ...(inherits ? [{ value: "0", label: t("autoContinue.waitFollow") }] : []),
            ...[...new Set([...waits, wait])]
              .filter((m) => m > 0)
              .sort((a, b) => a - b)
              .map((m) => ({ value: String(m), label: t("autoContinue.minutes", { count: String(m) }) })),
          ]}
        />
      </Row>
    </>
  );
}
