import { create } from "@bufbuild/protobuf";
import { expect, test, vi } from "vitest";

// The API module reads the page's address as it loads.
vi.hoisted(() => Object.assign(globalThis, { location: { origin: "http://localhost" } }));
import { ProjectSchema } from "@/gen/inaba/v1/host_pb";
import { pageTitle, projectFavicon } from "@/lib/head";

test("pageTitle puts what is shown before the app, leaving out what is not known", () => {
  expect(pageTitle("Fix login", undefined, "web")).toBe("Fix login · web · inaba");
  expect(pageTitle()).toBe("inaba");
});

test("projectFavicon is the project's picture, or its initial on its color", async () => {
  expect(projectFavicon(create(ProjectSchema, { id: "p", name: "x", icon: "data:image/png;base64,AA==" }))).toEqual({ href: "data:image/png;base64,AA==" });
  const { blob } = projectFavicon(create(ProjectSchema, { id: "p", name: "<web>" }));
  const svg = await blob!.text();
  expect(svg).toContain(">&#60;</text>");
  expect(svg).toContain("oklch(");
});
