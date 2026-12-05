import { describe, expect, it } from 'vitest';
import { DIRS, type Dir, type Vec3 } from '../lib/types';
import {
  buildCubeMesh,
  cubeCenterLocal,
  cubeEdgeSegments,
  cubeGeometryKey,
  FACE_NORMALS,
  faceFrame,
  faceTextureId,
  framePoint,
  localPosition,
  OVERLAY_LIFT,
  pixelGridSegments,
  pixelRectOutline,
  quadDir,
} from './meshdata';
import { boxCube, cube, doc, face, group } from './testdoc';

function vec(a: Float32Array, i: number): Vec3 {
  return [a[i * 3], a[i * 3 + 1], a[i * 3 + 2]];
}

function sub(a: Vec3, b: Vec3): Vec3 {
  return [a[0] - b[0], a[1] - b[1], a[2] - b[2]];
}

function cross(a: Vec3, b: Vec3): Vec3 {
  return [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
}

function close(a: ArrayLike<number>, b: ArrayLike<number>, eps = 1e-5): boolean {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (Math.abs(a[i] - b[i]) > eps) return false;
  return true;
}

describe('buildCubeMesh', () => {
  const c = cube('c1', [0, 0, 0], [8, 4, 2], { origin: [4, 2, 1] });
  const d = doc('block', ['c1'], [c]);

  it('builds four vertices and two triangles per enabled face', () => {
    const m = buildCubeMesh(d, c);
    expect(m.positions.length).toBe(6 * 4 * 3);
    expect(m.uvs.length).toBe(6 * 4 * 2);
    expect(m.index.length).toBe(6 * 6);
    expect(m.quads).toEqual(DIRS);
    expect(m.groups).toEqual([{ start: 0, count: 36, texture: 't1' }]);
  });

  it('puts positions relative to the cube origin', () => {
    const m = buildCubeMesh(d, c);
    // north TL = corner (max x, max y, min z) = (8, 4, 0) - origin (4, 2, 1)
    expect(vec(m.positions, 0)).toEqual([4, 2, -1]);
    for (let i = 0; i < m.positions.length / 3; i++) {
      const p = vec(m.positions, i);
      expect(Math.abs(p[0])).toBe(4);
      expect(Math.abs(p[1])).toBe(2);
      expect(Math.abs(p[2])).toBe(1);
    }
  });

  it('winds every triangle counter-clockwise seen from outside', () => {
    const m = buildCubeMesh(d, c);
    for (let t = 0; t < m.index.length / 3; t++) {
      const [a, b, e] = [m.index[t * 3], m.index[t * 3 + 1], m.index[t * 3 + 2]];
      const n = cross(sub(vec(m.positions, b), vec(m.positions, a)), sub(vec(m.positions, e), vec(m.positions, a)));
      const want = FACE_NORMALS[m.quads[Math.floor(t / 2)]];
      const dot = n[0] * want[0] + n[1] * want[1] + n[2] * want[2];
      expect(dot).toBeGreaterThan(0);
    }
  });

  it('writes outward normals', () => {
    const m = buildCubeMesh(d, c);
    m.quads.forEach((dir, q) => {
      for (let k = 0; k < 4; k++) expect(vec(m.normals, q * 4 + k)).toEqual(FACE_NORMALS[dir]);
    });
  });

  it('normalizes UVs by the UV space with v = 0 at the top', () => {
    const c2 = cube('c2', [0, 0, 0], [16, 16, 16]);
    c2.faces.north = face([2, 4, 10, 12]);
    const m = buildCubeMesh(doc('block', ['c2'], [c2], [32, 16]), c2);
    // TL, TR, BR, BL of the north face
    expect(Array.from(m.uvs.slice(0, 8))).toEqual([2 / 32, 4 / 16, 10 / 32, 4 / 16, 10 / 32, 12 / 16, 2 / 32, 12 / 16]);
  });

  it('applies the face UV rotation (clockwise)', () => {
    const c2 = cube('c2', [0, 0, 0], [16, 16, 16]);
    c2.faces.north = face([0, 0, 16, 16], 't1', 90);
    const m = buildCubeMesh(doc('block', ['c2'], [c2]), c2);
    // rotated 90° clockwise: TL takes the UV of BL, TR of TL, ...
    expect(Array.from(m.uvs.slice(0, 8))).toEqual([0, 1, 0, 0, 1, 0, 1, 1]);
  });

  it('leaves out disabled faces', () => {
    const c2 = cube('c2', [0, 0, 0], [16, 16, 16]);
    c2.faces.down = { ...c2.faces.down, enabled: false };
    c2.faces.up = { ...c2.faces.up, enabled: false };
    const m = buildCubeMesh(doc('block', ['c2'], [c2]), c2);
    expect(m.quads).toEqual(['north', 'east', 'south', 'west']);
    expect(m.index.length).toBe(24);
  });

  it('groups faces by texture in order of first use', () => {
    const c2 = cube('c2', [0, 0, 0], [16, 16, 16]);
    c2.faces.east = face([0, 0, 16, 16], 't2');
    c2.faces.up = face([0, 0, 16, 16], '');
    c2.faces.west = face([0, 0, 16, 16], 'missing');
    const dd = doc('block', ['c2'], [c2]);
    dd.textures.push({ id: 't2', name: 'b', path: 'b.png', width: 16, height: 16, palette: [] });
    const m = buildCubeMesh(dd, c2);
    // t1: north, south, down; t2: east; none: west (unknown texture), up
    expect(m.groups).toEqual([
      { start: 0, count: 18, texture: 't1' },
      { start: 18, count: 6, texture: 't2' },
      { start: 24, count: 12, texture: '' },
    ]);
    const order: Dir[] = ['north', 'south', 'down', 'east', 'west', 'up'];
    expect(m.quads).toEqual(order);
    expect(quadDir(m, 6)).toBe('east');
    expect(quadDir(m, 11)).toBe('up');
  });

  it('uses the first texture for every face of an entity model', () => {
    const c2 = boxCube('c2', [0, 0, 0], [4, 4, 4], [0, 0]);
    const dd = doc('entity', ['c2'], [c2], [64, 64]);
    for (const dir of DIRS) expect(faceTextureId(dd, c2.faces[dir])).toBe('t1');
    expect(buildCubeMesh(dd, c2).groups).toEqual([{ start: 0, count: 36, texture: 't1' }]);
    dd.textures = [];
    expect(buildCubeMesh(dd, c2).groups).toEqual([{ start: 0, count: 36, texture: '' }]);
  });

  it('includes inflate', () => {
    const c2 = cube('c2', [0, 0, 0], [2, 2, 2], { origin: [0, 0, 0], inflate: 0.5 });
    const m = buildCubeMesh(doc('entity', ['c2'], [c2]), c2);
    const xs = Array.from({ length: m.positions.length / 3 }, (_, i) => m.positions[i * 3]);
    expect(Math.min(...xs)).toBe(-0.5);
    expect(Math.max(...xs)).toBe(2.5);
  });
});

describe('quadDir', () => {
  it('maps triangle indexes to face directions', () => {
    const c = cube('c1', [0, 0, 0], [16, 16, 16]);
    const m = buildCubeMesh(doc('block', ['c1'], [c]), c);
    expect(quadDir(m, 0)).toBe('north');
    expect(quadDir(m, 1)).toBe('north');
    expect(quadDir(m, 2)).toBe('east');
    expect(quadDir(m, 11)).toBe('down');
    expect(quadDir(m, 12)).toBeUndefined();
  });
});

describe('cubeEdgeSegments and cubeCenterLocal', () => {
  it('returns the 12 edges relative to the origin', () => {
    const c = cube('c1', [0, 0, 0], [2, 4, 6], { origin: [1, 1, 1] });
    const e = cubeEdgeSegments(c);
    expect(e.length).toBe(12 * 6);
    let total = 0;
    for (let i = 0; i < 12; i++) total += Math.hypot(e[i * 6 + 3] - e[i * 6], e[i * 6 + 4] - e[i * 6 + 1], e[i * 6 + 5] - e[i * 6 + 2]);
    expect(total).toBeCloseTo(4 * (2 + 4 + 6));
    expect([e[0], e[1], e[2]]).toEqual([-1, -1, -1]);
    expect(cubeCenterLocal(c)).toEqual([0, 1, 2]);
  });
});

describe('cubeGeometryKey', () => {
  it('changes with the geometry but not with name, visibility or rotation', () => {
    const c = cube('c1', [0, 0, 0], [2, 2, 2]);
    const d = doc('block', ['c1'], [c]);
    const k = cubeGeometryKey(d, c);
    expect(cubeGeometryKey(d, { ...c, name: 'x', visible: false, rotation: [0, 22.5, 0] })).toBe(k);
    expect(cubeGeometryKey(d, { ...c, from: [1, 0, 0] })).not.toBe(k);
    expect(cubeGeometryKey(d, { ...c, origin: [0, 0, 0] })).not.toBe(k);
    expect(cubeGeometryKey(d, { ...c, inflate: 1 })).not.toBe(k);
    expect(cubeGeometryKey(d, { ...c, faces: { ...c.faces, up: face([0, 0, 8, 8]) } })).not.toBe(k);
    expect(cubeGeometryKey({ ...d, texture_size: [32, 32] }, c)).not.toBe(k);
    expect(cubeGeometryKey({ ...d, textures: [] }, c)).not.toBe(k);
  });
});

describe('localPosition', () => {
  it('is relative to the parent group origin', () => {
    const d = doc('entity', ['g1'], [group('g1', [0, 24, 0], ['c1']), cube('c1', [-4, 24, -4], [8, 8, 8], { origin: [1, 30, 2] })]);
    expect(localPosition(d, [1, 30, 2], 'g1')).toEqual([1, 6, 2]);
    expect(localPosition(d, [1, 30, 2], '')).toEqual([1, 30, 2]);
  });
});

describe('faceFrame', () => {
  const corner = (c: ReturnType<typeof cube>, x: number, y: number, z: number): Vec3 => [
    (x ? c.from[0] + c.size[0] : c.from[0]) - c.origin[0],
    (y ? c.from[1] + c.size[1] : c.from[1]) - c.origin[1],
    (z ? c.from[2] + c.size[2] : c.from[2]) - c.origin[2],
  ];

  it('maps the UV corners onto the face corners', () => {
    const c = cube('c1', [0, 0, 0], [8, 4, 2]);
    c.faces.north = face([0, 0, 8, 4]);
    const fr = faceFrame(c, 'north')!;
    expect(fr).not.toBeNull();
    expect(close(framePoint(fr, 0, 0), corner(c, 1, 1, 0))).toBe(true); // TL = max x, max y
    expect(close(framePoint(fr, 8, 0), corner(c, 0, 1, 0))).toBe(true); // TR
    expect(close(framePoint(fr, 8, 4), corner(c, 0, 0, 0))).toBe(true); // BR
    expect(close(framePoint(fr, 0, 4), corner(c, 1, 0, 0))).toBe(true); // BL
    expect(fr.rect).toEqual([0, 0, 8, 4]);
    expect(fr.normal).toEqual([0, 0, -1]);
  });

  it('follows mirrored and rotated UVs', () => {
    const c = cube('c1', [0, 0, 0], [4, 4, 4]);
    c.faces.up = face([4, 4, 0, 0]); // flipped on both axes
    const fr = faceFrame(c, 'up')!;
    expect(close(framePoint(fr, 4, 4), corner(c, 0, 1, 0))).toBe(true); // TL of up = (min x, max y, min z)
    expect(close(framePoint(fr, 0, 0), corner(c, 1, 1, 1))).toBe(true); // BR
    c.faces.south = face([0, 0, 4, 4], 't1', 90);
    const fs = faceFrame(c, 'south')!;
    // rotated 90°: TL shows UV (x1, y2), TR shows (x1, y1)
    expect(close(framePoint(fs, 0, 4), corner(c, 0, 1, 1))).toBe(true);
    expect(close(framePoint(fs, 0, 0), corner(c, 1, 1, 1))).toBe(true);
    expect(close(framePoint(fs, 4, 0), corner(c, 1, 0, 1))).toBe(true);
  });

  it('lifts points along the normal', () => {
    const c = cube('c1', [0, 0, 0], [4, 4, 4]);
    const fr = faceFrame(c, 'east')!;
    const p = framePoint(fr, 0, 0, 0.5);
    expect(p[0]).toBeCloseTo(2.5);
  });

  it('is null for an empty UV rectangle', () => {
    const c = cube('c1', [0, 0, 0], [4, 4, 4]);
    c.faces.west = face([3, 3, 3, 7]);
    expect(faceFrame(c, 'west')).toBeNull();
  });
});

describe('pixelGridSegments', () => {
  it('draws one line per pixel border inside the face', () => {
    const c = cube('c1', [0, 0, 0], [4, 4, 4]);
    c.faces.north = face([0, 0, 4, 4]);
    const g = pixelGridSegments(c, 'north', [16, 16], 16, 16)!;
    expect(g.length).toBe((5 + 5) * 6);
    // every point floats OVERLAY_LIFT in front of the face (z = -2 relative to the origin)
    for (let i = 0; i < g.length / 3; i++) expect(g[i * 3 + 2]).toBeCloseTo(-2 - OVERLAY_LIFT);
  });

  it('uses image pixels, not UV units', () => {
    const c = cube('c1', [0, 0, 0], [4, 4, 4]);
    c.faces.north = face([0, 0, 4, 4]);
    expect(pixelGridSegments(c, 'north', [16, 16], 32, 32)!.length).toBe((9 + 9) * 6);
    expect(pixelGridSegments(c, 'north', [16, 16], 32, 32, 8)).toBeNull();
  });

  it('is null for faces without area', () => {
    const c = cube('c1', [0, 0, 0], [4, 0, 4]);
    c.faces.north = face([0, 0, 4, 4]);
    expect(pixelGridSegments(c, 'north', [16, 16], 16, 16)).toBeNull();
  });
});

describe('pixelRectOutline', () => {
  it('outlines a pixel on the face, clipped to the face', () => {
    const c = cube('c1', [0, 0, 0], [4, 4, 4]);
    c.faces.north = face([0, 0, 4, 4]);
    const o = pixelRectOutline(c, 'north', [16, 16], 16, 16, 1, 1, 2, 2)!;
    // pixel (1,1): x from 4-1 = 3 down to 2 (north's left is +X), y from 4-1 = 3 down to 2
    const xs = [o[0], o[3], o[6], o[9]].map((x) => x + c.origin[0]);
    const ys = [o[1], o[4], o[7], o[10]].map((y) => y + c.origin[1]);
    expect(Math.max(...xs)).toBeCloseTo(3);
    expect(Math.min(...xs)).toBeCloseTo(2);
    expect(Math.max(...ys)).toBeCloseTo(3);
    expect(Math.min(...ys)).toBeCloseTo(2);
    // a brush hanging over the edge is clipped
    const big = pixelRectOutline(c, 'north', [16, 16], 16, 16, -3, -3, 2, 2)!;
    const bx = [big[0], big[3], big[6], big[9]].map((x) => x + c.origin[0]);
    expect(Math.max(...bx)).toBeCloseTo(4);
    expect(pixelRectOutline(c, 'north', [16, 16], 16, 16, 8, 8, 9, 9)).toBeNull();
  });
});
