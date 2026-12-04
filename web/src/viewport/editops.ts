// What the viewport's edit gizmos send: pure functions that turn a drag
// (a snapped delta) into `set` operations (help topic edit.ops) and the
// short history label shown to everyone ("Move c3" / "c3 を移動"). They also
// keep block and item models inside Minecraft's limits while dragging, so a
// drag never produces a batch the server would reject.
//
// Coordinates are the document's: pixels, absolute, before any group
// rotation. A delta applies in the frame of each node's parent group,
// exactly like the `move` field of the `set` operation.

import { ancestors, descendants } from '../lib/geometry';
import type { Cube, Doc, Vec3 } from '../lib/types';
import { addv, isZero, round4, round4v, snap } from './math';
import { tr, type StringKey } from './strings';

/** Block and item models keep every cube inside this range on all axes (from and from+size). */
export const BLOCK_MIN = -16;
export const BLOCK_MAX = 32;
/** Block and item cubes rotate in steps of this many degrees, up to ±BLOCK_ANGLE_MAX. */
export const BLOCK_ANGLE_STEP = 22.5;
export const BLOCK_ANGLE_MAX = 45;

export type Axis = 0 | 1 | 2;
export type Side = 1 | -1;

/** A `set` operation as sent to the server. */
export interface SetOp {
  op: 'set';
  id?: string;
  ids?: string[];
  from?: Vec3;
  size?: Vec3;
  origin?: Vec3;
  rotation?: Vec3;
  move?: Vec3;
}

/** The kinds of drags the edit gizmo makes. */
export type EditKind = 'move' | 'resize' | 'rotate' | 'pivot';

function isNode(doc: Doc, id: string): boolean {
  return !!doc.cubes[id] || !!doc.groups[id];
}

/**
 * The existing cubes and groups of ids (in order, without duplicates),
 * leaving out every node that is inside another selected group: moving the
 * group already moves it.
 */
export function topLevel(doc: Doc, ids: string[]): string[] {
  const set = new Set(ids.filter((id) => isNode(doc, id)));
  const out: string[] = [];
  for (const id of ids) {
    if (!set.has(id) || out.includes(id)) continue;
    if (ancestors(doc, id).some((a) => set.has(a))) continue;
    out.push(id);
  }
  return out;
}

/** The cubes of ids: the cubes themselves and every cube below a listed group, without duplicates. */
export function cubesOf(doc: Doc, ids: string[]): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  const add = (id: string) => {
    if (doc.cubes[id] && !seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  };
  for (const id of ids) {
    if (doc.cubes[id]) add(id);
    else if (doc.groups[id]) for (const d of descendants(doc, id)) add(d);
  }
  return out;
}

/** The selected cubes (only cubes, in selection order). */
export function selectedCubes(doc: Doc, ids: string[]): string[] {
  return ids.filter((id, i) => !!doc.cubes[id] && ids.indexOf(id) === i);
}

/** Axis-aligned box of the cubes (from .. from+size, document coordinates), or null when there are none. */
export function cubesBox(doc: Doc, cubeIds: string[]): { min: Vec3; max: Vec3 } | null {
  let min: Vec3 | null = null;
  let max: Vec3 | null = null;
  for (const id of cubeIds) {
    const c = doc.cubes[id];
    if (!c) continue;
    const lo: Vec3 = [Math.min(c.from[0], c.from[0] + c.size[0]), Math.min(c.from[1], c.from[1] + c.size[1]), Math.min(c.from[2], c.from[2] + c.size[2])];
    const hi: Vec3 = [Math.max(c.from[0], c.from[0] + c.size[0]), Math.max(c.from[1], c.from[1] + c.size[1]), Math.max(c.from[2], c.from[2] + c.size[2])];
    if (!min || !max) {
      min = lo;
      max = hi;
    } else {
      min = [Math.min(min[0], lo[0]), Math.min(min[1], lo[1]), Math.min(min[2], lo[2])];
      max = [Math.max(max[0], hi[0]), Math.max(max[1], hi[1]), Math.max(max[2], hi[2])];
    }
  }
  return min && max ? { min, max } : null;
}

/**
 * Where the move gizmo sits for a selection (document coordinates): the
 * center of its cubes, or the origin of the first node when it has no
 * cubes. null when nothing movable is selected.
 */
export function moveAnchor(doc: Doc, ids: string[]): Vec3 | null {
  const nodes = topLevel(doc, ids);
  if (nodes.length === 0) return null;
  const box = cubesBox(doc, cubesOf(doc, nodes));
  if (box) return [(box.min[0] + box.max[0]) / 2, (box.min[1] + box.max[1]) / 2, (box.min[2] + box.max[2]) / 2];
  const n = doc.cubes[nodes[0]] ?? doc.groups[nodes[0]];
  return [n.origin[0], n.origin[1], n.origin[2]];
}

/** The parent group ID of a node ("" for the root or an unknown ID). */
export function parentOf(doc: Doc, id: string): string {
  return doc.cubes[id]?.parent ?? doc.groups[id]?.parent ?? '';
}

// ---- limits -----------------------------------------------------------------

function clamp(v: number, lo: number, hi: number): number {
  return Math.min(Math.max(v, lo), hi);
}

/**
 * Limits a move delta so that the cubes of a block or item model stay
 * within BLOCK_MIN..BLOCK_MAX. Entity models are not limited, and neither is
 * an axis on which the cubes are already outside the range (the server
 * reports that).
 */
export function clampMoveDelta(doc: Doc, cubeIds: string[], d: Vec3): Vec3 {
  if (doc.kind === 'entity') return d;
  const box = cubesBox(doc, cubeIds);
  if (!box) return d;
  const out: Vec3 = [d[0], d[1], d[2]];
  for (let k = 0; k < 3; k++) {
    const lo = BLOCK_MIN - box.min[k];
    const hi = BLOCK_MAX - box.max[k];
    if (lo <= 0 && hi >= 0) out[k] = clamp(out[k], lo, hi);
  }
  return out;
}

// ---- move and pivot -----------------------------------------------------------

/**
 * Operations that move the selection by d (already snapped): one cube gets
 * its from and origin set; groups or several parts get `move`. Nodes inside
 * a selected group are left out (the group moves them). Empty when nothing
 * moves.
 */
export function moveOps(doc: Doc, ids: string[], d: Vec3): SetOp[] {
  const nodes = topLevel(doc, ids);
  const delta = round4v(d);
  if (nodes.length === 0 || isZero(delta)) return [];
  if (nodes.length === 1 && doc.cubes[nodes[0]]) {
    const c = doc.cubes[nodes[0]];
    return [{ op: 'set', id: c.id, from: round4v(addv(c.from, delta)), origin: round4v(addv(c.origin, delta)) }];
  }
  return [{ op: 'set', ids: nodes, move: delta }];
}

/** Operations that move the origin (pivot) of every selected node by d, leaving the geometry where it is. */
export function pivotOps(doc: Doc, ids: string[], d: Vec3): SetOp[] {
  const delta = round4v(d);
  if (isZero(delta)) return [];
  const out: SetOp[] = [];
  for (const id of ids) {
    const n = doc.cubes[id] ?? doc.groups[id];
    if (!n || out.some((o) => o.id === id)) continue;
    out.push({ op: 'set', id, origin: round4v(addv(n.origin, delta)) });
  }
  return out;
}

// ---- resize -------------------------------------------------------------------

/**
 * A cube resized along one axis: the face on `side` (+1 = the max face,
 * -1 = the min face) moves outward by `growth` (negative shrinks) while the
 * opposite face stays put. The size never goes below 0, and block/item
 * cubes stay within the block range.
 */
export function resizeCube(doc: Doc, c: Cube, axis: Axis, side: Side, growth: number): { from: Vec3; size: Vec3 } {
  const from: Vec3 = [c.from[0], c.from[1], c.from[2]];
  const size: Vec3 = [c.size[0], c.size[1], c.size[2]];
  const lo = c.from[axis];
  const hi = c.from[axis] + c.size[axis];
  let len = Math.max(0, c.size[axis] + growth);
  if (doc.kind !== 'entity') {
    // The moving face may not leave the range (unless the cube already does).
    if (side > 0 && hi <= BLOCK_MAX) len = Math.min(len, Math.max(c.size[axis], BLOCK_MAX - lo));
    if (side < 0 && lo >= BLOCK_MIN) len = Math.min(len, Math.max(c.size[axis], hi - BLOCK_MIN));
  }
  size[axis] = round4(len);
  if (side < 0) from[axis] = round4(hi - len);
  return { from, size };
}

/** Operations that resize every listed cube (see resizeCube). Empty when nothing changes. */
export function resizeOps(doc: Doc, cubeIds: string[], axis: Axis, side: Side, growth: number): SetOp[] {
  const out: SetOp[] = [];
  for (const id of cubeIds) {
    const c = doc.cubes[id];
    if (!c || out.some((o) => o.id === id)) continue;
    const r = resizeCube(doc, c, axis, side, growth);
    if (r.size[axis] === c.size[axis] && r.from[axis] === c.from[axis]) continue;
    out.push({ op: 'set', id, from: r.from, size: r.size });
  }
  return out;
}

// ---- rotate -------------------------------------------------------------------

/** Turns an angle in degrees into the range (-180, 180]. */
export function normalizeDeg(a: number): number {
  let r = a % 360;
  if (r <= -180) r += 360;
  else if (r > 180) r -= 360;
  return round4(r);
}

/**
 * What the rotate tool turns for a selection: groups in entity models
 * (their cubes cannot rotate), cubes in block and item models (their groups
 * cannot rotate). `refusal` names the message to show when the selection
 * has only parts of the wrong kind.
 */
export function rotationTargets(doc: Doc, ids: string[]): { ids: string[]; refusal: StringKey | null } {
  const entity = doc.kind === 'entity';
  const out: string[] = [];
  let wrong = false;
  for (const id of ids) {
    if (out.includes(id)) continue;
    if (doc.groups[id]) {
      if (entity) out.push(id);
      else wrong = true;
    } else if (doc.cubes[id]) {
      if (!entity) out.push(id);
      else wrong = true;
    }
  }
  if (out.length > 0 || !wrong) return { ids: out, refusal: null };
  return { ids: out, refusal: entity ? 'entityCubeRotate' : 'blockGroupRotate' };
}

/**
 * The axes the rotate gizmo offers for the targets. Entity groups rotate
 * freely. A block/item cube rotates about one axis only: the axis it is
 * already rotated about, or any axis while it is not rotated.
 */
export function allowedAxes(doc: Doc, ids: string[]): [boolean, boolean, boolean] {
  const out: [boolean, boolean, boolean] = [true, true, true];
  if (doc.kind === 'entity') return out;
  for (const id of ids) {
    const c = doc.cubes[id];
    if (!c) continue;
    const used = [0, 1, 2].filter((k) => Math.abs(c.rotation[k]) > 1e-9);
    if (used.length === 0) continue;
    for (let k = 0; k < 3; k++) if (!used.includes(k)) out[k] = false;
  }
  return out;
}

/** Rotation step of entity groups in degrees: 2.5, or 0.5 with Shift. */
export function entityAngleStep(fine: boolean): number {
  return fine ? 0.5 : 2.5;
}

/**
 * A node's rotation after turning it by `deg` degrees about one axis.
 * Block/item cubes snap to 22.5° steps within ±45°; entity groups turn by
 * the snapped amount (2.5°, Shift 0.5°) and stay within (-180, 180].
 */
export function rotatedValue(doc: Doc, start: Vec3, axis: Axis, deg: number, fine: boolean): Vec3 {
  const out: Vec3 = [start[0], start[1], start[2]];
  if (doc.kind === 'entity') {
    out[axis] = normalizeDeg(start[axis] + snap(deg, entityAngleStep(fine)));
  } else {
    out[axis] = round4(clamp(snap(start[axis] + deg, BLOCK_ANGLE_STEP), -BLOCK_ANGLE_MAX, BLOCK_ANGLE_MAX));
  }
  return out;
}

/** Operations that turn every target by `deg` about one axis (see rotatedValue). Empty when nothing changes. */
export function rotateOps(doc: Doc, ids: string[], axis: Axis, deg: number, fine: boolean): SetOp[] {
  const out: SetOp[] = [];
  for (const id of ids) {
    const n = doc.cubes[id] ?? doc.groups[id];
    if (!n || out.some((o) => o.id === id)) continue;
    const r = rotatedValue(doc, n.rotation, axis, deg, fine);
    if (r[0] === n.rotation[0] && r[1] === n.rotation[1] && r[2] === n.rotation[2]) continue;
    out.push({ op: 'set', id, rotation: r });
  }
  return out;
}

// ---- labels -------------------------------------------------------------------

/** How a label names the parts: "c3", "c1, c2, g4", or "5 parts". */
export function targetName(ids: string[]): string {
  if (ids.length <= 3) return ids.join(tr('listSep'));
  return tr('parts', { n: ids.length });
}

/** The history label of an edit-gizmo drag, in the UI language ("Move c3" / "c3 を移動"). */
export function editLabel(kind: EditKind, ids: string[]): string {
  return tr(kind, { target: targetName(ids) });
}

/** The IDs an operation list changes (for the label). */
export function opTargets(ops: SetOp[]): string[] {
  const out: string[] = [];
  for (const o of ops) for (const id of o.ids ?? (o.id ? [o.id] : [])) if (!out.includes(id)) out.push(id);
  return out;
}
