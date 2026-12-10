import { ReachEditor } from "@/modules/agenttools/ReachEditor";

/** The agent tools' settings on a host: where its threads' agents may reach, unless a project or thread says otherwise. */
export function AgentReachPanel({ hostId }: { hostId: string }) {
  return <ReachEditor hostId={hostId} level={{}} />;
}
