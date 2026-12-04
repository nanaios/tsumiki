import { describe, expect, it } from 'vitest';
import {
  clampZoom,
  fitView,
  gridVisible,
  MAX_ZOOM,
  MIN_ZOOM,
  panBy,
  toScreen,
  toWorld,
  visiblePixels,
  wheelFactor,
  zoomAt,
  zoomPercent,
  type View,
} from './view';

describe('view transform', () => {
  it('maps image pixels to the screen and back', () => {
    const v: View = { zoom: 4, panX: 10, panY: -6 };
    expect(toScreen(v, 2, 3)).toEqual([18, 6]);
    expect(toWorld(v, 18, 6)).toEqual([2, 3]);
    const [x, y] = toWorld(v, 123.5, 77.25);
    const [sx, sy] = toScreen(v, x, y);
    expect(sx).toBeCloseTo(123.5);
    expect(sy).toBeCloseTo(77.25);
  });

  it('pans', () => {
    expect(panBy({ zoom: 2, panX: 1, panY: 2 }, 5, -3)).toEqual({ zoom: 2, panX: 6, panY: -1 });
  });
});

describe('fitView', () => {
  it('centers the image with a whole-number zoom when it is 2 or more', () => {
    const v = fitView(300, 200, 64, 32, 10);
    // min(280/64, 180/32) = 4.375 -> 4
    expect(v.zoom).toBe(4);
    expect(v.panX).toBe((300 - 256) / 2);
    expect(v.panY).toBe((200 - 128) / 2);
  });

  it('keeps fractional zooms below 2 and shrinks large images', () => {
    const v = fitView(300, 300, 200, 200, 0);
    expect(v.zoom).toBe(1.5);
    const big = fitView(300, 300, 4096, 4096, 0);
    expect(big.zoom).toBeCloseTo(300 / 4096);
  });

  it('survives empty sizes', () => {
    expect(fitView(0, 0, 16, 16)).toEqual({ zoom: 1, panX: 0, panY: 0 });
    expect(fitView(100, 100, 0, 16)).toEqual({ zoom: 1, panX: 0, panY: 0 });
  });
});

describe('zoom', () => {
  it('keeps the point under the cursor', () => {
    const v: View = { zoom: 3, panX: 40, panY: 25 };
    const before = toWorld(v, 120, 90);
    const z = zoomAt(v, 120, 90, 2.5);
    expect(z.zoom).toBe(7.5);
    const after = toWorld(z, 120, 90);
    expect(after[0]).toBeCloseTo(before[0]);
    expect(after[1]).toBeCloseTo(before[1]);
  });

  it('clamps', () => {
    expect(zoomAt({ zoom: 200, panX: 0, panY: 0 }, 0, 0, 10).zoom).toBe(MAX_ZOOM);
    expect(zoomAt({ zoom: 0.05, panX: 0, panY: 0 }, 0, 0, 0.01).zoom).toBe(MIN_ZOOM);
    expect(clampZoom(Number.NaN)).toBe(1);
    expect(clampZoom(-3)).toBe(1);
  });

  it('turns wheel deltas into factors (one notch = 1.25x)', () => {
    expect(wheelFactor(-100)).toBeCloseTo(1.25);
    expect(wheelFactor(100)).toBeCloseTo(0.8);
    expect(wheelFactor(-3, 1)).toBeCloseTo(Math.exp((99 * Math.log(1.25)) / 100));
    expect(wheelFactor(0)).toBe(1);
    // Huge deltas are limited.
    expect(wheelFactor(-100000)).toBeCloseTo(1.25 ** 3);
  });
});

describe('visiblePixels', () => {
  it('lists the pixel columns and rows on screen', () => {
    const v: View = { zoom: 10, panX: -25, panY: 5 };
    // x from 2.5 to 12.5 -> columns 2..12, clamped to 0..9; y from -0.5 -> rows 0..
    expect(visiblePixels(v, 100, 50, 10, 10)).toEqual({ x0: 2, y0: 0, x1: 9, y1: 4 });
    expect(visiblePixels({ zoom: 1, panX: 500, panY: 0 }, 100, 100, 10, 10)).toBeNull();
  });
});

describe('grid', () => {
  it('shows from zoom 4 when enabled', () => {
    expect(gridVisible(4, true)).toBe(true);
    expect(gridVisible(3.9, true)).toBe(false);
    expect(gridVisible(16, false)).toBe(false);
  });

  it('formats the zoom', () => {
    expect(zoomPercent(4)).toBe('400%');
    expect(zoomPercent(0.0625)).toBe('6.3%');
  });
});
