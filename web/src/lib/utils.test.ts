import { afterEach, expect, test, vi } from "vitest";
import { formatDuration, inFolder, pathNames, shortPath } from "./utils";

test("a duration says its two largest units, in the reader's language", () => {
  expect(formatDuration(42, "en")).toBe("42s");
  expect(formatDuration(185, "en")).toBe("3m 5s");
  expect(formatDuration(180, "en")).toBe("3m");
  expect(formatDuration(3_725, "en")).toBe("1h 2m");
  expect(formatDuration(3 * 86_400 + 4 * 3_600 + 59, "en", "minutes")).toBe("3d 4h");
  // Seconds below the smallest unit are dropped, not rounded up into it.
  expect(formatDuration(119, "en", "minutes")).toBe("1m");
  expect(formatDuration(5 * 3_600 + 12 * 60, "ko", "minutes")).toBe("5시간 12분");
  // Nothing yet still says something.
  expect(formatDuration(0, "en")).toBe("0s");
  expect(formatDuration(30, "en", "minutes")).toBe("0m");
  expect(formatDuration(-5, "en")).toBe("0s");
});

afterEach(() => vi.unstubAllGlobals());

test("a duration reads the same where the browser has no Intl.DurationFormat", () => {
  vi.stubGlobal("Intl", Object.create(Intl, { DurationFormat: { value: undefined } }));
  expect(formatDuration(42, "en")).toBe("42s");
  expect(formatDuration(185, "en")).toBe("3m 5s");
  expect(formatDuration(180, "en")).toBe("3m");
  expect(formatDuration(3 * 86_400 + 4 * 3_600 + 59, "en", "minutes")).toBe("3d 4h");
  expect(formatDuration(5 * 3_600 + 12 * 60, "ko", "minutes")).toBe("5시간 12분");
  expect(formatDuration(0, "en")).toBe("0s");
  expect(formatDuration(30, "en", "minutes")).toBe("0m");
});

test("a path is cut to its last two names, with either slash", () => {
  expect(shortPath("/home/me/src/inaba")).toBe("…/src/inaba");
  expect(shortPath("C:\\Users\\me\\inaba\\")).toBe("…/me/inaba");
  expect(shortPath("/srv/inaba")).toBe("/srv/inaba");
  expect(shortPath("/")).toBe("/");
  expect(pathNames("C:\\Users/me")).toEqual(["C:", "Users", "me"]);
});

test("a path in a folder joins with the folder's own separator", () => {
  expect(inFolder("/home/me", "app")).toBe("/home/me/app");
  expect(inFolder("/", "app")).toBe("/app");
  expect(inFolder("~", "app")).toBe("~/app");
  expect(inFolder("C:\\Users\\me", "app")).toBe("C:\\Users\\me\\app");
  expect(inFolder("C:\\", "app")).toBe("C:\\app");
});
