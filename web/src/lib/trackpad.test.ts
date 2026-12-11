import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { type PointerAct, Trackpad, type TouchEvent } from "./trackpad";

// Written by Go's internal/rules tests (go test ./internal/rules -update), which check the apps' rules against it.
const cases: { name: string; events: TouchEvent[]; acts: PointerAct[] }[] = JSON.parse(
  readFileSync(new URL("../../../internal/rules/testdata/trackpad.json", import.meta.url), "utf8"),
);

// Go may fuse a multiply and an add where JavaScript rounds twice: the last digits may differ.
const rounded = (acts: PointerAct[]) => acts.map((a) => ({ ...a, x: Math.round(a.x * 1e6) / 1e6, y: Math.round(a.y * 1e6) / 1e6 }));

describe("Trackpad, as Go's", () => {
  it.each(cases.map((c) => [c.name, c] as const))("%s", (_, c) => {
    const pad = new Trackpad();
    expect(rounded(c.events.flatMap((e) => pad.feed(e)))).toEqual(rounded(c.acts));
  });
});
