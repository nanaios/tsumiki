// Cube geometry as plain arrays (turned into a THREE.BufferGeometry by
// modelview.ts) and the other per-cube data the viewport derives from the
// document. Vertex positions are relative to the cube's origin (its rotation
// pivot): the cube's pivot object carries the origin and the rotation.
//
// Faces follow lib/geometry.ts (= Go model.FaceCorners): corners TL, TR, BR,
// BL seen from outside get the UV corners of faceUVCorners (face UV rotation
// included). UVs are normalized by the model's UV space (texture_size) with
// v = 0 at the top row, matching a DataTexture with flipY = false.

import { cubeLocalCorners, faceCorners, faceUVCorners } from '../lib/geometry';
import { DIRS, type Cube, type Dir, type Doc, type Face, type Vec3 } from '../lib/types';

/** Outward unit normal of each face in the cube's own frame. */
export const FACE_NORMALS: Record<Dir, Vec3> = {
  north: [0, 0, -1],
  south: [0, 0, 1],
  east: [1, 0, 0],
  west: [-1, 0, 0],
  up: [0, 1, 0],
  down: [0, -1, 0],
};

/**
 * The texture a face shows: entity models use the model's first texture for
 * every face (single-texture models); block and item faces use their own
 * texture when it exists. "" = no texture.
 */
export function faceTextureId(doc: Doc, face: Face): string {
  if (doc.kind === 'entity') return doc.textures[0]?.id ?? '';
  if (!face.texture) return '';
  return doc.textures.some((t) => t.id === face.texture) ? face.texture : '';
}

export interface MeshGroup {
  /** First index (into `index`) of the group. */
  start: number;
  /** Number of indices (6 per face). */
  count: number;
  /** Texture ID of the faces in this group ("" = none). */
  texture: string;
}

export interface CubeMeshData {
  /** xyz per vertex (4 per face), relative to the cube origin. */
  positions: Float32Array;
  normals: Float32Array;
  /** uv per vertex, normalized by the UV space; v = 0 is the top row. */
  uvs: Float32Array;
  /** Two triangles per face, counter-clockwise seen from outside. */
  index: Uint16Array;
  /** Face direction of each quad, in index order (quad i = triangles 2i and 2i+1). */
  quads: Dir[];
  /** Index ranges by texture, in order of first use. */
  groups: MeshGroup[];
}

/**
 * Builds the triangles of a cube's enabled faces (inflate included),
 * grouped by the texture they show.
 */
export function buildCubeMesh(doc: Doc, c: Cube): CubeMeshData {
  const corners = cubeLocalCorners(c);
  const [tw, th] = doc.texture_size;
  const su = 1 / Math.max(tw, 1e-9);
  const sv = 1 / Math.max(th, 1e-9);

  // Enabled faces grouped by texture (stable: groups in order of first use).
  const order: string[] = [];
  const byTex = new Map<string, Dir[]>();
  for (const d of DIRS) {
    const f = c.faces[d];
    if (!f || !f.enabled) continue;
    const tex = faceTextureId(doc, f);
    let list = byTex.get(tex);
    if (!list) {
      list = [];
      byTex.set(tex, list);
      order.push(tex);
    }
    list.push(d);
  }

  const n = [...byTex.values()].reduce((a, l) => a + l.length, 0);
  const positions = new Float32Array(n * 12);
  const normals = new Float32Array(n * 12);
  const uvs = new Float32Array(n * 8);
  const index = new Uint16Array(n * 6);
  const quads: Dir[] = [];
  const groups: MeshGroup[] = [];

  let q = 0;
  for (const tex of order) {
    const dirs = byTex.get(tex)!;
    groups.push({ start: q * 6, count: dirs.length * 6, texture: tex });
    for (const d of dirs) {
      const f = c.faces[d];
      const ci = faceCorners(d);
      const uv = faceUVCorners(f);
      const nrm = FACE_NORMALS[d];
      for (let k = 0; k < 4; k++) {
        const p = corners[ci[k]];
        const vi = q * 4 + k;
        positions[vi * 3] = p[0] - c.origin[0];
        positions[vi * 3 + 1] = p[1] - c.origin[1];
        positions[vi * 3 + 2] = p[2] - c.origin[2];
        normals[vi * 3] = nrm[0];
        normals[vi * 3 + 1] = nrm[1];
        normals[vi * 3 + 2] = nrm[2];
        uvs[vi * 2] = uv[k][0] * su;
        uvs[vi * 2 + 1] = uv[k][1] * sv;
      }
      // TL=0, TR=1, BR=2, BL=3: (TL, BL, BR) and (TL, BR, TR) are
      // counter-clockwise seen from outside.
      const b = q * 4;
      index.set([b, b + 3, b + 2, b, b + 2, b + 1], q * 6);
      quads.push(d);
      q++;
    }
  }
  return { positions, normals, uvs, index, quads, groups };
}

/** Corner pairs of the 12 box edges (corner index bits: 1 = max x, 2 = max y, 4 = max z). */
const EDGES: [number, number][] = [
  [0, 1], [2, 3], [4, 5], [6, 7], // along x
  [0, 2], [1, 3], [4, 6], [5, 7], // along y
  [0, 4], [1, 5], [2, 6], [3, 7], // along z
];

/** The 12 edges of a cube (inflate included) as line segments, relative to the cube origin. */
export function cubeEdgeSegments(c: Cube): Float32Array {
  const corners = cubeLocalCorners(c);
  const out = new Float32Array(EDGES.length * 6);
  EDGES.forEach(([a, b], i) => {
    const pa = corners[a];
    const pb = corners[b];
    out.set(
      [pa[0] - c.origin[0], pa[1] - c.origin[1], pa[2] - c.origin[2], pb[0] - c.origin[0], pb[1] - c.origin[1], pb[2] - c.origin[2]],
      i * 6,
    );
  });
  return out;
}

/** Center of a cube's box (inflate does not move it), relative to the cube origin. */
export function cubeCenterLocal(c: Cube): Vec3 {
  return [
    c.from[0] + c.size[0] / 2 - c.origin[0],
    c.from[1] + c.size[1] / 2 - c.origin[1],
    c.from[2] + c.size[2] / 2 - c.origin[2],
  ];
}

/**
 * A string that changes whenever the cube's geometry (positions, UVs,
 * face set or face textures) changes; the cube's mesh is rebuilt only then.
 */
export function cubeGeometryKey(doc: Doc, c: Cube): string {
  const faces = DIRS.map((d) => {
    const f = c.faces[d];
    if (!f || !f.enabled) return 0;
    return [f.uv, f.rotation, faceTextureId(doc, f)];
  });
  return JSON.stringify([c.from, c.size, c.inflate, c.origin, doc.texture_size, faces]);
}

/** Position of a node's pivot relative to its parent group's origin (the parent's frame). */
export function localPosition(doc: Doc, origin: Vec3, parent: string): Vec3 {
  const p = parent ? doc.groups[parent] : undefined;
  if (!p) return [origin[0], origin[1], origin[2]];
  return [origin[0] - p.origin[0], origin[1] - p.origin[1], origin[2] - p.origin[2]];
}

/** The face direction of a triangle of a mesh built by buildCubeMesh (faceIndex as reported by a raycast). */
export function quadDir(data: CubeMeshData, faceIndex: number): Dir | undefined {
  return data.quads[Math.floor(faceIndex / 2)];
}

// ---- face frames: UV space -> 3D ------------------------------------------------

/**
 * The affine map of a face from UV space to positions relative to the cube
 * origin: P(u, v) = p0 + (u - u0)·eu + (v - v0)·ev, where (u0, v0) is the UV
 * of the face's top-left corner (face UV rotation included).
 */
export interface FaceFrame {
  p0: Vec3;
  u0: number;
  v0: number;
  eu: Vec3;
  ev: Vec3;
  /** Outward unit normal in the cube's frame. */
  normal: Vec3;
  /** The face's UV rectangle, normalized: [umin, vmin, umax, vmax]. */
  rect: [number, number, number, number];
}

function sub3(a: Vec3, b: Vec3): Vec3 {
  return [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
}

/** The UV -> 3D map of a face, or null when its UV rectangle is empty (no map exists). */
export function faceFrame(c: Cube, d: Dir): FaceFrame | null {
  const f = c.faces[d];
  if (!f) return null;
  const corners = cubeLocalCorners(c);
  const ci = faceCorners(d);
  const uv = faceUVCorners(f);
  const p = ci.map((i) => sub3(corners[i], c.origin));
  const du1 = uv[1][0] - uv[0][0];
  const dv1 = uv[1][1] - uv[0][1];
  const du3 = uv[3][0] - uv[0][0];
  const dv3 = uv[3][1] - uv[0][1];
  const det = du1 * dv3 - dv1 * du3;
  if (Math.abs(det) < 1e-12) return null;
  const a = sub3(p[1], p[0]);
  const b = sub3(p[3], p[0]);
  const eu: Vec3 = [(dv3 * a[0] - dv1 * b[0]) / det, (dv3 * a[1] - dv1 * b[1]) / det, (dv3 * a[2] - dv1 * b[2]) / det];
  const ev: Vec3 = [(du1 * b[0] - du3 * a[0]) / det, (du1 * b[1] - du3 * a[1]) / det, (du1 * b[2] - du3 * a[2]) / det];
  const [x1, y1, x2, y2] = f.uv;
  return {
    p0: p[0],
    u0: uv[0][0],
    v0: uv[0][1],
    eu,
    ev,
    normal: FACE_NORMALS[d],
    rect: [Math.min(x1, x2), Math.min(y1, y2), Math.max(x1, x2), Math.max(y1, y2)],
  };
}

/** The point of a face frame at UV (u, v), moved `lift` along the normal. */
export function framePoint(fr: FaceFrame, u: number, v: number, lift = 0): Vec3 {
  const a = u - fr.u0;
  const b = v - fr.v0;
  return [
    fr.p0[0] + a * fr.eu[0] + b * fr.ev[0] + lift * fr.normal[0],
    fr.p0[1] + a * fr.eu[1] + b * fr.ev[1] + lift * fr.normal[1],
    fr.p0[2] + a * fr.eu[2] + b * fr.ev[2] + lift * fr.normal[2],
  ];
}

/** Whether a face has (almost) no area in 3D, so nothing can be drawn on it. */
export function flatFace(fr: FaceFrame): boolean {
  const w = (fr.rect[2] - fr.rect[0]) * Math.hypot(fr.eu[0], fr.eu[1], fr.eu[2]);
  const h = (fr.rect[3] - fr.rect[1]) * Math.hypot(fr.ev[0], fr.ev[1], fr.ev[2]);
  return !(w > 1e-6 && h > 1e-6);
}

/** Distance the pixel grid and the paint cursor float above a face (model pixels). */
export const OVERLAY_LIFT = 0.01;

/**
 * Line segments (xyz pairs, relative to the cube origin) along the pixel
 * borders of a face's texture: the image pixels inside the face's UV
 * rectangle, for an image of imgW x imgH on a UV space of texSize. null when
 * the face shows no pixel borders or would need more than maxLines lines on
 * an axis (too dense to be useful).
 */
export function pixelGridSegments(
  c: Cube,
  d: Dir,
  texSize: [number, number],
  imgW: number,
  imgH: number,
  maxLines = 128,
): Float32Array | null {
  const fr = faceFrame(c, d);
  if (!fr || flatFace(fr) || !(imgW > 0) || !(imgH > 0)) return null;
  const sx = imgW / Math.max(texSize[0], 1e-9);
  const sy = imgH / Math.max(texSize[1], 1e-9);
  const [umin, vmin, umax, vmax] = fr.rect;
  const cx0 = Math.ceil(umin * sx - 1e-6);
  const cx1 = Math.floor(umax * sx + 1e-6);
  const cy0 = Math.ceil(vmin * sy - 1e-6);
  const cy1 = Math.floor(vmax * sy + 1e-6);
  const nx = Math.max(0, cx1 - cx0 + 1);
  const ny = Math.max(0, cy1 - cy0 + 1);
  if (nx + ny === 0 || nx > maxLines || ny > maxLines) return null;
  const out = new Float32Array((nx + ny) * 6);
  let o = 0;
  const put = (a: Vec3, b: Vec3) => {
    out.set(a, o);
    out.set(b, o + 3);
    o += 6;
  };
  for (let px = cx0; px <= cx1; px++) {
    const u = px / sx;
    put(framePoint(fr, u, vmin, OVERLAY_LIFT), framePoint(fr, u, vmax, OVERLAY_LIFT));
  }
  for (let py = cy0; py <= cy1; py++) {
    const v = py / sy;
    put(framePoint(fr, umin, v, OVERLAY_LIFT), framePoint(fr, umax, v, OVERLAY_LIFT));
  }
  return out;
}

/**
 * The outline of the image pixels [x0, x1) x [y0, y1) on a face, clipped to
 * the face's UV rectangle: four corner points (xyz, relative to the cube
 * origin) for a closed line loop, or null when nothing of it is on the face.
 */
export function pixelRectOutline(
  c: Cube,
  d: Dir,
  texSize: [number, number],
  imgW: number,
  imgH: number,
  x0: number,
  y0: number,
  x1: number,
  y1: number,
): Float32Array | null {
  const fr = faceFrame(c, d);
  if (!fr || flatFace(fr) || !(imgW > 0) || !(imgH > 0)) return null;
  const sx = imgW / Math.max(texSize[0], 1e-9);
  const sy = imgH / Math.max(texSize[1], 1e-9);
  const ua = Math.max(x0 / sx, fr.rect[0]);
  const ub = Math.min(x1 / sx, fr.rect[2]);
  const va = Math.max(y0 / sy, fr.rect[1]);
  const vb = Math.min(y1 / sy, fr.rect[3]);
  if (!(ub > ua) || !(vb > va)) return null;
  const lift = OVERLAY_LIFT * 2;
  const out = new Float32Array(12);
  out.set(framePoint(fr, ua, va, lift), 0);
  out.set(framePoint(fr, ub, va, lift), 3);
  out.set(framePoint(fr, ub, vb, lift), 6);
  out.set(framePoint(fr, ua, vb, lift), 9);
  return out;
}
