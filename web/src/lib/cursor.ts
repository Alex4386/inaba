// A remote pointer's own image (DesktopCursor) shown over a picture of its screen: drawn there for watchers, and as the
// CSS cursor of the picture while a person drives it with a mouse.

/** The smallest a pointer is shown, in CSS pixels along its longer side: a big screen in a small panel would shrink it to a speck. */
export const CURSOR_MIN = 16;
/** The largest image a browser takes for a CSS cursor, along either side: Chrome and Firefox ignore a bigger one (and Chrome may hide one over 32 near the window's edge). */
export const CURSOR_MAX = 128;

export type CursorPlan = {
  /** Its size and hot spot in CSS pixels. */
  width: number;
  height: number;
  hotX: number;
  hotY: number;
  /** Image pixels to a CSS pixel, for image-set: the screen's own density, unless that would make the image bigger than CURSOR_MAX. */
  resolution: number;
};

/**
 * How a pointer of w by h display pixels, its hot spot at hotX, hotY, is shown over a picture drawn at scale CSS pixels
 * to a display pixel: the size it is on that picture, but no smaller than CURSOR_MIN and no bigger than CURSOR_MAX, at
 * the screen's density dpr as far as CURSOR_MAX allows.
 */
export function cursorPlan(w: number, h: number, hotX: number, hotY: number, scale: number, dpr: number): CursorPlan {
  const long = Math.max(w, h, 1);
  const k = Math.min(Math.max(scale, CURSOR_MIN / long), CURSOR_MAX / long);
  const width = Math.max(1, Math.round(w * k));
  const height = Math.max(1, Math.round(h * k));
  return {
    width,
    height,
    hotX: Math.min(width - 1, Math.round(hotX * k)),
    hotY: Math.min(height - 1, Math.round(hotY * k)),
    resolution: Math.max(1, Math.min(dpr, CURSOR_MAX / Math.max(width, height))),
  };
}

/**
 * The CSS cursor of an image at url drawn as plan says, falling back to keyword (the system's own shape it is, or
 * default) where the image is not taken. imageSet says whether the browser takes image-set() in a cursor: without it the
 * image must be drawn at one pixel to a CSS pixel.
 */
export function cursorValue(url: string, plan: CursorPlan, keyword: string, imageSet: boolean): string {
  const image = imageSet ? `image-set(url("${url}") ${plan.resolution}x)` : `url("${url}")`;
  return `${image} ${plan.hotX} ${plan.hotY}, ${keyword || "default"}`;
}

let imageSetTaken: boolean | undefined;
/** Whether this browser takes image-set() in a cursor. */
export function cursorImageSet(): boolean {
  imageSetTaken ??= typeof CSS !== "undefined" && CSS.supports("cursor", 'image-set(url("x.png") 1x) 0 0, default');
  return imageSetTaken;
}

/** The pointer's image drawn as plan says, as a data URL for a CSS cursor: at plan.resolution, or at one pixel to a CSS pixel without image-set. */
export function drawCursor(image: ImageBitmap, plan: CursorPlan, imageSet: boolean): string {
  const r = imageSet ? plan.resolution : 1;
  const canvas = document.createElement("canvas");
  canvas.width = Math.round(plan.width * r);
  canvas.height = Math.round(plan.height * r);
  const g = canvas.getContext("2d");
  if (!g) return "";
  g.imageSmoothingQuality = "high";
  g.drawImage(image, 0, 0, canvas.width, canvas.height);
  return canvas.toDataURL("image/png");
}
