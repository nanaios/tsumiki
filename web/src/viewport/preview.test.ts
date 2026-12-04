import { describe, expect, it } from 'vitest';
import { boxUVRects } from '../lib/boxuv';
import { isolationSet, previewDoc } from './preview';
import { boxCube, cube, doc, group } from './testdoc';

describe('previewDoc', () => {
  const d = doc(
    'block',
    ['g1', 'c3'],
    [
      group('g1', [8, 0, 8], ['c1', 'g2']),
      group('g2', [8, 8, 8], ['c2']),
      cube('c1', [0, 0, 0], [16, 4, 16]),
      cube('c2', [4, 4, 4], [8, 8, 8]),
      cube('c3', [0, 8, 0], [2, 2, 2]),
    ],
  );

  it('returns the document itself without operations', () => {
    expect(previewDoc(d, [])).toBe(d);
  });

  it('sets fields and shares untouched parts', () => {
    const p = previewDoc(d, [{ op: 'set', id: 'c1', from: [1, 2, 3], size: [4, 5, 6], origin: [7, 8, 9], rotation: [0, 22.5, 0] }]);
    expect(p.cubes.c1.from).toEqual([1, 2, 3]);
    expect(p.cubes.c1.size).toEqual([4, 5, 6]);
    expect(p.cubes.c1.origin).toEqual([7, 8, 9]);
    expect(p.cubes.c1.rotation).toEqual([0, 22.5, 0]);
    expect(p.cubes.c2).toBe(d.cubes.c2);
    expect(p.groups.g1).toBe(d.groups.g1);
    // The input is unchanged.
    expect(d.cubes.c1.from).toEqual([0, 0, 0]);
    expect(d.cubes.c1.size).toEqual([16, 4, 16]);
  });

  it('moves groups with everything below them', () => {
    const p = previewDoc(d, [{ op: 'set', ids: ['g1', 'c3'], move: [1, -2, 0.25] }]);
    expect(p.groups.g1.origin).toEqual([9, -2, 8.25]);
    expect(p.groups.g2.origin).toEqual([9, 6, 8.25]);
    expect(p.cubes.c1.from).toEqual([1, -2, 0.25]);
    expect(p.cubes.c2.from).toEqual([5, 2, 4.25]);
    expect(p.cubes.c2.origin).toEqual([d.cubes.c2.origin[0] + 1, d.cubes.c2.origin[1] - 2, d.cubes.c2.origin[2] + 0.25]);
    expect(p.cubes.c3.from).toEqual([1, 6, 0.25]);
    expect(d.groups.g2.origin).toEqual([8, 8, 8]);
  });

  it('keeps Box UV faces in step with a new size', () => {
    const e = doc('entity', ['c1'], [boxCube('c1', [0, 0, 0], [4, 4, 4], [0, 16])], [64, 64]);
    const p = previewDoc(e, [{ op: 'set', id: 'c1', from: [0, 0, 0], size: [6, 4, 2] }]);
    const want = boxUVRects([6, 4, 2], [0, 16], false);
    for (const dir of ['north', 'east', 'south', 'west', 'up', 'down'] as const) expect(p.cubes.c1.faces[dir].uv).toEqual(want[dir]);
    expect(e.cubes.c1.faces.north.uv).toEqual(boxUVRects([4, 4, 4], [0, 16], false).north);
  });
});

describe('isolationSet', () => {
  const d = doc(
    'entity',
    ['g1', 'c4'],
    [group('g1', [0, 0, 0], ['g2', 'c3']), group('g2', [0, 0, 0], ['c1', 'c2']), cube('c1', [0, 0, 0], [1, 1, 1]), cube('c2', [0, 0, 0], [1, 1, 1]), cube('c3', [0, 0, 0], [1, 1, 1]), cube('c4', [0, 0, 0], [1, 1, 1])],
  );

  it('is null without isolation', () => {
    expect(isolationSet(d, null)).toBeNull();
  });

  it('keeps listed parts, their subtrees and the groups holding them', () => {
    expect([...isolationSet(d, ['g2'])!].sort()).toEqual(['c1', 'c2', 'g1', 'g2']);
    expect([...isolationSet(d, ['c1', 'c4', 'nope'])!].sort()).toEqual(['c1', 'c4', 'g1', 'g2']);
    expect(isolationSet(d, [])!.size).toBe(0);
  });
});
