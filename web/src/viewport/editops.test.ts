import { describe, expect, it } from 'vitest';
import {
  allowedAxes,
  clampMoveDelta,
  cubesBox,
  cubesOf,
  editLabel,
  entityAngleStep,
  moveAnchor,
  moveOps,
  normalizeDeg,
  opTargets,
  pivotOps,
  resizeCube,
  resizeOps,
  rotatedValue,
  rotateOps,
  rotationTargets,
  selectedCubes,
  targetName,
  topLevel,
} from './editops';
import { tr } from './strings';
import { cube, doc, group } from './testdoc';

// entity: g1 (pivot 0,24,0) > c1, g2 > c2 ; c3 at the root
function entityDoc() {
  return doc(
    'entity',
    ['g1', 'c3'],
    [
      group('g1', [0, 24, 0], ['c1', 'g2']),
      group('g2', [0, 30, 0], ['c2']),
      cube('c1', [-4, 24, -4], [8, 8, 8], { origin: [0, 24, 0] }),
      cube('c2', [-1, 30, -1], [2, 2, 2], { origin: [0, 30, 0] }),
      cube('c3', [10, 0, 10], [2, 4, 6], { origin: [0, 0, 0] }),
    ],
    [64, 64],
  );
}

function blockDoc() {
  return doc(
    'block',
    ['g1', 'c2'],
    [group('g1', [8, 8, 8], ['c1']), cube('c1', [0, 0, 0], [16, 8, 16]), cube('c2', [4, 8, 4], [8, 8, 8], { rotation: [0, 22.5, 0] })],
  );
}

describe('selection helpers', () => {
  it('leaves out parts inside selected groups', () => {
    const d = entityDoc();
    expect(topLevel(d, ['c1', 'g1', 'c3'])).toEqual(['g1', 'c3']);
    expect(topLevel(d, ['c2', 'g2', 'c2'])).toEqual(['g2']);
    expect(topLevel(d, ['nope', 'c2'])).toEqual(['c2']);
  });

  it('collects cubes of groups', () => {
    const d = entityDoc();
    expect(cubesOf(d, ['g1', 'c3', 'c1'])).toEqual(['c1', 'c2', 'c3']);
    expect(selectedCubes(d, ['g1', 'c3', 'c3', 'c1'])).toEqual(['c3', 'c1']);
  });

  it('measures boxes and anchors', () => {
    const d = entityDoc();
    expect(cubesBox(d, ['c1', 'c2'])).toEqual({ min: [-4, 24, -4], max: [4, 32, 4] });
    expect(cubesBox(d, [])).toBeNull();
    expect(moveAnchor(d, ['c3'])).toEqual([11, 2, 13]);
    expect(moveAnchor(d, ['g2'])).toEqual([0, 31, 0]);
    expect(moveAnchor(d, [])).toBeNull();
    const e = doc('entity', ['g9'], [group('g9', [1, 2, 3], [])]);
    expect(moveAnchor(e, ['g9'])).toEqual([1, 2, 3]);
  });
});

describe('move', () => {
  it('sets from and origin of a single cube', () => {
    const d = entityDoc();
    expect(moveOps(d, ['c3'], [1, 0, -2])).toEqual([{ op: 'set', id: 'c3', from: [11, 0, 8], origin: [1, 0, -2] }]);
  });

  it('uses move for groups and several parts', () => {
    const d = entityDoc();
    expect(moveOps(d, ['g1'], [0, 1, 0])).toEqual([{ op: 'set', ids: ['g1'], move: [0, 1, 0] }]);
    expect(moveOps(d, ['c3', 'c1', 'g1'], [0.25, 0, 0])).toEqual([{ op: 'set', ids: ['c3', 'g1'], move: [0.25, 0, 0] }]);
  });

  it('sends nothing for a zero delta or an empty selection', () => {
    const d = entityDoc();
    expect(moveOps(d, ['c3'], [0, 0, 0])).toEqual([]);
    expect(moveOps(d, ['c3'], [0.00001, 0, 0])).toEqual([]);
    expect(moveOps(d, [], [1, 0, 0])).toEqual([]);
  });

  it('keeps block cubes inside -16..32', () => {
    const d = blockDoc();
    expect(clampMoveDelta(d, ['c1'], [20, -20, 5])).toEqual([16, -16, 5]);
    expect(clampMoveDelta(d, ['c1', 'c2'], [0, 20, 0])).toEqual([0, 16, 0]);
    expect(clampMoveDelta(entityDoc(), ['c1'], [100, 0, 0])).toEqual([100, 0, 0]);
  });
});

describe('pivot', () => {
  it('moves only the origin of every selected node', () => {
    const d = entityDoc();
    expect(pivotOps(d, ['g1', 'c3', 'g1'], [0, -1, 0])).toEqual([
      { op: 'set', id: 'g1', origin: [0, 23, 0] },
      { op: 'set', id: 'c3', origin: [0, -1, 0] },
    ]);
    expect(pivotOps(d, ['g1'], [0, 0, 0])).toEqual([]);
  });
});

describe('resize', () => {
  const d = entityDoc();
  const c = d.cubes.c3; // from 10,0,10 size 2,4,6

  it('moves the max face and keeps the min face', () => {
    expect(resizeCube(d, c, 0, 1, 3)).toEqual({ from: [10, 0, 10], size: [5, 4, 6] });
  });

  it('moves the min face and keeps the max face', () => {
    expect(resizeCube(d, c, 1, -1, 2)).toEqual({ from: [10, -2, 10], size: [2, 6, 6] });
    expect(resizeCube(d, c, 2, -1, -2)).toEqual({ from: [10, 0, 12], size: [2, 4, 4] });
  });

  it('never makes a size negative', () => {
    expect(resizeCube(d, c, 0, 1, -5)).toEqual({ from: [10, 0, 10], size: [0, 4, 6] });
    expect(resizeCube(d, c, 0, -1, -5)).toEqual({ from: [12, 0, 10], size: [0, 4, 6] });
  });

  it('keeps block cubes inside the block range', () => {
    const b = blockDoc();
    expect(resizeCube(b, b.cubes.c1, 0, 1, 40).size[0]).toBe(32);
    expect(resizeCube(b, b.cubes.c1, 1, -1, 40)).toEqual({ from: [0, -16, 0], size: [16, 24, 16] });
  });

  it('builds one set per changed cube', () => {
    expect(resizeOps(d, ['c3', 'c1', 'c3'], 0, 1, 1)).toEqual([
      { op: 'set', id: 'c3', from: [10, 0, 10], size: [3, 4, 6] },
      { op: 'set', id: 'c1', from: [-4, 24, -4], size: [9, 8, 8] },
    ]);
    expect(resizeOps(d, ['c3'], 0, 1, 0)).toEqual([]);
  });
});

describe('rotate', () => {
  it('normalizes angles', () => {
    expect(normalizeDeg(190)).toBe(-170);
    expect(normalizeDeg(-190)).toBe(170);
    expect(normalizeDeg(180)).toBe(180);
    expect(normalizeDeg(-180)).toBe(180);
    expect(normalizeDeg(725)).toBe(5);
  });

  it('rotates groups of entity models and cubes of block models', () => {
    const e = entityDoc();
    expect(rotationTargets(e, ['g1', 'c1', 'g2'])).toEqual({ ids: ['g1', 'g2'], refusal: null });
    expect(rotationTargets(e, ['c1'])).toEqual({ ids: [], refusal: 'entityCubeRotate' });
    const b = blockDoc();
    expect(rotationTargets(b, ['c2', 'g1'])).toEqual({ ids: ['c2'], refusal: null });
    expect(rotationTargets(b, ['g1'])).toEqual({ ids: [], refusal: 'blockGroupRotate' });
    expect(rotationTargets(b, [])).toEqual({ ids: [], refusal: null });
  });

  it('offers one axis for rotated block cubes', () => {
    const b = blockDoc();
    expect(allowedAxes(b, ['c2'])).toEqual([false, true, false]);
    expect(allowedAxes(b, ['c1'])).toEqual([true, true, true]);
    expect(allowedAxes(entityDoc(), ['g1'])).toEqual([true, true, true]);
  });

  it('snaps block cubes to 22.5° within ±45°', () => {
    const b = blockDoc();
    expect(rotatedValue(b, [0, 0, 0], 1, 30, false)).toEqual([0, 22.5, 0]);
    expect(rotatedValue(b, [0, 0, 0], 1, 10, false)).toEqual([0, 0, 0]);
    expect(rotatedValue(b, [0, 22.5, 0], 1, 100, false)).toEqual([0, 45, 0]);
    expect(rotatedValue(b, [0, 0, 0], 0, -12, false)).toEqual([-22.5, 0, 0]);
  });

  it('turns entity groups by snapped steps', () => {
    const e = entityDoc();
    expect(entityAngleStep(false)).toBe(2.5);
    expect(entityAngleStep(true)).toBe(0.5);
    expect(rotatedValue(e, [10, 0, 0], 0, 3.6, false)).toEqual([12.5, 0, 0]);
    expect(rotatedValue(e, [10, 0, 0], 0, 3.6, true)).toEqual([13.5, 0, 0]);
    expect(rotatedValue(e, [0, 170, 0], 1, 20, false)).toEqual([0, -170, 0]);
  });

  it('builds one set per changed node', () => {
    const e = entityDoc();
    expect(rotateOps(e, ['g1', 'g2'], 2, 45, false)).toEqual([
      { op: 'set', id: 'g1', rotation: [0, 0, 45] },
      { op: 'set', id: 'g2', rotation: [0, 0, 45] },
    ]);
    expect(rotateOps(e, ['g1'], 2, 1, false)).toEqual([]);
  });
});

describe('labels', () => {
  it('names the parts', () => {
    expect(targetName(['c3'])).toBe('c3');
    expect(targetName(['c1', 'c2'])).toBe(`c1${tr('listSep')}c2`);
    expect(targetName(['c1', 'c2', 'c3', 'c4'])).toBe(tr('parts', { n: 4 }));
  });

  it('labels drags in the UI language', () => {
    expect(editLabel('move', ['c3'])).toBe(tr('move', { target: 'c3' }));
    expect(editLabel('rotate', ['g1'])).toContain('g1');
    expect(editLabel('resize', ['a', 'b', 'c', 'd', 'e'])).toContain('5');
  });

  it('lists the parts an operation list changes', () => {
    expect(opTargets([{ op: 'set', id: 'c1' }, { op: 'set', ids: ['g1', 'c1', 'c2'] }])).toEqual(['c1', 'g1', 'c2']);
  });
});
