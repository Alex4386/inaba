// How a thread's events become what the thread view shows.
import { type JsonObject, toJson } from "@bufbuild/protobuf";
import { ValueSchema } from "@bufbuild/protobuf/wkt";
import { type Attachment, type Event, type Plan_Entry, type PermissionRequest_Option, TextDelta_Kind, ThreadMode, type WorkflowAgent } from "@/gen/inaba/v1/host_pb";
import type { MessageKey } from "@/lib/i18n";

export type Item =
  | { type: "user"; text: string; at: number; seq: bigint; attachments: Attachment[] }
  | { type: "assistant"; text: string; at: number; seq: bigint }
  | { type: "thought" | "error"; text: string; at: number }
  // One of the agent's plans for the turn, as it last stood: its checklist, a subagent's, or the
  // approved plan, written as markdown. id is empty for an agent that keeps one plan.
  | { type: "plan"; id: string; entries: Plan_Entry[]; markdown?: string }
  // Something the agent wants noticed, such as a limit coming up.
  | { type: "notice"; severity: string; title: string; description: string }
  // The agent compacting its context, by itself or on /compact; status is in_progress, completed, failed or cancelled.
  | { type: "compaction"; id: string; status: string; summary: string; error: string }
  // A line of the UI's own, kept as a message key so it follows the language setting.
  | { type: "note"; key: MessageKey; values?: Record<string, string> }
  // inaba's own message carrying on a turn the host's restart cut short, in place of a person's.
  | { type: "restarted"; at: number }
  // agents are those of a background workflow the call started, such as an ultracode run. images are
  // those the tool gave back, and imagesSeq the event that carried them, which GetAttachment reads them from.
  | { type: "tool"; id: string; title: string; kind: string; status: string; input: string; output: string; agents: WorkflowAgent[]; images: Attachment[]; imagesSeq: bigint }
  | { type: "permission"; requestId: string; title: string; options: PermissionRequest_Option[]; answer?: string }
  /** A form the agent asks the person to fill in, such as its questions; answer is accept, decline or cancelled. */
  | { type: "form"; requestId: string; message: string; schema: JsonObject; url?: string; answer?: string; content?: JsonObject; toolId?: string }
  | { type: "raw"; method: string; json: string }
  // What a turn changed in the folder, as the two snapshots around it.
  | { type: "changes"; before: string; after: string; files: number; additions: number; deletions: number }
  // Marks where a turn began and, once it is over, when it ended. An own turn is work the agent
  // did after its turn had ended, such as reporting a background task: the log has no turn for it.
  // seq is the event that began it.
  | { type: "turn"; seq: bigint; startedAt: number; endedAt?: number; own?: boolean };

export const millis = (event: Event) => (event.time ? Number(event.time.seconds) * 1000 + event.time.nanos / 1e6 : Date.now());

/**
 * Gives work the agent does after its turn ended a turn of its own, so it does not fold the
 * ended turn's answer away among its steps.
 * shortcut: the own turn shows as done while the agent still works, as nothing says when it stops;
 * have the host mark these turns if the agent ever reports their end.
 */
function continueTurn(f: Fold, at: number, seq: bigint) {
  const turn = f.items[f.turn] as Extract<Item, { type: "turn" }> | undefined;
  if (turn?.endedAt === undefined) return;
  if (turn.own) f.items[f.turn] = { ...turn, endedAt: at };
  else f.turn = f.items.push({ type: "turn", seq, startedAt: at, endedAt: at, own: true }) - 1;
}

// partial: the log begins after the thread's first event, as a long one opens at its last turns.
// suggestions: what the agent offers the person to say next, until they say something.
export type Log = { items: Item[]; lastSeq: bigint; partial?: boolean; suggestions?: string[] };

// A log being folded, on its own copy of the items. tools has where each tool call, or the form
// standing in for it, is, and turn where the last turn is, so a long thread folds without scans.
type Fold = Log & { tools: Map<string, number>; turn: number };

function locate(f: Fold) {
  f.tools.clear();
  f.turn = -1;
  f.items.forEach((it, i) => {
    if (it.type === "tool") f.tools.set(it.id, i);
    else if (it.type === "form" && it.toolId) f.tools.set(it.toolId, i);
    else if (it.type === "turn") f.turn = i;
  });
}

/** Folds one event into the transcript. Events at or before lastSeq were already applied. */
export const apply = (log: Log, event: Event): Log => applyAll(log, [event]);

/** Folds events that arrived together, for one render for the lot rather than one each. */
export function applyAll(log: Log, events: Event[]): Log {
  if (!events.some((e) => e.seq > log.lastSeq)) return log;
  const f: Fold = { ...log, items: [...log.items], tools: new Map(), turn: -1 };
  locate(f);
  for (const e of events) fold(f, e);
  return { items: f.items, lastSeq: f.lastSeq, partial: f.partial, suggestions: f.suggestions };
}

function fold(f: Fold, event: Event) {
  if (event.seq <= f.lastSeq) return;
  if (f.lastSeq === 0n) f.partial = event.seq > 1n;
  f.lastSeq = event.seq;
  const { items, partial } = f;
  const p = event.payload;
  switch (p.case) {
    case "userMessage":
      f.suggestions = undefined;
      if (p.value.resume) items.push({ type: "restarted", at: millis(event) });
      else items.push({ type: "user", text: p.value.text, at: millis(event), seq: event.seq, attachments: p.value.attachments });
      break;
    case "rewound": {
      // Everything from the message rewound to onward is no longer part of the conversation.
      const i = items.findIndex((it) => it.type === "user" && it.seq === p.value.toSeq);
      // A message not read in yet is above all that is, so none of it stands.
      if (i >= 0) items.length = i;
      else if (partial) items.length = 0;
      // One note for rewinds in a row, and none when no conversation is left above it.
      const rewoundNotes: MessageKey[] = ["chat.rewound", "chat.rewoundElsewhere"];
      while (items.at(-1)?.type === "note" && rewoundNotes.includes((items.at(-1) as { key: MessageKey }).key)) items.pop();
      // Taken back in the agent's session elsewhere, it goes on in that session rather than a new one.
      if (items.some((it) => it.type === "user")) items.push({ type: "note", key: p.value.elsewhere ? "chat.rewoundElsewhere" : "chat.rewound" });
      // What the dead turn offered to say next went with it.
      f.suggestions = undefined;
      locate(f);
      break;
    }
    case "providerChanged":
      items.push({ type: "note", key: "chat.providerChanged", values: { from: p.value.from, to: p.value.provider } });
      break;
    case "textDelta": {
      continueTurn(f, millis(event), event.seq);
      const type = p.value.kind === TextDelta_Kind.THOUGHT ? "thought" : "assistant";
      const last = items.at(-1);
      // Consecutive chunks of the same kind are one message.
      if (last?.type === type) items[items.length - 1] = { ...last, text: last.text + p.value.text } as Item;
      else items.push(type === "assistant" ? { type, text: p.value.text, at: millis(event), seq: event.seq } : { type, text: p.value.text, at: millis(event) });
      break;
    }
    case "toolCall": {
      const found = items[f.tools.get(p.value.id) ?? -1];
      // A tool that asks through a form, such as AskUserQuestion, shows as the form alone.
      if (found?.type === "form") break;
      const old = found?.type === "tool" ? found : undefined;
      // A late update to a tool whose call is above where the log begins: it shows once that is read in.
      if (partial && !p.value.title && !old) break;
      // Late updates to a tool from an ended turn stay with it; only a new tool continues.
      if (!old) continueTurn(f, millis(event), event.seq);
      // Updates carry only what changed.
      const next = {
        type: "tool" as const,
        id: p.value.id,
        title: p.value.title || old?.title || "",
        kind: p.value.kind || old?.kind || "",
        status: p.value.status || old?.status || "",
        input: p.value.input || old?.input || "",
        output: p.value.output || old?.output || "",
        agents: p.value.agents.length ? p.value.agents : (old?.agents ?? []),
        images: p.value.images.length ? p.value.images : (old?.images ?? []),
        imagesSeq: p.value.images.length ? event.seq : (old?.imagesSeq ?? 0n),
      };
      if (old) items[f.tools.get(p.value.id)!] = next;
      else f.tools.set(p.value.id, items.push(next) - 1);
      break;
    }
    case "permissionRequest":
      items.push({ type: "permission", requestId: p.value.requestId, title: p.value.title, options: p.value.options });
      break;
    case "formRequest": {
      const form: Item = {
        type: "form",
        requestId: p.value.requestId,
        message: p.value.message,
        schema: p.value.schema ?? {},
        url: p.value.url || undefined,
        ...(p.value.toolCallId ? { toolId: p.value.toolCallId } : {}),
      };
      // In place of the tool that asks, so the question is shown once, where it was asked.
      const i = p.value.toolCallId ? (f.tools.get(p.value.toolCallId) ?? -1) : -1;
      if (items[i]?.type === "tool") items[i] = form;
      else if (p.value.toolCallId) f.tools.set(p.value.toolCallId, items.push(form) - 1);
      else items.push(form);
      break;
    }
    case "permissionResolved": {
      const i = items.findIndex((it) => (it.type === "permission" || it.type === "form") && it.requestId === p.value.requestId);
      const it = items[i];
      if (it?.type === "permission") items[i] = { ...it, answer: p.value.optionId || "cancelled" };
      else if (it?.type === "form") items[i] = { ...it, answer: p.value.optionId || "cancelled", content: p.value.content };
      break;
    }
    case "turnStarted":
      f.turn = items.push({ type: "turn", seq: event.seq, startedAt: millis(event) }) - 1;
      break;
    case "turnEnded": {
      const i = f.turn;
      if (i >= 0) items[i] = { ...(items[i] as Extract<Item, { type: "turn" }>), endedAt: millis(event) };
      // A compaction the agent never said the end of, as when it died, is over with the turn.
      for (let j = i + 1; i >= 0 && j < items.length; j++) {
        const it = items[j];
        if (it.type === "compaction" && it.status === "in_progress") items[j] = { ...it, status: "cancelled" };
      }
      if (p.value.error) items.push({ type: "error", text: p.value.error, at: millis(event) });
      // Cut short by the host's restart and going on: the next turn says so. The reasons are
      // the ones TurnEnded.stopReason documents.
      else if (p.value.stopReason && p.value.stopReason !== "end_turn" && p.value.stopReason !== "host_restarted") items.push({ type: "note", key: "chat.turnEnded", values: { reason: p.value.stopReason } });
      break;
    }
    case "plan": {
      // A plan is sent whole each time it changes; the turn shows each of its plans once, as it stands.
      const turn = items.findLastIndex((it) => it.type === "user");
      const i = items.findLastIndex((it) => it.type === "plan" && it.id === p.value.id);
      const plan: Item = { type: "plan", id: p.value.id, entries: p.value.entries, markdown: p.value.markdown || undefined };
      if (p.value.removed) {
        if (i > turn) {
          items.splice(i, 1);
          locate(f);
        }
      } else if (i > turn) items[i] = plan;
      else items.push(plan);
      break;
    }
    case "notice":
      items.push({ type: "notice", severity: p.value.severity, title: p.value.title, description: p.value.description });
      break;
    case "compaction": {
      // Its end takes the place of its start.
      const i = items.findLastIndex((it) => it.type === "compaction" && it.id === p.value.id);
      const next: Item = { type: "compaction", id: p.value.id, status: p.value.status, summary: p.value.summary, error: p.value.error };
      if (i >= 0) items[i] = next;
      else items.push(next);
      break;
    }
    case "promptSuggestions":
      f.suggestions = p.value.suggestions.length ? p.value.suggestions : undefined;
      break;
    case "turnChanges":
      items.push({ type: "changes", before: p.value.before, after: p.value.after, files: p.value.files, additions: p.value.additions, deletions: p.value.deletions });
      break;
    case "modeChanged":
      items.push({ type: "note", key: p.value.mode === ThreadMode.TERMINAL ? "chat.toTerminal" : "chat.fromTerminal" });
      break;
    case "raw":
      items.push({ type: "raw", method: p.value.method, json: p.value.params ? JSON.stringify(toJson(ValueSchema, p.value.params), null, 2) : "" });
      break;
  }
}

export type Turn = Extract<Item, { type: "turn" }>;
export type Block = Item | { turn: Turn; work: Item[] };

// A workflow's agents stay in view, as they go on after the turn that started them.
export const isWork = (item: Item) => item.type === "thought" || (item.type === "tool" && item.agents.length === 0) || item.type === "raw";

/**
 * Lays a transcript out for reading. Within each turn, the steps the agent took
 * (thinking, tool calls, and what it said along the way) become one foldable block,
 * and the turn's last message stands on its own as the answer. Questions to the
 * user, errors and notes always stay in view.
 */
export function blocks(items: Item[]): Block[] {
  const out: Block[] = [];
  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (item.type !== "turn") {
      out.push(item);
      continue;
    }
    let end = i + 1;
    while (end < items.length && items[end].type !== "turn" && items[end].type !== "user") end++;
    const rest = items.slice(i + 1, end);
    const answer = item.endedAt === undefined ? -1 : rest.findLastIndex((it) => it.type === "assistant");
    const work = rest.filter((it, j) => j !== answer && (isWork(it) || it.type === "assistant"));
    if (work.some(isWork) || item.endedAt === undefined) out.push({ turn: item, work });
    else work.length = 0;
    // What is not folded stays in its original order.
    const folded = new Set(work);
    out.push(...rest.filter((it, j) => j === answer || !folded.has(it)));
    i = end - 1;
  }
  return out;
}
