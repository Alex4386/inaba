import { describe, expect, it } from "vitest";
import { isBrowserTool, isDeviceOpenTool, newTabId } from "./tabs";

describe("isBrowserTool", () => {
  it("knows Playwright MCP's tools however a provider titles them", () => {
    for (const title of ["mcp__browser__browser_navigate", "browser.browser_click", "browser_snapshot (browser MCP Server)", "Browser_type"]) expect(isBrowserTool(title)).toBe(true);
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
