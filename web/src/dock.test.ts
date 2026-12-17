import { expect, test } from "vitest";
import type { SerializedDockview } from "dockview-react";
import { foldPopouts, popoutsOf, readLayout, withMain } from "@/lib/dock";

const leafOf = (dock: SerializedDockview, id: string): { data: { id: string; views: string[]; activeView?: string }; visible?: boolean } | undefined => {
  const walk = (node: any): any => (node.type === "leaf" ? (node.data.id === id ? node : undefined) : node.data.map(walk).find(Boolean));
  return walk(dock.grid.root);
};

test("readLayout turns the docks of before into groups beside and below the conversation", () => {
  const old = { right: { open: true, tabs: ["changes-1", "shell-1", "changes-2"], active: "shell-1" }, bottom: { open: false, tabs: ["files-1"] }, pages: { "browser-1": "p1" }, driver: "c1", left: { tabs: ["x"] } };
  const l = readLayout(JSON.stringify(old))!;
  expect(l.pages).toEqual({ "browser-1": "p1" });
  expect(l.driver).toBe("c1");
  expect(l.popouts).toEqual({});
  // The second changes tab goes, as before.
  expect(leafOf(l.dock, "right")).toMatchObject({ data: { views: ["changes-1", "shell-1"], activeView: "shell-1" } });
  expect(leafOf(l.dock, "right")!.visible).toBeUndefined();
  expect(leafOf(l.dock, "bottom")).toMatchObject({ data: { views: ["files-1"], activeView: "files-1" }, visible: false });
  expect(leafOf(l.dock, "main")!.data.views).toEqual(["conversation"]);
  expect(Object.keys(l.dock.panels).sort()).toEqual(["changes-1", "conversation", "files-1", "shell-1"]);
  // A layout with no docks at all is two empty, closed ones.
  expect(leafOf(readLayout("{}")!.dock, "right")).toMatchObject({ data: { views: [] }, visible: false });
});

test("readLayout passes this build's layout through and refuses what it cannot read", () => {
  const dock = readLayout("{}")!.dock;
  const l = readLayout(JSON.stringify({ dock, pages: {}, popouts: { "shell-1": { width: 800, height: 600 } }, driver: "c2" }))!;
  expect(l.dock).toEqual(dock);
  expect(l.popouts).toEqual({ "shell-1": { width: 800, height: 600 } });
  expect(l.hidden).toEqual([]);
  expect(readLayout(JSON.stringify({ dock, hidden: ["shell-2", 3, null] }))!.hidden).toEqual(["shell-2"]);
  for (const bad of ["", "garbage", "[]", "null", "3", JSON.stringify({ dock: 1 }), JSON.stringify({ dock: { grid: null, panels: {} } })]) expect(readLayout(bad)).toBeUndefined();
});

/** A dock as dockview writes it with one tab of the right group and the whole bottom group popped out. */
const popped = (): SerializedDockview => {
  const dock = readLayout(JSON.stringify({ right: { open: true, tabs: ["shell-1"] }, bottom: { open: true, tabs: [] } }))!.dock;
  dock.panels["browser-1"] = { id: "browser-1", contentComponent: "pane" };
  dock.panels["files-1"] = { id: "files-1", contentComponent: "pane" };
  dock.panels["files-2"] = { id: "files-2", contentComponent: "pane" };
  leafOf(dock, "bottom")!.visible = false;
  dock.popoutGroups = [
    { gridReferenceGroup: "right", position: { top: 0, left: 0, width: 1024.4, height: 700 }, url: "/ui/popout.html", data: { id: "1", views: ["browser-1"], activeView: "browser-1" } },
    { gridReferenceGroup: "bottom", position: { top: 0, left: 0, width: 640, height: 480 }, grid: { root: { type: "branch", size: 480, data: [{ type: "leaf", size: 320, data: { id: "2", views: ["files-1"] } }, { type: "leaf", size: 320, data: { id: "3", views: ["files-2"] } }] }, width: 640, height: 480, orientation: "HORIZONTAL" as never } },
    // Its group is gone: it comes back in the right one.
    { gridReferenceGroup: "gone", position: null, data: { id: "4", views: ["shell-2", "conversation"] } },
  ];
  dock.panels["shell-2"] = { id: "shell-2", contentComponent: "pane" };
  return dock;
};

test("popoutsOf reads each popped-out tab with its window's size, from either form dockview writes", () => {
  expect(popoutsOf(popped())).toEqual({
    "browser-1": { width: 1024, height: 700 },
    "files-1": { width: 640, height: 480 },
    "files-2": { width: 640, height: 480 },
    "shell-2": { width: 0, height: 0 },
    conversation: { width: 0, height: 0 },
  });
  expect(popoutsOf(readLayout("{}")!.dock)).toEqual({});
});

test("foldPopouts puts popped-out tabs back where they were, shown, and opens no windows", () => {
  const dock = popped();
  const folded = foldPopouts(dock);
  expect(folded.popoutGroups).toBeUndefined();
  expect(leafOf(folded, "right")!.data.views).toEqual(["shell-1", "browser-1", "shell-2", "conversation"]);
  expect(leafOf(folded, "bottom")).toMatchObject({ data: { views: ["files-1", "files-2"], activeView: "files-1" } });
  expect(leafOf(folded, "bottom")!.visible).toBeUndefined();
  // The layout given is left as it was.
  expect(dock.popoutGroups).toHaveLength(3);
  expect(foldPopouts(folded)).toBe(folded);
});

test("foldPopouts brings back a right group that is gone", () => {
  const dock = popped();
  dock.grid.root = { type: "branch", size: 1000, data: [{ type: "leaf", size: 1000, data: { id: "main", views: ["conversation"] } }] };
  dock.grid.orientation = "VERTICAL" as never;
  const folded = foldPopouts({ ...dock, popoutGroups: [dock.popoutGroups![0]] });
  expect(folded.grid.orientation).toBe("HORIZONTAL");
  expect(leafOf(folded, "right")!.data.views).toEqual(["browser-1"]);
  expect(leafOf(folded, "main")).toBeDefined();
});

test("withMain shows the conversation's group that a phone hid for itself", () => {
  const dock = readLayout("{}")!.dock;
  leafOf(dock, "main")!.visible = false;
  expect(leafOf(withMain(dock), "main")!.visible).toBeUndefined();
  expect(leafOf(dock, "main")!.visible).toBe(false);
});
