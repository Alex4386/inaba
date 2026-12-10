import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { ThreadLogDeltaSchema, ThreadLogItem_Note_Kind, ThreadLogItemSchema } from "@/gen/inaba/v1/host_pb";
import { applyDelta, emptyLog, itemOf, laidOut } from "./thread-log";

const user = (text: string, seq: bigint) => ({ kind: { case: "user" as const, value: { text, seq } } });
const answer = (text: string) => ({ kind: { case: "assistant" as const, value: { text, seq: 3n } } });

// What the host sends for "hi", a turn with one step and its answer, then the answer growing.
const snapshot = create(ThreadLogDeltaSchema, {
  itemCount: 4,
  items: [
    { index: 0, item: user("hi", 1n) },
    { index: 1, item: { kind: { case: "turn", value: { seq: 2n } } } },
    { index: 2, item: { kind: { case: "thought", value: { text: "hm" } } } },
    { index: 3, item: answer("he") },
  ],
  blockCount: 3,
  blocks: [
    { index: 0, block: { key: "s1", kind: { case: "item", value: 0 } } },
    { index: 1, block: { key: "s2", kind: { case: "work", value: { turn: 1, items: [2] } } } },
    { index: 2, block: { key: "s3", kind: { case: "item", value: 3 } } },
  ],
  lastSeq: 4n,
  firstSeq: 1n,
  suggestions: { texts: ["go on"] },
});

describe("applyDelta", () => {
  it("takes a snapshot whole and lays it out by the host's blocks", () => {
    const log = applyDelta(emptyLog, snapshot);
    expect(log.items.map((it) => it.type)).toEqual(["user", "turn", "thought", "assistant"]);
    expect(log.suggestions).toEqual(["go on"]);
    const blocks = laidOut(log);
    expect(blocks.map((b) => b.key)).toEqual(["s1", "s2", "s3"]);
    expect(blocks[1]).toMatchObject({ turn: { type: "turn", seq: 2n }, work: [{ type: "thought", text: "hm" }] });
  });

  it("replaces only the items a delta carries, keeps the rest as they were, and drops what is past the count", () => {
    const log = applyDelta(emptyLog, snapshot);
    const grown = applyDelta(log, create(ThreadLogDeltaSchema, { itemCount: 4, items: [{ index: 3, item: answer("hello") }], blockCount: 3, lastSeq: 5n, firstSeq: 1n }));
    expect(grown.items[3]).toMatchObject({ text: "hello" });
    expect(grown.items[0]).toBe(log.items[0]);
    expect(grown.blocks).toEqual(log.blocks);
    expect(grown.suggestions).toBeUndefined();
    // A rewind to the first message, with its note.
    const rewound = applyDelta(
      grown,
      create(ThreadLogDeltaSchema, {
        itemCount: 1,
        items: [{ index: 0, item: { kind: { case: "note", value: { kind: ThreadLogItem_Note_Kind.REWOUND } } } }],
        blockCount: 1,
        blocks: [{ index: 0, block: { key: "top+1", kind: { case: "item", value: 0 } } }],
        lastSeq: 6n,
      }),
    );
    expect(rewound.items).toEqual([{ type: "note", key: "chat.rewound", values: undefined }]);
    expect(laidOut(rewound).map((b) => b.key)).toEqual(["top+1"]);
  });
});

it("says what the agent was asked to stop", () => {
  expect(itemOf(create(ThreadLogItemSchema, { kind: { case: "note", value: { kind: ThreadLogItem_Note_Kind.STOP_ASKED, to: "Watch the build" } } }))).toEqual({
    type: "note",
    key: "chat.stopAsked",
    values: { from: "", to: "Watch the build" },
  });
});
