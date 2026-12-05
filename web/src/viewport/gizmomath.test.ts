import * as THREE from 'three';
import { describe, expect, it } from 'vitest';
import type { Vec3 } from '../lib/types';
import {
  angleStep,
  DEG,
  distanceForHalfHeight,
  gimbalAxes,
  halfHeightAt,
  perpendicular,
  ringAngle,
  rotateZYX,
  worldPerPixel,
} from './math';

function close(a: ArrayLike<number>, b: ArrayLike<number>, eps = 1e-9): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (Math.abs(a[i] - b[i]) > eps) return false;
  return true;
}

/** Turns v about a unit axis by an angle (Rodrigues). */
function turn(v: Vec3, axis: Vec3, rad: number): Vec3 {
  const q = new THREE.Quaternion().setFromAxisAngle(new THREE.Vector3(...axis).normalize(), rad);
  const r = new THREE.Vector3(...v).applyQuaternion(q);
  return [r.x, r.y, r.z];
}

describe('rotateZYX', () => {
  it('turns around X first, then Y, then Z (like three.js order ZYX)', () => {
    const rot: Vec3 = [30, -50, 70];
    const v: Vec3 = [1, 2, 3];
    const e = new THREE.Euler(rot[0] * DEG, rot[1] * DEG, rot[2] * DEG, 'ZYX');
    const want = new THREE.Vector3(...v).applyEuler(e);
    expect(close(rotateZYX(v, rot), [want.x, want.y, want.z])).toBe(true);
    // R = Rz·Ry·Rx: turning (0,1,0) by x = 90 gives (0,0,1); then z = 90 leaves it.
    expect(close(rotateZYX([0, 1, 0], [90, 0, 90]), [0, 0, 1])).toBe(true);
  });
});

describe('gimbalAxes', () => {
  it('gives the axis about which one Euler component turns the node', () => {
    const rot: Vec3 = [25, -40, 65];
    const axes = gimbalAxes(rot);
    const v: Vec3 = [0.3, -1.2, 2];
    for (const k of [0, 1, 2]) {
      const changed: Vec3 = [...rot];
      changed[k] += 17;
      const viaEuler = rotateZYX(v, changed);
      const viaAxis = turn(rotateZYX(v, rot), axes[k], 17 * DEG);
      expect(close(viaEuler, viaAxis, 1e-9)).toBe(true);
    }
  });

  it('are the plain axes without a rotation', () => {
    expect(gimbalAxes([0, 0, 0])).toEqual([[1, 0, 0], [0, 1, 0], [0, 0, 1]]);
  });
});

describe('ringAngle', () => {
  it('measures the angle counter-clockwise about the normal', () => {
    const center: Vec3 = [1, 2, 3];
    // A ray straight down onto the XZ plane (normal +Y) at center + (0,0,-1).
    const a = ringAngle(center, [0, 1, 0], [1, 0, 0], [1, 10, 2], [0, -1, 0]);
    // Seen from +Y, -Z is a quarter turn counter-clockwise from +X.
    expect(a).toBeCloseTo(Math.PI / 2, 9);
    const b = ringAngle(center, [0, 1, 0], [1, 0, 0], [2, 10, 3], [0, -1, 0]);
    expect(b).toBeCloseTo(0, 9);
  });

  it('projects the reference onto the plane', () => {
    const a = ringAngle([0, 0, 0], [0, 0, 1], [1, 0, 5], [0, 1, 4], [0, 0, -1]);
    expect(a).toBeCloseTo(Math.PI / 2, 9);
  });

  it('is null for rays along the plane or a reference along the normal', () => {
    expect(ringAngle([0, 0, 0], [0, 1, 0], [1, 0, 0], [0, 1, 0], [1, 0, 0])).toBeNull();
    expect(ringAngle([0, 0, 0], [0, 1, 0], [0, 2, 0], [0, 1, 0], [0, -1, 0])).toBeNull();
  });
});

describe('angleStep', () => {
  it('takes the short way around', () => {
    expect(angleStep(0.1, 0.3)).toBeCloseTo(0.2, 12);
    expect(angleStep(3.1, -3.1)).toBeCloseTo(2 * Math.PI - 6.2, 12);
    expect(angleStep(-3.1, 3.1)).toBeCloseTo(-(2 * Math.PI - 6.2), 12);
  });

  it('adds up across the seam', () => {
    let total = 0;
    let last = 0;
    for (let i = 1; i <= 40; i++) {
      const a = Math.atan2(Math.sin(i * 0.3), Math.cos(i * 0.3));
      total += angleStep(last, a);
      last = a;
    }
    expect(total).toBeCloseTo(12, 9);
  });
});

describe('perpendicular', () => {
  it('returns a unit vector at a right angle', () => {
    for (const v of [[1, 0, 0], [0, 1, 0], [0, 0, 1], [0.3, -0.8, 0.5]] as Vec3[]) {
      const p = perpendicular(v);
      expect(Math.hypot(...p)).toBeCloseTo(1, 12);
      expect(p[0] * v[0] + p[1] * v[1] + p[2] * v[2]).toBeCloseTo(0, 12);
    }
  });
});

describe('screen sizes', () => {
  it('converts between distance and half height', () => {
    const h = halfHeightAt(100, 40);
    expect(h).toBeCloseTo(100 * Math.tan(20 * DEG), 12);
    expect(distanceForHalfHeight(h, 40)).toBeCloseTo(100, 9);
  });

  it('gives world units per pixel', () => {
    expect(worldPerPixel(50, 200)).toBe(0.5);
    expect(worldPerPixel(50, 0)).toBe(100);
  });
});
