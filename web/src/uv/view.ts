// The 2D view of the UV / texture canvas: a zoom factor and a pan offset
// that map texture image pixels ("world" coordinates, (0,0) = top-left of
// the image, y down) to canvas CSS pixels:
//   screen = pan + world * zoom
// Pure functions; the component keeps the View in a $state.

export interface View {
  /** CSS pixels per image pixel. */
  zoom: number;
  /** Screen position (CSS px) of the image's top-left corner. */
  panX: number;
  panY: number;
}

export const MIN_ZOOM = 1 / 32;
export const MAX_ZOOM = 256;
/** The pixel grid is drawn from this zoom on (CSS px per image pixel). */
export const GRID_MIN_ZOOM = 4;

export function clampZoom(z: number): number {
  if (!Number.isFinite(z) || z <= 0) return 1;
  return Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, z));
}

/** Screen (CSS px) -> image pixels (fractional). */
export function toWorld(v: View, sx: number, sy: number): [number, number] {
  return [(sx - v.panX) / v.zoom, (sy - v.panY) / v.zoom];
}

/** Image pixels -> screen (CSS px). */
export function toScreen(v: View, wx: number, wy: number): [number, number] {
  return [v.panX + wx * v.zoom, v.panY + wy * v.zoom];
}

/**
 * The view that shows a w x h image centered in a viewW x viewH area with
 * a margin. Zooms of 2 and more are rounded down to whole numbers so that
 * every image pixel gets the same number of screen pixels.
 */
export function fitView(viewW: number, viewH: number, w: number, h: number, margin = 12): View {
  if (w <= 0 || h <= 0 || viewW <= 0 || viewH <= 0) return { zoom: 1, panX: 0, panY: 0 };
  const availW = Math.max(1, viewW - 2 * margin);
  const availH = Math.max(1, viewH - 2 * margin);
  let zoom = Math.min(availW / w, availH / h);
  if (zoom >= 2) zoom = Math.floor(zoom);
  zoom = clampZoom(zoom);
  return { zoom, panX: Math.round((viewW - w * zoom) / 2), panY: Math.round((viewH - h * zoom) / 2) };
}

/** Zooms by factor around the screen point (sx, sy), which keeps showing the same image point. */
export function zoomAt(v: View, sx: number, sy: number, factor: number): View {
  const zoom = clampZoom(v.zoom * factor);
  const [wx, wy] = toWorld(v, sx, sy);
  return { zoom, panX: sx - wx * zoom, panY: sy - wy * zoom };
}

/** The zoom factor for a wheel event (one mouse wheel notch = 1.25×; trackpads zoom smoothly). */
export function wheelFactor(deltaY: number, deltaMode = 0): number {
  // deltaMode: 0 = pixels, 1 = lines, 2 = pages.
  const px = deltaMode === 1 ? deltaY * 33 : deltaMode === 2 ? deltaY * 400 : deltaY;
  const clamped = Math.max(-300, Math.min(300, px));
  return Math.exp((-clamped * Math.log(1.25)) / 100);
}

/** Moves the view by (dx, dy) screen pixels. */
export function panBy(v: View, dx: number, dy: number): View {
  return { zoom: v.zoom, panX: v.panX + dx, panY: v.panY + dy };
}

/**
 * The integer pixel columns x0..x1 and rows y0..y1 of a w x h image that
 * are at least partly visible in a viewW x viewH area, or null when none is.
 */
export function visiblePixels(
  v: View,
  viewW: number,
  viewH: number,
  w: number,
  h: number,
): { x0: number; y0: number; x1: number; y1: number } | null {
  const [ax, ay] = toWorld(v, 0, 0);
  const [bx, by] = toWorld(v, viewW, viewH);
  const x0 = Math.max(0, Math.floor(ax));
  const y0 = Math.max(0, Math.floor(ay));
  const x1 = Math.min(w - 1, Math.ceil(bx) - 1);
  const y1 = Math.min(h - 1, Math.ceil(by) - 1);
  if (x0 > x1 || y0 > y1) return null;
  return { x0, y0, x1, y1 };
}

/** Whether the pixel grid is drawn at this zoom. */
export function gridVisible(zoom: number, showGrid: boolean): boolean {
  return showGrid && zoom >= GRID_MIN_ZOOM;
}

/** The zoom as a percentage for the status line ("400%"). */
export function zoomPercent(zoom: number): string {
  const p = zoom * 100;
  return `${p >= 10 ? Math.round(p) : Math.round(p * 10) / 10}%`;
}
