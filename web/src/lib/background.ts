// The thread's background work as the host lists it (Thread.backgroundTasks): what stopping it says, and
// finding the tool call that started it in the conversation.
import { create } from "@bufbuild/protobuf";
import { type AgentGroup, type BackgroundTask, BackgroundTask_Kind, BackgroundTask_Stop, BackgroundTaskSchema, type WorkflowAgent } from "@/gen/inaba/v1/host_pb";
import type { MessageKey, Translate } from "@/lib/i18n";
import { reducedMotion } from "@/lib/settings";

/** What stopping only the turn leaves of the background work: what keeps running, and that workflows end with it. */
export function stopTurnHelp(tasks: BackgroundTask[], t: Translate) {
  const keep = tasks.filter((b) => !b.endsWithTurn).length;
  return [keep > 0 && t("stop.keepsRunning", { count: String(keep) }), keep < tasks.length && t("stop.workflowsEnd")].filter(Boolean).join(" · ");
}

/**
 * The thread's background work, or, from a host older than Thread.backgroundTasks that only counts its workflow
 * agents, those running in the workflows read in, which such a host cannot stop one by one (Stop unspecified).
 */
export function backgroundTasks(thread: { backgroundTasks: BackgroundTask[]; backgroundAgents: number }, workflows: { toolCallId: string; agents: WorkflowAgent[] }[]) {
  if (thread.backgroundTasks.length || !thread.backgroundAgents) return thread.backgroundTasks;
  return workflows.flatMap((w) =>
    w.agents
      .filter((a) => !a.done && !a.stopped)
      .map((a) =>
        create(BackgroundTaskSchema, { toolCallId: w.toolCallId, agentId: a.id, kind: a.command ? BackgroundTask_Kind.COMMAND : BackgroundTask_Kind.WORKFLOW_AGENT, what: a.label, activity: a.activity, startedAt: a.startedAt }),
      ),
  );
}

/**
 * The workflows the conversation shows (ToolCall.agents), each as the host's groups list it where they do
 * (ListAgentGroups), with the groups, such as a subagent's, whose call the log has no agents for.
 */
export function withGroups(workflows: { toolCallId: string; agents: WorkflowAgent[] }[], groups: AgentGroup[]) {
  return [...groups.map((g) => ({ toolCallId: g.toolCallId, agents: g.agents })), ...workflows.filter((w) => !groups.some((g) => g.toolCallId === w.toolCallId))];
}

/** Whether a task has a conversation of its own to open (GetWorkflowAgent): an agent of a workflow, or a subagent its host names. */
export const opensTranscript = (b: BackgroundTask) => b.agentId !== "" && (b.kind === BackgroundTask_Kind.WORKFLOW_AGENT || b.kind === BackgroundTask_Kind.SUBAGENT);

/** What runs in the background, said in one line by kind: "2 subagents running", or with kinds mixed, "3 background tasks running". */
export function runningSummary(tasks: BackgroundTask[], t: Translate) {
  // A host that says no kind lists commands (the panel shows them so too).
  const kinds = new Set(tasks.map((b) => b.kind || BackgroundTask_Kind.COMMAND));
  const [only] = kinds;
  const key: MessageKey =
    kinds.size > 1 ? "bg.runningTasks" : only === BackgroundTask_Kind.SUBAGENT ? "bg.runningSubagents" : only === BackgroundTask_Kind.WORKFLOW_AGENT ? "bg.runningWorkflowAgents" : "bg.runningCommands";
  return t(key, { count: String(tasks.length) });
}

/** How a task's Stop reads, as the host says it stops: alone, its whole workflow (all of its agents running), or only with all the rest. */
export function stopChoice(task: BackgroundTask, tasks: BackgroundTask[]): { key: MessageKey; values?: Record<string, string>; all: boolean } {
  switch (task.stop) {
    case BackgroundTask_Stop.WORKFLOW:
      return { key: "bg.stopWorkflow", values: { count: String(tasks.filter((b) => b.toolCallId === task.toolCallId).length) }, all: false };
    case BackgroundTask_Stop.ALONE:
      return { key: "bg.stopTask", all: false };
  }
  return { key: "stop.allBackground", all: true };
}

// How a row found by Go to is marked for a moment.
const flash = ["ring-2", "ring-primary", "rounded-md", "bg-primary/10"];

/**
 * Brings the row of a tool call (data-call) into view, opening the work it is folded in, and marks it for a
 * moment. One above what is read in is read in first, back to seq, the event that first carried it.
 */
export function revealCall(scroller: HTMLElement, callId: string, seq: bigint, loadOlder: (to: bigint) => Promise<void>) {
  const selector = `[data-call="${CSS.escape(callId)}"]`;
  const show = () => {
    const row = scroller.querySelector<HTMLElement>(selector);
    if (!row) return false;
    const fold = row.closest("details");
    if (fold) fold.open = true;
    row.scrollIntoView({ block: "center", behavior: reducedMotion() ? "auto" : "smooth" });
    row.classList.add(...flash);
    setTimeout(() => row.classList.remove(...flash), 1500);
    return true;
  };
  if (show()) return;
  void loadOlder(seq).then(() => {
    // The turns read in are drawn in a render of their own, which keeps the reader's place first: go once the row is there.
    const found = new MutationObserver(() => {
      if (!scroller.querySelector(selector)) return;
      found.disconnect();
      requestAnimationFrame(show);
    });
    found.observe(scroller, { childList: true, subtree: true });
    setTimeout(() => found.disconnect(), 10_000);
  });
}
