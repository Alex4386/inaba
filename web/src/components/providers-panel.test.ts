import { describe, expect, it, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import { packageVersion, withPackageVersion } from "./providers-panel";

// The same cases as internal/rules' TestPackageVersion, which the apps ask through libinaba.
describe("package version", () => {
  it.each([
    ["npx -y @agentclientprotocol/claude-agent-acp@0.118.1", "0.118.1", "npx -y @agentclientprotocol/claude-agent-acp@2.0", "npx -y @agentclientprotocol/claude-agent-acp@latest"],
    ["npx -y @agentclientprotocol/claude-agent-acp", "", "npx -y @agentclientprotocol/claude-agent-acp@2.0", "npx -y @agentclientprotocol/claude-agent-acp@latest"],
    ["npx -y @google/gemini-cli@latest --acp", "", "npx -y @google/gemini-cli@2.0 --acp", "npx -y @google/gemini-cli@latest --acp"],
    ["uvx fast-agent-acp==0.1 -x", "0.1", "uvx fast-agent-acp@2.0 -x", "uvx fast-agent-acp@latest -x"],
    ["opencode acp", undefined, "opencode acp", "opencode acp"],
    ["npx", undefined, "npx", "npx"],
  ])("%s", (command, version, locked, follows) => {
    const c = command.split(" ");
    expect(packageVersion(c)).toBe(version);
    expect(withPackageVersion(c, " 2.0 ").join(" ")).toBe(locked);
    expect(withPackageVersion(c, "").join(" ")).toBe(follows);
  });
});
