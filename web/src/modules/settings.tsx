import type { ReactNode } from "react";
import { AgentReachPanel } from "@/modules/agenttools/AgentReachPanel";
import { BrowserSettingsPanel } from "@/modules/browser/BrowserSettingsPanel";
import { DesktopSettingsPanel } from "@/modules/desktop/DesktopSettingsPanel";
import { DevicesSettingsPanel } from "@/modules/devices/DevicesSettingsPanel";
import { FilesSettingsPanel } from "@/modules/files/FilesSettingsPanel";
import { InstructionsPanel } from "@/modules/instructions/InstructionsPanel";
import { McpServersPanel } from "@/modules/mcp/McpServersPanel";

/** Each module's own settings page, opened from its row under Modules; a module not here has none. */
export const moduleSettings: Record<string, { component: (props: { hostId: string }) => ReactNode }> = {
  "agent-tools": { component: AgentReachPanel },
  browser: { component: BrowserSettingsPanel },
  desktop: { component: DesktopSettingsPanel },
  devices: { component: DevicesSettingsPanel },
  files: { component: FilesSettingsPanel },
  instructions: { component: InstructionsPanel },
  mcp: { component: McpServersPanel },
};
