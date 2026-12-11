import { expect, test, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import { previewKind } from "@/components/file-preview";
import { hostPath, movedPath, shownFolders } from "@/components/files-panel";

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

test("renaming or deleting a moves what is under it, and nothing else", () => {
  expect(movedPath("a", "a", "b")).toBe("b");
  expect(movedPath("a/x/y.go", "a", "c/b")).toBe("c/b/x/y.go");
  expect(movedPath("ab/x", "a", "b")).toBe("ab/x");
  expect(movedPath("a/x", "a")).toBeUndefined();
  expect(movedPath("ab", "a")).toBe("ab");
});

test("an SVG opens as a picture, whatever its extension's case", () => {
  expect(previewKind("a/b.SVG")).toBe("svg");
  expect(previewKind("a/b.svgz")).toBeUndefined();
});
