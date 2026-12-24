import { describe, expect, it } from "vitest";
import { type Layout, ofThread, readLayout, toGroup } from "./dock";
import { threadOf } from "./tabs";

const leaf = (id: string, views: string[], size: number, activeView = views[0]) => ({ type: "leaf", data: { id, views, activeView }, size });
const layout = (data: unknown[], more: object = {}): Layout => {
  const ids = JSON.stringify(data).match(/"views":\[[^\]]*\]/g)!.flatMap((v) => JSON.parse(`{${v}}`).views as string[]);
  const dock = { grid: { root: { type: "branch", size: 100, data }, width: 1000, height: 100, orientation: "HORIZONTAL" }, panels: Object.fromEntries(ids.map((id) => [id, { id, contentComponent: "pane" }])), activeGroup: "g2" };
  return readLayout(JSON.stringify({ dock, pages: {}, popouts: {}, hidden: [], ...more }))!;
};
const groups = (l: Layout) => (l.dock.grid.root.data as { data: { id: string; views: string[]; activeView?: string }; size: number }[]).map((g) => [g.data.id, g.data.views, g.data.activeView, g.size]);

it("knows the thread of a tab, and a tab of none", () => {
  expect(["thread-a", "shell-2@a", "projects/p", "terminals/x", "projects"].map(threadOf)).toEqual(["a", "a", undefined, undefined, undefined]);
});

describe("a group of several threads' tabs", () => {
  const mixed = layout([leaf("g1", ["thread-a", "thread-b"], 600, "thread-b"), leaf("g2", ["shell-1@b", "projects/p"], 200), leaf("g3", ["browser-1@a"], 200)], {
    pages: { "browser-1@a": "p1" },
    hidden: ["files-1@a", "files-1@b"],
    popouts: { "shell-1@b": { width: 1, height: 2 } },
  });
  it("leaves each thread its own tabs alone, filling the room", () => {
    const a = ofThread(mixed, "a");
    expect(groups(a)).toEqual([["g1", ["conversation"], "conversation", 750], ["g3", ["browser-1"], "browser-1", 250]]);
    expect([a.pages, a.hidden, a.popouts]).toEqual([{ "browser-1": "p1" }, ["files-1"], {}]);
    expect(Object.keys(a.dock.panels)).toEqual(["conversation", "browser-1"]);
    // Its group went with the other thread's tabs.
    expect(a.dock.activeGroup).toBeUndefined();
  });
  it("gives the thread back as it was kept", () => {
    const b = ofThread(mixed, "b");
    expect(ofThread(toGroup(b, "b"), "b")).toEqual(b);
    expect(groups(toGroup(b, "b"))).toEqual([["g1", ["thread-b"], "thread-b", 750], ["g2", ["shell-1@b"], "shell-1@b", 250]]);
  });
  it("is empty for a thread with none", () => expect(groups(ofThread(mixed, "c"))).toEqual([]));
});

it("drops what is not the thread's own from a layout kept before pane groups", () => {
  const old = layout([leaf("g1", ["conversation", "hostterm-1", "newthread-2"], 500), leaf("g2", ["shell-1", "shell-1@x", "thread-x", "page-projects"], 500)]);
  expect(groups(toGroup(old, "a"))).toEqual([["g1", ["thread-a"], "thread-a", 500], ["g2", ["shell-1@a"], "shell-1@a", 500]]);
});
