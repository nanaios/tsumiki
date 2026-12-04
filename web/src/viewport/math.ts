// Pure math helpers of the 3D viewport: rounding and snapping, the camera
// presets and framing, pointer-ray geometry and texture pixel lookup. No
// three.js objects here, so everything is unit-tested (math.test.ts).
//
// Units are model pixels (16 = one block), Y up, front = north (-Z).

import type { CameraPreset, Vec3 } from '../lib/types';

export const DEG = Math.PI / 180;

/** Rounds to 4 decimals (the precision the server prints) and turns -0 into 0. */
export function round4(v: number): number {
  const r = Math.round(v * 1e4) / 1e4;
  return r === 0 ? 0 : r;
}

export function round4v(v: Vec3): Vec3 {
  return [round4(v[0]), round4(v[1]), round4(v[2])];
}

/** Snaps v to the nearest multiple of step (unchanged when step <= 0). */
export function snap(v: number, step: number): number {
  if (!(step > 0)) return v;
  return round4(Math.round(v / step) * step);
}

export function snapv(v: Vec3, step: number): Vec3 {
  return [snap(v[0], step), snap(v[1], step), snap(v[2], step)];
}

/** Drag step for moving and resizing: 1 px, or 0.25 px with Shift. */
export function moveStep(fine: boolean): number {
  return fine ? 0.25 : 1;
}

export function addv(a: Vec3, b: Vec3): Vec3 {
  return [a[0] + b[0], a[1] + b[1], a[2] + b[2]];
}

export function subv(a: Vec3, b: Vec3): Vec3 {
  return [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
}

export function isZero(v: Vec3): boolean {
  return v[0] === 0 && v[1] === 0 && v[2] === 0;
}

function dot(a: Vec3, b: Vec3): number {
  return a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
}

function normalize(a: Vec3): Vec3 | null {
  const l = Math.hypot(a[0], a[1], a[2]);
  if (!(l > 1e-12)) return null;
  return [a[0] / l, a[1] / l, a[2] / l];
}

/**
 * The point of an axis line (through axisOrigin along axisDir) that is
 * closest to a ray, as its signed distance t from axisOrigin along the
 * normalized axis direction. The directions need not be unit vectors.
 * Returns null when the ray is (nearly) parallel to the axis.
 */
export function axisParam(axisOrigin: Vec3, axisDir: Vec3, rayOrigin: Vec3, rayDir: Vec3): number | null {
  const u = normalize(axisDir);
  const v = normalize(rayDir);
  if (!u || !v) return null;
  const w0 = subv(axisOrigin, rayOrigin);
  const b = dot(u, v);
  const d = dot(u, w0);
  const e = dot(v, w0);
  const denom = 1 - b * b;
  if (denom < 1e-6) return null;
  return (b * e - d) / denom;
}

// ---- camera -----------------------------------------------------------------

/** Direction for yaw/pitch in degrees: (sin(yaw)cos(pitch), sin(pitch), -cos(yaw)cos(pitch)). */
export function yawPitchDirection(yawDeg: number, pitchDeg: number): Vec3 {
  const y = yawDeg * DEG;
  const p = pitchDeg * DEG;
  return [Math.sin(y) * Math.cos(p), Math.sin(p), -Math.cos(y) * Math.cos(p)];
}

/**
 * Unit vector from the camera target to the camera for a preset. "initial"
 * is the front-right view from above (yaw 45, pitch 30; the model's front
 * faces north, -Z, and its right side is +X). top and bottom are tilted by a
 * hair so that orbit controls keep a defined heading: top shows north at the
 * top of the image, bottom shows south at the top (like the down face's UV).
 */
export function presetDirection(p: CameraPreset): Vec3 {
  const tilt = 1e-4;
  switch (p) {
    case 'initial':
      return yawPitchDirection(45, 30);
    case 'top':
      return [0, 1, tilt];
    case 'bottom':
      return [0, -1, tilt];
    case 'south':
      return [0, 0, 1];
    case 'north':
      return [0, 0, -1];
    case 'east':
      return [1, 0, 0];
    case 'west':
      return [-1, 0, 0];
  }
}

/** Camera distance at which a perspective camera shows a sphere of the given radius. */
export function fitDistance(radius: number, fovDeg: number, aspect: number, margin = 1.15): number {
  const vHalf = (fovDeg * DEG) / 2;
  const hHalf = Math.atan(Math.tan(vHalf) * Math.max(aspect, 1e-3));
  const half = Math.min(vHalf, hHalf);
  return (Math.max(radius, 1) * margin) / Math.sin(half);
}

/** Half of the visible height an orthographic camera needs to show a sphere of the given radius. */
export function fitOrthoHalfHeight(radius: number, aspect: number, margin = 1.15): number {
  const r = Math.max(radius, 1) * margin;
  return aspect < 1 ? r / Math.max(aspect, 1e-3) : r;
}

/** Center and bounding-sphere radius of a box. */
export function boxSphere(min: Vec3, max: Vec3): { center: Vec3; radius: number } {
  const center: Vec3 = [(min[0] + max[0]) / 2, (min[1] + max[1]) / 2, (min[2] + max[2]) / 2];
  const radius = Math.hypot(max[0] - min[0], max[1] - min[1], max[2] - min[2]) / 2;
  return { center, radius };
}

// ---- textures ---------------------------------------------------------------

/**
 * The pixel rectangle [x0, y0, x1, y1) of a face UV rectangle on a texture
 * image (UV units are scaled by image size / UV space). Mirrored UVs are
 * normalized.
 */
export function faceRectPixels(
  uv: [number, number, number, number],
  texSize: [number, number],
  width: number,
  height: number,
): [number, number, number, number] {
  const sx = width / Math.max(texSize[0], 1e-9);
  const sy = height / Math.max(texSize[1], 1e-9);
  const x0 = Math.min(uv[0], uv[2]) * sx;
  const x1 = Math.max(uv[0], uv[2]) * sx;
  const y0 = Math.min(uv[1], uv[3]) * sy;
  const y1 = Math.max(uv[1], uv[3]) * sy;
  return [x0, y0, x1, y1];
}

/**
 * Converts a normalized texture coordinate (u = pixels / UV width, v =
 * pixels / UV height, v = 0 at the top row; DataTexture with flipY false) to
 * the integer pixel of an image of width x height: x = floor(u * width),
 * y = floor(v * height). The result is clamped into the image and, when
 * rect (from faceRectPixels) is given and not empty, into the face's
 * rectangle, so hits on a face's border never land on the neighbour's
 * pixels. Returns null for an empty image or non-finite input.
 */
export function uvToPixel(
  u: number,
  v: number,
  width: number,
  height: number,
  rect?: [number, number, number, number] | null,
): { x: number; y: number } | null {
  if (!(width > 0) || !(height > 0) || !Number.isFinite(u) || !Number.isFinite(v)) return null;
  let x = Math.floor(u * width);
  let y = Math.floor(v * height);
  if (rect) {
    const rx0 = Math.floor(rect[0] + 1e-6);
    const rx1 = Math.ceil(rect[2] - 1e-6) - 1;
    const ry0 = Math.floor(rect[1] + 1e-6);
    const ry1 = Math.ceil(rect[3] - 1e-6) - 1;
    if (rx1 >= rx0) x = Math.min(Math.max(x, rx0), rx1);
    if (ry1 >= ry0) y = Math.min(Math.max(y, ry0), ry1);
  }
  x = Math.min(Math.max(x, 0), width - 1);
  y = Math.min(Math.max(y, 0), height - 1);
  return { x, y };
}

// ---- colors -----------------------------------------------------------------

/** Flat colors for the "solid" display mode (one per cube, picked by ID). */
export const SOLID_COLORS: [number, number, number][] = [
  [0.85, 0.42, 0.38],
  [0.86, 0.62, 0.3],
  [0.84, 0.78, 0.36],
  [0.47, 0.75, 0.42],
  [0.34, 0.72, 0.7],
  [0.38, 0.58, 0.86],
  [0.6, 0.48, 0.84],
  [0.83, 0.48, 0.72],
];

/** Index into SOLID_COLORS for a part ID (stable across sessions). */
export function solidColorIndex(id: string): number {
  let h = 2166136261;
  for (let i = 0; i < id.length; i++) {
    h ^= id.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return (h >>> 0) % SOLID_COLORS.length;
}

/** Parses "#rrggbb" (or "#rgb") into 0..1 RGB; fallback when invalid. */
export function cssColor(s: string, fallback: [number, number, number]): [number, number, number] {
  let t = s.trim().toLowerCase();
  if (t.startsWith('#')) t = t.slice(1);
  if (t.length === 3) t = [...t].map((c) => c + c).join('');
  if (!/^[0-9a-f]{6}$/.test(t)) return fallback;
  const v = parseInt(t, 16);
  return [((v >> 16) & 255) / 255, ((v >> 8) & 255) / 255, (v & 255) / 255];
}

// ---- gizmo math -------------------------------------------------------------

function cross(a: Vec3, b: Vec3): Vec3 {
  return [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
}

function scalev(a: Vec3, s: number): Vec3 {
  return [a[0] * s, a[1] * s, a[2] * s];
}

/** Turns v by Euler angles in degrees with R = Rz·Ry·Rx (around X first, then Y, then Z). */
export function rotateZYX(v: Vec3, rotDeg: Vec3): Vec3 {
  const [ax, ay, az] = [rotDeg[0] * DEG, rotDeg[1] * DEG, rotDeg[2] * DEG];
  let [x, y, z] = v;
  // around X
  let c = Math.cos(ax);
  let s = Math.sin(ax);
  [y, z] = [y * c - z * s, y * s + z * c];
  // around Y
  c = Math.cos(ay);
  s = Math.sin(ay);
  [x, z] = [x * c + z * s, -x * s + z * c];
  // around Z
  c = Math.cos(az);
  s = Math.sin(az);
  [x, y] = [x * c - y * s, x * s + y * c];
  return [x, y, z];
}

/**
 * The axes (in the parent's frame) about which changing one component of
 * a rotation R = Rz·Ry·Rx turns the node: x turns it about Rz·Ry·X, y about
 * Rz·Y and z about Z. Turning a ring around axis k by an angle therefore
 * changes component k by exactly that angle.
 */
export function gimbalAxes(rotDeg: Vec3): [Vec3, Vec3, Vec3] {
  return [rotateZYX([1, 0, 0], [0, rotDeg[1], rotDeg[2]]), rotateZYX([0, 1, 0], [0, 0, rotDeg[2]]), [0, 0, 1]];
}

/**
 * The angle in radians (counter-clockwise about `normal`, right-hand rule)
 * of the point where a ray meets the plane through `center` with that
 * normal, measured from the direction `ref` projected onto the plane. null
 * when the ray runs (nearly) parallel to the plane or ref is parallel to the
 * normal.
 */
export function ringAngle(center: Vec3, normal: Vec3, ref: Vec3, rayOrigin: Vec3, rayDir: Vec3): number | null {
  const n = normalize(normal);
  const d = normalize(rayDir);
  if (!n || !d) return null;
  const denom = dot(n, d);
  if (Math.abs(denom) < 1e-4) return null;
  const t = dot(n, subv(center, rayOrigin)) / denom;
  const r = subv(addv(rayOrigin, scalev(d, t)), center);
  const u = normalize(subv(ref, scalev(n, dot(ref, n))));
  if (!u) return null;
  const v = cross(n, u);
  return Math.atan2(dot(r, v), dot(r, u));
}

/** The change from angle a to angle b in radians, the short way around (-π..π]. */
export function angleStep(a: number, b: number): number {
  let d = (b - a) % (2 * Math.PI);
  if (d > Math.PI) d -= 2 * Math.PI;
  else if (d <= -Math.PI) d += 2 * Math.PI;
  return d;
}

/** Any unit vector perpendicular to v (for the reference direction of a ring). */
export function perpendicular(v: Vec3): Vec3 {
  const a: Vec3 = Math.abs(v[0]) < 0.9 ? [1, 0, 0] : [0, 1, 0];
  return normalize(cross(v, a)) ?? [0, 0, 1];
}

/** Half of the visible height at `distance` in front of a perspective camera (vertical fov in degrees). */
export function halfHeightAt(distance: number, fovDeg: number): number {
  return distance * Math.tan((fovDeg * DEG) / 2);
}

/** The distance at which a perspective camera sees a half height of h (inverse of halfHeightAt). */
export function distanceForHalfHeight(h: number, fovDeg: number): number {
  return h / Math.tan((fovDeg * DEG) / 2);
}

/**
 * World units per screen pixel at a point: halfHeight is half of the
 * visible height there (halfHeightAt for a perspective camera, the frustum
 * half height / zoom for an orthographic one).
 */
export function worldPerPixel(halfHeight: number, viewportHeightPx: number): number {
  return (2 * halfHeight) / Math.max(viewportHeightPx, 1);
}
