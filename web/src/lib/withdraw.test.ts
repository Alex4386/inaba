import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";

// Written with Go's internal/rules tests, which check rules.Withdrawn against it.
const cases: { name: string; shown: { tag: string; at: number }[]; withdraw: { tag: string; before: number }[]; remove: number[] }[] = JSON.parse(
  readFileSync(new URL("../../../internal/rules/testdata/withdraw.json", import.meta.url), "utf8"),
);

// The service worker's copy of the rule, taken out of public/sw.js as it is served.
const source = readFileSync(new URL("../../public/sw.js", import.meta.url), "utf8");
const worker = { registration: { scope: "https://example.com/ui/" }, location: { origin: "https://example.com" }, addEventListener() {} };
const withdrawn = new Function("self", `${source}\nreturn withdrawn;`)(worker) as (shown: unknown[], ws: unknown[]) => number[];

describe("sw.js's withdrawn, as Go's", () => {
  it.each(cases.map((c) => [c.name, c] as const))("%s", (_, c) => {
    expect(withdrawn(c.shown, c.withdraw)).toEqual(c.remove);
  });
});
