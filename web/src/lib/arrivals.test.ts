import { expect, test } from "vitest";
import { arrivals, newArrivals } from "@/lib/arrivals";

test("only what comes in at the end after the first read slides in", () => {
  const a = newArrivals();
  expect(arrivals(a, [], false).size).toBe(0);
  expect(arrivals(a, ["a", "b"], true).size).toBe(0); // the first read
  expect([...arrivals(a, ["a", "b", "c"], true)]).toEqual(["c"]); // came in
  expect([...arrivals(a, ["z", "a", "b", "c"], true)]).toEqual(["c"]); // older, read in above
  expect([...arrivals(a, ["z", "a", "b", "c"], true)]).toEqual(["c"]); // kept
});

test("a thread opened empty slides in its first message", () => {
  const a = newArrivals();
  arrivals(a, [], true);
  expect([...arrivals(a, ["a"], true)]).toEqual(["a"]);
});
