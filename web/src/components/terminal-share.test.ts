import { expect, test, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import { create } from "@bufbuild/protobuf";
import { shareMode, watchWindowSize } from "@/components/terminal-share";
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

test("a watch window is the owner's terminal's shape, and no larger than the screen", () => {
  const screen = { width: 1920, height: 1080 };
  const wide = watchWindowSize(120, 30, 14, screen);
  const narrow = watchWindowSize(80, 30, 14, screen);
  expect(wide.height).toBe(narrow.height);
  expect(wide.width - narrow.width).toBe(Math.ceil(120 * 14 * 0.6) - Math.ceil(80 * 14 * 0.6));
  expect(watchWindowSize(400, 200, 14, screen)).toEqual(screen);
});
