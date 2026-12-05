import { describe, expect, it } from 'vitest';
import { boxUVFootprint, boxUVRects, normRect } from './boxuv';
import { faceUVCorners } from './geometry';
import type { Face } from './types';

// The same expectations as internal/model/model_test.go (TestBoxUVRects),
// so the editor and the server agree on the layout.
describe('boxUVRects', () => {
  it('lays out an 8x8x8 cube like Blockbench', () => {
    const r = boxUVRects([8, 8, 8], [0, 0], false);
    expect(r.east).toEqual([0, 8, 8, 16]);
    expect(r.north).toEqual([8, 8, 16, 16]);
    expect(r.west).toEqual([16, 8, 24, 16]);
    expect(r.south).toEqual([24, 8, 32, 16]);
    expect(r.up).toEqual([16, 8, 8, 0]);
    expect(r.down).toEqual([24, 0, 16, 8]);
  });

  it('uses the offset and the size', () => {
    const r = boxUVRects([4, 6, 2], [10, 20], false);
    expect(r.north).toEqual([12, 22, 16, 28]);
    expect(r.down).toEqual([20, 20, 16, 22]);
  });

  it('mirrors', () => {
    const m = boxUVRects([8, 8, 8], [0, 0], true);
    expect(m.east).toEqual([24, 8, 16, 16]);
    expect(m.west).toEqual([8, 8, 0, 16]);
    expect(m.north).toEqual([16, 8, 8, 16]);
    expect(m.south).toEqual([32, 8, 24, 16]);
    expect(m.up).toEqual([8, 8, 16, 0]);
    expect(m.down).toEqual([16, 0, 24, 8]);
  });

  it('computes the footprint and normalizes rects', () => {
    expect(boxUVFootprint([8, 12, 4])).toEqual([24, 16]);
    expect(normRect([16, 8, 8, 0])).toEqual([8, 0, 16, 8]);
  });
});

describe('faceUVCorners', () => {
  it('rotates clockwise like model.FaceUVCorners', () => {
    const f: Face = { uv: [0, 0, 4, 2], texture: '', rotation: 0, cullface: '', tintindex: -1, enabled: true };
    expect(faceUVCorners(f)).toEqual([
      [0, 0],
      [4, 0],
      [4, 2],
      [0, 2],
    ]);
    const r = faceUVCorners({ ...f, rotation: 90 });
    expect(r[1]).toEqual([0, 0]);
    expect(r[0]).toEqual([0, 2]);
  });
});
