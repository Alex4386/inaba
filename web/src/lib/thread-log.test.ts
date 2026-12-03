import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { EventSchema, TextDelta_Kind } from "@/gen/inaba/v1/host_pb";
import { apply, applyAll, type Log } from "./thread-log";

const time = { seconds: 1_700_000_000n, nanos: 0 };
const events = [
  create(EventSchema, { seq: 1n, time, payload: { case: "userMessage", value: { text: "hi" } } }),
  create(EventSchema, { seq: 2n, time, payload: { case: "turnStarted", value: {} } }),
  create(EventSchema, { seq: 3n, time, payload: { case: "textDelta", value: { kind: TextDelta_Kind.THOUGHT, text: "hm" } } }),
  create(EventSchema, { seq: 4n, time, payload: { case: "toolCall", value: { id: "t", title: "ls", status: "pending" } } }),
  create(EventSchema, { seq: 5n, time, payload: { case: "toolCall", value: { id: "t", status: "completed", output: "a" } } }),
  create(EventSchema, { seq: 6n, time, payload: { case: "textDelta", value: { text: "he" } } }),
  create(EventSchema, { seq: 7n, time, payload: { case: "textDelta", value: { text: "llo" } } }),
  create(EventSchema, { seq: 8n, time, payload: { case: "turnEnded", value: { stopReason: "end_turn" } } }),
];
const empty: Log = { items: [], lastSeq: 0n };

describe("applyAll", () => {
  it("folds a batch as one event at a time would", () => {
    let one = empty;
    for (const e of events) one = apply(one, e);
    const batched = applyAll(applyAll(empty, events.slice(0, 3)), events.slice(3));
    expect(batched).toEqual(one);
  });

  it("folds a log read from partway as the whole would, once the rest is read in", () => {
    const rewound = create(EventSchema, { seq: 9n, time, payload: { case: "rewound", value: { toSeq: 1n } } });
    const all = [...events, rewound];
    // From inside the tool call: its update and a rewind above where it begins show nothing.
    expect(applyAll(empty, all.slice(4)).items.some((it) => it.type === "tool" || it.type === "user")).toBe(false);
    expect(applyAll(empty, all.slice(4, 8)).items.filter((it) => it.type === "assistant")).toHaveLength(1);
    // From the start, the same update is kept with its call.
    expect(applyAll(empty, events).items.find((it) => it.type === "tool")).toMatchObject({ status: "completed", output: "a" });
  });

  it("keeps a tool's images, and the event they came in, through updates without them", () => {
    const image = { mimeType: "image/png", size: 3n };
    const log = applyAll(empty, [
      create(EventSchema, { seq: 1n, time, payload: { case: "toolCall", value: { id: "t", title: "Read a.png" } } }),
      create(EventSchema, { seq: 2n, time, payload: { case: "toolCall", value: { id: "t", images: [image] } } }),
      create(EventSchema, { seq: 3n, time, payload: { case: "toolCall", value: { id: "t", status: "completed" } } }),
    ]);
    expect(log.items.find((it) => it.type === "tool")).toMatchObject({ status: "completed", images: [image], imagesSeq: 2n });
  });

  it("skips what a resumed stream sends again", () => {
    const once = applyAll(empty, events);
    expect(applyAll(applyAll(empty, events.slice(0, 5)), events.slice(2))).toEqual(once);
  });
});

describe("forms", () => {
  it("shows the agent's form, then what it was answered with", () => {
    const schema = { type: "object", properties: { question_0: { type: "string", oneOf: [{ const: "A", title: "A" }] } } };
    const log = applyAll(empty, [
      create(EventSchema, { seq: 1n, time, payload: { case: "formRequest", value: { requestId: "r", message: "Which?", schema } } }),
      create(EventSchema, { seq: 2n, time, payload: { case: "permissionResolved", value: { requestId: "r", optionId: "accept", content: { question_0: "A" } } } }),
    ]);
    expect(log.items).toEqual([{ type: "form", requestId: "r", message: "Which?", schema, answer: "accept", content: { question_0: "A" } }]);
  });
  it("stands in for the tool that asks, there and for its later updates", () => {
    const log = applyAll(empty, [
      create(EventSchema, { seq: 1n, time, payload: { case: "toolCall", value: { id: "t", title: "Which?" } } }),
      create(EventSchema, { seq: 2n, time, payload: { case: "formRequest", value: { requestId: "r", message: "Which?", toolCallId: "t" } } }),
      create(EventSchema, { seq: 3n, time, payload: { case: "toolCall", value: { id: "t", status: "completed" } } }),
    ]);
    expect(log.items.filter((it) => it.type !== "turn").map((it) => it.type)).toEqual(["form"]);
  });
});

describe("plans, notices and suggestions", () => {
  const ev = (seq: bigint, payload: MessageInitShape<typeof EventSchema>["payload"]) => create(EventSchema, { seq, time, payload });
  it("keeps each plan of the turn by id, drops one taken down, and offers suggestions until the person speaks", () => {
    const log = applyAll(empty, [
      ev(1n, { case: "userMessage", value: { text: "go" } }),
      ev(2n, { case: "plan", value: { id: "plan", entries: [{ content: "a", status: "pending" }] } }),
      ev(3n, { case: "plan", value: { id: "approved", markdown: "# Do it" } }),
      ev(4n, { case: "plan", value: { id: "plan", entries: [{ content: "a", status: "completed" }] } }),
      ev(5n, { case: "plan", value: { id: "plan:sub", entries: [{ content: "b" }] } }),
      ev(6n, { case: "plan", value: { id: "plan:sub", removed: true } }),
      ev(7n, { case: "notice", value: { severity: "warning", title: "Limit", description: "soon" } }),
      ev(8n, { case: "promptSuggestions", value: { suggestions: ["run the tests"] } }),
    ]);
    expect(log.items.filter((it) => it.type === "plan").map((it) => [it.id, it.markdown ?? it.entries[0]?.status])).toEqual([
      ["plan", "completed"],
      ["approved", "# Do it"],
    ]);
    expect(log.items.at(-1)).toEqual({ type: "notice", severity: "warning", title: "Limit", description: "soon" });
    expect(log.suggestions).toEqual(["run the tests"]);
    expect(apply(log, ev(9n, { case: "userMessage", value: { text: "ok" } })).suggestions).toBeUndefined();
  });
});

describe("compactions", () => {
  const ev = (seq: bigint, payload: MessageInitShape<typeof EventSchema>["payload"]) => create(EventSchema, { seq, time, payload });
  const compactions = (log: Log) => log.items.flatMap((it) => (it.type === "compaction" ? [[it.id, it.status, it.summary]] : []));

  it("shows each once, as it last stood, and ends one left going with its turn", () => {
    const log = applyAll(empty, [
      ev(1n, { case: "turnStarted", value: {} }),
      ev(2n, { case: "compaction", value: { id: "a", status: "in_progress" } }),
      ev(3n, { case: "compaction", value: { id: "a", status: "completed", summary: "we did it" } }),
      ev(4n, { case: "compaction", value: { id: "b", status: "in_progress" } }),
      ev(5n, { case: "turnEnded", value: {} }),
    ]);
    expect(compactions(log)).toEqual([
      ["a", "completed", "we did it"],
      ["b", "cancelled", ""],
    ]);
  });
});

describe("rewinds", () => {
  const ev = (seq: bigint, payload: MessageInitShape<typeof EventSchema>["payload"]) => create(EventSchema, { seq, time, payload });
  const two = [
    ev(1n, { case: "userMessage", value: { text: "one" } }),
    ev(2n, { case: "textDelta", value: { text: "a" } }),
    ev(3n, { case: "userMessage", value: { text: "two" } }),
    ev(4n, { case: "textDelta", value: { text: "b" } }),
    ev(5n, { case: "promptSuggestions", value: { suggestions: ["more"] } }),
  ];
  const rewind = (seq: bigint, toSeq: bigint) => ev(seq, { case: "rewound", value: { toSeq } });
  const types = (log: Log) => log.items.map((it) => it.type);

  it("cuts at the message rewound to, notes it once for rewinds in a row, and drops the dead turn's suggestions", () => {
    const log = applyAll(empty, [...two, rewind(6n, 3n)]);
    expect(types(log)).toEqual(["user", "assistant", "note"]);
    expect(log.suggestions).toBeUndefined();
    // Not found in a log read from the start: nothing more to cut, still one note.
    expect(types(apply(log, rewind(7n, 99n)))).toEqual(["user", "assistant", "note"]);
  });

  it("leaves no note when no message of the person's is left", () => {
    expect(applyAll(empty, [...two, rewind(6n, 1n)]).items).toEqual([]);
  });

  it("clears a partial log when the message rewound to was not read in", () => {
    expect(applyAll(empty, [...two.slice(2), rewind(6n, 1n)]).items).toEqual([]);
  });
});
