// UV editing logic of the UV panel, without any DOM: which face rectangles
// to draw, hit testing, the drag math (snapping, keeping UVs inside the UV
// space) and the edit operations that are sent at the end of a drag.
//
// UV coordinates are in the model's UV space (doc.texture_size). The UV
// space covers the whole texture image, so one UV unit is
// image width / texture_size[0] image pixels (see uvScale).

import { boxUVFootprint, boxUVRects, normRect, type Rect } from '../lib/boxuv';
import { descendants, walk } from '../lib/geometry';
import { DIRS, type Cube, type Dir, type Doc } from '../lib/types';
import { tr } from './strings';

/** One face's UV rectangle as the panel draws it. */
export interface FaceRect {
  cube: string;
  dir: Dir;
  /** [x1, y1, x2, y2] in UV space; x1 > x2 or y1 > y2 = mirrored. */
  uv: Rect;
  /** The texture the face shows ("" = none). */
  texture: string;
  /** The cube is one the panel edits (selected, or inside a selected group). */
  selected: boolean;
}

/** Values shown while a drag is in progress (not yet sent). */
export interface UVOverrides {
  /** Box UV: cube ID -> uv_offset. */
  offsets?: ReadonlyMap<string, [number, number]>;
  /** Per-face UV: faceKey(cube, dir) -> uv. */
  faces?: ReadonlyMap<string, Rect>;
}

/** A plain edit operation (see help topic edit.ops). */
export type EditOp = { op: string } & Record<string, unknown>;

/** Short face names drawn on the canvas. */
export const FACE_LETTERS: Record<Dir, string> = { north: 'N', east: 'E', south: 'S', west: 'W', up: 'U', down: 'D' };

/** UV rotations a face can have (clockwise degrees). */
export const ROTATIONS = [0, 90, 180, 270] as const;

export function faceKey(cube: string, dir: Dir): string {
  return `${cube}:${dir}`;
}

/** Rounds away floating point noise (UVs are multiples of 1/4 or values from the server). */
export function roundUV(x: number): number {
  return Math.round(x * 1e6) / 1e6;
}

export function snap(x: number, step: number): number {
  return roundUV(Math.round(x / step) * step);
}

function clamp(x: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, x));
}

/** Image pixels per UV unit on each axis ([1, 1] when the image has the UV space's size). */
export function uvScale(doc: Doc, imgW: number, imgH: number): [number, number] {
  const [w, h] = doc.texture_size;
  if (w <= 0 || h <= 0 || imgW <= 0 || imgH <= 0) return [1, 1];
  return [imgW / w, imgH / h];
}

/** Cube IDs in outliner order. */
function cubeOrder(doc: Doc): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  walk(doc, (id) => {
    if (doc.cubes[id] && !seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  });
  // Cubes the outliner does not reach (should not happen) come last.
  for (const id of Object.keys(doc.cubes)) if (!seen.has(id)) out.push(id);
  return out;
}

/** The cubes the UV panel edits: the selected cubes and the cubes inside selected groups, in outliner order. */
export function uvCubeIds(doc: Doc, selection: readonly string[]): string[] {
  const want = new Set<string>();
  for (const id of selection) {
    if (doc.cubes[id]) want.add(id);
    else if (doc.groups[id]) for (const d of descendants(doc, id)) if (doc.cubes[d]) want.add(d);
  }
  if (want.size === 0) return [];
  return cubeOrder(doc).filter((id) => want.has(id));
}

/** The texture a face shows: entity models use their first texture, block/item faces their own (when it exists). */
export function faceTexture(doc: Doc, cube: Cube, dir: Dir): string {
  if (doc.kind === 'entity') return doc.textures[0]?.id ?? '';
  const t = cube.faces[dir].texture;
  return t && doc.textures.some((x) => x.id === t) ? t : '';
}

/**
 * The UV rectangles of the enabled faces of every cube, in outliner order
 * with the selected cubes last (they are drawn on top and hit first).
 * Box UV rectangles follow from uv_offset/size/mirror (with the drag's
 * offsets applied); per-face rectangles are the faces' UVs (or the drag's).
 */
export function faceRects(doc: Doc, selected: ReadonlySet<string>, ov?: UVOverrides): FaceRect[] {
  const rest: FaceRect[] = [];
  const top: FaceRect[] = [];
  const box = doc.uv_mode === 'box';
  for (const id of cubeOrder(doc)) {
    const c = doc.cubes[id];
    const sel = selected.has(id);
    const layout = box ? boxUVRects(c.size, ov?.offsets?.get(id) ?? c.uv_offset, c.mirror) : null;
    for (const dir of DIRS) {
      const f = c.faces[dir];
      if (!f || !f.enabled) continue;
      const uv: Rect = layout ? layout[dir] : (ov?.faces?.get(faceKey(id, dir)) ?? f.uv);
      (sel ? top : rest).push({ cube: id, dir, uv: [uv[0], uv[1], uv[2], uv[3]], texture: faceTexture(doc, c, dir), selected: sel });
    }
  }
  return rest.concat(top);
}

/**
 * The face that shows resize handles (per-face UV only): the active face
 * direction of the active cube, or of the first edited cube when the active
 * cube is not among them. None for "all", disabled faces and Box UV.
 */
export function handleFace(
  doc: Doc,
  cubes: ReadonlySet<string>,
  activeCube: string,
  activeDir: Dir | 'all',
): { cube: string; dir: Dir } | null {
  if (doc.uv_mode !== 'per_face' || activeDir === 'all') return null;
  const cube = cubes.has(activeCube) ? activeCube : cubes.values().next().value;
  if (!cube) return null;
  const f = doc.cubes[cube]?.faces[activeDir];
  return f && f.enabled ? { cube, dir: activeDir } : null;
}

/** The last face rectangle (the topmost) that contains UV point (u, v), grown by pad on each side. */
export function hitFace(rects: readonly FaceRect[], u: number, v: number, padU = 0, padV = padU): FaceRect | null {
  for (let i = rects.length - 1; i >= 0; i--) {
    const r = normRect(rects[i].uv);
    if (u >= r[0] - padU && u <= r[2] + padU && v >= r[1] - padV && v <= r[3] + padV) return rects[i];
  }
  return null;
}

/** The corners of a UV rectangle in handle order: 0 = (x1,y1), 1 = (x2,y1), 2 = (x2,y2), 3 = (x1,y2). */
export function rectCorners(uv: Rect): [number, number][] {
  return [
    [uv[0], uv[1]],
    [uv[2], uv[1]],
    [uv[2], uv[3]],
    [uv[0], uv[3]],
  ];
}

/** The corner of uv nearest to (u, v) within tolU / tolV UV units on each axis, or -1. */
export function hitCorner(uv: Rect, u: number, v: number, tolU: number, tolV: number): number {
  let best = -1;
  let bestD = Infinity;
  rectCorners(uv).forEach(([cx, cy], i) => {
    const dx = Math.abs(u - cx) / tolU;
    const dy = Math.abs(v - cy) / tolV;
    if (dx <= 1 && dy <= 1 && dx * dx + dy * dy < bestD) {
      bestD = dx * dx + dy * dy;
      best = i;
    }
  });
  return best;
}

/** The CSS cursor for resizing at a corner of uv (taking flipped UVs into account). */
export function cornerCursor(uv: Rect, corner: number): string {
  const [cx, cy] = rectCorners(uv)[corner];
  const [ox, oy] = rectCorners(uv)[(corner + 2) % 4];
  return (cx < ox) === (cy < oy) ? 'nwse-resize' : 'nesw-resize';
}

/** The interval of moves d that keep [lo, hi] inside [0, max], widened to include 0 (never forces a jump). */
function moveRange(lo: number, hi: number, max: number): [number, number] {
  return [Math.min(0, -lo), Math.max(0, max - hi)];
}

/**
 * Box UV: the uv_offsets after moving the layouts of several cubes together
 * by (du, dv) UV units. Offsets snap to whole pixels, and layouts that are
 * inside the UV space are kept inside.
 */
export function moveBoxOffsets(
  doc: Doc,
  starts: ReadonlyMap<string, [number, number]>,
  du: number,
  dv: number,
): Map<string, [number, number]> {
  const [W, H] = doc.texture_size;
  let ax = -Infinity;
  let bx = Infinity;
  let ay = -Infinity;
  let by = Infinity;
  for (const [id, [u, v]] of starts) {
    const c = doc.cubes[id];
    if (!c) continue;
    const [fw, fh] = boxUVFootprint(c.size);
    const [lx, hx] = moveRange(u, u + fw, W);
    const [ly, hy] = moveRange(v, v + fh, H);
    ax = Math.max(ax, lx);
    bx = Math.min(bx, hx);
    ay = Math.max(ay, ly);
    by = Math.min(by, hy);
  }
  const dx = clamp(Math.round(du), ax, bx);
  const dy = clamp(Math.round(dv), ay, by);
  const out = new Map<string, [number, number]>();
  for (const [id, [u, v]] of starts) {
    const c = doc.cubes[id];
    if (!c) continue;
    const [fw, fh] = boxUVFootprint(c.size);
    out.set(id, [keepInside(u, Math.round(u + dx), W - fw), keepInside(v, Math.round(v + dy), H - fh)]);
  }
  return out;
}

/** Undoes a rounding step that would push an offset that was inside [0, max] outside it. */
function keepInside(start: number, x: number, max: number): number {
  if (start >= 0 && x < 0) return 0;
  if (start <= max && x > max) return Math.max(0, Math.floor(max));
  return x;
}

/**
 * Per-face UV: uv moved by (du, dv) UV units. The rectangle's top-left
 * corner snaps to multiples of step; a rectangle inside the UV space stays
 * inside. Flipped UVs stay flipped.
 */
export function moveFaceUV(uv: Rect, du: number, dv: number, step: number, size: [number, number]): Rect {
  const [x0, y0, x1, y1] = normRect(uv);
  const [ax, bx] = moveRange(x0, x1, size[0]);
  const [ay, by] = moveRange(y0, y1, size[1]);
  const dx = clamp(snap(x0 + du, step) - x0, ax, bx);
  const dy = clamp(snap(y0 + dv, step) - y0, ay, by);
  return [roundUV(uv[0] + dx), roundUV(uv[1] + dy), roundUV(uv[2] + dx), roundUV(uv[3] + dy)];
}

/**
 * Per-face UV: uv with one corner (see rectCorners) moved by (du, dv) UV
 * units, snapped to multiples of step and kept inside the UV space (a
 * corner already outside may stay where it is). Dragging past the opposite
 * corner flips the UV.
 */
export function resizeFaceUV(uv: Rect, corner: number, du: number, dv: number, step: number, size: [number, number]): Rect {
  const [cx, cy] = rectCorners(uv)[corner];
  const x = clamp(snap(cx + du, step), Math.min(0, cx), Math.max(size[0], cx));
  const y = clamp(snap(cy + dv, step), Math.min(0, cy), Math.max(size[1], cy));
  const r: Rect = [uv[0], uv[1], uv[2], uv[3]];
  if (corner === 0 || corner === 3) r[0] = x;
  else r[2] = x;
  if (corner === 0 || corner === 1) r[1] = y;
  else r[3] = y;
  return r;
}

export function sameRect(a: Rect, b: Rect): boolean {
  return a[0] === b[0] && a[1] === b[1] && a[2] === b[2] && a[3] === b[3];
}

// ---- operations -------------------------------------------------------------

/** Box UV: one set op per cube whose uv_offset changes. */
export function boxOffsetOps(doc: Doc, offsets: ReadonlyMap<string, [number, number]>): EditOp[] {
  const ops: EditOp[] = [];
  for (const [id, [u, v]] of offsets) {
    const c = doc.cubes[id];
    if (!c || (c.uv_offset[0] === u && c.uv_offset[1] === v)) continue;
    ops.push({ op: 'set', id, uv_offset: [u, v] });
  }
  return ops;
}

/** Per-face UV: sets one face's UV. */
export function faceUVOp(cube: string, dir: Dir, uv: Rect): EditOp {
  return { op: 'set', id: cube, faces: { [dir]: { uv: uv.map(roundUV) } } };
}

/** auto_uv for the given cubes (none = all cubes). */
export function autoUVOp(ids: readonly string[]): EditOp {
  return ids.length > 0 ? { op: 'auto_uv', ids: [...ids] } : { op: 'auto_uv' };
}

/** Per-face: sets the texture of one face (or "all") of the cubes ("" = no texture). */
export function faceTextureOp(ids: readonly string[], dir: Dir | 'all', texture: string): EditOp {
  return { op: 'set', ids: [...ids], faces: { [dir]: { texture } } };
}

/** Per-face: sets the UV rotation of one face (or "all") of the cubes. */
export function faceRotationOp(ids: readonly string[], dir: Dir | 'all', rotation: number): EditOp {
  return { op: 'set', ids: [...ids], faces: { [dir]: { rotation } } };
}

/** The common texture and rotation of a face (or of all enabled faces) of the cubes; null = mixed. */
export function faceValues(
  doc: Doc,
  ids: readonly string[],
  dir: Dir | 'all',
): { texture: string | null; rotation: number | null; count: number } {
  let texture: string | null | undefined;
  let rotation: number | null | undefined;
  let count = 0;
  const visit = (c: Cube, d: Dir) => {
    const f = c.faces[d];
    count++;
    texture = texture === undefined || texture === f.texture ? f.texture : null;
    rotation = rotation === undefined || rotation === f.rotation ? f.rotation : null;
  };
  for (const id of ids) {
    const c = doc.cubes[id];
    if (!c) continue;
    if (dir !== 'all') {
      visit(c, dir);
      continue;
    }
    const enabled = DIRS.filter((d) => c.faces[d].enabled);
    for (const d of enabled.length > 0 ? enabled : DIRS) visit(c, d);
  }
  return { texture: texture === undefined ? '' : texture, rotation: rotation === undefined ? 0 : rotation, count };
}

/**
 * Per-face models: the texture that every enabled face of the cubes uses,
 * or "" when they use several, none, or a texture that does not exist.
 */
export function commonFaceTexture(doc: Doc, ids: readonly string[]): string {
  if (doc.kind === 'entity') return '';
  let found = '';
  for (const id of ids) {
    const c = doc.cubes[id];
    if (!c) continue;
    for (const d of DIRS) {
      const f = c.faces[d];
      if (!f.enabled) continue;
      if (!f.texture || (found && f.texture !== found)) return '';
      found = f.texture;
    }
  }
  return found && doc.textures.some((t) => t.id === found) ? found : '';
}

// ---- labels -----------------------------------------------------------------

/** "c3" for one cube, "3 cubes" for several. */
export function cubesTarget(ids: readonly string[]): string {
  return ids.length === 1 ? ids[0] : tr('label.cubes', { n: ids.length });
}

/** "c3 north", "3 cubes all". */
export function faceTarget(ids: readonly string[], dir: Dir | 'all'): string {
  return `${cubesTarget(ids)} ${dir === 'all' ? tr('uv.faceAll') : dir}`;
}
