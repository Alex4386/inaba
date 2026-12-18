import { create } from "@bufbuild/protobuf";
import { ChevronRightIcon, CopyIcon, ImageIcon } from "lucide-react";
import { type ChangeEvent, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { onHost } from "@/api";
import { AutoContinue } from "@/components/auto-continue";
import { AutoResume } from "@/components/auto-resume";
import { ConfirmDialog } from "@/components/dialogs";
import { pictureOf } from "@/components/host-about";
import { OptionsBar } from "@/components/options-bar";
import { Picker } from "@/components/picker";
import { ProjectIcon } from "@/components/project-tree";
import { Card, Row } from "@/components/section-dialog";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Spinner } from "@/components/ui/spinner";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { HousekeepingService, type Module, ModuleService, NewThreadDefaultsSchema, type Project, ProjectService, type ProjectTools, ProjectToolsSchema, type Provider, ThreadService } from "@/gen/inaba/v1/host_pb";
import { type Instruction, InstructionService, type Instructions, ProjectInstructionsSchema } from "@/gen/inaba/v1/instructions_pb";
import { type McpServer, McpService } from "@/gen/inaba/v1/mcp_pb";
import { ProjectBrowser } from "@/modules/browser/BrowserSettingsPanel";
import { InstructionList } from "@/modules/instructions/InstructionsPanel";
import { ReachEditor } from "@/modules/agenttools/ReachEditor";
import { copyText } from "@/lib/clipboard";
import { showError } from "@/lib/errors";
import { useI18n } from "@/lib/i18n";
import { maxName } from "@/lib/utils";

/** One project's own settings: its name, how it is shown, and what its new threads start with. */
function ProjectDetail({ hostId, project, onChanged, onBack }: { hostId: string; project: Project; onChanged: () => unknown; onBack: () => void }) {
  const { t } = useI18n();
  const projects = useMemo(() => onHost(hostId, ProjectService), [hostId]);
  const [providers, setProviders] = useState<Provider[]>([]);
  const [modules, setModules] = useState<Module[]>([]);
  const [name, setName] = useState(project.name);
  const [removing, setRemoving] = useState(false);
  const file = useRef<HTMLInputElement>(null);
  useEffect(() => {
    onHost(hostId, ThreadService).listProviders({}).then((r) => setProviders(r.providers), showError);
    onHost(hostId, ModuleService).listModules({}).then((r) => setModules(r.modules), showError);
  }, [hostId]);
  // A module's tab shows only where it runs.
  const runs = (name: string) => modules.some((m) => m.name === name && m.enabled && !m.error);
  const toolModules = modules.filter((m) => m.agentTools);
  const [saving, setSaving] = useState<"name" | "icon" | "other">();
  // What was just chosen, shown until the host's copy is read back, so a control does not snap back meanwhile.
  const [pending, setPending] = useState<{ pinned?: boolean; newThread?: NonNullable<Project["newThread"]>; tools?: ProjectTools }>({});
  const defaults = pending.newThread ?? project.newThread ?? create(NewThreadDefaultsSchema, {});
  const update = (change: { name?: string; icon?: string; pinned?: boolean; newThread?: typeof defaults; tools?: ProjectTools }) => {
    setSaving(change.name !== undefined ? "name" : change.icon !== undefined ? "icon" : "other");
    setPending({ pinned: change.pinned, newThread: change.newThread, tools: change.tools });
    return projects
      .updateProject({ projectId: project.id, ...change })
      .then(onChanged, showError)
      .finally(() => (setSaving(undefined), setPending({})));
  };
  const setDefaults = (change: Partial<typeof defaults>) => update({ newThread: create(NewThreadDefaultsSchema, { ...defaults, ...change }) });
  const provider = providers.find((p) => p.id === defaults.provider);
  const pick = async (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.target.files?.[0];
    e.target.value = "";
    if (f) await pictureOf(f).then((icon) => update({ icon }), showError);
  };

  return (
    <div className="grid gap-4">
      {/* Split by what it is about, so each part is found without scrolling past the rest. */}
      <Tabs defaultValue="general" className="gap-4">
        <TabsList className="max-w-full justify-start overflow-x-auto">
          <TabsTrigger value="general">{t("projectSettings.general")}</TabsTrigger>
          <TabsTrigger value="newThreads">{t("projectSettings.newThreads")}</TabsTrigger>
          {toolModules.length > 0 && <TabsTrigger value="tools">{t("projectTools.title")}</TabsTrigger>}
          {runs("instructions") && <TabsTrigger value="instructions">{t("instructions.title")}</TabsTrigger>}
          {runs("browser") && <TabsTrigger value="browser">{t("browser.title")}</TabsTrigger>}
        </TabsList>
        <TabsContent value="general" className="grid gap-4">
          <Card>
            <Row title={t("projectSettings.name")} description={t("projectSettings.nameHelp")} stretch>
              <form
                // On a phone the field goes under the words, the width of the row, not a narrow box at its end.
                className="flex w-full gap-2 sm:w-auto"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (name.trim() && name !== project.name) void update({ name: name.trim() });
                }}
              >
                <Input className="min-w-0 flex-1 sm:w-48 sm:flex-none" value={name} onChange={(e) => setName(e.target.value)} maxLength={maxName} required />
                <Button type="submit" variant="outline" disabled={!name.trim() || name === project.name || saving === "name"}>
                  {saving === "name" && <Spinner data-icon="inline-start" />}
                  {t("common.save")}
                </Button>
              </form>
            </Row>
            <Row title={t("projectSettings.icon")} description={t(project.icon ? "projectSettings.iconPicture" : "projectSettings.iconAuto")}>
              <div className="flex items-center gap-2">
                <ProjectIcon project={project} className="size-8 text-sm" />
                <input ref={file} type="file" accept="image/png,image/jpeg,image/webp" className="hidden" onChange={(e) => void pick(e)} />
                <Button variant="outline" disabled={saving === "icon"} onClick={() => file.current?.click()}>
                  {saving === "icon" ? <Spinner data-icon="inline-start" /> : <ImageIcon data-icon="inline-start" />}
                  {t("projectSettings.chooseFile")}
                </Button>
                {project.icon && (
                  <Button variant="ghost" disabled={saving === "icon"} onClick={() => void update({ icon: "" })}>
                    {t("projectSettings.automatic")}
                  </Button>
                )}
              </div>
            </Row>
            <Row title={t("projectSettings.pin")} description={t("projectSettings.pinHelp")}>
              <Switch checked={pending.pinned ?? project.pinned} aria-label={t("projectSettings.pin")} onCheckedChange={(pinned) => void update({ pinned })} />
            </Row>
            <Row title={t("projectSettings.folder")} description={project.cwd}>
              <Button variant="outline" onClick={() => copyText(project.cwd)}>
                <CopyIcon data-icon="inline-start" />
                {t("projectSettings.copyPath")}
              </Button>
            </Row>
          </Card>
          <Card>
            <AutoResume hostId={hostId} level={{ projectId: project.id }} />
            <AutoContinue hostId={hostId} level={{ projectId: project.id }} />
          </Card>
          <Card>
            <Row title={t("project.remove")} description={t("project.removeDescription")}>
              <Button variant="destructive" onClick={() => setRemoving(true)}>
                {t("project.remove")}
              </Button>
            </Row>
          </Card>
        </TabsContent>
        <TabsContent value="newThreads" className="grid gap-4">
          <Card>
            <Row title={t("projectSettings.provider")} description={t("projectSettings.providerHelp")}>
              <Picker
                label={t("projectSettings.provider")}
                value={defaults.provider || "_"}
                onChange={(id) => void setDefaults({ provider: id === "_" ? "" : id, options: {} })}
                options={[{ value: "_", label: t("projectSettings.anyProvider") }, ...providers.map((p) => ({ value: p.id, label: p.displayName || p.id }))]}
              />
            </Row>
            {provider && provider.options.length > 0 && (
              <Row title={t("projectSettings.model")} description={t("projectSettings.modelHelp")}>
                {/* What the agent offered the last time it ran, starting from the project's choices. */}
                <OptionsBar
                  options={provider.options.map((o) => ({ ...o, value: defaults.options[o.id] ?? o.value }))}
                  onSet={(id, value) => void setDefaults({ options: { ...defaults.options, [id]: value } })}
                  providers={[{ id: provider.id, name: provider.displayName || provider.id, icon: provider.icon }]}
                  provider={provider.id}
                  field
                />
              </Row>
            )}
            <Row title={t("projectSettings.workspace")} description={t("projectSettings.workspaceHelp")}>
              <Picker
                label={t("projectSettings.workspace")}
                value={defaults.worktree ? "worktree" : "folder"}
                onChange={(v) => void setDefaults({ worktree: v === "worktree" })}
                options={[
                  { value: "folder", label: t("projectSettings.inFolder") },
                  { value: "worktree", label: t("git.worktree") },
                ]}
              />
            </Row>
          </Card>
        </TabsContent>
        <TabsContent value="tools" className="grid gap-4">
          <AgentTools hostId={hostId} projectId={project.id} modules={toolModules} tools={pending.tools ?? project.tools ?? create(ProjectToolsSchema, {})} onSet={(tools) => void update({ tools })} />
          <h3 className="px-1 text-sm font-semibold">{t("reach.title")}</h3>
          <ReachEditor hostId={hostId} level={{ projectId: project.id }} />
        </TabsContent>
        <TabsContent value="instructions" className="grid gap-4">
          <ProjectInstructions hostId={hostId} projectId={project.id} />
        </TabsContent>
        <TabsContent value="browser" className="grid gap-4">
          <ProjectBrowser hostId={hostId} projectId={project.id} />
        </TabsContent>
      </Tabs>
      <ConfirmDialog
        open={removing}
        onClose={() => setRemoving(false)}
        title={t("project.removeTitle", { name: project.name })}
        description={t("project.removeDescription")}
        cancel={t("project.keep")}
        confirm={t("project.remove")}
        destructive
        onConfirm={() => projects.deleteProject({ projectId: project.id }).then(() => (onChanged(), onBack()), showError)}
      />
    </div>
  );
}

/** Which of the tools the host gives agents this project's agents get: each module's, and each MCP server's. */
function AgentTools({ hostId, projectId, modules, tools, onSet }: { hostId: string; projectId: string; modules: Module[]; tools: ProjectTools; onSet: (tools: ProjectTools) => void }) {
  const { t } = useI18n();
  const [servers, setServers] = useState<McpServer[]>([]);
  useEffect(() => {
    // Only for those who may see the host's settings, and only with the MCP module on.
    onHost(hostId, McpService)
      .listMcpServers({})
      .then((r) => setServers(r.servers.filter((s) => s.enabled && (s.projectIds.length === 0 || s.projectIds.includes(projectId)))), () => setServers([]));
  }, [hostId, projectId]);
  const toggle = (list: string[], key: string, on: boolean) => (on ? list.filter((k) => k !== key) : [...list, key]);
  return (
    <>
      <p className="text-muted-foreground px-1 text-sm">{t("projectTools.help")}</p>
      {/* A card a module, its MCP servers set in under it: one of them, not another module of the same name. */}
      <div className="grid gap-3">
        {modules.map((m) => {
          const moduleOn = !tools.offModules.includes(m.name);
          const own = m.name === "mcp" ? servers : [];
          return (
            <Card key={m.name}>
              <Row title={m.title || m.name} description={m.description}>
                <Switch checked={moduleOn} aria-label={m.title || m.name} onCheckedChange={(on) => onSet(create(ProjectToolsSchema, { ...tools, offModules: toggle(tools.offModules, m.name, on) }))} />
              </Row>
              {own.length > 0 && (
                <Collapsible defaultOpen>
                  <CollapsibleTrigger className="group text-muted-foreground hover:bg-muted/50 flex w-full items-center gap-1.5 px-4 py-2 text-left text-xs">
                    <ChevronRightIcon className="size-3.5 transition-transform group-data-panel-open:rotate-90" />
                    {t("projectTools.servers")}
                    <span className="ml-auto tabular-nums">{own.length}</span>
                  </CollapsibleTrigger>
                  {/* Under the module, on a line from it, as a tree's branch. */}
                  <CollapsibleContent className="pb-2">
                    <div className="border-border ml-6 divide-y border-l">
                      {/* Not a Row: its switch stays beside a server's address however long, which a Row's words, kept wide, put below it on a phone. */}
                      {own.map((s) => (
                        <div key={s.id} className="flex items-center gap-4 px-4 py-3">
                          <div className="grid min-w-0 flex-1 gap-0.5">
                            <span className="text-sm font-medium">{s.name}</span>
                            <span className="text-muted-foreground text-xs break-all">{t("projectTools.mcpServer", { address: s.url || s.command })}</span>
                          </div>
                          <Switch
                            checked={moduleOn && !tools.offMcpServers.includes(s.id)}
                            disabled={!moduleOn}
                            aria-label={s.name}
                            onCheckedChange={(on) => onSet(create(ProjectToolsSchema, { ...tools, offMcpServers: toggle(tools.offMcpServers, s.id, on) }))}
                          />
                        </div>
                      ))}
                    </div>
                  </CollapsibleContent>
                </Collapsible>
              )}
            </Card>
          );
        })}
      </div>
    </>
  );
}

/** What this project's agents are told: which of the host's instructions, and its own after them. */
function ProjectInstructions({ hostId, projectId }: { hostId: string; projectId: string }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, InstructionService), [hostId]);
  const [set, setSet] = useState<Instructions>();
  const [saving, setSaving] = useState(false);
  const refresh = useCallback(() => client.getInstructions({}).then(setSet, showError), [client]);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  if (!set) return <Spinner />;
  const own = set.projects[projectId] ?? create(ProjectInstructionsSchema, {});
  const store = (change: { own?: Instruction[]; off?: string[] }) =>
    client.saveProjectInstructions({ projectId, instructions: create(ProjectInstructionsSchema, { own: own.own, off: own.off, ...change }) }).then(setSet);
  const host = set.host.filter((i) => i.enabled);
  return (
    <>
      <p className="text-muted-foreground px-1 text-sm">{t("instructions.projectHelp")}</p>
      {host.length > 0 && (
        <>
          <h3 className="px-1 text-sm font-semibold">{t("instructions.fromHost")}</h3>
          <Card>
            {host.map((i) => (
              <Row key={i.id} title={i.name} description={i.text}>
                <Switch
                  checked={!own.off.includes(i.id)}
                  disabled={saving}
                  aria-label={i.name}
                  onCheckedChange={(on) => {
                    setSaving(true);
                    store({ off: on ? own.off.filter((id) => id !== i.id) : [...own.off, i.id] })
                      .catch(showError)
                      .finally(() => setSaving(false));
                  }}
                />
              </Row>
            ))}
          </Card>
        </>
      )}
      <h3 className="px-1 text-sm font-semibold">{t("instructions.projectOwn")}</h3>
      <InstructionList items={own.own} help={t("instructions.projectOwnHelp")} dialogHelp={t("instructions.projectOwnHelp")} save={(list) => store({ own: list })} onFail={refresh} />
    </>
  );
}

/** The folder Clone Repository puts a new clone in unless given another path. */
function CloneFolder({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, ProjectService), [hostId]);
  // As saved, and as typed; null when it could not be read.
  const [saved, setSaved] = useState<string | null>();
  const [folder, setFolder] = useState("");
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    client.getCloneTarget({}).then((r) => (setSaved(r.folder), setFolder(r.folder)), () => setSaved(null));
  }, [client]);
  if (saved === undefined) return <Spinner />;
  if (saved === null) return null;
  return (
    <Card>
      <Row title={t("cloneFolder.title")} description={t("cloneFolder.help")} stretch>
        <form
          className="flex w-full gap-2 sm:w-auto"
          onSubmit={(e) => {
            e.preventDefault();
            setSaving(true);
            client
              .setCloneFolder({ folder })
              .then((r) => (setSaved(r.folder), setFolder(r.folder)), showError)
              .finally(() => setSaving(false));
          }}
        >
          <Input className="min-w-0 flex-1 sm:w-48 sm:flex-none" value={folder} onChange={(e) => setFolder(e.target.value)} placeholder="~" spellCheck={false} />
          <Button type="submit" variant="outline" disabled={folder.trim() === saved || saving}>
            {saving && <Spinner data-icon="inline-start" />}
            {t("common.save")}
          </Button>
        </form>
      </Row>
    </Card>
  );
}

// How long a thread may sit quiet before the host archives it; 0 never.
const archiveDays = [0, 1, 3, 7, 14, 30, 90];

/** The host's policy for putting quiet threads away by itself. */
function ArchivePolicy({ hostId }: { hostId: string }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, HousekeepingService), [hostId]);
  // null when it could not be read.
  const [days, setDays] = useState<number | null>();
  useEffect(() => {
    client.getArchivePolicy({}).then((p) => setDays(p.afterDays), (e) => (showError(e), setDays(null)));
  }, [client]);
  if (days === undefined) return <Spinner />;
  if (days === null) return null;
  return (
    <Card>
      <Row title={t("archivePolicy.title")} description={t("archivePolicy.help")}>
        <Picker
          label={t("archivePolicy.title")}
          value={String(days)}
          onChange={(v) => client.setArchivePolicy({ afterDays: Number(v) }).then((p) => setDays(p.afterDays), showError)}
          options={[...new Set([...archiveDays, days])].sort((a, b) => a - b).map((d) => ({ value: String(d), label: d === 0 ? t("archivePolicy.never") : d === 1 ? t("archivePolicy.afterOne") : t("archivePolicy.after", { count: String(d) }) }))}
        />
      </Row>
    </Card>
  );
}

/** A host's projects, each opening its own settings. */
export function ProjectSettings({ hostId, open, onOpen, onName }: { hostId: string; /** The project whose settings show, by id. */ open?: string; onOpen: (id: string | undefined) => void; /** Tells the dialog the open project's name, for its breadcrumb. */ onName: (name: string | undefined) => void }) {
  const { t } = useI18n();
  const client = useMemo(() => onHost(hostId, ProjectService), [hostId]);
  const [projects, setProjects] = useState<Project[]>();
  const setOpen = onOpen;
  const load = useCallback(() => client.listProjects({}).then((r) => setProjects(r.projects), showError), [client]);
  useEffect(() => {
    void load();
  }, [load]);
  const project = projects?.find((p) => p.id === open);
  useEffect(() => onName(project?.name), [project?.name, onName]);
  if (!projects) return <Spinner />;
  if (project) return <ProjectDetail key={project.id} hostId={hostId} project={project} onChanged={load} onBack={() => setOpen(undefined)} />;
  return (
    <div className="grid gap-3">
      <ArchivePolicy hostId={hostId} />
      <Card>
        <AutoResume hostId={hostId} level={{}} />
        <AutoContinue hostId={hostId} level={{}} />
      </Card>
      <CloneFolder hostId={hostId} />
      <p className="text-muted-foreground text-sm">{t("projectSettings.description")}</p>
      <Card>
        {projects.length === 0 && <p className="text-muted-foreground px-4 py-3 text-sm">{t("projectSettings.none")}</p>}
        {projects.map((p) => (
          <button key={p.id} type="button" className="hover:bg-muted/50 flex w-full items-center gap-3 px-4 py-3 text-left" onClick={() => setOpen(p.id)}>
            <ProjectIcon project={p} className="size-7 text-xs" />
            <span className="grid min-w-0 flex-1 gap-0.5">
              <span className="truncate text-sm font-medium">{p.name}</span>
              <span className="text-muted-foreground truncate text-xs">{p.cwd}</span>
            </span>
            <ChevronRightIcon className="text-muted-foreground size-4" />
          </button>
        ))}
      </Card>
    </div>
  );
}
