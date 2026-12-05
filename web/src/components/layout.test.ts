import { describe, expect, it } from 'vitest';
import { clampLayout, fitPanels, LAYOUT_DEFAULT, modeKeys, PANEL_MIN } from './layout';

describe('clampLayout', () => {
  it('keeps valid values and clamps sizes', () => {
    const l = clampLayout({ left: 9999, right: 100, rightPaint: 400, split: 0.5, splitPaint: 0, showLeft: false });
    expect(l).toEqual({ ...LAYOUT_DEFAULT, left: 560, right: 240, rightPaint: 400, split: 0.5, splitPaint: 0.08, showLeft: false });
  });

  it('replaces broken values with the defaults (also layouts stored by older versions)', () => {
    expect(clampLayout({ left: Number.NaN, right: '300', showRight: 'yes' })).toEqual(LAYOUT_DEFAULT);
    expect(clampLayout({ left: 200, right: 300, split: 0.3 })).toEqual({ ...LAYOUT_DEFAULT, left: 200, right: 300, split: 0.3 });
  });
});

describe('modeKeys', () => {
  it('picks the right column sizes of the mode', () => {
    expect(modeKeys('edit')).toEqual({ right: 'right', split: 'split' });
    expect(modeKeys('paint')).toEqual({ right: 'rightPaint', split: 'splitPaint' });
  });
});

describe('fitPanels', () => {
  it('keeps the stored widths in a wide window', () => {
    expect(fitPanels(1280, 240, 320)).toEqual({ left: 240, right: 320 });
    expect(fitPanels(1024, 240, 380)).toEqual({ left: 240, right: 380 });
  });

  it('shrinks both panels in proportion so that the 3D view keeps its share', () => {
    const { left, right } = fitPanels(800, 240, 320);
    expect(left + right).toBeLessThanOrEqual(800 - 288);
    expect(left / right).toBeCloseTo(240 / 320, 1);
    expect(left).toBeGreaterThan(PANEL_MIN.left);
  });

  it('does not go below the smallest widths', () => {
    expect(fitPanels(420, 240, 320)).toEqual({ left: PANEL_MIN.left, right: PANEL_MIN.right });
  });

  it('gives hidden panels no width and the room to the other one', () => {
    expect(fitPanels(800, null, 320)).toEqual({ left: 0, right: 320 });
    expect(fitPanels(800, 240, null)).toEqual({ left: 240, right: 0 });
    expect(fitPanels(500, null, 400)).toEqual({ left: 0, right: 300 });
    expect(fitPanels(800, null, null)).toEqual({ left: 0, right: 0 });
  });
});
