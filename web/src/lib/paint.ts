// Painting on a texture with the editor's paint tools (pen, eraser, fill,
// gradient, eyedropper, line, rectangle). Used by both the 2D UV panel and the 3D
// viewport: both convert the pointer position to integer pixel coordinates
// of a texture image and call these functions.
//
// Behaviour: the stroke is drawn into the local TextureBuffer at once (and
// editor.texVersion is bumped) so it shows immediately; when it ends, the
// same change is sent to the server as one texture operation batch (one
// undo step). The server's patches then confirm it. Nothing is sent and the
// preview is undone when editor.canEdit is false.
//
// Tools (editor.paintTool; Alt held at the start of a stroke picks colors):
//   pen     square brush of editor.brushSize; button 0 = editor.color,
//           button 2 = editor.color2      -> {"op":"pixels","points":[[x,y,c],...]}
//   eraser  the same with transparent     -> {"op":"pixels",...}
//   fill    4-connected flood fill, tolerance 0 -> {"op":"flood_fill",x,y,color}
//   gradient  the pixels a fill from the start would cover get a smooth
//           gradient from the start pixel (editor.color; button 2:
//           editor.color2) to the pointer (the other color), Shift = 45°
//           steps; no move = no change   -> {"op":"pixels",...} (changed pixels)
//   picker  sets editor.color (button 0) or editor.color2 (button 2); sends nothing
//   line    1 px Bresenham line, Shift = 45° steps -> {"op":"line",x1,y1,x2,y2,color}
//   rect    1 px outline, or filled when uvState.fillShapes; Shift = square
//                                         -> {"op":"rect",x,y,w,h,color,fill}
// Line, rectangle and gradient previews are redrawn on every move.
// Pixel writes replace the pixel (no blending) and are clipped to the image,
// exactly like the server's texture operations (internal/paint).

import { editor } from './editor.svelte';
import { formatColor, parseColor, type RGBA, type TextureBuffer } from './textures';
import type { PaintTool } from './types';
import { tr, type StrKey } from '../uv/strings';
import { uvState } from '../uv/state.svelte';

/** A pixel of a texture image (integer coordinates, row 0 = top). */
export interface PixelPos {
  tex: string;
  x: number;
  y: number;
}

export interface PointerInfo {
  /** 0 = left (primary color), 2 = right (secondary color). */
  button: number;
  shift: boolean;
  alt: boolean;
  ctrl: boolean;
}

// ---------------------------------------------------------------------------
// Pure algorithms (no editor state). They follow the server's texture
// operations so that the local preview equals what the server computes.

/** A rectangle of RGBA pixels, e.g. a TextureBuffer's image data. */
export interface PixelGrid {
  readonly width: number;
  readonly height: number;
  /** Non-premultiplied RGBA bytes, row-major, row 0 = top. Written in place. */
  readonly pixels: Uint8ClampedArray;
}

export type Point = [number, number];

/** Inclusive pixel bounds. */
export interface Bounds {
  x0: number;
  y0: number;
  x1: number;
  y1: number;
}

/** Largest brush size the engine accepts. */
export const MAX_BRUSH = 256;

function brushSizeOf(size: number): number {
  return Math.min(MAX_BRUSH, Math.max(1, Math.floor(size) || 1));
}

/**
 * Offset of a square brush's top-left pixel from the pointer pixel. Odd
 * sizes are centered; even sizes put the extra column and row right/down.
 */
export function brushOffset(size: number): number {
  return Math.floor((brushSizeOf(size) - 1) / 2);
}

/** The pixels of a square brush of `size` at (x, y), row by row (not clipped). */
export function brushPoints(x: number, y: number, size: number): Point[] {
  const n = brushSizeOf(size);
  const off = brushOffset(n);
  const out: Point[] = [];
  for (let py = y - off; py < y - off + n; py++) for (let px = x - off; px < x - off + n; px++) out.push([px, py]);
  return out;
}

/**
 * Calls fn for every pixel of the 1 px line from (x1,y1) to (x2,y2), both
 * ends included, in order from the start. This is the classic integer
 * Bresenham algorithm for all octants (err = dx - |dy|; step x when
 * 2·err >= -|dy|, step y when 2·err <= dx), the same one the server's
 * "line" operation uses, so the preview matches the result pixel for pixel.
 */
export function forEachLinePixel(x1: number, y1: number, x2: number, y2: number, fn: (x: number, y: number) => void): void {
  const dx = Math.abs(x2 - x1);
  const sx = x1 < x2 ? 1 : -1;
  const dy = -Math.abs(y2 - y1);
  const sy = y1 < y2 ? 1 : -1;
  let err = dx + dy;
  let x = x1;
  let y = y1;
  for (;;) {
    fn(x, y);
    if (x === x2 && y === y2) return;
    const e2 = 2 * err;
    if (e2 >= dy) {
      err += dy;
      x += sx;
    }
    if (e2 <= dx) {
      err += dx;
      y += sy;
    }
  }
}

/** The pixels of the 1 px Bresenham line from (x1,y1) to (x2,y2), in order. */
export function linePoints(x1: number, y1: number, x2: number, y2: number): Point[] {
  const out: Point[] = [];
  forEachLinePixel(x1, y1, x2, y2, (x, y) => out.push([x, y]));
  return out;
}

/** The rectangle spanned by two corner pixels (in any order), both included. */
export function rectFromCorners(x0: number, y0: number, x1: number, y1: number): { x: number; y: number; w: number; h: number } {
  return { x: Math.min(x0, x1), y: Math.min(y0, y1), w: Math.abs(x1 - x0) + 1, h: Math.abs(y1 - y0) + 1 };
}

/**
 * Calls fn for the pixels of the rectangle (x, y, w, h), row by row: all of
 * them when fill is true, otherwise its 1 px outline. Only pixels inside
 * clip are visited (null = no clipping), so huge rectangles stay cheap.
 */
export function forEachRectPixel(
  x: number,
  y: number,
  w: number,
  h: number,
  fill: boolean,
  clip: Bounds | null,
  fn: (x: number, y: number) => void,
): void {
  if (w <= 0 || h <= 0) return;
  const left = x;
  const right = x + w - 1;
  const top = y;
  const bottom = y + h - 1;
  const xa = clip ? Math.max(left, clip.x0) : left;
  const xb = clip ? Math.min(right, clip.x1) : right;
  const ya = clip ? Math.max(top, clip.y0) : top;
  const yb = clip ? Math.min(bottom, clip.y1) : bottom;
  if (xa > xb || ya > yb) return;
  for (let py = ya; py <= yb; py++) {
    if (fill || py === top || py === bottom) {
      for (let px = xa; px <= xb; px++) fn(px, py);
    } else {
      if (left >= xa && left <= xb) fn(left, py);
      if (right !== left && right >= xa && right <= xb) fn(right, py);
    }
  }
}

/** The pixels of a rectangle (filled, or its 1 px outline), row by row. */
export function rectPoints(x: number, y: number, w: number, h: number, fill: boolean): Point[] {
  const out: Point[] = [];
  forEachRectPixel(x, y, w, h, fill, null, (px, py) => out.push([px, py]));
  return out;
}

const TAN_22_5 = Math.tan(Math.PI / 8);

/**
 * Shift for lines: moves the end point (x1,y1) so that the line from
 * (x0,y0) is horizontal, vertical or diagonal (45°), whichever direction
 * is nearest. Diagonals keep the projected length.
 */
export function constrainLine(x0: number, y0: number, x1: number, y1: number): Point {
  const dx = x1 - x0;
  const dy = y1 - y0;
  const ax = Math.abs(dx);
  const ay = Math.abs(dy);
  if (ay <= ax * TAN_22_5) return [x1, y0];
  if (ax <= ay * TAN_22_5) return [x0, y1];
  const d = Math.round((ax + ay) / 2);
  return [x0 + Math.sign(dx) * d, y0 + Math.sign(dy) * d];
}

/** Shift for rectangles: moves the corner (x1,y1) so that the rectangle is a square enclosing the pointer. */
export function constrainSquare(x0: number, y0: number, x1: number, y1: number): Point {
  const dx = x1 - x0;
  const dy = y1 - y0;
  const d = Math.max(Math.abs(dx), Math.abs(dy));
  return [x0 + (dx < 0 ? -d : d), y0 + (dy < 0 ? -d : d)];
}

/** The pixels a flood fill covers. */
export interface FloodRegion {
  /** 1 for every covered pixel (index y*width+x). */
  mask: Uint8Array;
  count: number;
  /** Bounds of the covered pixels, null when none. */
  bounds: Bounds | null;
}

/**
 * The region a flood fill from (x, y) covers, like the server's
 * "flood_fill": pixels whose every channel (R, G, B, A) differs from the
 * start pixel's by at most tolerance (0..255); 4-connected to the start
 * pixel when contiguous, otherwise every matching pixel of the image.
 * Fully transparent pixels compare as (0,0,0,0) whatever their RGB (an
 * invisible pixel has no color). A start outside the image covers nothing.
 */
export function floodRegion(grid: PixelGrid, x: number, y: number, tolerance = 0, contiguous = true): FloodRegion {
  const { width: w, height: h, pixels: p } = grid;
  const mask = new Uint8Array(w * h);
  if (x < 0 || y < 0 || x >= w || y >= h) return { mask, count: 0, bounds: null };
  const tol = Math.max(0, Math.min(255, Math.floor(tolerance) || 0));
  const s = (y * w + x) * 4;
  const a0 = p[s + 3];
  const r0 = a0 === 0 ? 0 : p[s];
  const g0 = a0 === 0 ? 0 : p[s + 1];
  const b0 = a0 === 0 ? 0 : p[s + 2];
  const match = (i: number): boolean => {
    const o = i * 4;
    const a = p[o + 3];
    if (Math.abs(a - a0) > tol) return false;
    if (a === 0) return r0 <= tol && g0 <= tol && b0 <= tol;
    return Math.abs(p[o] - r0) <= tol && Math.abs(p[o + 1] - g0) <= tol && Math.abs(p[o + 2] - b0) <= tol;
  };
  let count = 0;
  let bx0 = w;
  let by0 = h;
  let bx1 = -1;
  let by1 = -1;
  const mark = (row: number, from: number, to: number): void => {
    for (let i = from; i <= to; i++) mask[row * w + i] = 1;
    count += to - from + 1;
    if (from < bx0) bx0 = from;
    if (to > bx1) bx1 = to;
    if (row < by0) by0 = row;
    if (row > by1) by1 = row;
  };
  if (!contiguous) {
    for (let row = 0; row < h; row++) {
      for (let i = 0; i < w; i++) if (match(row * w + i)) mark(row, i, i);
    }
  } else {
    // Scanline fill: fill the whole run around a seed, then push one seed
    // for every run of matching pixels right above and below it.
    const stack: number[] = [x, y];
    while (stack.length > 0) {
      const sy = stack.pop()!;
      const sx = stack.pop()!;
      const row = sy * w;
      if (mask[row + sx] || !match(row + sx)) continue;
      let lx = sx;
      while (lx > 0 && !mask[row + lx - 1] && match(row + lx - 1)) lx--;
      let rx = sx;
      while (rx < w - 1 && !mask[row + rx + 1] && match(row + rx + 1)) rx++;
      mark(sy, lx, rx);
      for (const ny of [sy - 1, sy + 1]) {
        if (ny < 0 || ny >= h) continue;
        const nrow = ny * w;
        let inRun = false;
        for (let i = lx; i <= rx; i++) {
          const ok = !mask[nrow + i] && match(nrow + i);
          if (ok && !inRun) stack.push(i, ny);
          inRun = ok;
        }
      }
    }
  }
  return { mask, count, bounds: count > 0 ? { x0: bx0, y0: by0, x1: bx1, y1: by1 } : null };
}

/**
 * The color at t (0..1) between c0 and c1 (doc/gradient-study.md): each RGB
 * channel mixed linearly, weighted by alpha, so a gradient to transparent
 * keeps its color. t <= 0 gives c0 and t >= 1 gives c1 exactly; a fully
 * transparent result is (0,0,0,0). The same mixing as the server's
 * gradients (internal/paint/gradient.go).
 */
export function mixRGBA(c0: RGBA, c1: RGBA, t: number): RGBA {
  if (!(t > 0)) return c0;
  if (t >= 1) return c1;
  const a0 = c0[3];
  const a1 = c1[3];
  const a = a0 + (a1 - a0) * t;
  const alpha = Math.round(a);
  if (alpha <= 0) return [0, 0, 0, 0];
  const ch = (k: number): number => {
    const v = a0 === a1 ? c0[k] + (c1[k] - c0[k]) * t : (c0[k] * a0 + (c1[k] * a1 - c0[k] * a0) * t) / a;
    return Math.max(0, Math.min(255, Math.round(v)));
  };
  return [ch(0), ch(1), ch(2), Math.min(255, alpha)];
}

/**
 * Where pixel (px, py) lies on a gradient dragged from (sx, sy) to (ex, ey):
 * its projection on the drag, 0 at the start pixel and 1 at the end pixel,
 * clamped to 0..1 (0 when both are the same pixel).
 */
export function gradientT(sx: number, sy: number, ex: number, ey: number, px: number, py: number): number {
  const vx = ex - sx;
  const vy = ey - sy;
  const len2 = vx * vx + vy * vy;
  if (len2 === 0) return 0;
  return Math.max(0, Math.min(1, ((px - sx) * vx + (py - sy) * vy) / len2));
}

/** A texture operation produced by a stroke (see help topic texture.ops). */
export type TextureOp =
  | { op: 'pixels'; points: [number, number, string][] }
  | { op: 'flood_fill'; x: number; y: number; color: string }
  | { op: 'line'; x1: number; y1: number; x2: number; y2: number; color: string }
  | { op: 'rect'; x: number; y: number; w: number; h: number; color: string; fill: boolean };

/** The paint tools that change pixels. */
export type StrokeTool = Exclude<PaintTool, 'picker'>;

export interface StrokeOptions {
  tool: StrokeTool;
  /** The color to draw with ("#rrggbb", "#rrggbbaa", ...); ignored by the eraser. Gradient: the start color. */
  color: string;
  /** Gradient: the end color (default: transparent). */
  color2?: string;
  /** Pen and eraser brush size in pixels (default 1). */
  brushSize?: number;
  /** Rectangles are filled instead of 1 px outlines. */
  fillShapes?: boolean;
  /** Shift is held: lines and gradients snap to 45° steps, rectangles become squares. */
  shift?: boolean;
}

const CLEAR: RGBA = [0, 0, 0, 0];

/** The RGBA a tool paints with, or null for an invalid color. Fully transparent colors are (0,0,0,0) like on the server. */
export function strokeRGBA(tool: StrokeTool, color: string): RGBA | null {
  if (tool === 'eraser') return CLEAR;
  const c = parseColor(color);
  if (!c) return null;
  return c[3] === 0 ? CLEAR : c;
}

/**
 * One stroke of a paint tool on a pixel grid. It draws into the grid at
 * once (the local preview), can be cancelled (every pixel restored from a
 * snapshot taken at the start) and produces the texture operation that
 * makes the same change on the server.
 */
export class Stroke {
  readonly tool: StrokeTool;
  /** The color as sent to the server ("#rrggbb", "#rrggbbaa" or "#00000000"). */
  readonly color: string;
  readonly grid: PixelGrid;
  private readonly rgba: RGBA;
  /** Gradient: the end color. */
  private readonly rgba2: RGBA;
  /** Gradient: the pixels it paints (a fill from the start pixel); null for other tools. */
  private readonly region: FloodRegion | null = null;
  /** The pixels before the stroke. */
  private readonly before: Uint8ClampedArray;
  private readonly brush: number;
  private readonly fillShapes: boolean;
  private shift: boolean;
  private readonly start: Point;
  private end: Point;
  /** Pen/eraser: the last pointer pixel (null after leave()). */
  private last: Point | null = null;
  /** Pen/eraser: every painted pixel inside the image, in painting order (key y*width+x). */
  private readonly painted = new Map<number, Point>();
  /** Bounds of every pixel written so far. */
  private dirty: Bounds | null = null;
  /** Line/rect: bounds of the current preview. */
  private shape: Bounds | null = null;
  /** Whether the result differs from `before`. */
  private differs = false;

  /** Starts a stroke at pixel (x, y) and draws its first preview. Throws on an invalid color. */
  constructor(grid: PixelGrid, opts: StrokeOptions, x: number, y: number) {
    const c = strokeRGBA(opts.tool, opts.color);
    if (!c) throw new Error(`invalid color ${JSON.stringify(opts.color)}`);
    let c2: RGBA = CLEAR;
    if (opts.tool === 'gradient' && opts.color2 !== undefined) {
      const p = strokeRGBA(opts.tool, opts.color2);
      if (!p) throw new Error(`invalid color ${JSON.stringify(opts.color2)}`);
      c2 = p;
    }
    this.tool = opts.tool;
    this.rgba = c;
    this.rgba2 = c2;
    this.color = formatColor(c);
    this.grid = grid;
    this.before = grid.pixels.slice();
    this.brush = brushSizeOf(opts.brushSize ?? 1);
    this.fillShapes = opts.fillShapes ?? false;
    this.shift = opts.shift ?? false;
    this.start = [x, y];
    this.end = [x, y];
    switch (this.tool) {
      case 'pen':
      case 'eraser':
        this.last = [x, y];
        this.stamp(x, y);
        break;
      case 'fill':
        this.fill(x, y);
        break;
      case 'gradient':
        // Nothing to draw until the pointer moves away from the start.
        this.region = floodRegion(grid, x, y, 0, true);
        break;
      default:
        this.drawShape();
    }
  }

  /** Whether the stroke's result differs from the pixels before it. */
  get changed(): boolean {
    return this.differs;
  }

  /** The start pixel. */
  get origin(): Point {
    return [this.start[0], this.start[1]];
  }

  /** Line/rect/gradient: the end point after the Shift constraint. */
  get shapeEnd(): Point {
    const [x0, y0] = this.start;
    const [x1, y1] = this.end;
    if (!this.shift) return [x1, y1];
    return this.tool === 'rect' ? constrainSquare(x0, y0, x1, y1) : constrainLine(x0, y0, x1, y1);
  }

  /** Continues the stroke at pixel (x, y). Returns whether pixels of the grid changed. */
  move(x: number, y: number): boolean {
    switch (this.tool) {
      case 'pen':
      case 'eraser': {
        const from = this.last;
        this.last = [x, y];
        if (!from) return this.stamp(x, y);
        if (from[0] === x && from[1] === y) return false;
        let wrote = false;
        let first = true;
        forEachLinePixel(from[0], from[1], x, y, (px, py) => {
          if (first) first = false; // stamped by the previous move
          else if (this.stamp(px, py)) wrote = true;
        });
        return wrote;
      }
      case 'fill':
        return false;
      default:
        if (this.end[0] === x && this.end[1] === y) return false;
        this.end = [x, y];
        return this.redraw();
    }
  }

  /** Line/rect/gradient: draws the preview for the current end point. */
  private redraw(): boolean {
    return this.tool === 'gradient' ? this.drawGradient() : this.drawShape();
  }

  /** The pointer left the texture: the next move starts a new segment (pen, eraser). */
  leave(): void {
    this.last = null;
  }

  /** Updates the Shift state. Returns whether the preview changed. */
  setShift(shift: boolean): boolean {
    if (shift === this.shift) return false;
    this.shift = shift;
    return this.tool === 'line' || this.tool === 'rect' || this.tool === 'gradient' ? this.redraw() : false;
  }

  /** Restores every pixel the stroke changed. The stroke then changes nothing. */
  cancel(): void {
    if (this.dirty) this.restore(this.dirty);
    this.dirty = null;
    this.shape = null;
    this.painted.clear();
    this.differs = false;
  }

  /** The texture operation that makes this stroke's change on the server, or null when it changes nothing. */
  op(): TextureOp | null {
    if (!this.differs) return null;
    switch (this.tool) {
      case 'pen':
      case 'eraser':
        return { op: 'pixels', points: [...this.painted.values()].map(([x, y]) => [x, y, this.color]) };
      case 'fill':
        return { op: 'flood_fill', x: this.start[0], y: this.start[1], color: this.color };
      case 'gradient':
        return { op: 'pixels', points: this.changedPoints() };
      case 'line': {
        const [x2, y2] = this.shapeEnd;
        return { op: 'line', x1: this.start[0], y1: this.start[1], x2, y2, color: this.color };
      }
      case 'rect': {
        const [x1, y1] = this.shapeEnd;
        const r = rectFromCorners(this.start[0], this.start[1], x1, y1);
        return { op: 'rect', x: r.x, y: r.y, w: r.w, h: r.h, color: this.color, fill: this.fillShapes };
      }
    }
  }

  /** Writes the stroke color (or c) to pixel i. Returns whether the grid changed. */
  private put(i: number, c: RGBA = this.rgba): boolean {
    const p = this.grid.pixels;
    const b = this.before;
    const o = i * 4;
    if (b[o] !== c[0] || b[o + 1] !== c[1] || b[o + 2] !== c[2] || b[o + 3] !== c[3]) this.differs = true;
    if (p[o] === c[0] && p[o + 1] === c[1] && p[o + 2] === c[2] && p[o + 3] === c[3]) return false;
    p[o] = c[0];
    p[o + 1] = c[1];
    p[o + 2] = c[2];
    p[o + 3] = c[3];
    return true;
  }

  private grow(b: Bounds): void {
    const d = this.dirty;
    this.dirty = d
      ? { x0: Math.min(d.x0, b.x0), y0: Math.min(d.y0, b.y0), x1: Math.max(d.x1, b.x1), y1: Math.max(d.y1, b.y1) }
      : { ...b };
  }

  /** Copies the pixels of b back from the snapshot. */
  private restore(b: Bounds): void {
    const w = this.grid.width;
    const p = this.grid.pixels;
    for (let y = b.y0; y <= b.y1; y++) {
      const s = (y * w + b.x0) * 4;
      const e = (y * w + b.x1 + 1) * 4;
      p.set(this.before.subarray(s, e), s);
    }
  }

  /** Pen/eraser: paints the brush square at (x, y), clipped to the image. */
  private stamp(x: number, y: number): boolean {
    const { width: w, height: h } = this.grid;
    const off = brushOffset(this.brush);
    const x0 = Math.max(0, x - off);
    const y0 = Math.max(0, y - off);
    const x1 = Math.min(w - 1, x - off + this.brush - 1);
    const y1 = Math.min(h - 1, y - off + this.brush - 1);
    if (x0 > x1 || y0 > y1) return false;
    let wrote = false;
    for (let py = y0; py <= y1; py++) {
      for (let px = x0; px <= x1; px++) {
        const i = py * w + px;
        if (!this.painted.has(i)) this.painted.set(i, [px, py]);
        if (this.put(i)) wrote = true;
      }
    }
    this.grow({ x0, y0, x1, y1 });
    return wrote;
  }

  /** Fill: flood fills from (x, y) with tolerance 0. */
  private fill(x: number, y: number): void {
    const r = floodRegion(this.grid, x, y, 0, true);
    const b = r.bounds;
    if (!b) return;
    const w = this.grid.width;
    for (let py = b.y0; py <= b.y1; py++) {
      for (let px = b.x0; px <= b.x1; px++) {
        const i = py * w + px;
        if (r.mask[i]) this.put(i);
      }
    }
    this.grow(b);
  }

  /** Line/rect: replaces the previous preview with the current shape. */
  private drawShape(): boolean {
    let wrote = false;
    if (this.shape) {
      this.restore(this.shape);
      wrote = true;
    }
    this.shape = null;
    this.differs = false;
    const { width: w, height: h } = this.grid;
    const [sx, sy] = this.start;
    const [ex, ey] = this.shapeEnd;
    let bx0 = w;
    let by0 = h;
    let bx1 = -1;
    let by1 = -1;
    const visit = (px: number, py: number): void => {
      if (px < 0 || py < 0 || px >= w || py >= h) return;
      if (this.put(py * w + px)) wrote = true;
      if (px < bx0) bx0 = px;
      if (px > bx1) bx1 = px;
      if (py < by0) by0 = py;
      if (py > by1) by1 = py;
    };
    if (this.tool === 'line') {
      forEachLinePixel(sx, sy, ex, ey, visit);
    } else {
      const r = rectFromCorners(sx, sy, ex, ey);
      forEachRectPixel(r.x, r.y, r.w, r.h, this.fillShapes, { x0: 0, y0: 0, x1: w - 1, y1: h - 1 }, visit);
    }
    if (bx1 >= 0) {
      this.shape = { x0: bx0, y0: by0, x1: bx1, y1: by1 };
      this.grow(this.shape);
    }
    return wrote;
  }

  /**
   * Gradient: paints the region from the start color at the start pixel to
   * the end color at the end point (Shift-constrained); pixels before the
   * start keep the start color and those past the end the end color. With
   * the end on the start pixel the region shows its pixels from before.
   */
  private drawGradient(): boolean {
    const r = this.region;
    const b = r?.bounds;
    if (!r || !b) return false;
    const [sx, sy] = this.start;
    const [ex, ey] = this.shapeEnd;
    if (sx === ex && sy === ey) {
      const wrote = this.shape !== null;
      if (this.shape) this.restore(this.shape);
      this.shape = null;
      this.differs = false;
      return wrote;
    }
    this.differs = false;
    let wrote = false;
    const w = this.grid.width;
    for (let py = b.y0; py <= b.y1; py++) {
      for (let px = b.x0; px <= b.x1; px++) {
        const i = py * w + px;
        if (!r.mask[i]) continue;
        if (this.put(i, mixRGBA(this.rgba, this.rgba2, gradientT(sx, sy, ex, ey, px, py)))) wrote = true;
      }
    }
    this.shape = { ...b };
    this.grow(b);
    return wrote;
  }

  /** Gradient: the pixels of the region whose color changed, with their new colors, row by row. */
  private changedPoints(): [number, number, string][] {
    const out: [number, number, string][] = [];
    const r = this.region;
    const b = r?.bounds;
    if (!r || !b) return out;
    const w = this.grid.width;
    const p = this.grid.pixels;
    const before = this.before;
    for (let py = b.y0; py <= b.y1; py++) {
      for (let px = b.x0; px <= b.x1; px++) {
        const i = py * w + px;
        const o = i * 4;
        if (!r.mask[i]) continue;
        if (p[o] === before[o] && p[o + 1] === before[o + 1] && p[o + 2] === before[o + 2] && p[o + 3] === before[o + 3]) continue;
        out.push([px, py, formatColor([p[o], p[o + 1], p[o + 2], p[o + 3]])]);
      }
    }
    return out;
  }
}

const LABELS: Record<StrokeTool, StrKey> = {
  pen: 'label.pen',
  eraser: 'label.eraser',
  fill: 'label.fill',
  gradient: 'label.gradient',
  line: 'label.line',
  rect: 'label.rect',
};

/** The history label of a stroke ("Draw on t1"), in the UI language. */
export function strokeLabel(tool: StrokeTool, tex: string): string {
  return tr(LABELS[tool], { tex });
}

// ---------------------------------------------------------------------------
// The stroke in progress (one at a time, shared by the UV panel and the 3D
// viewport), wired to the editor.

interface Active {
  tex: string;
  buf: TextureBuffer;
  /** buf.data.data when the stroke started; a replaced image ends the stroke. */
  pixels: Uint8ClampedArray;
  /** null while picking colors (eyedropper, or Alt held at the start). */
  stroke: Stroke | null;
  button: number;
}

let active: Active | null = null;
let listening = false;

function gridOf(buf: TextureBuffer): PixelGrid {
  return { width: buf.width, height: buf.height, pixels: buf.data.data };
}

/** Whether the buffer the stroke draws into is still the editor's texture. */
function alive(a: Active): boolean {
  return editor.textures.get(a.tex) === a.buf && a.buf.data.data === a.pixels;
}

function shown(a: Active): void {
  a.buf.changed();
  editor.texVersion++;
}

function pickColor(buf: TextureBuffer, x: number, y: number, button: number): void {
  if (!buf.inside(x, y)) return;
  const c = formatColor(buf.getPixel(x, y));
  if (button === 2) editor.color2 = c;
  else editor.color = c;
}

function onKey(e: KeyboardEvent): void {
  const a = active;
  if (!a) return;
  if (e.key === 'Escape') {
    if (e.type === 'keydown') paintCancel();
    return;
  }
  if (e.key === 'Shift') paintShift(e.type === 'keydown');
}

function listen(): void {
  if (listening || typeof window === 'undefined') return;
  window.addEventListener('keydown', onKey, true);
  window.addEventListener('keyup', onKey, true);
  listening = true;
}

/** Forgets the stroke in progress (without touching pixels). */
function finish(): void {
  active = null;
  if (listening) {
    window.removeEventListener('keydown', onKey, true);
    window.removeEventListener('keyup', onKey, true);
    listening = false;
  }
}

/** Starts a stroke with the current editor.paintTool at pos. */
export function paintBegin(pos: PixelPos, info: PointerInfo): void {
  if (active) return;
  const doc = editor.doc;
  const buf = editor.textures.get(pos.tex);
  if (!doc || !buf) return;
  const x = Math.floor(pos.x);
  const y = Math.floor(pos.y);
  // Show the texture being painted in the UV panel.
  if (editor.currentTexture !== pos.tex && doc.textures.some((t) => t.id === pos.tex)) editor.activeTexture = pos.tex;
  const tool = info.alt ? 'picker' : editor.paintTool;
  if (tool === 'picker') {
    active = { tex: pos.tex, buf, pixels: buf.data.data, stroke: null, button: info.button };
    pickColor(buf, x, y, info.button);
    listen();
    return;
  }
  if (!editor.canEdit) return;
  // The right button draws with the secondary color (a gradient: from the
  // secondary color to the primary one).
  const color = info.button === 2 ? editor.color2 : editor.color;
  const color2 = info.button === 2 ? editor.color : editor.color2;
  if (!strokeRGBA(tool, color)) return;
  if (tool === 'gradient' && !strokeRGBA(tool, color2)) return;
  if ((tool === 'fill' || tool === 'gradient') && !buf.inside(x, y)) return;
  const stroke = new Stroke(
    gridOf(buf),
    { tool, color, color2, brushSize: editor.brushSize, fillShapes: uvState.fillShapes, shift: info.shift },
    x,
    y,
  );
  const a: Active = { tex: pos.tex, buf, pixels: buf.data.data, stroke, button: info.button };
  active = a;
  shown(a);
  editor.touch();
  listen();
  if (editor.lock.holder !== 'human') {
    // Hold the lock for the whole stroke so that Claude cannot take it in between.
    void editor.acquireLock().then((ok) => {
      if (!ok && active === a) paintCancel();
    });
  }
}

/** Continues the stroke (pos null = the pointer left the texture). */
export function paintMove(pos: PixelPos | null): void {
  const a = active;
  if (!a) return;
  if (!alive(a)) {
    finish();
    return;
  }
  if (!a.stroke) {
    if (pos && pos.tex === a.tex) pickColor(a.buf, Math.floor(pos.x), Math.floor(pos.y), a.button);
    return;
  }
  if (!editor.canEdit) {
    paintCancel();
    return;
  }
  if (!pos || pos.tex !== a.tex) {
    a.stroke.leave();
    return;
  }
  if (a.stroke.move(Math.floor(pos.x), Math.floor(pos.y))) shown(a);
  editor.touch();
}

/**
 * Updates the Shift state of the stroke in progress (line: 45° steps,
 * rectangle: square). Key events update it too; pointer handlers may call
 * this with the event's shiftKey.
 */
export function paintShift(shift: boolean): void {
  const a = active;
  if (!a || !a.stroke || !alive(a)) return;
  if (a.stroke.setShift(shift)) shown(a);
}

/** Ends the stroke and sends it to the server. */
export function paintEnd(): void {
  const a = active;
  if (!a) return;
  finish();
  const s = a.stroke;
  if (!s || !alive(a)) return;
  if (!editor.canEdit) {
    s.cancel();
    shown(a);
    return;
  }
  const op = s.op();
  if (!op) return; // nothing changed: no history entry
  void editor.sendTexture(a.tex, [op], strokeLabel(s.tool, a.tex));
}

/** Cancels the stroke and restores the pixels. */
export function paintCancel(): void {
  const a = active;
  if (!a) return;
  finish();
  if (a.stroke && alive(a)) {
    a.stroke.cancel();
    shown(a);
  }
}

/** Whether a stroke is in progress. */
export function painting(): boolean {
  return active !== null;
}
