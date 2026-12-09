import { expect, test } from "vitest";
import { fileUrl, hostPath, inFolder } from "./host-path";

test("a link's path on the host", () => {
  expect(hostPath("/tmp/claude-1000/uiux/mock-1.png")).toBe("/tmp/claude-1000/uiux/mock-1.png");
  expect(hostPath("mock.html")).toBe("mock.html");
  expect(hostPath("docs/my%20plan.md#top")).toBe("docs/my plan.md");
  expect(hostPath("file:///home/me/shot.png")).toBe("/home/me/shot.png");
  expect(hostPath("file:///C:/Users/me/shot.png")).toBe("C:/Users/me/shot.png");
  expect(hostPath("C:\\Users\\me\\shot.png")).toBe("C:\\Users\\me\\shot.png");
  expect(hostPath("100%.png")).toBe("100%.png");
  // Not files of the host.
  for (const href of ["\\\\evil\\share\\a.png", "file:////evil/share/a.png", "https://example.com/a.png", "//example.com/a.png", "mailto:a@b.c", "data:image/png;base64,AA", "#top", ""]) expect(hostPath(href)).toBeUndefined();
});

test("whether a path is in the thread's folder", () => {
  expect(inFolder("docs/plan.md", "/home/me/app")).toBe(true);
  expect(inFolder("/home/me/app/docs/plan.md", "/home/me/app/")).toBe(true);
  expect(inFolder("C:\\work\\app\\a.png", "C:\\work\\app")).toBe(true);
  expect(inFolder("../other/a.png", "/home/me/app")).toBe(false);
  expect(inFolder("/home/me/application/a.png", "/home/me/app")).toBe(false);
  expect(inFolder("/tmp/a.png", "/home/me/app")).toBe(false);
});

test("a host path as the address its browser opens", () => {
  expect(fileUrl("mock.html", "/home/me/app")).toBe("file:///home/me/app/mock.html");
  expect(fileUrl("/tmp/my page#1.html", "/home/me/app")).toBe("file:///tmp/my%20page%231.html");
  expect(fileUrl("C:\\work\\a.html", "C:\\work")).toBe("file:///C:/work/a.html");
});
