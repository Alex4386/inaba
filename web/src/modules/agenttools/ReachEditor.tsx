import { create } from "@bufbuild/protobuf";
import { useEffect, useMemo, useState } from "react";
import { agentReach, hosts as hostsApi, onHost } from "@/api";
import { Picker } from "@/components/picker";
import { Card, Row } from "@/components/section-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { type Project, ProjectService } from "@/gen/inaba/v1/host_pb";
import { type AgentReach, AgentReachSchema, type AgentReaches, type Host, ReachTargetSchema } from "@/gen/inaba/v1/server_pb";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";

/** Which level of a host's access list: the host's own, a project's, or a thread's. */
export type ReachLevel = { projectId?: string; threadId?: string };

type Mode = "inherit" | "nothing" | "reach";

/** The level's own list in the lists the server gave, undefined where it follows the level below. */
const ownOf = (all: AgentReaches, level: ReachLevel): AgentReach | undefined =>
  level.threadId ? all.threads[level.threadId] : level.projectId ? all.projects[level.projectId] : all.host;

/**
 * Where agents at one level of a host may reach through inaba's agent tools, beyond their own threads and project:
 * nothing, any host the editor can use, or chosen hosts and projects, with auto mode. The host's, a project's and a
 * thread's are the same editor; the narrower overrides the wider.
 */
export function ReachEditor({ hostId, level, disabled }: { hostId: string; level: ReachLevel; disabled?: boolean }) {
  const { t } = useI18n();
  const [all, setAll] = useState<AgentReaches>();
  const [hosts, setHosts] = useState<Host[]>([]);
  // The projects of each host, read as it is picked.
  const [projects, setProjects] = useState<Record<string, Project[]>>({});
  const [draft, setDraft] = useState<{ mode: Mode; reach: AgentReach }>();
  const [saving, setSaving] = useState(false);
  const inherits = level.projectId !== undefined || level.threadId !== undefined;
  useEffect(() => {
    agentReach.getAgentReach({ hostId }).then(setAll, showError);
    hostsApi.listHosts({}).then((r) => setHosts(r.hosts), showError);
  }, [hostId]);
  const own = useMemo(() => all && ownOf(all, level), [all, level.projectId, level.threadId]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!all) return;
    const mode: Mode = !own ? (inherits ? "inherit" : "nothing") : own.anyHost || own.targets.length > 0 ? "reach" : "nothing";
    setDraft({ mode, reach: own ?? create(AgentReachSchema, {}) });
  }, [all, own, inherits]);
  const picked = draft?.reach.targets.map((x) => x.hostId).join(",") ?? "";
  useEffect(() => {
    for (const id of picked.split(",").filter(Boolean))
      if (!projects[id])
        onHost(id, ProjectService)
          .listProjects({})
          .then((r) => setProjects((p) => ({ ...p, [id]: r.projects.filter((x) => !x.archived) })), () => setProjects((p) => ({ ...p, [id]: [] })));
  }, [picked]); // eslint-disable-line react-hooks/exhaustive-deps
  if (!all || !draft) return <Spinner />;
  const { mode, reach } = draft;
  const set = (change: Partial<AgentReach>) => setDraft({ mode, reach: create(AgentReachSchema, { ...reach, ...change }) });
  const target = (id: string) => reach.targets.find((x) => x.hostId === id);
  const toggleHost = (id: string, on: boolean) =>
    set({ targets: on ? [...reach.targets, create(ReachTargetSchema, { hostId: id })] : reach.targets.filter((x) => x.hostId !== id) });
  const toggleProject = (id: string, project: string, on: boolean) =>
    set({
      targets: reach.targets.map((x) =>
        x.hostId !== id ? x : create(ReachTargetSchema, { hostId: id, projectIds: on ? [...x.projectIds, project] : x.projectIds.filter((p) => p !== project) }),
      ),
    });
  const save = () => {
    setSaving(true);
    const body = mode === "inherit" ? undefined : mode === "nothing" ? create(AgentReachSchema, {}) : reach;
    agentReach
      .setAgentReach({ hostId, projectId: level.projectId ?? "", threadId: level.threadId ?? "", reach: body })
      .then(setAll, showError)
      .finally(() => setSaving(false));
  };
  const hostName = (id: string) => hosts.find((h) => h.id === id)?.name ?? id;
  return (
    <div className="grid gap-3">
      <p className="text-muted-foreground px-1 text-sm">{t("reach.help")}</p>
      <Card>
        <Row title={t("reach.title")} description={t(inherits ? "reach.levelHelp" : "reach.hostHelp")}>
          <Picker
            label={t("reach.title")}
            value={mode}
            disabled={disabled}
            onChange={(m: Mode) => setDraft({ mode: m, reach })}
            options={[
              ...(inherits ? [{ value: "inherit" as Mode, label: t("reach.inherit") }] : []),
              { value: "nothing", label: t("reach.nothing") },
              { value: "reach", label: t("reach.some") },
            ]}
          />
        </Row>
        {mode === "reach" && (
          <>
            <Row title={t("reach.anyHost")} description={t("reach.anyHostHelp")}>
              <Switch checked={reach.anyHost} disabled={disabled} aria-label={t("reach.anyHost")} onCheckedChange={(anyHost) => set({ anyHost })} />
            </Row>
            {!reach.anyHost &&
              hosts.map((h) => {
                const on = target(h.id);
                return (
                  <div key={h.id} className="grid gap-2 px-4 py-3">
                    <label className="flex items-center gap-2 text-sm font-medium">
                      <Checkbox checked={!!on} disabled={disabled} onCheckedChange={(c) => toggleHost(h.id, c === true)} />
                      {h.name}
                      {h.id === hostId && <span className="text-muted-foreground text-xs font-normal">{t("reach.thisHost")}</span>}
                    </label>
                    {on && (
                      <div className="ml-6 grid gap-1.5">
                        <label className="flex items-center gap-2 text-sm">
                          <Checkbox checked={on.projectIds.length === 0} disabled={disabled} onCheckedChange={(c) => c === true && set({ targets: reach.targets.map((x) => (x.hostId === h.id ? create(ReachTargetSchema, { hostId: h.id }) : x)) })} />
                          {t("reach.allProjects")}
                        </label>
                        {(projects[h.id] ?? []).map((p) => (
                          <label key={p.id} className="flex items-center gap-2 text-sm">
                            <Checkbox checked={on.projectIds.includes(p.id)} disabled={disabled} onCheckedChange={(c) => toggleProject(h.id, p.id, c === true)} />
                            {p.name}
                          </label>
                        ))}
                      </div>
                    )}
                  </div>
                );
              })}
            <Row title={t("reach.auto")} description={t("reach.autoHelp")}>
              <Switch checked={reach.auto} disabled={disabled} aria-label={t("reach.auto")} onCheckedChange={(auto) => set({ auto })} />
            </Row>
          </>
        )}
      </Card>
      {own?.setBy && <p className="text-muted-foreground px-1 text-xs">{t("reach.setBy", { name: own.setByName || own.setBy })}</p>}
      {own && own.lostHosts.length > 0 && <p className="text-warning px-1 text-xs">{t("reach.lost", { hosts: own.lostHosts.map(hostName).join(", ") })}</p>}
      <div className="flex flex-wrap items-center justify-end gap-3">
        {mode === "reach" && <span className="text-muted-foreground text-xs">{t("reach.actsAsYou")}</span>}
        <Button onClick={save} disabled={disabled || saving}>
          {saving && <Spinner data-icon="inline-start" />}
          {t("common.save")}
        </Button>
      </div>
    </div>
  );
}
