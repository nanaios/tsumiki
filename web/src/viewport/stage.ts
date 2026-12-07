// The fixed part of the 3D scene: the ground grid (one line per block of
// 16 px, a faint pixel grid near the center), small axis hints at the
// origin, the outline of one block for block and item models, and the
// lights. Line positions are computed by pure functions (stage.test.ts).

import * as THREE from 'three';
import type { Kind } from '../lib/types';
import { COLORS, lineMaterial } from './materials';

/** Blocks of grid on each side of the center. */
export const GRID_BLOCKS = 8;
/** Pixels of fine grid on each side of the center. */
export const FINE_PX = 16;

/** Where the ground grid is centered (x, z): block models sit on 0..16, entities around the origin. */
export function gridCenter(kind: Kind): [number, number] {
  return kind === 'entity' ? [0, 0] : [8, 8];
}

/**
 * The ground grid at y = 0 as line segments (xyz pairs): `major` has one
 * line per block (16 px) over `blocks` blocks on each side of the center,
 * except the two center lines, which are in `center`; `minor` has one line
 * per pixel over `fine` pixels on each side of the center, except where a
 * block line already is.
 */
export function gridSegments(
  center: [number, number],
  blocks = GRID_BLOCKS,
  fine = FINE_PX,
): { major: Float32Array; center: Float32Array; minor: Float32Array } {
  const [cx, cz] = center;
  const ext = blocks * 16;
  const major: number[] = [];
  const mid: number[] = [];
  for (let i = -blocks; i <= blocks; i++) {
    const o = i * 16;
    const target = i === 0 ? mid : major;
    target.push(cx + o, 0, cz - ext, cx + o, 0, cz + ext); // along z
    target.push(cx - ext, 0, cz + o, cx + ext, 0, cz + o); // along x
  }
  const minor: number[] = [];
  for (let i = -fine; i <= fine; i++) {
    if (i % 16 === 0) continue;
    minor.push(cx + i, 0, cz - fine, cx + i, 0, cz + fine);
    minor.push(cx - fine, 0, cz + i, cx + fine, 0, cz + i);
  }
  return { major: new Float32Array(major), center: new Float32Array(mid), minor: new Float32Array(minor) };
}

/** The 12 edges of the box min..max as line segments. */
export function boxSegments(min: [number, number, number], max: [number, number, number]): Float32Array {
  const out: number[] = [];
  const p = (k: number): number[] => [k & 1 ? max[0] : min[0], k & 2 ? max[1] : min[1], k & 4 ? max[2] : min[2]];
  for (const [a, b] of [
    [0, 1], [2, 3], [4, 5], [6, 7],
    [0, 2], [1, 3], [4, 6], [5, 7],
    [0, 4], [1, 5], [2, 6], [3, 7],
  ]) {
    out.push(...p(a), ...p(b));
  }
  return new Float32Array(out);
}

function lines(positions: Float32Array, material: THREE.LineBasicMaterial): THREE.LineSegments {
  const g = new THREE.BufferGeometry();
  g.setAttribute('position', new THREE.BufferAttribute(positions, 3));
  const l = new THREE.LineSegments(g, material);
  l.raycast = () => {}; // never picked
  return l;
}

/** The grid, axis hints and block outline of a model kind, plus the lights. */
export class Stage {
  readonly root = new THREE.Group();
  private kind: Kind | null = null;
  private readonly content = new THREE.Group();
  private readonly materials = {
    major: lineMaterial(COLORS.gridMajor),
    center: lineMaterial(COLORS.gridCenter),
    minor: lineMaterial(COLORS.gridMinor, 0.6),
    block: lineMaterial(COLORS.blockOutline, 0.8),
    axisX: lineMaterial(COLORS.axisX),
    axisZ: lineMaterial(COLORS.axisZ),
  };

  constructor() {
    this.root.add(this.content);
    // Lambert lighting: the sky light keeps every face readable, the sun
    // gives the faces of a box different brightness (top brightest).
    const sky = new THREE.HemisphereLight(0xffffff, 0x9aa0ad, 2.1);
    const sun = new THREE.DirectionalLight(0xffffff, 1.25);
    sun.position.set(0.35, 1, 0.6);
    this.root.add(sky, sun);
  }

  /** Rebuilds the grid for a model kind (block models center it on the block). */
  setKind(kind: Kind): void {
    if (kind === this.kind) return;
    this.kind = kind;
    this.clear();
    const m = this.materials;
    const g = gridSegments(gridCenter(kind));
    this.content.add(lines(g.minor, m.minor), lines(g.major, m.major), lines(g.center, m.center));
    if (kind !== 'entity') this.content.add(lines(boxSegments([0, 0, 0], [16, 16, 16]), m.block));
    // Axis hints: +X red, +Z blue, slightly above the grid.
    this.content.add(lines(new Float32Array([0, 0.02, 0, 6, 0.02, 0]), m.axisX));
    this.content.add(lines(new Float32Array([0, 0.02, 0, 0, 0.02, 6]), m.axisZ));
  }

  /** Shows or hides the grid, the axis hints and the block outline (the lights stay). */
  setGridVisible(on: boolean): void {
    this.content.visible = on;
  }

  private clear(): void {
    for (const c of [...this.content.children]) {
      this.content.remove(c);
      if (c instanceof THREE.LineSegments) c.geometry.dispose();
    }
  }

  dispose(): void {
    this.clear();
    for (const m of Object.values(this.materials)) m.dispose();
  }
}
