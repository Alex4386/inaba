import { afterEach, expect, test, vi } from "vitest";
import { STALL_MS, stallGuard } from "./reconnect";

afterEach(() => vi.useRealTimers());

test("a stream that goes quiet is cut, one that is heard from is not, and the outer abort reaches it", () => {
  vi.useFakeTimers();
  const outer = new AbortController();
  const guard = stallGuard(outer.signal);
  vi.advanceTimersByTime(STALL_MS - 1000);
  guard.heard();
  vi.advanceTimersByTime(STALL_MS - 1000);
  expect(guard.signal.aborted).toBe(false);
  vi.advanceTimersByTime(2000);
  expect(guard.signal.aborted).toBe(true);
  guard.stop();

  const next = stallGuard(outer.signal);
  outer.abort();
  expect(next.signal.aborted).toBe(true);
  next.stop();
});
