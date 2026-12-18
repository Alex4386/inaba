import { BotIcon, BrushCleaningIcon, ChartColumnIcon, FolderIcon, InfoIcon, PuzzleIcon, UsersIcon } from "lucide-react";
import { type ReactNode, useEffect, useState } from "react";
import { moduleSettings } from "@/modules/settings";
import { HostAbout } from "@/components/host-about";
import { HostSharing } from "@/components/host-sharing";
import { HostUsage } from "@/components/host-usage";
import { HostHousekeeping } from "@/components/housekeeping-panel";
import { ModulesPanel } from "@/components/modules-panel";
import { ProjectSettings } from "@/components/project-settings";
import { ProvidersPanel } from "@/components/providers-panel";
import { SectionDialog } from "@/components/section-dialog";
import type { Module } from "@/gen/inaba/v1/host_pb";
import { type Host, Permission } from "@/gen/inaba/v1/server_pb";
import { useI18n } from "@/lib/i18n";
import { Role } from "@/lib/roles";

export type HostSection = "about" | "usage" | "sharing" | "projects" | "providers" | "modules" | "housekeeping";

/** One host's own settings: the agents it offers, its modules, and the MCP servers it gives them. */
export function HostSettingsDialog({
  host,
  section,
  onSection,
  onClose,
  connection,
  project: initialProject,
  toUpdate,
  canRename,
  onHostChanged,
  onModulesChanged,
  onUpdateCheck,
  onOpenThread,
}: {
  host?: Host;
  /** The section shown; the dialog is open while it is set. */
  section?: HostSection;
  onSection: (section: HostSection) => void;
  onClose: () => void;
  /** A project to open straight to, under Projects. */
  project?: string;
  /** Opened to update the host: About shows its software update rows. */
  toUpdate?: boolean;
  /** How this browser reaches the host, when it is the one in use. */
  connection?: "direct" | "relayed";
  /** Whether the account may rename the host, which its settings alone do not allow. */
  canRename: boolean;
  /** The host's name or look changed. */
  onHostChanged: () => void;
  /** A module was turned on or off. */
  onModulesChanged: () => void;
  /** Its automatic update check was set. */
  onUpdateCheck: () => void;
  /** A thread on this host was picked, such as from Usage. */
  onOpenThread: (id: string) => void;
}) {
  const { t } = useI18n();
  // The project whose settings show under Projects, which the caller may open directly, and its name for the breadcrumb.
  const [project, setProject] = useState(initialProject);
  useEffect(() => setProject(initialProject), [initialProject]);
  const [projectName, setProjectName] = useState<string>();
  // The module whose own settings show under Modules.
  const [module, setModule] = useState<Module>();
  const Settings = module && moduleSettings[module.name]?.component;
  return (
    <SectionDialog
      title={t("hostSettings.title", { name: host?.name ?? "" })}
      sections={[
        ["about", t("hostAbout.title"), <InfoIcon />],
        // Anyone who can use the host sees its usage: totals and thread titles they already see.
        ["usage", t("usage.title"), <ChartColumnIcon />],
        // A personal host is its owner's alone until they share it.
        // Who may invite: a personal host's owner, or any host's manager; administrators use the admin page.
        ...(host && (host.role === Role.owner || host.role === Role.manager) ? ([["sharing", t("sharing.title"), <UsersIcon />]] as [HostSection, string, ReactNode][]) : []),
        ["projects", t("projectSettings.title"), <FolderIcon />],
        ["providers", t("providers.title"), <BotIcon />],
        ["modules", t("modules.title"), <PuzzleIcon />],
        // Its owner, managers and members hold it; on a shared host, accounts an administrator allowed.
        ...(host?.grants.includes(Permission.HOUSEKEEPING) ? ([["housekeeping", t("housekeeping.title"), <BrushCleaningIcon />]] as [HostSection, string, ReactNode][]) : []),
      ]}
      section={host ? section : undefined}
      onSection={(s) => {
        setProject(undefined);
        setModule(undefined);
        onSection(s);
      }}
      page={
        section === "projects" && project && projectName
          ? { label: projectName, onBack: () => setProject(undefined) }
          : section === "modules" && module
            ? { label: module.title || module.name, onBack: () => setModule(undefined) }
            : undefined
      }
      onClose={onClose}
    >
      {(current) =>
        !host ? null : current === "about" ? (
          <HostAbout key={host.id} host={host} connection={connection} canRename={canRename} canRestart={canRename} toUpdate={toUpdate} onChanged={onHostChanged} onUpdateCheck={onUpdateCheck} />
        ) : current === "sharing" ? (
          <HostSharing key={host.id} host={host} />
        ) : !host.online ? (
          <p className="text-muted-foreground text-sm">{t("empty.offlineHelp")}</p>
        ) : current === "usage" ? (
          <HostUsage key={host.id} hostId={host.id} onOpenThread={onOpenThread} />
        ) : current === "projects" ? (
          <ProjectSettings key={host.id} hostId={host.id} open={project} onOpen={setProject} onName={setProjectName} />
        ) : current === "housekeeping" ? (
          <HostHousekeeping key={host.id} hostId={host.id} />
        ) : current === "providers" ? (
          <ProvidersPanel key={host.id} hostId={host.id} />
        ) : Settings ? (
          <Settings key={host.id} hostId={host.id} />
        ) : (
          <ModulesPanel key={host.id} hostId={host.id} onChanged={onModulesChanged} onOpen={setModule} />
        )
      }
    </SectionDialog>
  );
}
