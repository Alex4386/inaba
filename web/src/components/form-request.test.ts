import type { JsonObject } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { answersOf, fieldsOf, hostOf } from "./form-request";

// As the Claude adapter renders AskUserQuestion: a pick, several picks, and each one's own answer.
const schema: JsonObject = {
  type: "object",
  properties: {
    question_0: { type: "string", title: "Store", oneOf: [{ const: "Redis", title: "Redis", description: "in memory" }, { const: "SQLite", title: "SQLite" }] },
    question_0_custom: { type: "string", title: "Other" },
    question_1: { type: "array", description: "Which ones?", items: { anyOf: [{ const: "a", title: "A" }, { const: "b", title: "B" }] } },
    count: { type: "integer" },
    ok: { type: "boolean" },
  },
};

describe("fieldsOf", () => {
  it("reads picks, several picks, text, numbers and switches in order", () => {
    const f = fieldsOf(schema);
    expect(f.map((x) => x.key)).toEqual(["question_0", "question_0_custom", "question_1", "count", "ok"]);
    expect(f[0]).toMatchObject({ title: "Store", multiple: false, choices: [{ value: "Redis", title: "Redis", description: "in memory" }, { value: "SQLite", title: "SQLite" }] });
    expect(f[1].choices).toBeUndefined();
    expect(f[2]).toMatchObject({ multiple: true, choices: [{ value: "a", title: "A" }, { value: "b", title: "B" }] });
  });
});

describe("answersOf", () => {
  it("leaves out what was not answered and sends numbers as numbers", () => {
    expect(answersOf(fieldsOf(schema), { question_0: "Redis", question_0_custom: "", question_1: [], count: "3", ok: false })).toEqual({ question_0: "Redis", count: 3, ok: false });
  });
});

describe("hostOf", () => {
  it("names where a page takes the person", () => {
    expect(hostOf("https://auth.example.com/login?x=1")).toBe("auth.example.com");
    expect(hostOf("not a url")).toBe("not a url");
  });
});
