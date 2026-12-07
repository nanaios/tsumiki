import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  brushOffset,
  brushPoints,
  constrainLine,
  constrainSquare,
  floodRegion,
  forEachRectPixel,
  gradientT,
  linePoints,
  MAX_BRUSH,
  mixRGBA,
  paintBegin,
  paintCancel,
  paintEnd,
  painting,
  paintMove,
  paintShift,
  rectFromCorners,
  rectPoints,
  Stroke,
  strokeLabel,
  strokeRGBA,
  type PixelGrid,
  type Point,
  type PointerInfo,
} from './paint';
import { editor } from './editor.svelte';
import { TextureBuffer, type RGBA } from './textures';
import type { Doc, LockState } from './types';
import { uvState } from '../uv/state.svelte';

// Node has no ImageData; TextureBuffer only needs its data/width/height.
class TestImageData {
  readonly data: Uint8ClampedArray;
  readonly width: number;
  readonly height: number;
  constructor(a: Uint8ClampedArray | number, b: number, c?: number) {
    if (typeof a === 'number') {
      this.width = a;
      this.height = b;
      this.data = new Uint8ClampedArray(a * b * 4);
    } else {
      this.data = a;
      this.width = b;
      this.height = c ?? a.length / 4 / b;
    }
  }
}
const g = globalThis as unknown as { ImageData?: unknown };
if (typeof g.ImageData === 'undefined') g.ImageData = TestImageData;

const RED: RGBA = [255, 0, 0, 255];
const GREEN: RGBA = [0, 255, 0, 255];
const BLUE: RGBA = [0, 0, 255, 255];
const CLEAR: RGBA = [0, 0, 0, 0];

function makeGrid(w: number, h: number, fill: RGBA = CLEAR): PixelGrid {
  const pixels = new Uint8ClampedArray(w * h * 4);
  for (let i = 0; i < w * h; i++) pixels.set(fill, i * 4);
  return { width: w, height: h, pixels };
}

function setPx(gr: PixelGrid, x: number, y: number, c: RGBA): void {
  gr.pixels.set(c, (y * gr.width + x) * 4);
}

function getPx(gr: PixelGrid, x: number, y: number): RGBA {
  const o = (y * gr.width + x) * 4;
  const p = gr.pixels;
  return [p[o], p[o + 1], p[o + 2], p[o + 3]];
}

/** The pixels of the grid that have color c, row by row. */
function pixelsWith(gr: PixelGrid, c: RGBA): Point[] {
  const out: Point[] = [];
  for (let y = 0; y < gr.height; y++) {
    for (let x = 0; x < gr.width; x++) {
      const p = getPx(gr, x, y);
      if (p[0] === c[0] && p[1] === c[1] && p[2] === c[2] && p[3] === c[3]) out.push([x, y]);
    }
  }
  return out;
}

function sortPoints(ps: Point[]): Point[] {
  return [...ps].sort((a, b) => a[1] - b[1] || a[0] - b[0]);
}

describe('brush', () => {
  it('centers odd sizes and puts the extra pixel right/down for even sizes', () => {
    expect([1, 2, 3, 4, 5, 6].map(brushOffset)).toEqual([0, 0, 1, 1, 2, 2]);
    expect(brushPoints(5, 5, 1)).toEqual([[5, 5]]);
    expect(brushPoints(5, 5, 2)).toEqual([
      [5, 5],
      [6, 5],
      [5, 6],
      [6, 6],
    ]);
    expect(brushPoints(5, 5, 3)).toEqual([
      [4, 4],
      [5, 4],
      [6, 4],
      [4, 5],
      [5, 5],
      [6, 5],
      [4, 6],
      [5, 6],
      [6, 6],
    ]);
    const four = brushPoints(10, 10, 4);
    expect(four).toHaveLength(16);
    expect(four[0]).toEqual([9, 9]);
    expect(four[15]).toEqual([12, 12]);
  });

  it('clamps bad sizes', () => {
    expect(brushPoints(1, 1, 0)).toEqual([[1, 1]]);
    expect(brushPoints(1, 1, -4)).toEqual([[1, 1]]);
    expect(brushPoints(1, 1, Number.NaN)).toEqual([[1, 1]]);
    expect(brushPoints(1, 1, 2.9)).toHaveLength(4);
    expect(brushPoints(0, 0, MAX_BRUSH + 100)).toHaveLength(MAX_BRUSH * MAX_BRUSH);
  });
});

describe('Bresenham line (must match the server "line" op pixel for pixel)', () => {
  // The server's texture op "line" uses the same integer algorithm
  // (err = dx - |dy|, e2 = 2*err; step x when e2 >= -|dy|, step y when
  // e2 <= dx), starting at (x1,y1). These cases pin it down, including
  // the tie-breaking that depends on the direction.
  const cases: [number, number, number, number, Point[]][] = [
    [0, 0, 0, 0, [[0, 0]]],
    [
      0,
      0,
      5,
      2,
      [
        [0, 0],
        [1, 0],
        [2, 1],
        [3, 1],
        [4, 2],
        [5, 2],
      ],
    ],
    [
      5,
      2,
      0,
      0,
      [
        [5, 2],
        [4, 2],
        [3, 1],
        [2, 1],
        [1, 0],
        [0, 0],
      ],
    ],
    [
      0,
      0,
      2,
      5,
      [
        [0, 0],
        [0, 1],
        [1, 2],
        [1, 3],
        [2, 4],
        [2, 5],
      ],
    ],
    // Ties: the minor axis steps at the first opportunity, so the two
    // directions differ.
    [
      0,
      0,
      2,
      1,
      [
        [0, 0],
        [1, 1],
        [2, 1],
      ],
    ],
    [
      2,
      1,
      0,
      0,
      [
        [2, 1],
        [1, 0],
        [0, 0],
      ],
    ],
    [
      2,
      5,
      2,
      1,
      [
        [2, 5],
        [2, 4],
        [2, 3],
        [2, 2],
        [2, 1],
      ],
    ],
    [
      0,
      0,
      3,
      -3,
      [
        [0, 0],
        [1, -1],
        [2, -2],
        [3, -3],
      ],
    ],
    [
      -1,
      3,
      -4,
      3,
      [
        [-1, 3],
        [-2, 3],
        [-3, 3],
        [-4, 3],
      ],
    ],
  ];
  for (const [x1, y1, x2, y2, want] of cases) {
    it(`(${x1},${y1})-(${x2},${y2})`, () => {
      expect(linePoints(x1, y1, x2, y2)).toEqual(want);
    });
  }

  it('is a 1 px 8-connected line closest to the ideal one for every direction', () => {
    for (let x1 = -3; x1 <= 3; x1++)
      for (let y1 = -3; y1 <= 3; y1++)
        for (let x2 = -4; x2 <= 4; x2++)
          for (let y2 = -4; y2 <= 4; y2++) {
            const pts = linePoints(x1, y1, x2, y2);
            const dx = x2 - x1;
            const dy = y2 - y1;
            const n = Math.max(Math.abs(dx), Math.abs(dy));
            expect(pts).toHaveLength(n + 1);
            expect(pts[0]).toEqual([x1, y1]);
            expect(pts[n]).toEqual([x2, y2]);
            for (let i = 1; i <= n; i++) {
              const [px, py] = pts[i - 1];
              const [qx, qy] = pts[i];
              expect(Math.max(Math.abs(qx - px), Math.abs(qy - py))).toBe(1);
            }
            for (const [px, py] of pts) {
              // Distance along the minor axis to the ideal line is at most 1/2.
              if (Math.abs(dx) >= Math.abs(dy)) {
                const ideal = dx === 0 ? y1 : y1 + ((px - x1) * dy) / dx;
                expect(Math.abs(py - ideal)).toBeLessThanOrEqual(0.5 + 1e-9);
              } else {
                const ideal = x1 + ((py - y1) * dx) / dy;
                expect(Math.abs(px - ideal)).toBeLessThanOrEqual(0.5 + 1e-9);
              }
            }
          }
  });
});

describe('rectangles', () => {
  it('spans two corners in any order', () => {
    expect(rectFromCorners(5, 2, 1, 4)).toEqual({ x: 1, y: 2, w: 5, h: 3 });
    expect(rectFromCorners(3, 3, 3, 3)).toEqual({ x: 3, y: 3, w: 1, h: 1 });
  });

  it('draws a 1 px outline or a filled rectangle', () => {
    expect(sortPoints(rectPoints(0, 0, 4, 3, false))).toEqual([
      [0, 0],
      [1, 0],
      [2, 0],
      [3, 0],
      [0, 1],
      [3, 1],
      [0, 2],
      [1, 2],
      [2, 2],
      [3, 2],
    ]);
    expect(rectPoints(0, 0, 4, 3, true)).toHaveLength(12);
    expect(rectPoints(2, 2, 1, 1, false)).toEqual([[2, 2]]);
    expect(rectPoints(0, 0, 1, 3, false)).toEqual([
      [0, 0],
      [0, 1],
      [0, 2],
    ]);
    expect(rectPoints(0, 0, 3, 1, false)).toEqual([
      [0, 0],
      [1, 0],
      [2, 0],
    ]);
    expect(rectPoints(0, 0, 0, 5, true)).toEqual([]);
  });

  it('visits only clipped pixels', () => {
    const seen: Point[] = [];
    forEachRectPixel(-2, -2, 5, 5, false, { x0: 0, y0: 0, x1: 9, y1: 9 }, (x, y) => seen.push([x, y]));
    // Only the right column (x=2) and the bottom row (y=2) of the outline are inside.
    expect(sortPoints(seen)).toEqual([
      [2, 0],
      [2, 1],
      [0, 2],
      [1, 2],
      [2, 2],
    ]);
    const none: Point[] = [];
    forEachRectPixel(20, 20, 3, 3, true, { x0: 0, y0: 0, x1: 9, y1: 9 }, (x, y) => none.push([x, y]));
    expect(none).toEqual([]);
  });
});

describe('Shift constraints', () => {
  it('snaps lines to horizontal, vertical or 45°', () => {
    expect(constrainLine(0, 0, 10, 2)).toEqual([10, 0]);
    expect(constrainLine(0, 0, 2, -10)).toEqual([0, -10]);
    expect(constrainLine(0, 0, 10, 9)).toEqual([10, 10]);
    expect(constrainLine(0, 0, -7, 6)).toEqual([-7, 7]);
    expect(constrainLine(5, 5, 5, 5)).toEqual([5, 5]);
  });

  it('makes squares that enclose the pointer', () => {
    expect(constrainSquare(0, 0, 5, -2)).toEqual([5, -5]);
    expect(constrainSquare(3, 3, 1, 0)).toEqual([0, 0]);
    expect(constrainSquare(1, 1, 1, 4)).toEqual([4, 4]);
  });
});

describe('floodRegion (server "flood_fill" semantics)', () => {
  it('fills 4-connected pixels of the same color only', () => {
    // A blue diagonal splits the grid; 4-connectivity cannot cross it.
    const gr = makeGrid(4, 4, RED);
    for (let i = 0; i < 4; i++) setPx(gr, i, 3 - i, BLUE);
    const r = floodRegion(gr, 0, 0);
    expect(r.count).toBe(6);
    expect(r.bounds).toEqual({ x0: 0, y0: 0, x1: 2, y1: 2 });
    expect(r.mask[3 * 4 + 3]).toBe(0); // bottom-right corner is on the other side
    expect(r.mask[0]).toBe(1);
  });

  it('uses the tolerance on every channel', () => {
    const gr = makeGrid(3, 1, [100, 100, 100, 255]);
    setPx(gr, 1, 0, [110, 100, 100, 255]);
    setPx(gr, 2, 0, [100, 100, 100, 255]);
    expect(floodRegion(gr, 0, 0, 0).count).toBe(1);
    expect(floodRegion(gr, 0, 0, 9).count).toBe(1);
    expect(floodRegion(gr, 0, 0, 10).count).toBe(3);
    // Alpha counts too.
    setPx(gr, 1, 0, [100, 100, 100, 250]);
    expect(floodRegion(gr, 0, 0, 4).count).toBe(1);
    expect(floodRegion(gr, 0, 0, 5).count).toBe(3);
  });

  it('fills every matching pixel when not contiguous', () => {
    const gr = makeGrid(5, 1, RED);
    setPx(gr, 2, 0, BLUE);
    expect(floodRegion(gr, 0, 0, 0, true).count).toBe(2);
    expect(floodRegion(gr, 0, 0, 0, false).count).toBe(4);
  });

  it('treats every fully transparent pixel as (0,0,0,0)', () => {
    const gr = makeGrid(3, 1, CLEAR);
    setPx(gr, 1, 0, [255, 10, 10, 0]);
    expect(floodRegion(gr, 0, 0).count).toBe(3);
    expect(floodRegion(gr, 1, 0).count).toBe(3);
  });

  it('covers nothing from outside the image', () => {
    const gr = makeGrid(2, 2, RED);
    const r = floodRegion(gr, -1, 0);
    expect(r.count).toBe(0);
    expect(r.bounds).toBeNull();
  });

  it('handles large regions (scanline fill)', () => {
    const gr = makeGrid(300, 300, RED);
    for (let y = 0; y < 299; y++) setPx(gr, 150, y, BLUE); // a wall with a gap at the bottom
    expect(floodRegion(gr, 0, 0).count).toBe(300 * 300 - 299);
  });
});

describe('strokeRGBA', () => {
  it('parses colors and makes transparent ones canonical', () => {
    expect(strokeRGBA('pen', '#f00')).toEqual(RED);
    expect(strokeRGBA('pen', '#ff000080')).toEqual([255, 0, 0, 128]);
    expect(strokeRGBA('pen', '#ff000000')).toEqual(CLEAR);
    expect(strokeRGBA('eraser', '#123456')).toEqual(CLEAR);
    expect(strokeRGBA('pen', 'nope')).toBeNull();
  });
});

describe('Stroke', () => {
  it('pen: paints the path, deduplicates points and sends them in painting order', () => {
    const gr = makeGrid(8, 4);
    const s = new Stroke(gr, { tool: 'pen', color: '#f00' }, 1, 1);
    expect(s.move(4, 1)).toBe(true);
    expect(s.move(2, 1)).toBe(false); // already painted
    expect(sortPoints(pixelsWith(gr, RED))).toEqual([
      [1, 1],
      [2, 1],
      [3, 1],
      [4, 1],
    ]);
    expect(s.changed).toBe(true);
    expect(s.op()).toEqual({
      op: 'pixels',
      points: [
        [1, 1, '#ff0000'],
        [2, 1, '#ff0000'],
        [3, 1, '#ff0000'],
        [4, 1, '#ff0000'],
      ],
    });
  });

  it('pen: square brush clipped to the image', () => {
    const gr = makeGrid(4, 4);
    const s = new Stroke(gr, { tool: 'pen', color: '#00ff00', brushSize: 3 }, 0, 0);
    expect(sortPoints(pixelsWith(gr, GREEN))).toEqual([
      [0, 0],
      [1, 0],
      [0, 1],
      [1, 1],
    ]);
    const op = s.op();
    expect(op?.op).toBe('pixels');
    if (op?.op === 'pixels') expect(op.points).toHaveLength(4);
  });

  it('pen: a brush moved fast leaves no gaps', () => {
    const gr = makeGrid(20, 5);
    const s = new Stroke(gr, { tool: 'pen', color: '#0000ff', brushSize: 2 }, 0, 1);
    s.move(15, 1);
    for (let x = 0; x <= 16; x++) {
      expect(getPx(gr, x, 1)).toEqual(BLUE);
      expect(getPx(gr, x, 2)).toEqual(BLUE);
    }
    const op = s.op();
    if (op?.op !== 'pixels') throw new Error('want pixels');
    const keys = op.points.map(([x, y]) => `${x},${y}`);
    expect(new Set(keys).size).toBe(keys.length);
    expect(keys).toHaveLength(34);
  });

  it('pen: replaces pixels without blending', () => {
    const gr = makeGrid(2, 1, BLUE);
    new Stroke(gr, { tool: 'pen', color: '#ff000080' }, 0, 0);
    expect(getPx(gr, 0, 0)).toEqual([255, 0, 0, 128]);
    expect(getPx(gr, 1, 0)).toEqual(BLUE);
  });

  it('pen: leave() starts a new segment', () => {
    const gr = makeGrid(10, 1);
    const s = new Stroke(gr, { tool: 'pen', color: '#f00' }, 0, 0);
    s.leave();
    s.move(5, 0);
    expect(sortPoints(pixelsWith(gr, RED))).toEqual([
      [0, 0],
      [5, 0],
    ]);
  });

  it('painting the existing color changes nothing and sends nothing', () => {
    const gr = makeGrid(3, 3, RED);
    const s = new Stroke(gr, { tool: 'pen', color: '#ff0000' }, 1, 1);
    s.move(2, 2);
    expect(s.changed).toBe(false);
    expect(s.op()).toBeNull();
  });

  it('eraser: clears to transparent', () => {
    const gr = makeGrid(3, 1, RED);
    const s = new Stroke(gr, { tool: 'eraser', color: '#ffffff' }, 0, 0);
    s.move(1, 0);
    expect(getPx(gr, 0, 0)).toEqual(CLEAR);
    expect(getPx(gr, 1, 0)).toEqual(CLEAR);
    expect(getPx(gr, 2, 0)).toEqual(RED);
    expect(s.op()).toEqual({
      op: 'pixels',
      points: [
        [0, 0, '#00000000'],
        [1, 0, '#00000000'],
      ],
    });
  });

  it('fill: floods the region and sends flood_fill', () => {
    const gr = makeGrid(4, 4, RED);
    for (let i = 0; i < 4; i++) setPx(gr, i, 3 - i, BLUE);
    const s = new Stroke(gr, { tool: 'fill', color: '#00ff00' }, 0, 0);
    expect(pixelsWith(gr, GREEN)).toHaveLength(6);
    expect(s.move(3, 3)).toBe(false);
    expect(s.op()).toEqual({ op: 'flood_fill', x: 0, y: 0, color: '#00ff00' });
  });

  it('line: the preview is redrawn from the snapshot on every move', () => {
    const gr = makeGrid(6, 6, BLUE);
    const s = new Stroke(gr, { tool: 'line', color: '#f00' }, 0, 0);
    s.move(5, 0);
    expect(pixelsWith(gr, RED)).toHaveLength(6);
    s.move(0, 5);
    expect(sortPoints(pixelsWith(gr, RED))).toEqual(linePoints(0, 0, 0, 5));
    expect(pixelsWith(gr, BLUE)).toHaveLength(36 - 6); // the first preview is gone
    expect(s.op()).toEqual({ op: 'line', x1: 0, y1: 0, x2: 0, y2: 5, color: '#ff0000' });
  });

  it('line: Shift snaps to 45° and can be toggled during the drag', () => {
    const gr = makeGrid(12, 12);
    const s = new Stroke(gr, { tool: 'line', color: '#f00', shift: true }, 0, 0);
    s.move(10, 2);
    expect(s.op()).toEqual({ op: 'line', x1: 0, y1: 0, x2: 10, y2: 0, color: '#ff0000' });
    expect(s.setShift(false)).toBe(true);
    expect(s.op()).toEqual({ op: 'line', x1: 0, y1: 0, x2: 10, y2: 2, color: '#ff0000' });
    expect(sortPoints(pixelsWith(gr, RED))).toEqual(sortPoints(linePoints(0, 0, 10, 2)));
  });

  it('line: may leave the image; only inside pixels are drawn', () => {
    const gr = makeGrid(4, 4);
    const s = new Stroke(gr, { tool: 'line', color: '#f00' }, 1, 1);
    s.move(-5, 1);
    expect(sortPoints(pixelsWith(gr, RED))).toEqual([
      [0, 1],
      [1, 1],
    ]);
    expect(s.op()).toEqual({ op: 'line', x1: 1, y1: 1, x2: -5, y2: 1, color: '#ff0000' });
  });

  it('rect: outline by default, filled with fillShapes, square with Shift', () => {
    const gr = makeGrid(8, 8);
    const s = new Stroke(gr, { tool: 'rect', color: '#f00' }, 5, 5);
    s.move(2, 3);
    expect(s.op()).toEqual({ op: 'rect', x: 2, y: 3, w: 4, h: 3, color: '#ff0000', fill: false });
    expect(sortPoints(pixelsWith(gr, RED))).toEqual(sortPoints(rectPoints(2, 3, 4, 3, false)));
    s.setShift(true);
    // (5,5) to (2,3): the larger side (3) wins, toward the pointer.
    expect(s.op()).toEqual({ op: 'rect', x: 2, y: 2, w: 4, h: 4, color: '#ff0000', fill: false });
    expect(pixelsWith(gr, RED)).toHaveLength(12);

    const g2 = makeGrid(8, 8);
    const f = new Stroke(g2, { tool: 'rect', color: '#f00', fillShapes: true }, 0, 0);
    f.move(2, 1);
    expect(f.op()).toEqual({ op: 'rect', x: 0, y: 0, w: 3, h: 2, color: '#ff0000', fill: true });
    expect(pixelsWith(g2, RED)).toHaveLength(6);
  });

  it('cancel restores every pixel', () => {
    const gr = makeGrid(6, 6);
    for (let i = 0; i < 36; i++) gr.pixels.set([i, 2 * i, 3 * i, 255], i * 4);
    const before = gr.pixels.slice();
    for (const tool of ['pen', 'eraser', 'fill', 'gradient', 'line', 'rect'] as const) {
      const s = new Stroke(gr, { tool, color: '#abcdef', brushSize: 2, fillShapes: true }, 2, 2);
      s.move(5, 0);
      s.move(0, 5);
      s.cancel();
      expect(gr.pixels).toEqual(before);
      expect(s.op()).toBeNull();
    }
  });

  it('rejects invalid colors', () => {
    expect(() => new Stroke(makeGrid(1, 1), { tool: 'pen', color: 'red' }, 0, 0)).toThrow();
    expect(() => new Stroke(makeGrid(1, 1), { tool: 'gradient', color: '#f00', color2: 'blue' }, 0, 0)).toThrow();
  });

  it('gradient: paints the region of the start color from the start to the end color', () => {
    const gr = makeGrid(6, 4, BLUE);
    for (let y = 0; y < 4; y++) setPx(gr, 4, y, GREEN); // a wall: the region is x 0..3
    const s = new Stroke(gr, { tool: 'gradient', color: '#000000', color2: '#ffffff' }, 0, 1);
    expect(pixelsWith(gr, BLUE)).toHaveLength(20); // nothing drawn before a move
    expect(s.op()).toBeNull();
    expect(s.move(3, 1)).toBe(true);
    for (let y = 0; y < 4; y++) {
      expect(getPx(gr, 0, y)).toEqual([0, 0, 0, 255]);
      expect(getPx(gr, 1, y)).toEqual([85, 85, 85, 255]);
      expect(getPx(gr, 2, y)).toEqual([170, 170, 170, 255]);
      expect(getPx(gr, 3, y)).toEqual([255, 255, 255, 255]);
      expect(getPx(gr, 4, y)).toEqual(GREEN);
      expect(getPx(gr, 5, y)).toEqual(BLUE);
    }
    const op = s.op();
    if (!op || op.op !== 'pixels') throw new Error('want a pixels op');
    expect(op.points).toHaveLength(16);
    expect(op.points[1]).toEqual([1, 0, '#555555']);
  });

  it('gradient: keeps the colors before the start and past the end; no move changes nothing', () => {
    const gr = makeGrid(8, 1);
    const s = new Stroke(gr, { tool: 'gradient', color: '#ff0000', color2: '#0000ff' }, 2, 0);
    s.move(5, 0);
    expect(getPx(gr, 0, 0)).toEqual(RED);
    expect(getPx(gr, 2, 0)).toEqual(RED);
    expect(getPx(gr, 5, 0)).toEqual(BLUE);
    expect(getPx(gr, 7, 0)).toEqual(BLUE);
    // Back on the start pixel: the pixels from before.
    expect(s.move(2, 0)).toBe(true);
    expect(pixelsWith(gr, CLEAR)).toHaveLength(8);
    expect(s.op()).toBeNull();
  });

  it('gradient: Shift snaps the direction to 45° steps', () => {
    const gr = makeGrid(4, 4);
    const s = new Stroke(gr, { tool: 'gradient', color: '#000000', color2: '#ffffff', shift: true }, 0, 0);
    s.move(3, 1); // snapped to (3, 0): a horizontal gradient
    expect(getPx(gr, 0, 3)).toEqual([0, 0, 0, 255]);
    expect(getPx(gr, 3, 3)).toEqual([255, 255, 255, 255]);
    expect(s.setShift(false)).toBe(true);
    expect(getPx(gr, 0, 3)).not.toEqual([0, 0, 0, 255]);
  });
});

describe('mixRGBA / gradientT (the server gradient mixing)', () => {
  it('mixes each channel linearly, weighted by alpha, with exact ends', () => {
    expect(mixRGBA([0, 0, 0, 255], [255, 255, 255, 255], 0.5)).toEqual([128, 128, 128, 255]);
    expect(mixRGBA(RED, CLEAR, 0.5)).toEqual([255, 0, 0, 128]);
    expect(mixRGBA([255, 0, 0, 64], BLUE, 0.5)).toEqual([51, 0, 204, 160]);
    expect(mixRGBA(RED, BLUE, 0)).toEqual(RED);
    expect(mixRGBA(RED, BLUE, 1)).toEqual(BLUE);
    expect(mixRGBA(CLEAR, CLEAR, 0.5)).toEqual(CLEAR);
  });

  it('projects pixels on the drag and clamps to 0..1', () => {
    expect(gradientT(0, 0, 4, 0, 2, 3)).toBe(0.5);
    expect(gradientT(0, 0, 4, 0, -1, 0)).toBe(0);
    expect(gradientT(0, 0, 4, 0, 9, 0)).toBe(1);
    expect(gradientT(1, 1, 1, 1, 5, 5)).toBe(0);
  });
});

describe('strokeLabel', () => {
  it('names the texture', () => {
    for (const tool of ['pen', 'eraser', 'fill', 'gradient', 'line', 'rect'] as const) {
      const l = strokeLabel(tool, 't7');
      expect(l).toContain('t7');
      expect(l.length).toBeGreaterThan(3);
    }
  });
});

// ---------------------------------------------------------------------------
// The engine wired to the editor (paintBegin / paintMove / paintEnd).

const HUMAN: LockState = { holder: 'human', label: '', expires_in: 60, requested: false, request_note: '' };
const FREE: LockState = { holder: 'free', label: '', expires_in: 0, requested: false, request_note: '' };
const CLAUDE: LockState = { holder: 'claude', label: 'x', expires_in: 60, requested: false, request_note: '' };

function testDoc(): Doc {
  return {
    id: 'entity/test',
    name: 'test',
    kind: 'entity',
    uv_mode: 'box',
    texture_size: [8, 8],
    root: [],
    groups: {},
    cubes: {},
    textures: [
      { id: 't1', name: 'test', path: 'a/test.png', width: 8, height: 8, palette: [] },
      { id: 't2', name: 'other', path: 'a/other.png', width: 4, height: 4, palette: [] },
    ],
  };
}

const LEFT: PointerInfo = { button: 0, shift: false, alt: false, ctrl: false };
const RIGHT: PointerInfo = { button: 2, shift: false, alt: false, ctrl: false };

describe('paintBegin / paintMove / paintEnd', () => {
  let buf: TextureBuffer;
  let send: ReturnType<typeof vi.fn>;

  function px(x: number, y: number): RGBA {
    return buf.getPixel(x, y);
  }

  beforeEach(() => {
    paintCancel();
    editor.status = 'open';
    editor.doc = testDoc();
    editor.lock = HUMAN;
    editor.activeTexture = '';
    editor.paintTool = 'pen';
    editor.color = '#ff0000';
    editor.color2 = '#00ff00';
    editor.brushSize = 1;
    uvState.fillShapes = false;
    editor.textures.clear();
    buf = new TextureBuffer('t1', 8, 8);
    editor.textures.set('t1', buf);
    editor.textures.set('t2', new TextureBuffer('t2', 4, 4));
    send = vi.fn(async () => ({ t: 'ack' as const, id: 1, ok: true }));
    editor.sendTexture = send as unknown as typeof editor.sendTexture;
  });

  afterEach(() => {
    paintCancel();
    vi.restoreAllMocks();
  });

  it('paints at once and sends one pixels op at the end', () => {
    const v0 = editor.texVersion;
    paintBegin({ tex: 't1', x: 1.7, y: 2.2 }, LEFT);
    expect(painting()).toBe(true);
    expect(px(1, 2)).toEqual(RED);
    expect(editor.texVersion).toBeGreaterThan(v0);
    paintMove({ tex: 't1', x: 3.9, y: 2.99 });
    expect(px(2, 2)).toEqual(RED);
    expect(px(3, 2)).toEqual(RED);
    expect(send).not.toHaveBeenCalled();
    paintEnd();
    expect(painting()).toBe(false);
    expect(send).toHaveBeenCalledTimes(1);
    const [tex, ops, label] = send.mock.calls[0];
    expect(tex).toBe('t1');
    expect(ops).toEqual([
      {
        op: 'pixels',
        points: [
          [1, 2, '#ff0000'],
          [2, 2, '#ff0000'],
          [3, 2, '#ff0000'],
        ],
      },
    ]);
    expect(label).toBe(strokeLabel('pen', 't1'));
  });

  it('uses the secondary color for the right button', () => {
    paintBegin({ tex: 't1', x: 0, y: 0 }, RIGHT);
    paintEnd();
    expect(px(0, 0)).toEqual(GREEN);
    expect(send.mock.calls[0][1]).toEqual([{ op: 'pixels', points: [[0, 0, '#00ff00']] }]);
  });

  it('uses the brush size', () => {
    editor.brushSize = 2;
    paintBegin({ tex: 't1', x: 3, y: 3 }, LEFT);
    paintEnd();
    expect(send.mock.calls[0][1][0].points).toHaveLength(4);
  });

  it('sends flood_fill, line and rect ops', () => {
    editor.paintTool = 'fill';
    paintBegin({ tex: 't1', x: 4, y: 4 }, LEFT);
    paintEnd();
    expect(send.mock.calls[0][1]).toEqual([{ op: 'flood_fill', x: 4, y: 4, color: '#ff0000' }]);
    expect(px(7, 7)).toEqual(RED);

    editor.paintTool = 'line';
    paintBegin({ tex: 't1', x: 0, y: 0 }, RIGHT);
    paintMove({ tex: 't1', x: 7, y: 1 });
    paintEnd();
    expect(send.mock.calls[1][1]).toEqual([{ op: 'line', x1: 0, y1: 0, x2: 7, y2: 1, color: '#00ff00' }]);

    editor.paintTool = 'rect';
    editor.color = '#0000ff';
    uvState.fillShapes = true;
    paintBegin({ tex: 't1', x: 1, y: 1 }, LEFT);
    paintShift(true);
    paintMove({ tex: 't1', x: 3, y: 2 });
    paintEnd();
    expect(send.mock.calls[2][1]).toEqual([{ op: 'rect', x: 1, y: 1, w: 3, h: 3, color: '#0000ff', fill: true }]);
    expect(px(3, 3)).toEqual(BLUE);
    expect(send.mock.calls[2][2]).toBe(strokeLabel('rect', 't1'));
  });

  it('gradient: drags from the primary to the secondary color and sends the changed pixels', () => {
    editor.paintTool = 'gradient';
    paintBegin({ tex: 't1', x: 0, y: 0 }, LEFT);
    paintMove({ tex: 't1', x: 7, y: 0 });
    paintEnd();
    expect(px(0, 5)).toEqual(RED);
    expect(px(7, 5)).toEqual(GREEN);
    expect(send).toHaveBeenCalledTimes(1);
    const [tex, ops, label] = send.mock.calls[0];
    expect(tex).toBe('t1');
    expect(ops).toHaveLength(1);
    expect(ops[0].op).toBe('pixels');
    expect(ops[0].points).toHaveLength(64);
    expect(label).toBe(strokeLabel('gradient', 't1'));
  });

  it('gradient: the right button reverses the colors; a click or a start outside sends nothing', () => {
    editor.paintTool = 'gradient';
    paintBegin({ tex: 't1', x: 0, y: 0 }, RIGHT);
    paintMove({ tex: 't1', x: 0, y: 7 });
    paintEnd();
    expect(px(3, 0)).toEqual(GREEN);
    expect(px(3, 7)).toEqual(RED);
    paintBegin({ tex: 't1', x: 2, y: 2 }, LEFT);
    paintEnd();
    expect(send).toHaveBeenCalledTimes(1);
    paintBegin({ tex: 't1', x: -1, y: 2 }, LEFT);
    expect(painting()).toBe(false);
  });

  it('does nothing while Claude holds the lock', () => {
    editor.lock = CLAUDE;
    paintBegin({ tex: 't1', x: 1, y: 1 }, LEFT);
    expect(painting()).toBe(false);
    paintEnd();
    expect(px(1, 1)).toEqual(CLEAR);
    expect(send).not.toHaveBeenCalled();
  });

  it('restores the preview when Claude takes the lock during the stroke', () => {
    paintBegin({ tex: 't1', x: 1, y: 1 }, LEFT);
    expect(px(1, 1)).toEqual(RED);
    editor.lock = CLAUDE;
    paintMove({ tex: 't1', x: 2, y: 1 });
    expect(px(1, 1)).toEqual(CLEAR);
    expect(px(2, 1)).toEqual(CLEAR);
    paintEnd();
    expect(send).not.toHaveBeenCalled();
  });

  it('restores the preview when the lock cannot be taken', async () => {
    editor.lock = FREE;
    let resolve: (ok: boolean) => void = () => {};
    editor.acquireLock = vi.fn(() => new Promise<boolean>((r) => (resolve = r)));
    paintBegin({ tex: 't1', x: 1, y: 1 }, LEFT);
    expect(px(1, 1)).toEqual(RED);
    resolve(false);
    await Promise.resolve();
    await Promise.resolve();
    expect(painting()).toBe(false);
    expect(px(1, 1)).toEqual(CLEAR);
    paintEnd();
    expect(send).not.toHaveBeenCalled();
  });

  it('paintCancel restores and sends nothing', () => {
    buf.setPixel(2, 2, BLUE);
    editor.paintTool = 'fill';
    paintBegin({ tex: 't1', x: 0, y: 0 }, LEFT);
    expect(px(0, 0)).toEqual(RED);
    paintCancel();
    expect(px(0, 0)).toEqual(CLEAR);
    expect(px(2, 2)).toEqual(BLUE);
    paintEnd();
    expect(send).not.toHaveBeenCalled();
  });

  it('sends nothing when the stroke changes no pixel', () => {
    buf.setPixel(0, 0, RED);
    paintBegin({ tex: 't1', x: 0, y: 0 }, LEFT);
    paintEnd();
    expect(send).not.toHaveBeenCalled();
  });

  it('ignores fills outside the image', () => {
    editor.paintTool = 'fill';
    paintBegin({ tex: 't1', x: -1, y: 3 }, LEFT);
    expect(painting()).toBe(false);
    paintEnd();
    expect(send).not.toHaveBeenCalled();
  });

  it('eyedropper sets the primary or secondary color and sends nothing', () => {
    buf.setPixel(1, 1, [18, 52, 86, 255]);
    buf.setPixel(2, 1, [1, 2, 3, 128]);
    editor.paintTool = 'picker';
    paintBegin({ tex: 't1', x: 1, y: 1 }, LEFT);
    expect(editor.color).toBe('#123456');
    paintMove({ tex: 't1', x: 2, y: 1 });
    expect(editor.color).toBe('#01020380');
    paintEnd();
    paintBegin({ tex: 't1', x: 1, y: 1 }, RIGHT);
    paintEnd();
    expect(editor.color2).toBe('#123456');
    expect(send).not.toHaveBeenCalled();
  });

  it('Alt picks colors with any tool, even while Claude holds the lock', () => {
    buf.setPixel(3, 3, BLUE);
    editor.lock = CLAUDE;
    paintBegin({ tex: 't1', x: 3, y: 3 }, { ...LEFT, alt: true });
    paintEnd();
    expect(editor.color).toBe('#0000ff');
    expect(px(3, 3)).toEqual(BLUE);
    expect(send).not.toHaveBeenCalled();
  });

  it('shows the painted texture in the UV panel', () => {
    paintBegin({ tex: 't2', x: 0, y: 0 }, LEFT);
    paintEnd();
    expect(editor.activeTexture).toBe('t2');
    expect(send.mock.calls[0][0]).toBe('t2');
  });

  it('ends the stroke without sending when the texture is replaced', () => {
    paintBegin({ tex: 't1', x: 1, y: 1 }, LEFT);
    editor.textures.set('t1', new TextureBuffer('t1', 8, 8));
    paintMove({ tex: 't1', x: 2, y: 2 });
    expect(painting()).toBe(false);
    paintEnd();
    expect(send).not.toHaveBeenCalled();
  });

  it('starts only one stroke at a time', () => {
    paintBegin({ tex: 't1', x: 0, y: 0 }, LEFT);
    paintBegin({ tex: 't1', x: 5, y: 5 }, RIGHT);
    paintEnd();
    expect(send).toHaveBeenCalledTimes(1);
    expect(px(5, 5)).toEqual(CLEAR);
  });
});
