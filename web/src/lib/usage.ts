import { create } from "@bufbuild/protobuf";
import { type UsageSummary, type UsageSummary_Group, UsageSummary_GroupSchema, UsageSummarySchema, type UsageTotals, UsageTotalsSchema } from "@/gen/inaba/v1/host_pb";

// Series colors for usage charts. The theme's --chart-1..5 are one CVD-checked palette, so a
// sixth series is never a made-up hue: everything past the fifth folds into "other".

// Written out in full so Tailwind finds the class names.
const fills = ["fill-chart-1", "fill-chart-2", "fill-chart-3", "fill-chart-4", "fill-chart-5"];
const backgrounds = ["bg-chart-1", "bg-chart-2", "bg-chart-3", "bg-chart-4", "bg-chart-5"];
export const otherTone = { fill: "fill-muted-foreground/40", bg: "bg-muted-foreground/40" };

export interface Tone {
  fill: string;
  bg: string;
  /** Folded into "other": past the palette's five colors. */
  other: boolean;
}

/**
 * A color per id, by the ids' sorted order rather than by how much each used, so a series
 * keeps its color when the ranking changes.
 * shortcut: colors follow the ids present in one summary, so a provider that only appears in a
 * longer range can shift the others; key colors to the host's provider list if that bothers people.
 */
export function seriesTones(ids: string[]): Map<string, Tone> {
  const sorted = [...new Set(ids)].sort();
  return new Map(sorted.map((id, i) => [id, i < fills.length ? { fill: fills[i], bg: backgrounds[i], other: false } : { ...otherTone, other: true }]));
}

/** What several hosts' usage summaries come to together: totals, days stacked by host, and providers merged. */
export interface UsageAcross {
  /** The one currency every cost here is in; empty when none reported one or the hosts' differ, so tokens are shown. */
  currency: string;
  totals: UsageTotals;
  /** A summary whose days are stacked by host (each day's providers are its hosts), for the per-day chart. */
  byDay: UsageSummary;
  /** Each host's totals, and the providers of all of them merged, most first by cost then tokens. */
  hosts: UsageSummary_Group[];
  providers: UsageSummary_Group[];
}

const add = (a: UsageTotals, b?: UsageTotals) => {
  if (!b) return a;
  a.cost += b.cost;
  a.inputTokens += b.inputTokens;
  a.outputTokens += b.outputTokens;
  a.cachedReadTokens += b.cachedReadTokens;
  a.cachedWriteTokens += b.cachedWriteTokens;
  a.thoughtTokens += b.thoughtTokens;
  a.totalTokens += b.totalTokens;
  a.turns += b.turns;
  a.threads += b.threads;
  return a;
};
const empty = () => create(UsageTotalsSchema);
const most = (groups: UsageSummary_Group[]) => groups.sort((x, y) => (y.totals?.cost ?? 0) - (x.totals?.cost ?? 0) || Number((y.totals?.totalTokens ?? 0n) - (x.totals?.totalTokens ?? 0n)));

/** Sums the summaries of several hosts, keyed by host id. Days are matched by date, each host's own local date. */
export function usageAcross(summaries: { hostId: string; summary: UsageSummary }[]): UsageAcross {
  const currencies = new Set(summaries.map((s) => s.summary.currency).filter(Boolean));
  const totals = empty();
  const days = new Map<string, { totals: UsageTotals; hosts: UsageSummary_Group[] }>();
  const providers = new Map<string, UsageTotals>();
  const hosts: UsageSummary_Group[] = [];
  for (const { hostId, summary } of summaries) {
    add(totals, summary.totals);
    hosts.push(create(UsageSummary_GroupSchema, { id: hostId, totals: add(empty(), summary.totals) }));
    for (const d of summary.days) {
      const day = days.get(d.date) ?? { totals: empty(), hosts: [] };
      add(day.totals, d.totals);
      day.hosts.push(create(UsageSummary_GroupSchema, { id: hostId, totals: add(empty(), d.totals) }));
      days.set(d.date, day);
    }
    for (const p of summary.providers) providers.set(p.id, add(providers.get(p.id) ?? empty(), p.totals));
  }
  const byDay = create(UsageSummarySchema, {
    days: [...days.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([date, d]) => ({ date, totals: d.totals, providers: d.hosts })),
  });
  return {
    currency: currencies.size === 1 ? [...currencies][0] : "",
    totals,
    byDay,
    hosts: most(hosts),
    providers: most([...providers.entries()].map(([id, t]) => create(UsageSummary_GroupSchema, { id, totals: t }))),
  };
}
