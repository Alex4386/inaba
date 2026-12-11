import { create } from "@bufbuild/protobuf";
import { afterEach, expect, test, vi } from "vitest";
import { AgentGroup_Kind, AgentGroupSchema, BackgroundTask_Kind, BackgroundTask_Stop, BackgroundTaskSchema, WorkflowAgentSchema } from "@/gen/inaba/v1/host_pb";
import { backgroundTasks, opensTranscript, revealCall, runningSummary, stopChoice, stopTurnHelp, withGroups } from "./background";

const task = (toolCallId: string, stop: BackgroundTask_Stop, endsWithTurn = false) => create(BackgroundTaskSchema, { toolCallId, stop, endsWithTurn });
const t = (key: string, values?: Record<string, string>) => (values ? `${key}(${values.count})` : key);

test("a task's Stop says how far it reaches, as the host decided", () => {
  const tasks = [task("cmd", BackgroundTask_Stop.ALONE), task("wf", BackgroundTask_Stop.WORKFLOW, true), task("wf", BackgroundTask_Stop.WORKFLOW, true), task("x", BackgroundTask_Stop.ALL_ONLY)];
  expect(stopChoice(tasks[0], tasks)).toEqual({ key: "bg.stopTask", all: false });
  // A workflow stops whole: with every one of its agents running.
  expect(stopChoice(tasks[1], tasks)).toEqual({ key: "bg.stopWorkflow", values: { count: "2" }, all: false });
  expect(stopChoice(tasks[3], tasks)).toEqual({ key: "stop.allBackground", all: true });
  // Stopping the turn only keeps what does not end with it, and says when workflows do.
  expect(stopTurnHelp(tasks, t)).toBe("stop.keepsRunning(2) · stop.workflowsEnd");
  expect(stopTurnHelp(tasks.slice(1, 3), t)).toBe("stop.workflowsEnd");
  expect(stopTurnHelp(tasks.slice(0, 1), t)).toBe("stop.keepsRunning(1)");
});

test("a host that lists no tasks but counts workflow agents has its running agents listed from the log, with no stop of their own", () => {
  const workflows = [{ toolCallId: "wf", agents: [create(WorkflowAgentSchema, { id: "a1", label: "Find bugs" }), create(WorkflowAgentSchema, { id: "a2", done: true })] }];
  const old = backgroundTasks({ backgroundTasks: [], backgroundAgents: 1 }, workflows);
  expect(old.map((b) => [b.toolCallId, b.agentId, b.kind, b.what, b.stop])).toEqual([["wf", "a1", BackgroundTask_Kind.WORKFLOW_AGENT, "Find bugs", BackgroundTask_Stop.UNSPECIFIED]]);
  // A host that counts none has none, whatever the log still shows; one that lists its own is taken at its word.
  expect(backgroundTasks({ backgroundTasks: [], backgroundAgents: 0 }, workflows)).toEqual([]);
  const own = [task("cmd", BackgroundTask_Stop.ALONE)];
  expect(backgroundTasks({ backgroundTasks: own, backgroundAgents: 1 }, workflows)).toBe(own);
});

test("what runs in the background is said by its kind, or as tasks when kinds are mixed", () => {
  const of = (...kinds: BackgroundTask_Kind[]) => kinds.map((kind) => create(BackgroundTaskSchema, { kind }));
  expect(runningSummary(of(BackgroundTask_Kind.COMMAND), t)).toBe("bg.runningCommands(1)");
  expect(runningSummary(of(BackgroundTask_Kind.SUBAGENT, BackgroundTask_Kind.SUBAGENT), t)).toBe("bg.runningSubagents(2)");
  expect(runningSummary(of(BackgroundTask_Kind.WORKFLOW_AGENT), t)).toBe("bg.runningWorkflowAgents(1)");
  // No kind said is a command, as the panel shows it.
  expect(runningSummary(of(BackgroundTask_Kind.UNSPECIFIED, BackgroundTask_Kind.COMMAND), t)).toBe("bg.runningCommands(2)");
  expect(runningSummary(of(BackgroundTask_Kind.COMMAND, BackgroundTask_Kind.SUBAGENT, BackgroundTask_Kind.WORKFLOW_AGENT), t)).toBe("bg.runningTasks(3)");
});

afterEach(() => vi.unstubAllGlobals());

// A stand-in for the chat's scroller: rows by tool call, which a read further back adds.
function chat(calls: string[]) {
  const rows = new Map<string, { classList: Set<string>; scrolled: number; fold: { open: boolean } }>();
  const add = (id: string) => rows.set(id, { classList: new Set(), scrolled: 0, fold: { open: false } });
  calls.forEach(add);
  const el = {
    querySelector: (sel: string) => {
      const row = rows.get(/data-call="(.*)"/.exec(sel)![1]);
      return (
        row && {
          closest: () => row.fold,
          scrollIntoView: () => row.scrolled++,
          classList: { add: (...c: string[]) => c.forEach((x) => row.classList.add(x)), remove: (...c: string[]) => c.forEach((x) => row.classList.delete(x)) },
        }
      );
    },
  };
  return { el: el as unknown as HTMLElement, rows, add };
}

test("Go to finds a call read in at once, and reads back to one that is not", async () => {
  let observed: (() => void) | undefined;
  vi.stubGlobal("CSS", { escape: (s: string) => s });
  vi.stubGlobal("matchMedia", () => ({ matches: true }));
  vi.stubGlobal("requestAnimationFrame", (f: () => void) => f());
  vi.stubGlobal(
    "MutationObserver",
    class {
      constructor(f: () => void) {
        observed = f;
      }
      observe() {}
      disconnect() {
        observed = undefined;
      }
    },
  );
  const { el, rows, add } = chat(["near"]);
  const loadOlder = vi.fn(() => Promise.resolve());
  revealCall(el, "near", 9n, loadOlder);
  expect(loadOlder).not.toHaveBeenCalled();
  expect(rows.get("near")).toMatchObject({ scrolled: 1, fold: { open: true } });
  expect(rows.get("near")!.classList.has("ring-2")).toBe(true);

  revealCall(el, "far", 3n, loadOlder);
  expect(loadOlder).toHaveBeenCalledWith(3n);
  await Promise.resolve();
  add("far");
  observed?.();
  expect(rows.get("far")!.scrolled).toBe(1);
  expect(observed).toBeUndefined();
});

test("the host's groups stand for the log's agents of the same call, and add those the log has none for", () => {
  const old = { toolCallId: "w", agents: [create(WorkflowAgentSchema, { id: "a" })] };
  const kept = { toolCallId: "x", agents: [create(WorkflowAgentSchema, { id: "b" })] };
  const w = create(AgentGroupSchema, { toolCallId: "w", kind: AgentGroup_Kind.WORKFLOW, agents: [create(WorkflowAgentSchema, { id: "a", done: true })] });
  const sub = create(AgentGroupSchema, { toolCallId: "s", kind: AgentGroup_Kind.SUBAGENT, agents: [create(WorkflowAgentSchema, { id: "s" })] });
  const all = withGroups([old, kept], [w, sub]);
  expect(all.map((g) => g.toolCallId)).toEqual(["w", "s", "x"]);
  expect(all[0].agents[0].done).toBe(true);
  expect(withGroups([old], [])).toEqual([old]);
});

test("a workflow agent or a subagent with an id opens its transcript; a command, or a subagent from an older host, does not", () => {
  const task = (kind: BackgroundTask_Kind, agentId: string) => create(BackgroundTaskSchema, { toolCallId: "t", kind, agentId });
  expect(opensTranscript(task(BackgroundTask_Kind.WORKFLOW_AGENT, "a"))).toBe(true);
  expect(opensTranscript(task(BackgroundTask_Kind.SUBAGENT, "t"))).toBe(true);
  expect(opensTranscript(task(BackgroundTask_Kind.SUBAGENT, ""))).toBe(false);
  expect(opensTranscript(task(BackgroundTask_Kind.COMMAND, "c"))).toBe(false);
});
