import { describe, expect, it } from 'vitest';
import {
  axisParam,
  boxSphere,
  cssColor,
  faceRectPixels,
  fitDistance,
  fitOrthoHalfHeight,
  moveStep,
  presetDirection,
  round4,
  snap,
  snapv,
  SOLID_COLORS,
  solidColorIndex,
  uvToPixel,
  yawPitchDirection,
} from './math';

describe('rounding and snapping', () => {
  it('rounds to 4 decimals without negative zero', () => {
    expect(round4(0.1 + 0.2)).toBe(0.3);
    expect(round4(1.23456)).toBe(1.2346);
    expect(Object.is(round4(-0.00001), 0)).toBe(true);
  });

  it('snaps to steps', () => {
    expect(snap(2.4, 1)).toBe(2);
    expect(snap(2.6, 1)).toBe(3);
    expect(snap(-1.4, 1)).toBe(-1);
    expect(snap(0.3, 0.25)).toBe(0.25);
    expect(snap(0.4, 0.25)).toBe(0.5);
    expect(snap(33, 22.5)).toBe(22.5);
    expect(snap(1.234, 0)).toBe(1.234);
    expect(snapv([0.6, -0.6, 1.1], 1)).toEqual([1, -1, 1]);
  });

  it('uses 1 px steps, 0.25 px with Shift', () => {
    expect(moveStep(false)).toBe(1);
    expect(moveStep(true)).toBe(0.25);
  });
});

describe('axisParam', () => {
  it('finds the point of the axis closest to the ray', () => {
    // axis: x axis through the origin; ray straight down through x = 5
    expect(axisParam([0, 0, 0], [1, 0, 0], [5, 10, 3], [0, -1, 0])).toBeCloseTo(5);
    // axis directions need not be unit vectors; t is along the normalized axis
    expect(axisParam([1, 0, 0], [2, 0, 0], [5, 10, 3], [0, -2, 0])).toBeCloseTo(4);
    // a slanted ray
    expect(axisParam([0, 0, 0], [0, 1, 0], [10, 7, 0], [-1, 0, 0])).toBeCloseTo(7);
  });

  it('is null for rays parallel to the axis', () => {
    expect(axisParam([0, 0, 0], [1, 0, 0], [0, 5, 0], [1, 0, 0])).toBeNull();
    expect(axisParam([0, 0, 0], [0, 0, 0], [0, 5, 0], [1, 0, 0])).toBeNull();
  });
});

describe('camera presets', () => {
  it('follows the yaw/pitch convention of the contract', () => {
    const d = yawPitchDirection(0, 0);
    expect(d[0]).toBeCloseTo(0);
    expect(d[2]).toBeCloseTo(-1); // yaw 0 = camera at -Z (front, the model faces north)
    const iso = yawPitchDirection(45, 30);
    expect(iso[0]).toBeGreaterThan(0);
    expect(iso[1]).toBeCloseTo(0.5);
    expect(iso[2]).toBeLessThan(0);
  });

  it('places the camera on the named side', () => {
    expect(presetDirection('initial')).toEqual(yawPitchDirection(45, 30));
    expect(presetDirection('south')).toEqual([0, 0, 1]);
    expect(presetDirection('north')).toEqual([0, 0, -1]);
    expect(presetDirection('east')).toEqual([1, 0, 0]);
    expect(presetDirection('west')).toEqual([-1, 0, 0]);
    const top = presetDirection('top');
    expect(top[1]).toBeCloseTo(1);
    expect(top[2]).toBeGreaterThan(0); // a hair to the south: north stays at the top of the image
    const bottom = presetDirection('bottom');
    expect(bottom[1]).toBeCloseTo(-1);
  });

  it('fits a sphere into the view', () => {
    // 90° vertical field of view, square: the sphere touches the frustum at r / sin(45°)
    expect(fitDistance(10, 90, 1, 1)).toBeCloseTo(10 / Math.sin(Math.PI / 4));
    // a narrow view needs more distance
    expect(fitDistance(10, 90, 0.5, 1)).toBeGreaterThan(fitDistance(10, 90, 1, 1));
    expect(fitOrthoHalfHeight(10, 2, 1)).toBe(10);
    expect(fitOrthoHalfHeight(10, 0.5, 1)).toBe(20);
  });

  it('computes bounding spheres', () => {
    const s = boxSphere([0, 0, 0], [16, 16, 16]);
    expect(s.center).toEqual([8, 8, 8]);
    expect(s.radius).toBeCloseTo(Math.sqrt(3) * 8);
  });
});

describe('faceRectPixels and uvToPixel', () => {
  it('scales UV rectangles to image pixels and normalizes them', () => {
    expect(faceRectPixels([8, 8, 0, 0], [16, 16], 32, 32)).toEqual([0, 0, 16, 16]);
    expect(faceRectPixels([0, 4, 4, 8], [64, 32], 64, 32)).toEqual([0, 4, 4, 8]);
  });

  it('converts texture coordinates to pixels (v = 0 is the top row)', () => {
    expect(uvToPixel(0.5, 0.25, 16, 16)).toEqual({ x: 8, y: 4 });
    expect(uvToPixel(0.999, 0.999, 16, 16)).toEqual({ x: 15, y: 15 });
    expect(uvToPixel(1, 1, 16, 16)).toEqual({ x: 15, y: 15 });
    expect(uvToPixel(-0.1, 0, 16, 16)).toEqual({ x: 0, y: 0 });
  });

  it('keeps hits on a face border inside the face', () => {
    const rect = faceRectPixels([4, 4, 8, 8], [16, 16], 16, 16);
    // exactly on the right border of the face: would be pixel 8, which belongs to the neighbour
    expect(uvToPixel(8 / 16, 6 / 16, 16, 16, rect)).toEqual({ x: 7, y: 6 });
    expect(uvToPixel(3.99 / 16, 4 / 16, 16, 16, rect)).toEqual({ x: 4, y: 4 });
  });

  it('rejects empty images and bad input', () => {
    expect(uvToPixel(0.5, 0.5, 0, 16)).toBeNull();
    expect(uvToPixel(Number.NaN, 0.5, 16, 16)).toBeNull();
  });
});

describe('colors', () => {
  it('picks a stable solid color per part', () => {
    const i = solidColorIndex('c12');
    expect(i).toBe(solidColorIndex('c12'));
    expect(i).toBeGreaterThanOrEqual(0);
    expect(i).toBeLessThan(SOLID_COLORS.length);
    const used = new Set(['c1', 'c2', 'c3', 'c4', 'c5', 'c6', 'c7', 'c8'].map(solidColorIndex));
    expect(used.size).toBeGreaterThan(2);
  });

  it('parses CSS hex colors', () => {
    expect(cssColor('#ff0000', [0, 0, 0])).toEqual([1, 0, 0]);
    expect(cssColor('#0f0', [0, 0, 0])).toEqual([0, 1, 0]);
    expect(cssColor('nope', [0.5, 0.5, 0.5])).toEqual([0.5, 0.5, 0.5]);
  });
});
