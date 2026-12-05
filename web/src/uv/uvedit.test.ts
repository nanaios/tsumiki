import { describe, expect, it } from 'vitest';
import { boxUVRects, type Rect } from '../lib/boxuv';
import type { Cube, Dir, Doc, Face, Vec3 } from '../lib/types';
import {
  autoUVOp,
  boxOffsetOps,
  commonFaceTexture,
  cornerCursor,
  cubesTarget,
  faceKey,
  faceRects,
  faceRotationOp,
  faceTarget,
  faceTextureOp,
  faceUVOp,
  faceValues,
  handleFace,
  hitCorner,
  hitFace,
  moveBoxOffsets,
  moveFaceUV,
  rectCorners,
  resizeFaceUV,
  snap,
  uvCubeIds,
  uvScale,
} from './uvedit';
import { tr } from './strings';

function face(uv: Rect, texture = 't1', extra: Partial<Face> = {}): Face {
  return { uv, texture, rotation: 0, cullface: '', tintindex: -1, enabled: true, ...extra };
}

function cube(id: string, parent: string, size: Vec3, uv_offset: [number, number] = [0, 0], faces?: Partial<Record<Dir, Face>>): Cube {
  const all = {} as Record<Dir, Face>;
  for (const d of ['north', 'east', 'south', 'west', 'up', 'down'] as Dir[]) all[d] = faces?.[d] ?? face([0, 0, 1, 1]);
  return {
    id,
    name: id,
    parent,
    from: [0, 0, 0],
    size,
    origin: [0, 0, 0],
    rotation: [0, 0, 0],
    inflate: 0,
    mirror: false,
    uv_offset,
    visible: true,
    faces: all,
  };
}

/** Entity: g1 { c1 8x8x8 at uv(0,0), c2 4x4x4 at uv(32,0) }, c3 2x2x2 at uv(0,16); UV space 64x32. */
function entityDoc(): Doc {
  return {
    id: 'entity/wolf',
    name: 'wolf',
    kind: 'entity',
    uv_mode: 'box',
    texture_size: [64, 32],
    root: ['g1', 'c3'],
    groups: {
      g1: { id: 'g1', name: 'head', parent: '', origin: [0, 0, 0], rotation: [0, 0, 0], visible: true, children: ['c1', 'c2'] },
    },
    cubes: {
      c1: cube('c1', 'g1', [8, 8, 8], [0, 0]),
      c2: cube('c2', 'g1', [4, 4, 4], [32, 0]),
      c3: cube('c3', '', [2, 2, 2], [0, 16]),
    },
    textures: [
      { id: 't1', name: 'wolf', path: 'a/wolf.png', width: 64, height: 32, palette: [] },
      { id: 't2', name: 'extra', path: 'a/extra.png', width: 16, height: 16, palette: [] },
    ],
  };
}

/** Block: c1 with north on t1 [0,0,8,8], south on t2, down disabled; c2 all on t1. UV space 16x16. */
function blockDoc(): Doc {
  return {
    id: 'block/lamp',
    name: 'lamp',
    kind: 'block',
    uv_mode: 'per_face',
    texture_size: [16, 16],
    root: ['c2', 'c1'],
    groups: {},
    cubes: {
      c1: cube('c1', '', [16, 16, 16], [0, 0], {
        north: face([0, 0, 8, 8], 't1'),
        south: face([8, 8, 16, 16], 't2', { rotation: 90 }),
        down: face([0, 0, 16, 16], 't1', { enabled: false }),
      }),
      c2: cube('c2', '', [4, 4, 4], [0, 0], { north: face([4, 4, 8, 8], 't1') }),
    },
    textures: [
      { id: 't1', name: 'lamp', path: 'a/lamp.png', width: 32, height: 32, palette: [] },
      { id: 't2', name: 'lamp_on', path: 'a/lamp_on.png', width: 16, height: 16, palette: [] },
    ],
  };
}

describe('uvCubeIds', () => {
  it('expands groups and keeps outliner order', () => {
    const d = entityDoc();
    expect(uvCubeIds(d, ['g1'])).toEqual(['c1', 'c2']);
    expect(uvCubeIds(d, ['c3', 'c2'])).toEqual(['c2', 'c3']);
    expect(uvCubeIds(d, ['c3', 'g1', 'c1'])).toEqual(['c1', 'c2', 'c3']);
    expect(uvCubeIds(d, ['nope'])).toEqual([]);
    expect(uvCubeIds(d, [])).toEqual([]);
  });
});

describe('uvScale', () => {
  it('is image pixels per UV unit', () => {
    expect(uvScale(blockDoc(), 32, 32)).toEqual([2, 2]);
    expect(uvScale(entityDoc(), 64, 32)).toEqual([1, 1]);
    expect(uvScale(entityDoc(), 0, 0)).toEqual([1, 1]);
  });
});

describe('faceRects', () => {
  it('box UV: derives the layout from uv_offset and puts selected cubes last', () => {
    const d = entityDoc();
    const rects = faceRects(d, new Set(['c1']));
    expect(rects).toHaveLength(18);
    const last6 = rects.slice(12);
    expect(last6.every((r) => r.cube === 'c1' && r.selected)).toBe(true);
    const north = rects.find((r) => r.cube === 'c2' && r.dir === 'north');
    expect(north?.uv).toEqual(boxUVRects([4, 4, 4], [32, 0], false).north);
    expect(north?.texture).toBe('t1');
    expect(north?.selected).toBe(false);
  });

  it('box UV: applies drag offsets', () => {
    const d = entityDoc();
    const rects = faceRects(d, new Set(['c2']), { offsets: new Map([['c2', [40, 8] as [number, number]]]) });
    const north = rects.find((r) => r.cube === 'c2' && r.dir === 'north');
    expect(north?.uv).toEqual(boxUVRects([4, 4, 4], [40, 8], false).north);
  });

  it('per-face: uses the face UVs, skips disabled faces and applies drag UVs', () => {
    const d = blockDoc();
    const rects = faceRects(d, new Set(['c2']), { faces: new Map([[faceKey('c1', 'north'), [1, 1, 9, 9] as Rect]]) });
    expect(rects).toHaveLength(11);
    expect(rects.find((r) => r.cube === 'c1' && r.dir === 'down')).toBeUndefined();
    expect(rects.find((r) => r.cube === 'c1' && r.dir === 'north')?.uv).toEqual([1, 1, 9, 9]);
    expect(rects.find((r) => r.cube === 'c1' && r.dir === 'south')?.texture).toBe('t2');
    expect(rects[rects.length - 1].cube).toBe('c2');
  });
});

describe('hit testing', () => {
  it('finds the topmost face, preferring selected cubes', () => {
    const d = blockDoc();
    // c2 north [4,4,8,8] overlaps c1 north [0,0,8,8].
    const rects = faceRects(d, new Set(['c1']));
    expect(hitFace(rects, 5, 5)?.cube).toBe('c1');
    const rects2 = faceRects(d, new Set(['c2']));
    const h = hitFace(rects2, 5, 5);
    expect(h?.cube).toBe('c2');
    expect(hitFace(rects2, 100, 100)).toBeNull();
    // Padding catches zero-width faces.
    const flat = [{ cube: 'c9', dir: 'east' as Dir, uv: [3, 0, 3, 4] as Rect, texture: '', selected: true }];
    expect(hitFace(flat, 3.2, 1)).toBeNull();
    expect(hitFace(flat, 3.2, 1, 0.5)?.cube).toBe('c9');
  });

  it('finds corners in handle order, also for flipped UVs', () => {
    const uv: Rect = [8, 0, 0, 8]; // flipped on x
    expect(rectCorners(uv)).toEqual([
      [8, 0],
      [0, 0],
      [0, 8],
      [8, 8],
    ]);
    expect(hitCorner(uv, 7.8, 0.3, 0.5, 0.5)).toBe(0);
    expect(hitCorner(uv, 0.2, 7.9, 0.5, 0.5)).toBe(2);
    expect(hitCorner(uv, 4, 4, 0.5, 0.5)).toBe(-1);
    expect(cornerCursor([0, 0, 8, 8], 0)).toBe('nwse-resize');
    expect(cornerCursor([0, 0, 8, 8], 1)).toBe('nesw-resize');
    expect(cornerCursor(uv, 0)).toBe('nesw-resize');
  });
});

describe('box UV drag', () => {
  it('moves several layouts together by whole pixels', () => {
    const d = entityDoc();
    const starts = new Map<string, [number, number]>([
      ['c1', [0, 0]],
      ['c3', [0, 16]],
    ]);
    const m = moveBoxOffsets(d, starts, 3.4, 1.6);
    expect(m.get('c1')).toEqual([3, 2]);
    expect(m.get('c3')).toEqual([3, 18]);
  });

  it('keeps layouts inside the UV space together', () => {
    const d = entityDoc();
    const starts = new Map<string, [number, number]>([
      ['c1', [0, 0]], // 32x16 footprint
      ['c3', [0, 16]], // 8x4 footprint
    ]);
    const m = moveBoxOffsets(d, starts, 100, 100);
    expect(m.get('c1')).toEqual([32, 12]); // c3 limits y: 16 + 12 + 4 = 32
    expect(m.get('c3')).toEqual([32, 28]);
    const back = moveBoxOffsets(d, starts, -5, -5);
    expect(back.get('c1')).toEqual([0, 0]);
  });

  it('does not make a layout that is already outside jump', () => {
    const d = entityDoc();
    const starts = new Map<string, [number, number]>([['c2', [60, 0]]]); // 16 wide: already past 64
    expect(moveBoxOffsets(d, starts, 0.2, 0).get('c2')).toEqual([60, 0]);
    expect(moveBoxOffsets(d, starts, 2, 0).get('c2')).toEqual([60, 0]); // not further out
    expect(moveBoxOffsets(d, starts, -10, 0).get('c2')).toEqual([50, 0]);
  });

  it('makes one set op per changed cube', () => {
    const d = entityDoc();
    const ops = boxOffsetOps(
      d,
      new Map<string, [number, number]>([
        ['c1', [0, 0]],
        ['c2', [36, 4]],
      ]),
    );
    expect(ops).toEqual([{ op: 'set', id: 'c2', uv_offset: [36, 4] }]);
  });
});

describe('per-face UV drag', () => {
  it('snaps the moved rectangle to whole UV units or quarters', () => {
    expect(snap(3.3, 1)).toBe(3);
    expect(snap(3.4, 0.25)).toBe(3.5);
    expect(moveFaceUV([0, 0, 8, 8], 2.4, 1.6, 1, [16, 16])).toEqual([2, 2, 10, 10]);
    expect(moveFaceUV([0, 0, 8, 8], 2.4, 1.6, 0.25, [16, 16])).toEqual([2.5, 1.5, 10.5, 9.5]);
    // The top-left corner snaps to the grid even when it started between.
    expect(moveFaceUV([0.5, 0.25, 4.5, 4.25], 0.2, 0, 1, [16, 16])).toEqual([1, 0, 5, 4]);
  });

  it('keeps the rectangle inside and keeps flips', () => {
    expect(moveFaceUV([8, 0, 0, 8], 20, -3, 1, [16, 16])).toEqual([16, 0, 8, 8]);
    expect(moveFaceUV([2, 2, 6, 6], -10, -10, 1, [16, 16])).toEqual([0, 0, 4, 4]);
  });

  it('resizes from any corner and flips when dragged past the opposite one', () => {
    const uv: Rect = [0, 0, 8, 8];
    expect(resizeFaceUV(uv, 2, 2.2, -3.4, 1, [16, 16])).toEqual([0, 0, 10, 5]);
    expect(resizeFaceUV(uv, 0, 1.1, 1.1, 0.25, [16, 16])).toEqual([1, 1, 8, 8]);
    expect(resizeFaceUV(uv, 1, -12, 0, 1, [16, 16])).toEqual([0, 0, 0, 8]); // clamped at 0
    expect(resizeFaceUV(uv, 3, 12, 0, 1, [16, 16])).toEqual([12, 0, 8, 8]); // flipped
    expect(resizeFaceUV(uv, 2, 30, 30, 1, [16, 16])).toEqual([0, 0, 16, 16]);
  });

  it('makes a set op for the face', () => {
    expect(faceUVOp('c1', 'north', [1, 2, 3.0000000001, 4])).toEqual({ op: 'set', id: 'c1', faces: { north: { uv: [1, 2, 3, 4] } } });
  });
});

describe('face controls', () => {
  it('reports common and mixed values', () => {
    const d = blockDoc();
    expect(faceValues(d, ['c1', 'c2'], 'north')).toEqual({ texture: 't1', rotation: 0, count: 2 });
    expect(faceValues(d, ['c1'], 'south')).toEqual({ texture: 't2', rotation: 90, count: 1 });
    expect(faceValues(d, ['c1'], 'all')).toEqual({ texture: null, rotation: null, count: 5 });
    expect(faceValues(d, ['c2'], 'all')).toEqual({ texture: 't1', rotation: 0, count: 6 });
    expect(faceValues(d, [], 'north')).toEqual({ texture: '', rotation: 0, count: 0 });
  });

  it('builds the ops', () => {
    expect(autoUVOp(['c1', 'c2'])).toEqual({ op: 'auto_uv', ids: ['c1', 'c2'] });
    expect(autoUVOp([])).toEqual({ op: 'auto_uv' });
    expect(faceTextureOp(['c1'], 'all', 't2')).toEqual({ op: 'set', ids: ['c1'], faces: { all: { texture: 't2' } } });
    expect(faceTextureOp(['c1', 'c2'], 'up', '')).toEqual({ op: 'set', ids: ['c1', 'c2'], faces: { up: { texture: '' } } });
    expect(faceRotationOp(['c2'], 'east', 270)).toEqual({ op: 'set', ids: ['c2'], faces: { east: { rotation: 270 } } });
  });

  it('finds the one texture the faces use', () => {
    const d = blockDoc();
    expect(commonFaceTexture(d, ['c2'])).toBe('t1');
    expect(commonFaceTexture(d, ['c1'])).toBe(''); // t1 and t2
    expect(commonFaceTexture(entityDoc(), ['c1'])).toBe('');
  });

  it('labels targets', () => {
    expect(cubesTarget(['c3'])).toBe('c3');
    expect(cubesTarget(['c3', 'c4'])).toBe(tr('label.cubes', { n: 2 }));
    expect(faceTarget(['c3'], 'north')).toBe('c3 north');
    expect(faceTarget(['c3'], 'all')).toBe(`c3 ${tr('uv.faceAll')}`);
  });
});

describe('handleFace', () => {
  it('is the active face of the active cube, else of the first edited cube', () => {
    const doc = blockDoc();
    expect(handleFace(doc, new Set(['c1', 'c2']), 'c2', 'north')).toEqual({ cube: 'c2', dir: 'north' });
    expect(handleFace(doc, new Set(['c1', 'c2']), 'c9', 'south')).toEqual({ cube: 'c1', dir: 'south' });
    expect(handleFace(doc, new Set(['c1']), 'c2', 'north')).toEqual({ cube: 'c1', dir: 'north' });
  });

  it('has none for all faces, disabled faces, no cubes and Box UV', () => {
    const doc = blockDoc();
    expect(handleFace(doc, new Set(['c1']), 'c1', 'all')).toBeNull();
    expect(handleFace(doc, new Set(['c1']), 'c1', 'down')).toBeNull();
    expect(handleFace(doc, new Set(), '', 'north')).toBeNull();
    expect(handleFace(entityDoc(), new Set(['c1']), 'c1', 'north')).toBeNull();
  });
});
