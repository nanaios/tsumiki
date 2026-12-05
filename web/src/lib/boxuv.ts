// Box UV layout, identical to the Go function model.BoxUVRects
// (internal/model/boxuv.go). With uv_offset (u,v) and size (W,H,D):
//   row v .. v+D:     up at u+D (flipped on both axes), down at u+D+W (flipped on x)
//   row v+D .. v+D+H: east [u, u+D], north [u+D, u+D+W], west [u+D+W, u+2D+W], south [u+2D+W, u+2D+2W]
// With mirror every rectangle is flipped on x and east/west swap columns.

import type { Dir, Vec3 } from './types';

export type Rect = [number, number, number, number];

export function boxUVRects(size: Vec3, offset: [number, number], mirror: boolean): Record<Dir, Rect> {
  const W = Math.abs(size[0]);
  const H = Math.abs(size[1]);
  const D = Math.abs(size[2]);
  const [u, v] = offset;
  const tab: Record<Dir, [number, number, number, number]> = {
    east: [0, D, D, H],
    west: [D + W, D, D, H],
    up: [D + W, D, -W, -D],
    down: [D + 2 * W, 0, -W, D],
    south: [2 * D + W, D, W, H],
    north: [D, D, W, H],
  };
  if (mirror) {
    for (const d of Object.keys(tab) as Dir[]) {
      const e = tab[d];
      tab[d] = [e[0] + e[2], e[1], -e[2], e[3]];
    }
    const e = tab.east;
    tab.east = tab.west;
    tab.west = e;
  }
  const out = {} as Record<Dir, Rect>;
  for (const d of Object.keys(tab) as Dir[]) {
    const [fx, fy, sx, sy] = tab[d];
    out[d] = [u + fx, v + fy, u + fx + sx, v + fy + sy];
  }
  return out;
}

/** Width and height a Box UV cube occupies: (2D+2W) x (D+H). */
export function boxUVFootprint(size: Vec3): [number, number] {
  const W = Math.abs(size[0]);
  const H = Math.abs(size[1]);
  const D = Math.abs(size[2]);
  return [2 * D + 2 * W, D + H];
}

/** A rectangle with x1<=x2 and y1<=y2. */
export function normRect(r: Rect): Rect {
  return [Math.min(r[0], r[2]), Math.min(r[1], r[3]), Math.max(r[0], r[2]), Math.max(r[1], r[3])];
}
