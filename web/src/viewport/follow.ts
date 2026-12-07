// Following Claude's work with the camera ("Follow Claude" in the lock
// band, doc/contract.md §14). Pure functions on plain vectors (no
// three.js objects), so everything is unit-tested (follow.test.ts);
// controller.ts collects Claude's changes, animates the camera and applies
// the views through camera.ts.
//
// What to show (changeFocus): the parts Claude added or changed (a group
// counts with its cubes), the places of the parts it deleted, and the faces
// under the texture pixels it painted. Only drawn parts count: hidden parts
// and parts the isolation (key I) hides never move the camera.
//
// How the camera moves (planFollow), as little as it can:
//   - a target that is on screen and not tiny: the camera stays;
//   - painted faces turned away from the camera (or seen nearly edge-on):
//     the camera turns just enough to show them;
//   - changed parts hidden behind other parts (the controller casts rays):
//     the camera turns toward the side of the model they are on;
//   - a target off screen: the camera shows the whole model from the same
//     direction, unless the target would be tiny there; then it centers on
//     the target, keeping the zoom unless the target does not fit;
//   - a tiny target: the camera zooms in on it, but never closer than half
//     the distance that shows the whole model.
//
// Claude's renders (planRender): when Claude looks at the model with the
// render tool, the camera turns to the same angles and shows the whole
// model, as the render does.

import { ancestors, cubeLocalCorners, effectiveVisible, faceCorners } from '../lib/geometry';
import { DIRS, type Dir, type Doc, type PaintedRect, type Vec3 } from '../lib/types';
import { cubesOf } from './editops';
import { DEG, boxSphere, distanceForHalfHeight, faceRectPixels, fitDistance, fitOrthoHalfHeight, halfHeightAt, rotateZYX, yawPitchDirection } from './math';
import { FACE_NORMALS, faceTextureId } from './meshdata';
import { isolationSet } from './preview';

/**
 * A camera view: the orbit target, the unit direction from the target to
 * the camera, and half of the visible height at the target (the zoom, the
 * same for both projections).
 */
export interface CamView {
  target: Vec3;
  dir: Vec3;
  half: number;
}

/** The camera's projection: perspective (vertical field of view in degrees) or orthographic; aspect = width / height. */
export interface Lens {
  ortho: boolean;
  fov: number;
  aspect: number;
}

/** A sphere in model space (pixels, Y up). */
export interface Sphere {
  center: Vec3;
  radius: number;
}

/**
 * Where Claude's changes are: a sphere around them, and the mean outward
 * normal of the faces Claude painted (null when it painted none, or faces
 * that point every way, like all six faces of a cube).
 */
export interface Focus extends Sphere {
  normal: Vec3 | null;
  /** The drawn cubes Claude changed or painted (for the controller's check whether they are hidden). */
  cubes: string[];
}

/** Claude's changes collected for one camera move. */
export interface Changes {
  /** Parts added or changed (IDs in the current document). */
  touched: string[];
  /** Model-space corners of the drawn cubes Claude deleted (goneCorners). */
  gone: Vec3[];
  /** Texture pixels Claude changed. */
  painted: PaintedRect[];
}

/** The tuning of planFollow. */
export const FOLLOW = {
  /** A target counts as on screen when it stays inside this part of the view (center to edge). */
  inner: 0.9,
  /** A target whose radius is below this part of half the view's shorter side counts as tiny. */
  tiny: 0.06,
  /** Zooming in on a tiny target makes its radius this part of half the view's shorter side... */
  comfortable: 0.25,
  /** ...but never comes closer than this part of the zoom (half height) that shows the whole model. */
  zoomInLimit: 0.5,
  /** Painted faces seen at a larger angle (degrees) from their normal make the camera turn... */
  maxFaceAngle: 75,
  /** ...until they are seen at this angle (also the turn toward hidden parts). */
  faceAngle: 50,
  /** Hidden parts closer to the model's center than this part of its radius make no turn (no side to turn to). */
  outwardMin: 0.25,
};

// ---- vectors -----------------------------------------------------------------

function add(a: Vec3, b: Vec3): Vec3 {
  return [a[0] + b[0], a[1] + b[1], a[2] + b[2]];
}

function sub(a: Vec3, b: Vec3): Vec3 {
  return [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
}

function scale(a: Vec3, s: number): Vec3 {
  return [a[0] * s, a[1] * s, a[2] * s];
}

function dot(a: Vec3, b: Vec3): number {
  return a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
}

function cross(a: Vec3, b: Vec3): Vec3 {
  return [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
}

function len(a: Vec3): number {
  return Math.hypot(a[0], a[1], a[2]);
}

function unit(a: Vec3): Vec3 {
  const l = len(a);
  return l > 1e-12 ? scale(a, 1 / l) : [0, 0, 1];
}

/** The angle between two directions in degrees. */
export function angleDeg(a: Vec3, b: Vec3): number {
  const c = dot(unit(a), unit(b));
  return Math.acos(Math.min(1, Math.max(-1, c))) / DEG;
}

/** v turned around the unit axis k by an angle in radians (right-hand rule). */
function rotateAround(v: Vec3, k: Vec3, angle: number): Vec3 {
  const c = Math.cos(angle);
  const s = Math.sin(angle);
  return add(add(scale(v, c), scale(cross(k, v), s)), scale(k, dot(k, v) * (1 - c)));
}

/**
 * An axis perpendicular to d for turning d to its opposite: the vertical
 * one (an orbit around the model) unless d is vertical itself.
 */
function sideAxis(d: Vec3): Vec3 {
  let a = sub([0, 1, 0], scale(d, d[1]));
  if (len(a) < 1e-3) a = sub([1, 0, 0], scale(d, d[0]));
  return unit(a);
}

/** The smallest sphere around two spheres. */
export function enclose(a: Sphere, b: Sphere): Sphere {
  const d = len(sub(b.center, a.center));
  if (d + b.radius <= a.radius) return a;
  if (d + a.radius <= b.radius) return b;
  const radius = (d + a.radius + b.radius) / 2;
  const center = add(a.center, scale(sub(b.center, a.center), (radius - a.radius) / d));
  return { center, radius };
}

/** The bounding sphere of the axis-aligned box around points (like THREE.Box3.getBoundingSphere), or null for none. */
function pointsSphere(points: Vec3[]): Sphere | null {
  if (points.length === 0) return null;
  const min: Vec3 = [Infinity, Infinity, Infinity];
  const max: Vec3 = [-Infinity, -Infinity, -Infinity];
  for (const p of points) {
    for (let k = 0; k < 3; k++) {
      min[k] = Math.min(min[k], p[k]);
      max[k] = Math.max(max[k], p[k]);
    }
  }
  return boxSphere(min, max);
}

// ---- model space -------------------------------------------------------------

/** Turns a point of a part by the rotations of its groups, around their origins, nearest group first (as the scene's pivots do). */
function throughGroups(doc: Doc, id: string, p: Vec3): Vec3 {
  let q = p;
  for (const g of ancestors(doc, id)) {
    const grp = doc.groups[g];
    if (grp) q = add(grp.origin, rotateZYX(sub(q, grp.origin), grp.rotation));
  }
  return q;
}

/**
 * The 8 corners of a cube where they are drawn: turned by the cube's
 * rotation around its origin, then by its groups' rotations (same order as
 * cubeLocalCorners). Empty for an unknown ID.
 */
export function cubeWorldCorners(doc: Doc, id: string): Vec3[] {
  const c = doc.cubes[id];
  if (!c) return [];
  return cubeLocalCorners(c).map((p) => throughGroups(doc, id, add(c.origin, rotateZYX(sub(p, c.origin), c.rotation))));
}

/** The center of a cube where it is drawn, or null for an unknown ID. */
export function cubeWorldCenter(doc: Doc, id: string): Vec3 | null {
  const corners = cubeWorldCorners(doc, id);
  if (corners.length === 0) return null;
  return scale(corners.reduce((s, p) => add(s, p), [0, 0, 0] as Vec3), 1 / corners.length);
}

/** The outward unit normal of a cube's face where it is drawn. */
export function faceWorldNormal(doc: Doc, id: string, d: Dir): Vec3 {
  const c = doc.cubes[id];
  let n = c ? rotateZYX(FACE_NORMALS[d], c.rotation) : FACE_NORMALS[d];
  for (const g of ancestors(doc, id)) {
    const grp = doc.groups[g];
    if (grp) n = rotateZYX(n, grp.rotation);
  }
  return unit(n);
}

/** Whether a part is drawn: visible together with its groups, and kept by the isolation (keep from isolationSet; null = nothing isolated). */
function shown(doc: Doc, id: string, keep: Set<string> | null): boolean {
  return effectiveVisible(doc, id) && (!keep || keep.has(id));
}

/** The faces of drawn cubes whose texture pixels overlap a painted rectangle (enabled faces that show that texture). */
export function paintedFaces(doc: Doc, rect: PaintedRect, isolated: string[] | null): { cube: string; dir: Dir }[] {
  const tex = doc.textures.find((t) => t.id === rect.texture);
  if (!tex || !(rect.w > 0) || !(rect.h > 0)) return [];
  const keep = isolationSet(doc, isolated);
  const out: { cube: string; dir: Dir }[] = [];
  for (const c of Object.values(doc.cubes)) {
    if (!shown(doc, c.id, keep)) continue;
    for (const d of DIRS) {
      const f = c.faces[d];
      if (!f || !f.enabled || faceTextureId(doc, f) !== rect.texture) continue;
      const [x0, y0, x1, y1] = faceRectPixels(f.uv, doc.texture_size, tex.width, tex.height);
      if (x1 <= x0 || y1 <= y0) continue;
      if (x0 < rect.x + rect.w && rect.x < x1 && y0 < rect.y + rect.h && rect.y < y1) out.push({ cube: c.id, dir: d });
    }
  }
  return out;
}

/** The corners of the drawn cubes of `before` that `after` no longer has (where the parts Claude deleted were). */
export function goneCorners(before: Doc, after: Doc, isolated: string[] | null): Vec3[] {
  const keep = isolationSet(before, isolated);
  const out: Vec3[] = [];
  for (const id of Object.keys(before.cubes)) {
    if (after.cubes[id] || !shown(before, id, keep)) continue;
    out.push(...cubeWorldCorners(before, id));
  }
  return out;
}

/**
 * Where Claude's changes are, or null when no drawn part changed (only a
 * name, the texture size, pixels that no drawn face shows, ...).
 */
export function changeFocus(doc: Doc, changes: Changes, isolated: string[] | null): Focus | null {
  const keep = isolationSet(doc, isolated);
  const points: Vec3[] = [...changes.gone];
  const cubes = new Set<string>();
  for (const id of cubesOf(doc, changes.touched)) {
    if (!shown(doc, id, keep)) continue;
    cubes.add(id);
    points.push(...cubeWorldCorners(doc, id));
  }
  const faces = new Set<string>();
  let normals: Vec3 = [0, 0, 0];
  for (const rect of changes.painted) {
    for (const f of paintedFaces(doc, rect, isolated)) {
      const key = `${f.cube} ${f.dir}`;
      if (faces.has(key)) continue;
      faces.add(key);
      cubes.add(f.cube);
      const corners = cubeWorldCorners(doc, f.cube);
      for (const k of faceCorners(f.dir)) points.push(corners[k]);
      normals = add(normals, faceWorldNormal(doc, f.cube, f.dir));
    }
  }
  const sphere = pointsSphere(points);
  if (!sphere) return null;
  const mean = faces.size > 0 ? scale(normals, 1 / faces.size) : null;
  return { ...sphere, normal: mean && len(mean) >= 0.5 ? unit(mean) : null, cubes: [...cubes] };
}

/** The sphere around every drawn cube, or null when none is drawn. */
export function modelSphere(doc: Doc, isolated: string[] | null): Sphere | null {
  const keep = isolationSet(doc, isolated);
  const points: Vec3[] = [];
  for (const id of Object.keys(doc.cubes)) if (shown(doc, id, keep)) points.push(...cubeWorldCorners(doc, id));
  return pointsSphere(points);
}

// ---- camera ------------------------------------------------------------------

/** The zoom (half height at the target) that shows a sphere of this radius whole, like CameraRig.frame. */
export function fitHalf(radius: number, lens: Lens): number {
  return lens.ortho ? fitOrthoHalfHeight(radius, lens.aspect) : halfHeightAt(fitDistance(radius, lens.fov, lens.aspect), lens.fov);
}

/** Half of the visible height at a point: at its depth for a perspective camera (the view's own when it is behind the camera). */
function halfAt(view: CamView, lens: Lens, p: Vec3): number {
  if (lens.ortho) return view.half;
  const eye = add(view.target, scale(view.dir, distanceForHalfHeight(view.half, lens.fov)));
  const depth = -dot(sub(p, eye), view.dir);
  return depth > 1e-3 ? halfHeightAt(depth, lens.fov) : view.half;
}

/** Whether a radius is tiny at a zoom (relative to half of the view's shorter side). */
function tiny(radius: number, half: number, lens: Lens): boolean {
  return radius < FOLLOW.tiny * half * Math.min(1, lens.aspect);
}

/** Whether a sphere is inside the inner part of the view (FOLLOW.inner). */
export function onScreen(view: CamView, lens: Lens, s: Sphere): boolean {
  const fwd = scale(view.dir, -1);
  let right = cross(fwd, [0, 1, 0]);
  right = len(right) < 1e-9 ? [1, 0, 0] : unit(right);
  const up = cross(right, fwd);
  const m = FOLLOW.inner;
  if (lens.ortho) {
    const d = sub(s.center, view.target);
    return Math.abs(dot(d, right)) + s.radius <= view.half * lens.aspect * m && Math.abs(dot(d, up)) + s.radius <= view.half * m;
  }
  const eye = add(view.target, scale(view.dir, distanceForHalfHeight(view.half, lens.fov)));
  const d = sub(s.center, eye);
  const z = dot(d, fwd);
  if (z <= s.radius) return false;
  const tv = Math.tan((lens.fov * DEG) / 2) * m;
  const th = tv * lens.aspect;
  // Distances from the center to the four side planes of the frustum.
  return (z * th - Math.abs(dot(d, right))) / Math.hypot(1, th) >= s.radius && (z * tv - Math.abs(dot(d, up))) / Math.hypot(1, tv) >= s.radius;
}

/** dir turned toward n just enough to be at most keepDeg away from it, the short way round. */
export function turnToward(dir: Vec3, n: Vec3, keepDeg: number): Vec3 {
  const a = angleDeg(dir, n);
  if (a <= keepDeg) return dir;
  let axis = cross(dir, n);
  axis = len(axis) < 1e-6 ? sideAxis(unit(dir)) : unit(axis);
  return unit(rotateAround(unit(dir), axis, (a - keepDeg) * DEG));
}

/** Whether two views are the same for the eye (no move needed). */
function sameView(a: CamView, b: CamView): boolean {
  return len(sub(a.target, b.target)) <= 0.02 * a.half && Math.abs(b.half / a.half - 1) <= 0.03 && angleDeg(a.dir, b.dir) <= 1;
}

/**
 * The view that shows a focus with the least camera movement from view,
 * or null when the camera can stay. model is the sphere around the drawn
 * model (null = an empty model); hidden tells that every changed cube is
 * behind other parts in this view (the controller checks with rays).
 */
export function planFollow(view: CamView, lens: Lens, focus: Focus, model: Sphere | null, hidden = false): CamView | null {
  let dir = view.dir;
  let turned = false;
  if (focus.normal && angleDeg(dir, focus.normal) > FOLLOW.maxFaceAngle) {
    dir = turnToward(dir, focus.normal, FOLLOW.faceAngle);
    turned = true;
  } else if (hidden && !focus.normal && model) {
    // Parts sit on one side of the model: look at them from that side.
    const out = sub(focus.center, model.center);
    if (len(out) > FOLLOW.outwardMin * model.radius) {
      dir = turnToward(dir, unit(out), FOLLOW.faceAngle);
      turned = dir !== view.dir;
    }
  }
  const current = halfAt(view, lens, focus.center);
  const visible = !turned && onScreen(view, lens, focus);
  if (visible && !tiny(focus.radius, current, lens)) return null;

  // Off screen: the whole model, unless the target would be tiny in it.
  const whole = model ? enclose(model, focus) : focus;
  const wholeHalf = fitHalf(whole.radius, lens);
  let next: CamView;
  if (!visible && !tiny(focus.radius, wholeHalf, lens)) {
    next = { target: whole.center, dir, half: wholeHalf };
  } else {
    // Centered on the target: keep the zoom, back off when it does not fit,
    // come closer when it is tiny (within the limit).
    const fit = fitHalf(focus.radius, lens);
    let half = Math.max(current, fit);
    if (tiny(focus.radius, half, lens)) {
      const comfortable = focus.radius / (FOLLOW.comfortable * Math.min(1, lens.aspect));
      half = Math.min(half, Math.max(fit, comfortable, FOLLOW.zoomInLimit * wholeHalf));
    }
    next = { target: focus.center, dir, half };
  }
  if (visible && Math.abs(next.half / current - 1) <= 0.05) return null;
  return sameView(view, next) ? null : next;
}

/**
 * The largest pitch (degrees) the camera takes for a render. Straight above
 * or below, the orbit has no up; just short of it, the screen shows the
 * same side at the top as the render (north at the top for the top view).
 */
export const MAX_RENDER_PITCH = 89.99;

/** The direction from the target to the camera for a render's yaw and pitch (degrees, as the render tool counts them). */
export function renderDirection(yaw: number, pitch: number): Vec3 {
  const p = Math.max(-MAX_RENDER_PITCH, Math.min(MAX_RENDER_PITCH, pitch));
  return yawPitchDirection(yaw, p);
}

/**
 * The view for a render Claude looked at: the render's direction (see
 * renderDirection) on the whole drawn model, as the render frames it, or,
 * for an empty model, around the current target. Null when the camera
 * already shows it.
 */
export function planRender(view: CamView, lens: Lens, dir: Vec3, model: Sphere | null): CamView | null {
  const d = unit(dir);
  const next: CamView = model ? { target: model.center, dir: d, half: fitHalf(model.radius, lens) } : { target: view.target, dir: d, half: view.half };
  // Seen from straight above or below, nearly the same direction can still put another side at the top of the screen.
  return sameView(view, next) && angleDeg(screenUp(view.dir), screenUp(d)) <= 1 ? null : next;
}

/** The way up on the screen for a camera looking along -dir with the world's up, as OrbitControls places it (from straight above: the side away from the camera's tilt). */
export function screenUp(dir: Vec3): Vec3 {
  const d = unit(dir);
  return unit(sub([0, 1, 0], scale(d, d[1])));
}

/** The view a fraction t (0..1) of the way from a to b: straight for the target, along the great circle for the direction, steady for the zoom. */
export function tweenView(a: CamView, b: CamView, t: number): CamView {
  if (t <= 0) return a;
  if (t >= 1) return b;
  const target: Vec3 = add(a.target, scale(sub(b.target, a.target), t));
  const from = unit(a.dir);
  const angle = angleDeg(from, b.dir) * DEG;
  let dir = from;
  if (angle > 1e-9) {
    let axis = cross(from, b.dir);
    axis = len(axis) < 1e-9 ? sideAxis(from) : unit(axis);
    dir = unit(rotateAround(from, axis, angle * t));
  }
  const half = a.half * Math.pow(b.half / a.half, t);
  return { target, dir, half };
}

/** Ease-in-out (cubic) for the camera motion. */
export function easeInOut(t: number): number {
  return t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
}
