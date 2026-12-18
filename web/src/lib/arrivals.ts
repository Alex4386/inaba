/** What a list has seen of its keys: whether each came in at its end once the list had settled, kept from first sight. */
export interface Arrivals {
  seen: Map<string, boolean>;
  count: number;
  /** Settled on the drawing before: what the next adds came in after. */
  ready: boolean;
}

export const newArrivals = (): Arrivals => ({ seen: new Map(), count: 0, ready: false });

/** The keys that came in at the end once settled: not those there when it was first read, nor older ones read in above. */
export function arrivals(a: Arrivals, keys: string[], settled: boolean): Set<string> {
  keys.forEach((k, i) => {
    if (!a.seen.has(k)) a.seen.set(k, a.ready && i >= a.count);
  });
  a.count = keys.length;
  a.ready = settled;
  return new Set(keys.filter((k) => a.seen.get(k)));
}
