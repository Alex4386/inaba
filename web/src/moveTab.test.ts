import { expect, test } from "vitest";
import { type Docks, newTabId, oneChanges } from "@/lib/tabs";

test("newTabId opens any surface as many times as wanted", () => {
  expect(newTabId("shell", [])).toBe("shell-1");
  expect(newTabId("shell", ["shell-1", "shell-3"])).toBe("shell-2");
  expect(newTabId("browser", ["browser-1"])).toBe("browser-2");
  expect(newTabId("changes", ["changes-1"])).toBe("changes-1");
  expect(newTabId("changes", [])).toBe("changes-1");
  expect(newTabId("changes", ["shell-1", "changes-2"])).toBe("changes-2");
});

test("oneChanges drops a second changes tab from a saved layout", () => {
  const docks: Docks<"right" | "bottom"> = { right: { open: true, tabs: ["changes-1", "changes-2", "shell-1"], active: "changes-2" }, bottom: { open: false, tabs: ["changes-3"] } };
  const fixed = oneChanges(docks);
  expect(fixed.right).toEqual({ open: true, tabs: ["changes-1", "shell-1"], active: undefined });
  expect(fixed.bottom.tabs).toEqual([]);
  expect(oneChanges(fixed)).toEqual(fixed);
});
