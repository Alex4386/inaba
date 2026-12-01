import { expect, test, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import type { Presence } from "@/gen/inaba/v1/server_pb";
import { heldByOther } from "@/components/presence";

test("the seat's holder is oneself in another tab only when among the clients and in no one else's presence", () => {
  const bob = { clients: ["b1"] } as Presence;
  expect(heldByOther("a2", ["a2", "b1"], [bob])).toBe(false);
  expect(heldByOther("b1", ["a2", "b1"], [bob])).toBe(true);
  // An administrator in stealth: neither among the clients nor present.
  expect(heldByOther("s1", ["a2", "b1"], [bob])).toBe(true);
  expect(heldByOther("a2", undefined, [])).toBe(true);
});
