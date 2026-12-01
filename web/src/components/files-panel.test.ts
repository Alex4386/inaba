import { expect, test, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import { hostPath, shownFolders } from "@/components/files-panel";

test("a path is copied under the thread's folder, with the host's separator", () => {
  expect(hostPath("/home/a/proj", "src/main.go")).toBe("/home/a/proj/src/main.go");
  expect(hostPath("C:\\x", "src/main.go")).toBe("C:\\x\\src\\main.go");
  expect(hostPath("/home/a/proj/", "a")).toBe("/home/a/proj/a");
  expect(hostPath("C:\\x\\", "a/b")).toBe("C:\\x\\a\\b");
  expect(hostPath("/", "a")).toBe("/a");
  expect(hostPath("/home/a/proj", "")).toBe("/home/a/proj");
});

test("making a/b/c lists again and opens every folder down to it", () => {
  expect(shownFolders("a/b/c.txt", false)).toEqual(["", "a", "a/b"]);
  expect(shownFolders("a/b/c", true)).toEqual(["", "a", "a/b", "a/b/c"]);
  expect(shownFolders("x", false)).toEqual([""]);
});
