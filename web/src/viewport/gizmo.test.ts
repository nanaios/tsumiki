import * as THREE from 'three';
import { describe, expect, it } from 'vitest';
import type { Vec3 } from '../lib/types';
import { Gizmo, sameHandle } from './gizmo';

function ray(origin: Vec3, dir: Vec3): THREE.Raycaster {
  return new THREE.Raycaster(new THREE.Vector3(...origin), new THREE.Vector3(...dir).normalize());
}

describe('Gizmo', () => {
  it('picks the arrow of each axis', () => {
    const g = new Gizmo();
    g.setLayout('move', [true, true, true]);
    g.place(new THREE.Vector3(0, 0, 0), new THREE.Quaternion(), 10);
    expect(g.pick(ray([6, 0, -100], [0, 0, 1]))).toEqual({ kind: 'move', axis: 0, side: 1 });
    expect(g.pick(ray([0, 6, -100], [0, 0, 1]))).toEqual({ kind: 'move', axis: 1, side: 1 });
    expect(g.pick(ray([-100, 0, 6], [1, 0, 0]))).toEqual({ kind: 'move', axis: 2, side: 1 });
    expect(g.pick(ray([-6, -6, -100], [0, 0, 1]))).toBeNull();
    g.hide();
    expect(g.pick(ray([6, 0, -100], [0, 0, 1]))).toBeNull();
  });

  it('follows the frame orientation', () => {
    const g = new Gizmo();
    g.setLayout('pivot', [true, true, true]);
    // Frame turned 90° about Y: its X axis points to world -Z.
    g.place(new THREE.Vector3(0, 0, 0), new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(0, 1, 0), Math.PI / 2), 10);
    expect(g.pick(ray([-100, 0, -6], [1, 0, 0]))).toEqual({ kind: 'pivot', axis: 0, side: 1 });
  });

  it('leaves out axes that are not allowed', () => {
    const g = new Gizmo();
    g.setLayout('rotate', [false, true, false]);
    g.place(new THREE.Vector3(), new THREE.Quaternion(), 10, { ringAxes: [[1, 0, 0], [0, 1, 0], [0, 0, 1]] });
    // The Y ring lies in the XZ plane with radius 9.
    expect(g.pick(ray([9, 100, 0], [0, -1, 0]))).toEqual({ kind: 'rotate', axis: 1, side: 1 });
    expect(g.pick(ray([0, 9, -100], [0, 0, 1]))).toBeNull();
  });

  it('puts the resize handles beyond the faces of the box', () => {
    const g = new Gizmo();
    g.setLayout('resize', [true, true, true]);
    g.place(new THREE.Vector3(100, 0, 0), new THREE.Quaternion(), 1, { box: { min: [-4, -2, -1], max: [4, 2, 1] } });
    expect(g.pick(ray([104.16, 0, -50], [0, 0, 1]))).toEqual({ kind: 'resize', axis: 0, side: 1 });
    expect(g.pick(ray([95.84, 0, -50], [0, 0, 1]))).toEqual({ kind: 'resize', axis: 0, side: -1 });
    expect(g.pick(ray([100, 50, -1.16], [0, -1, 0]))).toEqual({ kind: 'resize', axis: 2, side: -1 });
  });

  it('compares handles', () => {
    expect(sameHandle(null, null)).toBe(true);
    expect(sameHandle({ kind: 'move', axis: 0, side: 1 }, null)).toBe(false);
    expect(sameHandle({ kind: 'resize', axis: 0, side: 1 }, { kind: 'resize', axis: 0, side: -1 })).toBe(false);
  });
});
