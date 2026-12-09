import { describe, expect, it } from "vitest";
import { answersOf, hostOf } from "./form-request";

describe("answersOf", () => {
  it("leaves out what was not answered and sends numbers as numbers", () => {
    const fields = [
      { key: "question_0", type: "string" },
      { key: "question_0_custom", type: "string" },
      { key: "question_1", type: "array" },
      { key: "count", type: "integer" },
      { key: "ok", type: "boolean" },
    ];
    expect(answersOf(fields, { question_0: "Redis", question_0_custom: "", question_1: [], count: "3", ok: false })).toEqual({ question_0: "Redis", count: 3, ok: false });
  });
});

describe("hostOf", () => {
  it("names where a page takes the person", () => {
    expect(hostOf("https://auth.example.com/login?x=1")).toBe("auth.example.com");
    expect(hostOf("not a url")).toBe("not a url");
  });
});
