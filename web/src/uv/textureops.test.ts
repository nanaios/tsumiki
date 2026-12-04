import { describe, expect, it } from 'vitest';
import type { Doc } from '../lib/types';
import {
  createTextureOp,
  cssColor,
  defaultSyncUVSpace,
  defaultTextureName,
  joinColor,
  NEW_TEXTURE_ALIAS,
  paletteRemoveOp,
  paletteSetOp,
  resizeTextureOp,
  sameColor,
  splitColor,
  suggestPaletteName,
  textureNameTaken,
  toResourceName,
  validPaletteName,
  validResourceName,
  validTextureSize,
} from './textureops';

function doc(id: string, textures: string[]): Doc {
  return {
    id,
    name: id.split('/').pop() ?? id,
    kind: 'entity',
    uv_mode: 'box',
    texture_size: [64, 32],
    root: [],
    groups: {},
    cubes: {},
    textures: textures.map((name, i) => ({ id: `t${i + 1}`, name, path: `x/${name}.png`, width: 64, height: 32, palette: [] })),
  };
}

describe('validation (same rules as the server)', () => {
  it('resource names', () => {
    for (const ok of ['wolf', 'wolf_2', 'a.b-c', '0', 'x'.repeat(100)]) expect(validResourceName(ok)).toBe(true);
    for (const bad of ['', 'Wolf', 'wolf head', 'wolf/head', '.', '..', 'ö', 'x'.repeat(101)]) expect(validResourceName(bad)).toBe(false);
  });

  it('palette names', () => {
    for (const ok of ['fur', 'fur_dark', 'a1', 'x'.repeat(32)]) expect(validPaletteName(ok)).toBe(true);
    for (const bad of ['', '1fur', '_fur', 'Fur', 'fur-dark', 'x'.repeat(33)]) expect(validPaletteName(bad)).toBe(false);
  });

  it('texture sizes', () => {
    expect(validTextureSize(1)).toBe(true);
    expect(validTextureSize(4096)).toBe(true);
    expect(validTextureSize(0)).toBe(false);
    expect(validTextureSize(4097)).toBe(false);
    expect(validTextureSize(16.5)).toBe(false);
    expect(validTextureSize(Number.NaN)).toBe(false);
  });
});

describe('names', () => {
  it('makes resource names', () => {
    expect(toResourceName('Wolf Head!')).toBe('wolf_head');
    expect(toResourceName('__x__')).toBe('x');
    expect(toResourceName('日本')).toBe('');
  });

  it('suggests a unique texture name from the model', () => {
    expect(defaultTextureName(doc('entity/wolf', []))).toBe('wolf');
    expect(defaultTextureName(doc('entity/wolf', ['wolf', 'wolf_2']))).toBe('wolf_3');
    expect(defaultTextureName(doc('block/日本', []))).toBe('texture');
    expect(textureNameTaken(doc('entity/wolf', ['wolf']), 'wolf')).toBe(true);
    expect(textureNameTaken(doc('entity/wolf', ['wolf']), 'wolf_2')).toBe(false);
  });

  it('suggests palette names', () => {
    expect(suggestPaletteName([])).toBe('color');
    expect(
      suggestPaletteName([
        { name: 'color', color: '#000000' },
        { name: 'color_2', color: '#000000' },
      ]),
    ).toBe('color_3');
  });
});

describe('ops', () => {
  it('builds create, resize and palette ops', () => {
    expect(createTextureOp('wolf', 64, 32)).toEqual({ op: 'create', name: 'wolf', width: 64, height: 32, as: NEW_TEXTURE_ALIAS });
    expect(NEW_TEXTURE_ALIAS.startsWith('$')).toBe(true);
    expect(resizeTextureOp(128, 64, 'scale', false)).toEqual({ op: 'resize', width: 128, height: 64, mode: 'scale', texture_size: false });
    expect(paletteSetOp('fur', '#8b5a2b')).toEqual({ op: 'palette', set: { fur: '#8b5a2b' } });
    expect(paletteRemoveOp('fur')).toEqual({ op: 'palette', remove: ['fur'] });
  });

  it('defaults texture_size like the server', () => {
    const d = doc('entity/wolf', ['wolf']);
    expect(defaultSyncUVSpace('canvas', { width: 64, height: 32 }, d)).toBe(true);
    expect(defaultSyncUVSpace('canvas', { width: 32, height: 32 }, d)).toBe(false);
    expect(defaultSyncUVSpace('scale', { width: 64, height: 32 }, d)).toBe(false);
  });
});

describe('color strings', () => {
  it('splits and joins', () => {
    expect(splitColor('#8b5a2b')).toEqual({ hex: '#8b5a2b', alpha: 255 });
    expect(splitColor('#8b5a2b80')).toEqual({ hex: '#8b5a2b', alpha: 128 });
    expect(splitColor('#abc')).toEqual({ hex: '#aabbcc', alpha: 255 });
    expect(splitColor('junk')).toEqual({ hex: '#000000', alpha: 255 });
    expect(joinColor('#8b5a2b', 255)).toBe('#8b5a2b');
    expect(joinColor('#8b5a2b', 128)).toBe('#8b5a2b80');
    // The RGB survives alpha 0.
    expect(joinColor('#8b5a2b', 0)).toBe('#8b5a2b00');
    expect(splitColor(joinColor('#8b5a2b', 0))).toEqual({ hex: '#8b5a2b', alpha: 0 });
    expect(joinColor('#8B5A2B', 300)).toBe('#8b5a2b');
  });

  it('compares and shows colors', () => {
    expect(cssColor('#f00')).toBe('#ff0000');
    expect(cssColor('#ff000080')).toBe('#ff000080');
    expect(cssColor('nope')).toBe('transparent');
    expect(sameColor('#ff0000', '#f00')).toBe(true);
    expect(sameColor('#ff000000', 'transparent')).toBe(true);
    expect(sameColor('#ff0000', '#ff0001')).toBe(false);
  });
});
