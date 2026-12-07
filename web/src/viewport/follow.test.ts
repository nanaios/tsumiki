import * as THREE from 'three';
import { describe, expect, it } from 'vitest';
import type { Vec3 } from '../lib/types';
import {
  angleDeg,
  changeFocus,
  cubeWorldCorners,
  easeInOut,
  enclose,
  faceWorldNormal,
  fitHalf,
  FOLLOW,
  goneCorners,
  modelSphere,
  onScreen,
  paintedFaces,
  planFollow,
  planRender,
  renderDirection,
  screenUp,
  turnToward,
  tweenView,
  type CamView,
  type Focus,
  type Lens,
} from './follow';
import { boxCube, cube, doc, face, group } from './testdoc';

const persp: Lens = { ortho: false, fov: 40, aspect: 1 };

function bounds(points: Vec3[]): { min: Vec3; max: Vec3 } {
  const r = (k: number, f: (...v: number[]) => number) => Math.round(f(...points.map((p) => p[k])) * 1e6) / 1e6 + 0;
  return { min: [r(0, Math.min), r(1, Math.min), r(2, Math.min)], max: [r(0, Math.max), r(1, Math.max), r(2, Math.max)] };
}

function expectVec(v: Vec3, want: Vec3, digits = 6): void {
  for (let k = 0; k < 3; k++) expect(v[k]).toBeCloseTo(want[k], digits);
}

/** An entity with c1 (4x4x4 at the origin, Box UV at 0,0) in group g1, on a 64x64 texture. */
function entity() {
  return doc('entity', ['g1'], [group('g1', [0, 0, 0], ['c1', 'c2']), boxCube('c1', [0, 0, 0], [4, 4, 4], [0, 0]), boxCube('c2', [10, 0, 0], [2, 2, 2], [0, 16])], [64, 64]);
}

describe('model space', () => {
  it('places cubes through their groups', () => {
    const d = doc('entity', ['g1'], [group('g1', [0, 0, 0], ['c1'], { rotation: [0, 90, 0] }), cube('c1', [2, 0, 0], [2, 2, 2])]);
    // 90° about Y around the group origin: x -> z, z -> -x.
    expect(bounds(cubeWorldCorners(d, 'c1'))).toEqual({ min: [0, 0, -4], max: [2, 2, -2] });
    expectVec(faceWorldNormal(d, 'c1', 'east'), [0, 0, -1]);
    expect(cubeWorldCorners(d, 'nope')).toEqual([]);
  });

  it('turns cubes around their own origin first', () => {
    const d = doc('block', ['c1'], [cube('c1', [0, 0, 0], [16, 2, 2], { origin: [0, 0, 0], rotation: [0, 0, 90] })]);
    expect(bounds(cubeWorldCorners(d, 'c1'))).toEqual({ min: [-2, 0, 0], max: [0, 16, 2] });
    expectVec(faceWorldNormal(d, 'c1', 'up'), [-1, 0, 0]);
  });
});

describe('paintedFaces', () => {
  it('finds the Box UV faces under the pixels', () => {
    const d = entity();
    // c1's north face is (4,4)-(8,8).
    expect(paintedFaces(d, { texture: 't1', x: 5, y: 5, w: 2, h: 2 }, null)).toEqual([{ cube: 'c1', dir: 'north' }]);
    // The corner where east, north and up meet.
    expect(paintedFaces(d, { texture: 't1', x: 3, y: 3, w: 2, h: 2 }, null).map((f) => f.dir).sort()).toEqual(['east', 'north', 'up']);
    expect(paintedFaces(d, { texture: 't1', x: 40, y: 40, w: 4, h: 4 }, null)).toEqual([]);
    expect(paintedFaces(d, { texture: 't9', x: 0, y: 0, w: 64, h: 64 }, null)).toEqual([]);
  });

  it('skips disabled faces, other textures and parts that are not drawn', () => {
    const c1 = cube('c1', [0, 0, 0], [16, 16, 16]);
    c1.faces.north = { ...c1.faces.north, enabled: false };
    c1.faces.south = face([0, 0, 16, 16], 't2');
    const d = doc('block', ['c1', 'c2'], [c1, cube('c2', [0, 0, 0], [1, 1, 1], { visible: false })]);
    const dirs = paintedFaces(d, { texture: 't1', x: 0, y: 0, w: 1, h: 1 }, null);
    expect(dirs.map((f) => `${f.cube} ${f.dir}`).sort()).toEqual(['c1 down', 'c1 east', 'c1 up', 'c1 west']);
    expect(paintedFaces(d, { texture: 't1', x: 0, y: 0, w: 1, h: 1 }, ['c2'])).toEqual([]);
  });
});

describe('changeFocus', () => {
  it('surrounds the touched parts (a group with its cubes)', () => {
    const f = changeFocus(entity(), { touched: ['g1'], gone: [], painted: [] }, null);
    expect(f).not.toBeNull();
    expectVec(f!.center, [6, 2, 2]);
    expect(f!.radius).toBeCloseTo(Math.hypot(12, 4, 4) / 2, 6);
    expect(f!.normal).toBeNull();
    expect([...f!.cubes].sort()).toEqual(['c1', 'c2']);
  });

  it('ignores hidden and isolated-away parts and changes without a place', () => {
    const d = entity();
    d.cubes.c2 = { ...d.cubes.c2, visible: false };
    expect(changeFocus(d, { touched: ['c2'], gone: [], painted: [] }, null)).toBeNull();
    expect(changeFocus(entity(), { touched: ['c2'], gone: [], painted: [] }, ['c1'])).toBeNull();
    expect(changeFocus(entity(), { touched: [], gone: [], painted: [] }, null)).toBeNull();
    expect(changeFocus(entity(), { touched: ['g9'], gone: [], painted: [{ texture: 't1', x: 60, y: 60, w: 2, h: 2 }] }, null)).toBeNull();
  });

  it('includes where deleted cubes were', () => {
    const before = entity();
    const after = entity();
    delete after.cubes.c2;
    after.groups.g1 = { ...after.groups.g1, children: ['c1'] };
    const gone = goneCorners(before, after, null);
    expect(bounds(gone)).toEqual({ min: [10, 0, 0], max: [12, 2, 2] });
    expect(goneCorners(before, after, ['c1'])).toEqual([]);
    const f = changeFocus(after, { touched: [], gone, painted: [] }, null)!;
    expectVec(f.center, [11, 1, 1]);
  });

  it('frames painted faces and points at them', () => {
    const f = changeFocus(entity(), { touched: [], gone: [], painted: [{ texture: 't1', x: 5, y: 5, w: 2, h: 2 }] }, null)!;
    expectVec(f.normal!, [0, 0, -1]);
    expectVec(f.center, [2, 2, 0]); // the north face of c1 (z = 0)
    expect(f.cubes).toEqual(['c1']);
    const corner = changeFocus(entity(), { touched: [], gone: [], painted: [{ texture: 't1', x: 3, y: 3, w: 2, h: 2 }] }, null)!;
    const s = 1 / Math.sqrt(3);
    expectVec(corner.normal!, [s, s, -s]);
  });

  it('has no direction when the painted faces point every way', () => {
    const f = changeFocus(entity(), { touched: ['c1'], gone: [], painted: [{ texture: 't1', x: 0, y: 0, w: 16, h: 8 }] }, null)!;
    expect(f.normal).toBeNull();
  });
});

describe('modelSphere and enclose', () => {
  it('surrounds the drawn cubes only', () => {
    const d = entity();
    expectVec(modelSphere(d, null)!.center, [6, 2, 2]);
    expectVec(modelSphere(d, ['c2'])!.center, [11, 1, 1]);
    d.groups.g1 = { ...d.groups.g1, visible: false };
    expect(modelSphere(d, null)).toBeNull();
  });

  it('encloses two spheres', () => {
    const a = { center: [0, 0, 0] as Vec3, radius: 10 };
    expect(enclose(a, { center: [2, 0, 0], radius: 3 })).toBe(a);
    const b = { center: [20, 0, 0] as Vec3, radius: 2 };
    const e = enclose(a, b);
    expect(e.radius).toBeCloseTo(16, 9);
    expectVec(e.center, [6, 0, 0]);
  });
});

describe('onScreen', () => {
  it('counts a sphere framed by fitHalf as on screen (no second move)', () => {
    for (const ortho of [false, true]) {
      for (const aspect of [0.4, 1, 2.5]) {
        const lens: Lens = { ortho, fov: 40, aspect };
        for (const r of [1, 7, 300]) {
          const view: CamView = { target: [5, -3, 8], dir: [0.6, 0.48, -0.64], half: fitHalf(r, lens) };
          expect(onScreen(view, lens, { center: [5, -3, 8], radius: r })).toBe(true);
        }
      }
    }
  });

  it('sees what is in front and inside the view only', () => {
    const view: CamView = { target: [0, 0, 0], dir: [0, 0, -1], half: 20 };
    expect(onScreen(view, persp, { center: [15, 0, 0], radius: 1 })).toBe(true);
    expect(onScreen(view, persp, { center: [25, 0, 0], radius: 1 })).toBe(false);
    expect(onScreen(view, persp, { center: [0, 0, -80], radius: 1 })).toBe(false); // behind the camera
    const ortho: Lens = { ortho: true, fov: 40, aspect: 2 };
    expect(onScreen(view, ortho, { center: [30, 0, 0], radius: 2 })).toBe(true);
    expect(onScreen(view, ortho, { center: [40, 0, 0], radius: 2 })).toBe(false);
    expect(onScreen(view, ortho, { center: [0, 17, 0], radius: 2 })).toBe(false);
  });
});

describe('planFollow', () => {
  const front: CamView = { target: [0, 0, 0], dir: [0, 0, -1], half: 20 };
  const at = (center: Vec3, radius: number, normal: Vec3 | null = null): Focus => ({ center, radius, normal, cubes: [] });

  it('stays when the change is on screen and not tiny', () => {
    expect(planFollow(front, persp, at([0, 0, 0], 5), { center: [0, 0, 0], radius: 20 })).toBeNull();
    expect(planFollow(front, persp, at([10, 5, 0], 3), { center: [0, 0, 0], radius: 20 })).toBeNull();
  });

  it('shows the whole model when the change is off screen', () => {
    const v = planFollow(front, persp, at([100, 0, 0], 5), { center: [50, 0, 0], radius: 60 })!;
    expectVec(v.target, [50, 0, 0]);
    expectVec(v.dir, [0, 0, -1]);
    expect(v.half).toBeCloseTo(fitHalf(60, persp), 6);
    // A deleted part outside the model still fits.
    const g = planFollow(front, persp, at([200, 0, 0], 10), { center: [0, 0, 0], radius: 10 })!;
    expectVec(g.target, [100, 0, 0]);
    expect(g.half).toBeCloseTo(fitHalf(110, persp), 6);
  });

  it('centers on a change that would be tiny in the whole model, keeping the zoom', () => {
    const v = planFollow(front, persp, at([100, 0, 0], 1), { center: [50, 0, 0], radius: 60 })!;
    expectVec(v.target, [100, 0, 0]);
    expect(v.half).toBeCloseTo(20, 6);
  });

  it('backs off when the change does not fit', () => {
    const v = planFollow(front, persp, at([0, 0, 0], 30), { center: [0, 0, 0], radius: 30 })!;
    expect(v.half).toBeCloseTo(fitHalf(30, persp), 6);
  });

  it('zooms in on tiny changes, not closer than half the whole-model zoom', () => {
    const far: CamView = { ...front, half: 200 };
    const model = { center: [0, 0, 0] as Vec3, radius: 10 };
    const small = planFollow(far, persp, at([0, 0, 0], 2), model)!;
    expect(small.half).toBeCloseTo(2 / FOLLOW.comfortable, 6);
    const eye = planFollow(far, persp, at([0, 0, 0], 0.5), model)!;
    expect(eye.half).toBeCloseTo(FOLLOW.zoomInLimit * fitHalf(10, persp), 6);
    // Already closer than that: stays (never zooms out to the limit).
    expect(planFollow({ ...front, half: 5 }, persp, at([0, 0, 0], 0.2), model)).toBeNull();
  });

  it('turns to painted faces that face away, and only then', () => {
    const v = planFollow(front, persp, at([0, 0, 0], 4, [0, 0, 1]), { center: [0, 0, 0], radius: 4 })!;
    expect(angleDeg(v.dir, [0, 0, 1])).toBeCloseTo(FOLLOW.faceAngle, 6);
    expect(Math.abs(v.dir[1])).toBeLessThan(1e-9); // turned around the vertical
    // The east face seen from the initial view (52° away) needs no turn.
    const initial: CamView = { target: [0, 0, 0], dir: [Math.sin(Math.PI / 4) * Math.cos(Math.PI / 6), 0.5, -Math.cos(Math.PI / 4) * Math.cos(Math.PI / 6)], half: 20 };
    expect(planFollow(initial, persp, at([0, 0, 0], 4, [1, 0, 0]), { center: [0, 0, 0], radius: 4 })).toBeNull();
  });

  it('turns toward the side of the model where hidden parts are', () => {
    // A snout at the front (-Z) seen from behind (camera at +Z).
    const back: CamView = { target: [0, 0, 0], dir: [0, 0, 1], half: 30 };
    const model = { center: [0, 0, 0] as Vec3, radius: 20 };
    const snout = at([0, 0, -15], 3);
    expect(planFollow(back, persp, snout, model)).toBeNull(); // on screen, not known to be hidden
    const v = planFollow(back, persp, snout, model, true)!;
    expect(angleDeg(v.dir, [0, 0, -1])).toBeCloseTo(FOLLOW.faceAngle, 6);
    // Near the center there is no side to turn to; painted faces keep their own rule.
    expect(planFollow(back, persp, at([0, 0, -2], 3), model, true)).toBeNull();
    expect(planFollow(back, persp, at([0, 0, -15], 3, [0, 0, 1]), model, true)).toBeNull();
  });
});

describe('Claude renders', () => {
  /** The image axes of the server's render camera (internal/render newCamera): screen right and up. */
  function renderAxes(yaw: number, pitch: number): { right: Vec3; up: Vec3 } {
    const [sy, cy] = [Math.sin((yaw * Math.PI) / 180), Math.cos((yaw * Math.PI) / 180)];
    const [sp, cp] = [Math.sin((pitch * Math.PI) / 180), Math.cos((pitch * Math.PI) / 180)];
    const toward = new THREE.Vector3(sy * cp, sp, -cy * cp);
    const up = new THREE.Vector3(-sy * sp, cp, cy * sp);
    const right = up.clone().cross(toward);
    return { right: [right.x, right.y, right.z], up: [up.x, up.y, up.z] };
  }

  /** The screen axes of the editor's camera looking from dir with the world's up (CameraRig.look). */
  function editorAxes(dir: Vec3): { right: Vec3; up: Vec3 } {
    const cam = new THREE.PerspectiveCamera();
    cam.position.set(dir[0] * 50, dir[1] * 50, dir[2] * 50);
    cam.up.set(0, 1, 0);
    cam.lookAt(0, 0, 0);
    cam.updateMatrixWorld();
    const right = new THREE.Vector3().setFromMatrixColumn(cam.matrixWorld, 0);
    const up = new THREE.Vector3().setFromMatrixColumn(cam.matrixWorld, 1);
    return { right: [right.x, right.y, right.z], up: [up.x, up.y, up.z] };
  }

  it('looks from the render angles, with the same side at the top of the screen', () => {
    // The named views (front, back, left, right, top, bottom, iso, iso back) and explicit angles.
    const angles: [number, number][] = [[0, 0], [180, 0], [-90, 0], [90, 0], [180, 90], [180, -90], [45, 30], [225, 30], [0, 90], [30, -90], [200, -15], [720, 10]];
    for (const [yaw, pitch] of angles) {
      const want = renderAxes(yaw, pitch);
      const got = editorAxes(renderDirection(yaw, pitch));
      expectVec(got.right, want.right, 3);
      expectVec(got.up, want.up, 3);
    }
    expectVec(renderDirection(0, 0), [0, 0, -1]);
    expectVec(renderDirection(90, 0), [1, 0, 0]);
    // Straight above, it tilts by a hair only.
    expect(angleDeg(renderDirection(180, 90), [0, 1, 0])).toBeCloseTo(0.01, 6);
  });

  it('shows the whole model from the render angles', () => {
    const view: CamView = { target: [100, 0, 0], dir: [0, 0, -1], half: 3 };
    const model = { center: [0, 8, 0] as Vec3, radius: 12 };
    const v = planRender(view, persp, renderDirection(45, 30), model)!;
    expectVec(v.target, [0, 8, 0]);
    expectVec(v.dir, renderDirection(45, 30));
    expect(v.half).toBeCloseTo(fitHalf(12, persp), 6);
    // Already there: no move.
    expect(planRender(v, persp, renderDirection(45, 30), model)).toBeNull();
    // An empty model: turns around the current target, keeping the zoom.
    const e = planRender(view, persp, [1, 0, 0], null)!;
    expect(e).toEqual({ target: [100, 0, 0], dir: [1, 0, 0], half: 3 });
  });

  it('turns the screen around when only the side at the top differs (seen from straight above)', () => {
    const model = { center: [0, 0, 0] as Vec3, radius: 10 };
    const top = planRender({ target: [0, 0, 0], dir: [0, 0, -1], half: 20 }, persp, renderDirection(180, 90), model)!;
    expectVec(screenUp(top.dir), [0, 0, -1], 3); // north at the top
    // Yaw 0 from above has south at the top: nearly the same direction, but a move.
    const south = planRender(top, persp, renderDirection(0, 90), model)!;
    expect(angleDeg(south.dir, top.dir)).toBeLessThan(0.1);
    expectVec(screenUp(south.dir), [0, 0, 1], 3);
  });
});

describe('turnToward and tweenView', () => {
  it('turns the short way just enough', () => {
    const d = turnToward([1, 0, 0], [0, 1, 0], 30);
    expect(angleDeg(d, [0, 1, 0])).toBeCloseTo(30, 6);
    expect(Math.abs(d[2])).toBeLessThan(1e-9);
    expect(turnToward([1, 0, 0], [1, 0.1, 0], 30)).toEqual([1, 0, 0]);
    const down = turnToward([0, 1, 0], [0, -1, 0], 50);
    expect(angleDeg(down, [0, -1, 0])).toBeCloseTo(50, 6);
  });

  it('moves steadily from one view to the other', () => {
    const a: CamView = { target: [0, 0, 0], dir: [0, 0, -1], half: 10 };
    const b: CamView = { target: [10, 0, 0], dir: [1, 0, 0], half: 40 };
    expect(tweenView(a, b, 0)).toBe(a);
    expect(tweenView(a, b, 1)).toBe(b);
    const m = tweenView(a, b, 0.5);
    expectVec(m.target, [5, 0, 0]);
    expect(m.half).toBeCloseTo(20, 9);
    expect(angleDeg(m.dir, a.dir)).toBeCloseTo(45, 6);
    expect(Math.hypot(...m.dir)).toBeCloseTo(1, 9);
    // Opposite directions turn around the vertical.
    const o = tweenView(a, { ...a, dir: [0, 0, 1] }, 0.5);
    expect(Math.abs(o.dir[1])).toBeLessThan(1e-9);
    expect(angleDeg(o.dir, [0, 0, 1])).toBeCloseTo(90, 6);
  });

  it('eases in and out', () => {
    expect(easeInOut(0)).toBe(0);
    expect(easeInOut(0.5)).toBe(0.5);
    expect(easeInOut(1)).toBe(1);
    expect(easeInOut(0.25)).toBeLessThan(0.25);
    expect(easeInOut(0.75)).toBeGreaterThan(0.75);
  });
});
