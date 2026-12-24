import { describe, expect, it } from "vitest";
import { create } from "@bufbuild/protobuf";
import { BrowserControl, BrowserStateSchema } from "@/gen/inaba/v1/browser_pb";
import { addressOf, agentTookBrowser, bindTab, isBrowserTool, isDeviceOpenTool, HOME, localOf, newTabId, ownerOf, surfaceOf, tabOf, threadOf } from "./tabs";

it("sees the thread's own agent take its browser once, the first word heard included", () => {
  const st = (control: BrowserControl, agentThread = "") => create(BrowserStateSchema, { control, agentThread });
  const mine = st(BrowserControl.AGENT, "t");
  expect(agentTookBrowser(undefined, mine, "t")).toBe(true);
  expect(agentTookBrowser(st(BrowserControl.UNSPECIFIED), mine, "t")).toBe(true);
  expect(agentTookBrowser(st(BrowserControl.AGENT, "other"), mine, "t")).toBe(true);
  expect(agentTookBrowser(mine, mine, "t")).toBe(false);
  expect(agentTookBrowser(undefined, st(BrowserControl.AGENT, "other"), "t")).toBe(false);
  expect(agentTookBrowser(undefined, st(BrowserControl.USER), "t")).toBe(false);
});

describe("isBrowserTool", () => {
  it("knows Playwright MCP's tools however a provider titles them", () => {
    for (const title of ["mcp__browser__browser_navigate", "browser.browser_click", "browser_snapshot (browser MCP Server)", "Browser_type", "mcp__inaba-mcp__sign_in_mcp_server"]) expect(isBrowserTool(title)).toBe(true);
    for (const title of ["Bash", "mcp__inaba__list_threads", "Read src/browser.ts", "open the browser", ""]) expect(isBrowserTool(title)).toBe(false);
  });
});

it("knows the devices module's device_open however a provider titles it", () => {
  for (const title of ["mcp__devices__device_open", "devices.device_open", "device_open"]) expect(isDeviceOpenTool(title)).toBe(true);
  for (const title of ["device_list", "mcp__devices__device_opener", "Bash", ""]) expect(isDeviceOpenTool(title)).toBe(false);
});

it("opens a devices tab for each device, as each shows a device of its own", () => {
  expect(newTabId("devices", [])).toBe("devices-1");
  expect(newTabId("devices", ["shell-1", "devices-1"])).toBe("devices-2");
});

it("names a thread's tabs after it, each thread's numbered apart", () => {
  const open = ["shell-1", "changes-1@t2", "shell-1@t2", "thread-t2"];
  expect(newTabId("shell", open)).toBe("shell-2");
  expect(newTabId("shell", open, "t2")).toBe("shell-2@t2");
  expect(newTabId("changes", open)).toBe("changes-1");
  expect(newTabId("changes", open, "t2")).toBe("changes-1@t2");
  expect(newTabId("changes", open, "t3")).toBe("changes-1@t3");
  expect(localOf("shell-2@t2")).toBe("shell-2");
  expect(localOf("thread-t2")).toBe("thread-t2");
  expect(surfaceOf("browser-3@t2")).toBe("browser");
  expect(surfaceOf("thread-t2")).toBe("thread");
});

describe("bindTab", () => {
  it("lets only the first of two tabs take a free device", () => {
    const tabs = ["devices", "devices-2"];
    let bound: Record<string, string> = {};
    for (const tab of tabs) bound = bindTab(bound, tab, "iphone", tabs.filter((t) => t !== tab), true);
    expect(bound).toEqual({ devices: "iphone" });
    // The second then takes the next one.
    expect(bindTab(bound, "devices-2", "pixel", ["devices"], true)).toEqual({ devices: "iphone", "devices-2": "pixel" });
  });

  it("ties a tab the user opened a device in whatever the others show, and unties with no id", () => {
    const bound = bindTab({ devices: "iphone" }, "devices-2", "iphone", ["devices"]);
    expect(bound).toEqual({ devices: "iphone", "devices-2": "iphone" });
    expect(bindTab(bound, "devices-2", undefined, ["devices"])).toEqual({ devices: "iphone" });
  });
});

it("opens each address of a host as a tab, and knows where each tab is", () => {
  for (const [address, tab] of [["threads/a", "thread-a"], ["projects/p", "projects/p"], ["projects/p/threads", "projects/p/threads"], ["terminals/x", "terminals/x"], ["", HOME]]) {
    expect(tabOf(address)).toBe(tab);
    expect(addressOf(tab)).toBe(address);
  }
  // A thread's other tabs are at the thread.
  expect(addressOf("shell-1@a")).toBe("threads/a");
  // Those opened beside a project's new thread page are at the project, and of no thread.
  const files = newTabId("files", ["files-1@a"], "projects/p");
  expect(files).toBe("files-1@projects/p");
  expect([addressOf(files), surfaceOf(files), threadOf(files), ownerOf(files), ownerOf("projects/p")]).toEqual(["projects/p", "files", undefined, "projects/p", "projects/p"]);
  expect([ownerOf("shell-1@a"), ownerOf("thread-a"), ownerOf("projects"), ownerOf("projects/p/threads"), ownerOf(HOME)]).toEqual(["a", "a", undefined, undefined, undefined]);
});
