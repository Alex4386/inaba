import { describe, expect, it } from "vitest";
import { create } from "@bufbuild/protobuf";
import { BrowserControl, BrowserStateSchema } from "@/gen/inaba/v1/browser_pb";
import { agentTookBrowser, bindTab, isBrowserTool, isDeviceOpenTool, isShellTool, newTabId } from "./tabs";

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

it("knows the shell tools of a shell handed to the agent however a provider titles them", () => {
  for (const title of ["mcp__shell__shell_type", "shell.shell_read", "shell_wait", "shell_list (shell MCP Server)"]) expect(isShellTool(title)).toBe(true);
  for (const title of ["mcp__terminal__terminal_type", "shell_typed", "Bash", "myshell_type", ""]) expect(isShellTool(title)).toBe(false);
});

it("knows the devices module's device_open however a provider titles it", () => {
  for (const title of ["mcp__devices__device_open", "devices.device_open", "device_open"]) expect(isDeviceOpenTool(title)).toBe(true);
  for (const title of ["device_list", "mcp__devices__device_opener", "Bash", ""]) expect(isDeviceOpenTool(title)).toBe(false);
});

it("opens a devices tab for each device, as each shows a device of its own", () => {
  expect(newTabId("devices", [])).toBe("devices-1");
  expect(newTabId("devices", ["shell-1", "devices-1"])).toBe("devices-2");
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
