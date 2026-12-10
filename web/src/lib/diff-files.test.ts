import { describe, expect, it } from "vitest";
import { isLargeDiff } from "@/lib/diff-files";

describe("isLargeDiff", () => {
  const file = (rows: number, line = "a") => ({ unifiedLineCount: rows, additionLines: [line], deletionLines: [] });
  it("holds back many rows or a very long line", () => {
    expect(isLargeDiff(file(10))).toBe(false);
    expect(isLargeDiff(file(1001))).toBe(true);
    expect(isLargeDiff(file(1, "a".repeat(2001)))).toBe(true);
  });
});
