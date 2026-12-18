// A thread's conversation as the host folds it (ThreadService.SubscribeLog): the deltas it streams,
// applied to the copy on screen, and its items in the shape the thread view draws.
import { timestampMs, type Timestamp } from "@bufbuild/protobuf/wkt";
import { type AgentFrom, type Attachment, type FormField, type FormPair, type Plan_Entry, type PermissionRequest_Option, type ReachAsk, type SentTo, type ThreadLogBlock, type ThreadLogDelta, type ThreadLogItem, ThreadLogItem_Note_Kind, type WorkflowAgent } from "@/gen/inaba/v1/host_pb";
import type { MessageKey } from "@/lib/i18n";

export type Item =
  // from is set on a message another thread's agent sent through inaba.
  | { type: "user"; text: string; at: number; seq: bigint; attachments: Attachment[]; from?: AgentFrom }
  | { type: "assistant"; text: string; at: number; seq: bigint }
  | { type: "thought" | "error"; text: string; at: number }
  // One of the agent's plans for the turn, as it last stood: its checklist, a subagent's, or the
  // approved plan, written as markdown. id is empty for an agent that keeps one plan.
  | { type: "plan"; id: string; entries: Plan_Entry[]; markdown?: string }
  // Something the agent wants noticed, such as a limit coming up.
  // sentTo is where the thread's conversation was sent, for a notice that says so.
  | { type: "notice"; severity: string; title: string; description: string; sentTo?: SentTo }
  // The agent compacting its context, by itself or on /compact; status is in_progress, completed, failed or cancelled.
  | { type: "compaction"; id: string; status: string; summary: string; error: string }
  // A line of the UI's own, kept as a message key so it follows the language setting.
  | { type: "note"; key: MessageKey; values?: Record<string, string> }
  // inaba's own message carrying on a turn the host's restart cut short, in place of a person's.
  | { type: "restarted"; at: number }
  // agents are those of a background workflow the call started, such as an ultracode run. images are
  // those the tool gave back, and imagesSeq the event that carried them, which GetAttachment reads them from. at is
  // when the call began; unset from a host from before it said. endedAt is when it completed or failed, unset while it runs.
  | { type: "tool"; id: string; title: string; kind: string; status: string; input: string; output: string; agents: WorkflowAgent[]; images: Attachment[]; imagesSeq: bigint; at?: number; endedAt?: number }
  // reach is set on inaba's own question, whether its agent tools may reach another thread.
  | { type: "permission"; requestId: string; title: string; options: PermissionRequest_Option[]; answer?: string; reach?: ReachAsk }
  /** A form the agent asks the person to fill in, such as its questions; answer is accept, decline or cancelled, and pairs what was answered. */
  | { type: "form"; requestId: string; message: string; fields: FormField[]; pairs: FormPair[]; url?: string; answer?: string }
  | { type: "raw"; method: string; json: string }
  // What a turn changed in the folder, as the two snapshots around it.
  | { type: "changes"; before: string; after: string; files: number; additions: number; deletions: number }
  // Marks where a turn began and, once it is over, when it ended. An own turn is work the agent
  // did after its turn had ended, such as reporting a background task.
  | { type: "turn"; seq: bigint; startedAt: number; endedAt?: number; own?: boolean };

export type Turn = Extract<Item, { type: "turn" }>;

// The host leaves a time out when the event had none: it shows as now.
const ms = (t?: Timestamp) => (t ? timestampMs(t) : Date.now());

const notes: Record<ThreadLogItem_Note_Kind, MessageKey | undefined> = {
  [ThreadLogItem_Note_Kind.UNSPECIFIED]: undefined,
  [ThreadLogItem_Note_Kind.REWOUND]: "chat.rewound",
  [ThreadLogItem_Note_Kind.REWOUND_ELSEWHERE]: "chat.rewoundElsewhere",
  [ThreadLogItem_Note_Kind.PROVIDER_CHANGED]: "chat.providerChanged",
  [ThreadLogItem_Note_Kind.TURN_ENDED]: "chat.turnEnded",
  [ThreadLogItem_Note_Kind.TO_TERMINAL]: "chat.toTerminal",
  [ThreadLogItem_Note_Kind.FROM_TERMINAL]: "chat.fromTerminal",
  [ThreadLogItem_Note_Kind.STOP_ASKED]: "chat.stopAsked",
};

/** An item as the host sent it, in the shape the view draws; a kind this web UI does not know is a raw line. */
export function itemOf({ kind: k }: ThreadLogItem): Item {
  switch (k.case) {
    case "user":
      return { type: "user", text: k.value.text, at: ms(k.value.at), seq: k.value.seq, attachments: k.value.attachments, from: k.value.from };
    case "assistant":
      return { type: "assistant", text: k.value.text, at: ms(k.value.at), seq: k.value.seq };
    case "thought":
    case "error":
      return { type: k.case, text: k.value.text, at: ms(k.value.at) };
    case "plan":
      return { type: "plan", id: k.value.id, entries: k.value.entries, markdown: k.value.markdown };
    case "notice":
      return { type: "notice", severity: k.value.severity, title: k.value.title, description: k.value.description, sentTo: k.value.sentTo };
    case "compaction":
      return { type: "compaction", id: k.value.id, status: k.value.status, summary: k.value.summary, error: k.value.error };
    case "note": {
      const { kind, from, to, reason } = k.value;
      const key = notes[kind];
      if (!key) break;
      return { type: "note", key, values: kind === ThreadLogItem_Note_Kind.PROVIDER_CHANGED || kind === ThreadLogItem_Note_Kind.STOP_ASKED ? { from, to } : kind === ThreadLogItem_Note_Kind.TURN_ENDED ? { reason } : undefined };
    }
    case "restarted":
      return { type: "restarted", at: ms(k.value.at) };
    case "tool":
      return { type: "tool", id: k.value.id, title: k.value.title, kind: k.value.kind, status: k.value.status, input: k.value.input, output: k.value.output, agents: k.value.agents, images: k.value.images, imagesSeq: k.value.imagesSeq, at: k.value.at && timestampMs(k.value.at), endedAt: k.value.endedAt && timestampMs(k.value.endedAt) };
    case "permission":
      return { type: "permission", requestId: k.value.requestId, title: k.value.title, options: k.value.options, answer: k.value.answer, reach: k.value.reach };
    case "form":
      return { type: "form", requestId: k.value.requestId, message: k.value.message, fields: k.value.fields, pairs: k.value.pairs, url: k.value.url, answer: k.value.answer };
    case "raw":
      return { type: "raw", method: k.value.method, json: k.value.json };
    case "changes":
      return { type: "changes", before: k.value.before, after: k.value.after, files: k.value.files, additions: k.value.additions, deletions: k.value.deletions };
    case "turn":
      return { type: "turn", seq: k.value.seq, startedAt: ms(k.value.startedAt), endedAt: k.value.endedAt && timestampMs(k.value.endedAt), own: k.value.own || undefined };
  }
  return { type: "raw", method: k.case ?? "", json: "" };
}

// suggestions: what the agent offers the person to say next, until they say something. sideForkSeq:
// where /side forks, 0 until a turn has ended. firstSeq: the first event read in, for reading further back.
export type Log = { items: Item[]; blocks: ThreadLogBlock[]; lastSeq: bigint; firstSeq: bigint; partial: boolean; suggestions?: string[]; sideForkSeq: bigint };

export const emptyLog: Log = { items: [], blocks: [], lastSeq: 0n, firstSeq: 0n, partial: false, sideForkSeq: 0n };

/**
 * The log with one of SubscribeLog's deltas applied: resized to its counts, the entries it carries put
 * at their places, the rest taken whole. Items not in it stay the same objects, so their rows do not draw again.
 */
export function applyDelta(log: Log, d: ThreadLogDelta): Log {
  const items = log.items.slice(0, d.itemCount);
  items.length = d.itemCount;
  for (const e of d.items) if (e.item) items[e.index] = itemOf(e.item);
  const blocks = log.blocks.slice(0, d.blockCount);
  blocks.length = d.blockCount;
  for (const b of d.blocks) if (b.block) blocks[b.index] = b.block;
  return { items, blocks, lastSeq: d.lastSeq, firstSeq: d.firstSeq, partial: d.partial, suggestions: d.suggestions?.texts, sideForkSeq: d.sideForkSeq };
}

export type Block = { key: string } & ({ item: Item } | { turn: Turn; work: Item[] });

/**
 * The log laid out for reading, as the host laid it out: a turn's steps folded into one work block,
 * the answer, questions, errors and notes on their own. Keys stay with a block as older turns are read in.
 */
export const laidOut = ({ items, blocks }: Log): Block[] =>
  blocks.flatMap((b): Block[] => {
    if (b.kind.case === "item") return items[b.kind.value] ? [{ key: b.key, item: items[b.kind.value] }] : [];
    if (b.kind.case !== "work") return [];
    const turn = items[b.kind.value.turn];
    return turn?.type === "turn" ? [{ key: b.key, turn, work: b.kind.value.items.map((i) => items[i]).filter(Boolean) }] : [];
  });
