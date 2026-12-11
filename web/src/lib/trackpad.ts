// A touch screen used as a trackpad over a remote desktop's picture. A copy of Go's internal/rules.Trackpad,
// which the apps reach through libinaba and the web cannot: trackpad.test.ts checks it against the same
// internal/rules/testdata/trackpad.json, so a change goes to both. Lengths in CSS pixels, times in seconds.

const TAP_SLOP = 10;
const TAP_TIME = 0.3;
const TAP_AGAIN = 0.4;
const SCROLL_STEP = 20;
const SLOW_SPEED = 150;
const GAIN_SPEED = 400;
const MAX_GAIN = 4;

type Point = { x: number; y: number };

/** Go's TouchEvent: where the fingers are, between them; scale is the display's pixels to a CSS pixel of the picture. */
export type TouchEvent = {
  kind: "down" | "move" | "up" | "cancel" | "wheel";
  fingers?: number;
  x: number;
  y: number;
  t?: number;
  scale?: number;
  width?: number;
  height?: number;
  cursor?: Point;
};

/** Go's PointerAct, in the display's pixels. */
export type PointerAct = { act: "move" | "click" | "down" | "up" | "scroll"; x: number; y: number; button?: "left" | "right"; count?: number; dx?: number; dy?: number };

/** Go's Gain. */
export const gain = (dist: number, dt: number) => (dt <= 0 ? 1 : Math.min(MAX_GAIN, 1 + Math.max(0, dist / dt - SLOW_SPEED) / GAIN_SPEED));

export class Trackpad {
  private cursor: Point = { x: 0, y: 0 };
  private fingers = 0;
  private most = 0;
  private start: Point = { x: 0, y: 0 };
  private startT = 0;
  private last: Point = { x: 0, y: 0 };
  private lastT = 0;
  private moved = false;
  private again = false;
  private dragging = false;
  private taps = 0;
  private tapT = 0;
  private rest: Point = { x: 0, y: 0 };

  private lines(dx: number, dy: number): [number, number] {
    this.rest.x -= dx / SCROLL_STEP;
    this.rest.y -= dy / SCROLL_STEP;
    const lx = Math.trunc(this.rest.x) || 0;
    const ly = Math.trunc(this.rest.y) || 0;
    this.rest.x -= lx;
    this.rest.y -= ly;
    return [lx, ly];
  }

  private restart(e: TouchEvent) {
    if (!this.moved) this.start = { x: e.x, y: e.y };
  }

  private at(act: PointerAct["act"], more: Partial<PointerAct> = {}): PointerAct {
    return { act, x: this.cursor.x, y: this.cursor.y, ...more };
  }

  private scroll(lx: number, ly: number): PointerAct[] {
    if (lx === 0 && ly === 0) return [];
    // Go leaves a zero out of the JSON.
    return [this.at("scroll", { ...(lx && { dx: lx }), ...(ly && { dy: ly }) })];
  }

  feed(e: TouchEvent): PointerAct[] {
    const fingers = e.fingers ?? 0;
    const t = e.t ?? 0;
    switch (e.kind) {
      case "wheel":
        return this.scroll(...this.lines(e.x, e.y));
      case "down":
        if (this.fingers === 0) {
          if (e.cursor) this.cursor = { ...e.cursor };
          this.start = { x: e.x, y: e.y };
          this.startT = t;
          this.most = 0;
          this.moved = false;
          this.rest = { x: 0, y: 0 };
          this.again = this.taps > 0 && t - this.tapT < TAP_AGAIN;
        }
        this.fingers = fingers;
        this.last = { x: e.x, y: e.y };
        this.lastT = t;
        this.most = Math.max(this.most, fingers);
        this.restart(e);
        return [];
      case "move": {
        if (this.fingers === 0) return [];
        // The point between the fingers jumps when one comes or goes: start again from there.
        if (fingers !== this.fingers) {
          this.fingers = fingers;
          this.last = { x: e.x, y: e.y };
          this.lastT = t;
          this.most = Math.max(this.most, fingers);
          this.restart(e);
          return [];
        }
        const dx = e.x - this.last.x;
        const dy = e.y - this.last.y;
        const dt = t - this.lastT;
        this.last = { x: e.x, y: e.y };
        this.lastT = t;
        if (!this.moved) {
          if (Math.sqrt((e.x - this.start.x) ** 2 + (e.y - this.start.y) ** 2) < TAP_SLOP) return [];
          this.moved = true;
        }
        if (this.most >= 2) return this.scroll(...this.lines(dx, dy));
        const acts: PointerAct[] = [];
        if (this.again && !this.dragging) {
          this.dragging = true;
          acts.push(this.at("down"));
        }
        const g = gain(Math.sqrt(dx * dx + dy * dy), dt) * (e.scale ?? 1);
        this.cursor = {
          x: Math.max(0, Math.min(e.width ?? 0, this.cursor.x + dx * g)),
          y: Math.max(0, Math.min(e.height ?? 0, this.cursor.y + dy * g)),
        };
        acts.push(this.at("move"));
        return acts;
      }
      case "up":
      case "cancel": {
        if (this.fingers === 0) return [];
        this.fingers = e.kind === "cancel" ? 0 : fingers;
        if (this.fingers > 0) {
          this.last = { x: e.x, y: e.y };
          this.lastT = t;
          this.restart(e);
          return [];
        }
        if (this.dragging) {
          this.dragging = false;
          this.taps = 0;
          return [this.at("up")];
        }
        if (e.kind === "cancel" || this.moved || t - this.startT >= TAP_TIME) {
          this.taps = 0;
          return [];
        }
        if (this.most >= 2) {
          this.taps = 0;
          return [this.at("click", { button: "right", count: 1 })];
        }
        this.taps = this.again ? Math.min(this.taps + 1, 3) : 1;
        this.tapT = t;
        return [this.at("click", { button: "left", count: this.taps })];
      }
    }
  }
}
