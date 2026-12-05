// Geometry shared by the viewport and the UV panel. Mirrors
// internal/model/geometry.go: rotation order R = Rz*Ry*Rx (degrees), all
// positions absolute in model space (pixels, Y up), group rotations turn
// their children around the group origin.

import type { Cube, Dir, Doc, Face, Vec3 } from './types';

/**
 * Corner indexes (bit0 = max x, bit1 = max y, bit2 = max z) of a face in the
 * order top-left, top-right, bottom-right, bottom-left as seen from outside.
 * These corners get the UVs [x1,y1], [x2,y1], [x2,y2], [x1,y2] before UV
 * rotation. Same table as model.FaceCorners in Go.
 */
export function faceCorners(d: Dir): [number, number, number, number] {
  const i = (x: number, y: number, z: number) => x | (y << 1) | (z << 2);
  switch (d) {
    case 'north':
      return [i(1, 1, 0), i(0, 1, 0), i(0, 0, 0), i(1, 0, 0)];
    case 'south':
      return [i(0, 1, 1), i(1, 1, 1), i(1, 0, 1), i(0, 0, 1)];
    case 'east':
      return [i(1, 1, 1), i(1, 1, 0), i(1, 0, 0), i(1, 0, 1)];
    case 'west':
      return [i(0, 1, 0), i(0, 1, 1), i(0, 0, 1), i(0, 0, 0)];
    case 'up':
      return [i(0, 1, 0), i(1, 1, 0), i(1, 1, 1), i(0, 1, 1)];
    case 'down':
      return [i(0, 0, 1), i(1, 0, 1), i(1, 0, 0), i(0, 0, 0)];
  }
}

/** UVs for the corners of faceCorners (TL, TR, BR, BL) after the face's UV rotation (clockwise). */
export function faceUVCorners(f: Face): [number, number][] {
  const [x1, y1, x2, y2] = f.uv;
  let c: [number, number][] = [
    [x1, y1],
    [x2, y1],
    [x2, y2],
    [x1, y2],
  ];
  const steps = (((Math.round(f.rotation / 90) % 4) + 4) % 4);
  for (let s = 0; s < steps; s++) c = [c[3], c[0], c[1], c[2]];
  return c;
}

/** The 8 local corners of a cube (after inflate, before any rotation). */
export function cubeLocalCorners(c: Cube): Vec3[] {
  const lo: Vec3 = [c.from[0] - c.inflate, c.from[1] - c.inflate, c.from[2] - c.inflate];
  const hi: Vec3 = [c.from[0] + c.size[0] + c.inflate, c.from[1] + c.size[1] + c.inflate, c.from[2] + c.size[2] + c.inflate];
  const out: Vec3[] = [];
  for (let k = 0; k < 8; k++) {
    out.push([k & 1 ? hi[0] : lo[0], k & 2 ? hi[1] : lo[1], k & 4 ? hi[2] : lo[2]]);
  }
  return out;
}

/** Ancestor group IDs of a node, from its parent to the root. */
export function ancestors(doc: Doc, id: string): string[] {
  const out: string[] = [];
  let p = doc.cubes[id]?.parent ?? doc.groups[id]?.parent ?? '';
  let guard = 0;
  while (p && guard++ < 1000) {
    out.push(p);
    p = doc.groups[p]?.parent ?? '';
  }
  return out;
}

/** Whether a node and all its ancestors are visible. */
export function effectiveVisible(doc: Doc, id: string): boolean {
  const n = doc.cubes[id] ?? doc.groups[id];
  if (!n || !n.visible) return false;
  return ancestors(doc, id).every((g) => doc.groups[g]?.visible !== false);
}

/** Pre-order walk of the outliner. Return false from fn to skip children. */
export function walk(doc: Doc, fn: (id: string, depth: number) => boolean | void): void {
  const rec = (list: string[], depth: number) => {
    for (const id of list) {
      if (fn(id, depth) === false) continue;
      const g = doc.groups[id];
      if (g) rec(g.children, depth + 1);
    }
  };
  rec(doc.root, 0);
}

/** All descendant IDs of a group (pre-order). */
export function descendants(doc: Doc, id: string): string[] {
  const out: string[] = [];
  const rec = (gid: string) => {
    const g = doc.groups[gid];
    if (!g) return;
    for (const c of g.children) {
      out.push(c);
      rec(c);
    }
  };
  rec(id);
  return out;
}
