import { create } from "@bufbuild/protobuf";
import { describe, expect, it } from "vitest";
import { UsageSummarySchema } from "@/gen/inaba/v1/host_pb";
import { usageAcross } from "./usage";

const summary = (currency: string, cost: number, tokens: bigint, provider: string) =>
  create(UsageSummarySchema, {
    currency,
    totals: { cost, totalTokens: tokens, turns: 1 },
    days: [{ date: "2026-12-17", totals: { cost, totalTokens: tokens } }],
    providers: [{ id: provider, totals: { cost, totalTokens: tokens } }],
  });

describe("usageAcross", () => {
  it("sums hosts, stacks days by host and merges providers", () => {
    const u = usageAcross([
      { hostId: "a", summary: summary("USD", 1, 10n, "claude") },
      { hostId: "b", summary: summary("USD", 3, 5n, "claude") },
    ]);
    expect(u.currency).toBe("USD");
    expect(u.totals.cost).toBe(4);
    expect(u.totals.totalTokens).toBe(15n);
    expect(u.totals.turns).toBe(2);
    expect(u.hosts.map((h) => h.id)).toEqual(["b", "a"]);
    expect(u.byDay.days[0].providers.map((h) => h.id)).toEqual(["a", "b"]);
    expect(u.providers).toHaveLength(1);
    expect(u.providers[0].totals?.cost).toBe(4);
  });
  it("shows tokens when the hosts' currencies differ", () => {
    expect(usageAcross([{ hostId: "a", summary: summary("USD", 1, 1n, "x") }, { hostId: "b", summary: summary("EUR", 1, 1n, "x") }]).currency).toBe("");
  });
});
