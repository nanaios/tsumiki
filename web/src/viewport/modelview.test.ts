import * as THREE from 'three';
import { describe, expect, it } from 'vitest';
import type { TextureBuffer } from '../lib/textures';
import type { Doc, Vec3 } from '../lib/types';
import { Materials } from './materials';
import { rotateZYX } from './math';
import { ModelView, type ViewState } from './modelview';
import { cube, doc, group } from './testdoc';

function state(over: Partial<ViewState> = {}): ViewState {
  return { display: 'textured', mode: 'edit', selection: [], isolated: null, pixelGrid: false, hover: '', ...over };
}

/** A rotated group holding a rotated cube, and a second cube at the root. */
function sample(): Doc {
  return doc(
    'entity',
    ['g1', 'c2'],
    [
      group('g1', [0, 12, 0], ['c1'], { rotation: [0, 0, 30] }),
      cube('c1', [-2, 10, -3], [4, 4, 6], { origin: [1, 11, 0], rotation: [10, 0, 0] }),
      cube('c2', [5, 0, 5], [2, 2, 2]),
    ],
    [64, 64],
  );
}

function mesh(view: ModelView, id: string): THREE.Mesh {
  return view.pivot(id)!.children.find((o) => o instanceof THREE.Mesh) as THREE.Mesh;
}

function ray(origin: Vec3, dir: Vec3): THREE.Raycaster {
  return new THREE.Raycaster(new THREE.Vector3(...origin), new THREE.Vector3(...dir).normalize());
}

function close(a: ArrayLike<number>, b: ArrayLike<number>, eps = 1e-4): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (Math.abs(a[i] - b[i]) > eps) return false;
  return true;
}

describe('ModelView', () => {
  it('places vertices like the model: cube rotation about its origin, then group rotation about the group origin', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    view.sync(d, state());
    const m = mesh(view, 'c1');
    const pos = m.geometry.getAttribute('position');
    const c = d.cubes.c1;
    const g = d.groups.g1;
    for (let i = 0; i < pos.count; i++) {
      const local = new THREE.Vector3().fromBufferAttribute(pos, i);
      const world = m.localToWorld(local.clone());
      // The model point is the vertex relative to the cube origin.
      const p: Vec3 = [local.x + c.origin[0], local.y + c.origin[1], local.z + c.origin[2]];
      const inCube = rotateZYX([p[0] - c.origin[0], p[1] - c.origin[1], p[2] - c.origin[2]], c.rotation);
      const inGroup: Vec3 = [inCube[0] + c.origin[0] - g.origin[0], inCube[1] + c.origin[1] - g.origin[1], inCube[2] + c.origin[2] - g.origin[2]];
      const r = rotateZYX(inGroup, g.rotation);
      expect(close([world.x, world.y, world.z], [r[0] + g.origin[0], r[1] + g.origin[1], r[2] + g.origin[2]])).toBe(true);
    }
    expect(view.pivot('c1')!.rotation.order).toBe('ZYX');
    expect(view.parentObject('c1')).toBe(view.pivot('g1'));
    expect(view.parentObject('c2')).toBe(view.root);
  });

  it('reuses geometry until the cube changes, and removes deleted parts', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    view.sync(d, state());
    const geo = mesh(view, 'c2').geometry;
    view.sync({ ...d, cubes: { ...d.cubes, c1: { ...d.cubes.c1, name: 'renamed', visible: false } } }, state());
    expect(mesh(view, 'c2').geometry).toBe(geo);
    const moved = { ...d.cubes.c2, size: [3, 2, 2] as Vec3 };
    view.sync({ ...d, cubes: { ...d.cubes, c2: moved } }, state());
    expect(mesh(view, 'c2').geometry).not.toBe(geo);

    const { c1: _gone, ...rest } = d.cubes;
    view.sync({ ...d, groups: {}, root: ['c2'], cubes: rest }, state());
    expect(view.pivot('c1')).toBeUndefined();
    expect(view.pivot('g1')).toBeUndefined();
    expect(view.root.children).toHaveLength(1);
  });

  it('hides invisible parts and keeps only isolated ones', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    view.sync({ ...d, groups: { g1: { ...d.groups.g1, visible: false } } }, state());
    expect(view.shown('c1')).toBe(false);
    expect(view.shown('c2')).toBe(true);
    view.sync(d, state({ isolated: ['c1'] }));
    expect(view.shown('c1')).toBe(true);
    expect(view.shown('c2')).toBe(false);
  });

  it('picks the face under a ray, also in wireframe mode, but not hidden cubes', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    for (const display of ['textured', 'solid', 'wireframe'] as const) {
      view.sync(d, state({ display }));
      const hit = view.pick(ray([6, 1, -20], [0, 0, 1]));
      expect(hit?.cube).toBe('c2');
      expect(hit?.dir).toBe('north');
      expect(hit!.uv![0]).toBeGreaterThanOrEqual(0);
      expect(hit!.uv![0]).toBeLessThanOrEqual(1);
      expect(hit!.point.z).toBeCloseTo(5, 6);
    }
    view.sync(d, state({ isolated: ['c1'] }));
    expect(view.pick(ray([6, 1, -20], [0, 0, 1]))).toBeNull();
    const top = view.pick(ray([6, 50, 6], [0, -1, 0]));
    expect(top).toBeNull();
    view.sync(d, state());
    expect(view.pick(ray([6, 50, 6], [0, -1, 0]))?.dir).toBe('up');
  });

  it('outlines selected cubes (a group outlines its cubes) and the hovered one', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    const lines = (id: string) => view.pivot(id)!.children.filter((o) => o instanceof THREE.LineSegments && o.visible) as THREE.LineSegments[];
    view.sync(d, state({ selection: ['g1'] }));
    expect(lines('c1')).toHaveLength(2); // depth-tested and x-ray
    expect(lines('c2')).toHaveLength(0);
    view.setHover('c2');
    expect(lines('c2')).toHaveLength(1);
    view.sync(d, state({ display: 'wireframe' }));
    expect(lines('c1')).toHaveLength(1);
  });

  it('fades highlights and reports while any is visible', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    view.sync(d, state());
    const hl = () =>
      view.pivot('c1')!.children.find((o) => o instanceof THREE.LineSegments && (o.material as THREE.LineBasicMaterial).color.getHex() === 0xffb02e) as
        | THREE.LineSegments
        | undefined;
    expect(view.updateHighlights(1000, { g1: 2000 }, 4000)).toBe(true);
    expect((hl()!.material as THREE.LineBasicMaterial).opacity).toBeCloseTo(0.5, 9);
    expect(view.updateHighlights(1000, { g1: 9000 }, 4000)).toBe(true);
    expect((hl()!.material as THREE.LineBasicMaterial).opacity).toBe(1);
    expect(view.updateHighlights(3000, { g1: 2000 }, 4000)).toBe(false);
    expect(hl()).toBeUndefined();
  });

  it('measures bounds of shown cubes', () => {
    const d = sample();
    const view = new ModelView(new Materials());
    view.sync(d, state({ isolated: ['c2'] }));
    const box = view.bounds()!;
    expect(close(box.min.toArray(), [5, 0, 5])).toBe(true);
    expect(close(box.max.toArray(), [7, 2, 7])).toBe(true);
    expect(view.bounds(['nope'])).toBeNull();
  });

  it('draws the pixel grid and the brush on textured faces', () => {
    const d = doc('block', ['c1'], [cube('c1', [0, 0, 0], [16, 16, 16])]);
    const materials = new Materials();
    const buf = { id: 't1', width: 16, height: 16, version: 0, data: { data: new Uint8ClampedArray(16 * 16 * 4) } } as unknown as TextureBuffer;
    materials.sync(d, new Map([['t1', buf]]));
    const view = new ModelView(materials);
    view.sync(d, state({ mode: 'paint', pixelGrid: true }));
    const grid = view.pivot('c1')!.children.find((o) => o instanceof THREE.LineSegments && o.visible) as THREE.LineSegments;
    // Six faces of 16x16 pixels: 17 + 17 lines each.
    expect(grid.geometry.getAttribute('position').count).toBe(6 * 34 * 2);
    view.sync(d, state({ mode: 'paint', pixelGrid: false }));
    expect(grid.visible).toBe(false);

    const hit = view.pick(ray([8.5, 8.5, -20], [0, 0, 1]))!;
    expect(view.setCursor(hit, { x0: 7, y0: 7, x1: 8, y1: 8 })).toBe(true);
    expect(view.setCursor(null, null)).toBe(true);
    expect(view.setCursor(null, null)).toBe(false);
    view.dispose();
  });
});
