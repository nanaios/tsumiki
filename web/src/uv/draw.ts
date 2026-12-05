// Draws the UV / texture canvas: a checkerboard behind the texture image
// (nearest-neighbour scaled), the pixel grid, the outline of the UV space,
// the face UV rectangles with their labels and handles, and the brush
// outline. Everything is computed from a Scene; the component builds the
// scene from the editor state and calls drawScene once per frame.

import { normRect, type Rect } from '../lib/boxuv';
import { brushOffset } from '../lib/paint';
import type { Dir } from '../lib/types';
import { FACE_LETTERS, rectCorners, type FaceRect } from './uvedit';
import { gridVisible, toScreen, visiblePixels, type View } from './view';

export interface FaceRef {
  cube: string;
  dir: Dir;
}

export interface Scene {
  /** Canvas size in CSS pixels. */
  width: number;
  height: number;
  view: View;
  /** The texture pixels, or null (no texture yet, or still loading: the UV space is drawn empty). */
  image: CanvasImageSource | null;
  /** Size of the drawn area in image pixels (the image, or the UV space without one). */
  areaW: number;
  areaH: number;
  /** Image pixels per UV unit. */
  scaleX: number;
  scaleY: number;
  /** The UV space (texture_size). */
  uvW: number;
  uvH: number;
  showGrid: boolean;
  /** Face UV rectangles (selected cubes last). */
  rects: readonly FaceRect[];
  /** The texture shown; faces showing another texture are dashed. */
  texture: string;
  /** Draw only the selected cubes' rectangles, thin (paint mode). */
  faint: boolean;
  /** Face with resize handles, or null. */
  handles: FaceRef | null;
  /** Face under the pointer, or null. */
  hover: FaceRef | null;
  /** Cubes Claude changed recently (drawn in the highlight color). */
  highlighted: ReadonlySet<string>;
  /** Paint mode: the brush square under the pointer (image pixels). */
  brush: { x: number; y: number; size: number } | null;
}

/** Colors (the dark theme of app.css; a canvas cannot read CSS variables cheaply). */
const C = {
  background: '#1a1b1f',
  checkA: '#3a3b42',
  checkB: '#2d2e34',
  border: 'rgba(255,255,255,0.35)',
  grid: 'rgba(255,255,255,0.13)',
  gridDark: 'rgba(0,0,0,0.25)',
  uvGrid: 'rgba(120,180,255,0.30)',
  uvSpace: '#d29922',
  highlight: '#ffb02e',
  handleFill: '#ffffff',
  handleStroke: '#1e1f24',
  label: '#ffffff',
};

/** One color per face direction for the UV rectangles. */
export const FACE_COLORS: Record<Dir, string> = {
  north: '#4ea1ff',
  east: '#ff6b6b',
  south: '#5ad17a',
  west: '#ffb347',
  up: '#c792ea',
  down: '#e8d55c',
};

/** Size of the resize handles in CSS pixels. */
export const HANDLE_PX = 7;

const patterns = new WeakMap<CanvasRenderingContext2D, CanvasPattern>();

function checker(ctx: CanvasRenderingContext2D): CanvasPattern | string {
  const cached = patterns.get(ctx);
  if (cached) return cached;
  const c = document.createElement('canvas');
  c.width = 16;
  c.height = 16;
  const g = c.getContext('2d');
  if (!g) return C.checkB;
  g.fillStyle = C.checkA;
  g.fillRect(0, 0, 16, 16);
  g.fillStyle = C.checkB;
  g.fillRect(0, 0, 8, 8);
  g.fillRect(8, 8, 8, 8);
  const p = ctx.createPattern(c, 'repeat');
  if (!p) return C.checkB;
  patterns.set(ctx, p);
  return p;
}

/** Draws the scene; the canvas's backing store is width*dpr x height*dpr. */
export function drawScene(ctx: CanvasRenderingContext2D, dpr: number, s: Scene): void {
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.fillStyle = C.background;
  ctx.fillRect(0, 0, s.width, s.height);

  // Device-pixel aligned edges of the image area.
  const px = (v: number) => Math.round(v * dpr) / dpr;
  // Centers of device pixels, for crisp 1 px lines.
  const line = (v: number) => (Math.round(v * dpr) + 0.5) / dpr;
  const [ax, ay] = toScreen(s.view, 0, 0);
  const [bx, by] = toScreen(s.view, s.areaW, s.areaH);
  const x0 = px(ax);
  const y0 = px(ay);
  const x1 = px(bx);
  const y1 = px(by);

  // Checkerboard and image.
  ctx.fillStyle = checker(ctx);
  ctx.fillRect(x0, y0, x1 - x0, y1 - y0);
  if (s.image) {
    ctx.imageSmoothingEnabled = false;
    ctx.drawImage(s.image, x0, y0, x1 - x0, y1 - y0);
  }

  ctx.lineWidth = 1 / dpr;

  // Pixel grid.
  if (gridVisible(s.view.zoom, s.showGrid)) {
    const vis = visiblePixels(s.view, s.width, s.height, s.areaW, s.areaH);
    if (vis) {
      const top = Math.max(y0, 0);
      const bottom = Math.min(y1, s.height);
      const left = Math.max(x0, 0);
      const right = Math.min(x1, s.width);
      ctx.beginPath();
      for (let x = vis.x0 + 1; x <= vis.x1; x++) {
        const sx = line(toScreen(s.view, x, 0)[0]);
        ctx.moveTo(sx, top);
        ctx.lineTo(sx, bottom);
      }
      for (let y = vis.y0 + 1; y <= vis.y1; y++) {
        const sy = line(toScreen(s.view, 0, y)[1]);
        ctx.moveTo(left, sy);
        ctx.lineTo(right, sy);
      }
      ctx.strokeStyle = C.gridDark;
      ctx.stroke();
      ctx.strokeStyle = C.grid;
      ctx.stroke();
    }
  }

  // UV unit grid when one UV unit spans several image pixels (e.g. a 32x32
  // image on a 16x16 block model), once those units are large on screen.
  const uvDiffers = s.uvW !== s.areaW || s.uvH !== s.areaH;
  if (s.showGrid && uvDiffers && (s.scaleX > 1 || s.scaleY > 1) && s.view.zoom * Math.min(s.scaleX, s.scaleY) >= 8) {
    ctx.beginPath();
    for (let u = 1; u < s.uvW; u++) {
      const sx = line(toScreen(s.view, u * s.scaleX, 0)[0]);
      if (sx < 0 || sx > s.width) continue;
      ctx.moveTo(sx, y0);
      ctx.lineTo(sx, y1);
    }
    for (let v = 1; v < s.uvH; v++) {
      const sy = line(toScreen(s.view, 0, v * s.scaleY)[1]);
      if (sy < 0 || sy > s.height) continue;
      ctx.moveTo(x0, sy);
      ctx.lineTo(x1, sy);
    }
    ctx.strokeStyle = C.uvGrid;
    ctx.stroke();
  }

  // Border of the image; the UV space (which covers the whole image) is
  // outlined and labeled when its size differs from the image's.
  ctx.strokeStyle = uvDiffers ? C.uvSpace : C.border;
  ctx.setLineDash(uvDiffers ? [5, 3] : []);
  ctx.strokeRect(line(x0) - 1 / dpr, line(y0) - 1 / dpr, x1 - x0 + 1 / dpr, y1 - y0 + 1 / dpr);
  ctx.setLineDash([]);
  if (uvDiffers) {
    ctx.font = '11px system-ui, sans-serif';
    ctx.textBaseline = 'bottom';
    ctx.textAlign = 'left';
    ctx.fillStyle = C.uvSpace;
    ctx.fillText(`UV ${s.uvW}×${s.uvH}`, x0, y0 - 2);
  }

  drawRects(ctx, dpr, s);
  drawHandles(ctx, dpr, s);
  drawBrush(ctx, dpr, s);
}

/** The screen rectangle (left, top, right, bottom; CSS px) of a UV rectangle. */
export function uvToScreenRect(s: Pick<Scene, 'view' | 'scaleX' | 'scaleY'>, uv: Rect): [number, number, number, number] {
  const n = normRect(uv);
  const [l, t] = toScreen(s.view, n[0] * s.scaleX, n[1] * s.scaleY);
  const [r, b] = toScreen(s.view, n[2] * s.scaleX, n[3] * s.scaleY);
  return [l, t, r, b];
}

function sameFace(a: FaceRef | null, r: FaceRect): boolean {
  return !!a && a.cube === r.cube && a.dir === r.dir;
}

function drawRects(ctx: CanvasRenderingContext2D, dpr: number, s: Scene): void {
  const crisp = (v: number) => (Math.round(v * dpr) + 0.5) / dpr;
  ctx.font = 'bold 11px system-ui, sans-serif';
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  for (const r of s.rects) {
    if (s.faint && !r.selected) continue;
    const [l, t, rt, b] = uvToScreenRect(s, r.uv);
    if (rt < -2 || b < -2 || l > s.width + 2 || t > s.height + 2) continue;
    const other = r.texture !== s.texture;
    const hl = s.highlighted.has(r.cube);
    const color = hl ? C.highlight : FACE_COLORS[r.dir];
    const hovered = sameFace(s.hover, r);
    let alpha = r.selected ? 1 : 0.38;
    if (s.faint) alpha = 0.55;
    if (other) alpha *= 0.6;
    ctx.globalAlpha = alpha;
    if (r.selected && !s.faint) {
      ctx.globalAlpha = alpha * (hovered ? 0.3 : 0.14);
      ctx.fillStyle = color;
      ctx.fillRect(l, t, rt - l, b - t);
      ctx.globalAlpha = alpha;
    } else if (hovered) {
      ctx.globalAlpha = 0.18;
      ctx.fillStyle = color;
      ctx.fillRect(l, t, rt - l, b - t);
      ctx.globalAlpha = alpha;
    }
    ctx.strokeStyle = color;
    ctx.lineWidth = (r.selected && !s.faint ? 2 : 1) / dpr;
    if (r.selected && !s.faint) ctx.lineWidth = Math.max(1, Math.round(1.5 * dpr)) / dpr;
    ctx.setLineDash(other ? [4, 3] : []);
    const w = Math.max(0, crisp(rt) - crisp(l));
    const h = Math.max(0, crisp(b) - crisp(t));
    ctx.strokeRect(crisp(l), crisp(t), w, h);
    ctx.setLineDash([]);
    // Labels on the selected cubes' faces that are big enough on screen.
    if (r.selected && !s.faint && rt - l >= 13 && b - t >= 13) {
      const cx = (l + rt) / 2;
      const cy = (t + b) / 2;
      ctx.globalAlpha = other ? 0.6 : 1;
      ctx.fillStyle = 'rgba(0,0,0,0.55)';
      ctx.fillText(FACE_LETTERS[r.dir], cx + 1 / dpr + 0.5, cy + 1 / dpr + 0.5);
      ctx.fillStyle = C.label;
      ctx.fillText(FACE_LETTERS[r.dir], cx, cy);
    }
    ctx.globalAlpha = 1;
  }
  ctx.lineWidth = 1 / dpr;
}

function drawHandles(ctx: CanvasRenderingContext2D, dpr: number, s: Scene): void {
  if (!s.handles) return;
  const r = s.rects.find((x) => sameFace(s.handles, x));
  if (!r) return;
  const half = HANDLE_PX / 2;
  ctx.lineWidth = 1 / dpr;
  for (const [u, v] of rectCorners(r.uv)) {
    const [x, y] = toScreen(s.view, u * s.scaleX, v * s.scaleY);
    const l = Math.round((x - half) * dpr) / dpr;
    const t = Math.round((y - half) * dpr) / dpr;
    ctx.fillStyle = C.handleFill;
    ctx.fillRect(l, t, HANDLE_PX, HANDLE_PX);
    ctx.strokeStyle = C.handleStroke;
    ctx.strokeRect(l + 0.5 / dpr, t + 0.5 / dpr, HANDLE_PX - 1 / dpr, HANDLE_PX - 1 / dpr);
  }
}

function drawBrush(ctx: CanvasRenderingContext2D, dpr: number, s: Scene): void {
  const b = s.brush;
  if (!b) return;
  const off = brushOffset(b.size);
  const [l, t] = toScreen(s.view, b.x - off, b.y - off);
  const [r, btm] = toScreen(s.view, b.x - off + b.size, b.y - off + b.size);
  const crisp = (v: number) => (Math.round(v * dpr) + 0.5) / dpr;
  ctx.lineWidth = 1 / dpr;
  ctx.strokeStyle = 'rgba(0,0,0,0.8)';
  ctx.strokeRect(crisp(l) - 1 / dpr, crisp(t) - 1 / dpr, crisp(r) - crisp(l) + 2 / dpr, crisp(btm) - crisp(t) + 2 / dpr);
  ctx.strokeStyle = 'rgba(255,255,255,0.9)';
  ctx.strokeRect(crisp(l), crisp(t), crisp(r) - crisp(l), crisp(btm) - crisp(t));
}
