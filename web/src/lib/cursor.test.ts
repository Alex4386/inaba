import { describe, expect, it } from "vitest";
import { CURSOR_MAX, cursorPlan, cursorValue } from "./cursor";

describe("cursorPlan", () => {
  it("is the size it is on the picture, at the screen's density", () => {
    // A Retina Mac's 64-pixel arrow, on a picture at half size, on a 2x screen.
    expect(cursorPlan(64, 64, 8, 6, 0.5, 2)).toEqual({ width: 32, height: 32, hotX: 4, hotY: 3, resolution: 2 });
  });
  it("is no smaller than a pointer can be seen", () => {
    // A 32-pixel pointer of a 4K screen in a small panel.
    const p = cursorPlan(32, 32, 31, 31, 0.1, 1);
    expect([p.width, p.height, p.hotX, p.hotY]).toEqual([16, 16, 15, 15]);
  });
  it("is no bigger than a browser takes, losing density first", () => {
    const p = cursorPlan(256, 128, 0, 0, 1, 2);
    expect([p.width, p.height, p.resolution]).toEqual([CURSOR_MAX, 64, 1]);
    // 100 CSS pixels at 2x would be a 200-pixel image: drawn at 1.28x instead.
    expect(cursorPlan(100, 100, 0, 0, 1, 2).resolution).toBeCloseTo(1.28);
  });
  it("keeps the hot spot on the image", () => {
    expect(cursorPlan(10, 10, 10, 10, 2, 1)).toMatchObject({ width: 20, hotX: 19, hotY: 19 });
  });
});

describe("cursorValue", () => {
  const plan = cursorPlan(32, 32, 4, 4, 1, 2);
  it("names the image at its density, with the keyword behind it", () => {
    expect(cursorValue("data:x", plan, "text", true)).toBe('image-set(url("data:x") 2x) 4 4, text');
  });
  it("is a plain url without image-set, and default with no keyword", () => {
    expect(cursorValue("data:x", plan, "", false)).toBe('url("data:x") 4 4, default');
  });
});
