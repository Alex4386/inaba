import { expect, test, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import { create } from "@bufbuild/protobuf";
import { shareMode } from "@/components/terminal-share";
import { TerminalHolder, TerminalShareSchema } from "@/gen/inaba/v1/host_pb";

test("the banner says who has a shared terminal, and nothing for one not shared", () => {
  const share = (threadId: string, holder: TerminalHolder) => create(TerminalShareSchema, { threadId, holder });
  expect(shareMode(undefined)).toBeUndefined();
  // A host says "not shared" with a share that names no thread.
  expect(shareMode(share("", TerminalHolder.AGENT))).toBeUndefined();
  expect(shareMode(share("t1", TerminalHolder.AGENT))).toBe("agent");
  expect(shareMode(share("t1", TerminalHolder.UNSPECIFIED))).toBe("idle");
  expect(shareMode(share("t1", TerminalHolder.PERSON))).toBe("person");
});
