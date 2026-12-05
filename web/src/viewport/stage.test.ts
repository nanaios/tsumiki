import { describe, expect, it } from 'vitest';
import { boxSegments, gridCenter, gridSegments } from './stage';

/** Splits xyz pairs into segments. */
function segments(a: Float32Array): number[][] {
  const out: number[][] = [];
  for (let i = 0; i < a.length; i += 6) out.push(Array.from(a.subarray(i, i + 6)));
  return out;
}

describe('gridSegments', () => {
  it('draws one line per block and the center lines apart', () => {
    const g = gridSegments([0, 0], 2, 4);
    // 2 blocks on each side: 5 positions per direction, the middle one is a center line.
    expect(segments(g.major)).toHaveLength(8);
    expect(segments(g.center)).toEqual([
      [0, 0, -32, 0, 0, 32],
      [-32, 0, 0, 32, 0, 0],
    ]);
    for (const s of segments(g.major)) {
      expect(s[1]).toBe(0);
      expect(Math.abs(s[0] === s[3] ? s[0] : s[2]) % 16).toBe(0);
    }
  });

  it('adds a pixel grid near the center without doubling block lines', () => {
    const g = gridSegments([8, 8], 1, 16);
    const minor = segments(g.minor);
    // -16..16 without -16, 0 and 16: 30 offsets, two directions.
    expect(minor).toHaveLength(60);
    expect(minor).toContainEqual([9, 0, -8, 9, 0, 24]);
    expect(minor.some((s) => s[0] === 8 && s[3] === 8)).toBe(false);
  });

  it('centers block models on the block', () => {
    expect(gridCenter('block')).toEqual([8, 8]);
    expect(gridCenter('item')).toEqual([8, 8]);
    expect(gridCenter('entity')).toEqual([0, 0]);
  });
});

describe('boxSegments', () => {
  it('returns the 12 edges', () => {
    const s = segments(boxSegments([0, 0, 0], [16, 16, 16]));
    expect(s).toHaveLength(12);
    for (const e of s) {
      const changed = [0, 1, 2].filter((k) => e[k] !== e[k + 3]);
      expect(changed).toHaveLength(1);
    }
  });
});
