// Local previews of the viewport: what the model looks like while a gizmo
// drag is in progress, and which parts the isolation (key I) keeps. These
// documents are only drawn; they are never stored in the editor or sent to
// the server (the drag sends its operations once, when it ends).

import { boxUVRects } from '../lib/boxuv';
import { ancestors, descendants } from '../lib/geometry';
import { DIRS, type Cube, type Doc, type Group, type Vec3 } from '../lib/types';
import type { SetOp } from './editops';
import { addv, round4v } from './math';

function copyCube(c: Cube): Cube {
  return { ...c, from: [...c.from], size: [...c.size], origin: [...c.origin], rotation: [...c.rotation], faces: { ...c.faces } };
}

function copyGroup(g: Group): Group {
  return { ...g, origin: [...g.origin], rotation: [...g.rotation] };
}

/**
 * A copy of doc with the `set` operations of a gizmo drag applied: the
 * fields from, size, origin, rotation and move (the only ones the gizmos
 * send). Parts the operations do not touch are shared with doc. Box UV
 * faces follow a new size, like the server's SyncBoxUV.
 */
export function previewDoc(doc: Doc, ops: SetOp[]): Doc {
  if (ops.length === 0) return doc;
  const cubes: Record<string, Cube> = { ...doc.cubes };
  const groups: Record<string, Group> = { ...doc.groups };
  const resized = new Set<string>();
  const cube = (id: string): Cube => {
    if (cubes[id] === doc.cubes[id]) cubes[id] = copyCube(doc.cubes[id]);
    return cubes[id];
  };
  const group = (id: string): Group => {
    if (groups[id] === doc.groups[id]) groups[id] = copyGroup(doc.groups[id]);
    return groups[id];
  };
  const shift = (id: string, d: Vec3) => {
    if (doc.cubes[id]) {
      const c = cube(id);
      c.from = round4v(addv(c.from, d));
      c.origin = round4v(addv(c.origin, d));
    } else if (doc.groups[id]) {
      const g = group(id);
      g.origin = round4v(addv(g.origin, d));
    }
  };
  for (const op of ops) {
    const ids = op.ids ?? (op.id ? [op.id] : []);
    for (const id of ids) {
      if (doc.cubes[id]) {
        const c = cube(id);
        if (op.from) c.from = [...op.from];
        if (op.size) {
          c.size = [...op.size];
          resized.add(id);
        }
        if (op.origin) c.origin = [...op.origin];
        if (op.rotation) c.rotation = [...op.rotation];
        if (op.move) shift(id, op.move);
      } else if (doc.groups[id]) {
        const g = group(id);
        if (op.origin) g.origin = [...op.origin];
        if (op.rotation) g.rotation = [...op.rotation];
        if (op.move) {
          shift(id, op.move);
          for (const d of descendants(doc, id)) shift(d, op.move);
        }
      }
    }
  }
  if (doc.uv_mode === 'box') {
    for (const id of resized) {
      const c = cubes[id];
      const rects = boxUVRects(c.size, c.uv_offset, c.mirror);
      for (const d of DIRS) c.faces[d] = { ...c.faces[d], uv: rects[d] };
    }
  }
  return { ...doc, cubes, groups };
}

/**
 * The parts the isolation keeps visible: every listed part, everything
 * below a listed group, and the groups above listed parts (they hold them).
 * null when nothing is isolated.
 */
export function isolationSet(doc: Doc, isolated: string[] | null): Set<string> | null {
  if (!isolated) return null;
  const keep = new Set<string>();
  for (const id of isolated) {
    if (!doc.cubes[id] && !doc.groups[id]) continue;
    keep.add(id);
    for (const d of descendants(doc, id)) keep.add(d);
    for (const a of ancestors(doc, id)) keep.add(a);
  }
  return keep;
}
