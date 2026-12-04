// Texture management for the UV panel without any DOM: validation like the
// server's (model.ValidResourceName, palette names), the texture
// operations for create / resize / palette (see help topic texture.ops),
// and helpers for the "#rrggbb" / "#rrggbbaa" color strings of the color
// swatches.

import { formatColor, parseColor } from '../lib/textures';
import type { Doc, PaletteColor, TextureMeta } from '../lib/types';

/** A plain texture operation (see help topic texture.ops). */
export type TexOp = { op: string } & Record<string, unknown>;

/** Largest texture side the server accepts. */
export const MAX_TEXTURE_SIZE = 4096;

/** Alias used to learn the ID of a texture created by the panel (ack.result.aliases). */
export const NEW_TEXTURE_ALIAS = '$new_texture';

/** Like model.ValidResourceName: 1-100 chars of a-z 0-9 _ - . (not "." or ".."). */
export function validResourceName(name: string): boolean {
  return /^[a-z0-9_.-]{1,100}$/.test(name) && name !== '.' && name !== '..';
}

/** Palette names: a lowercase letter, then a-z 0-9 _, at most 32 chars. */
export function validPaletteName(name: string): boolean {
  return /^[a-z][a-z0-9_]{0,31}$/.test(name);
}

/** Texture sizes: whole numbers 1..4096. */
export function validTextureSize(n: number): boolean {
  return Number.isInteger(n) && n >= 1 && n <= MAX_TEXTURE_SIZE;
}

/** Makes a valid resource name out of any text ("Wolf Head" -> "wolf_head"), "" when nothing is left. */
export function toResourceName(s: string): string {
  const n = s
    .toLowerCase()
    .replace(/[^a-z0-9_.-]+/g, '_')
    .replace(/^[_.-]+|[_.-]+$/g, '')
    .slice(0, 100);
  return validResourceName(n) ? n : '';
}

/** The name suggested for a new texture: the model's name (last ID segment), made unique among its textures. */
export function defaultTextureName(doc: Doc): string {
  const base = toResourceName(doc.id.split('/').pop() ?? '') || toResourceName(doc.name) || 'texture';
  const taken = new Set(doc.textures.map((t) => t.name));
  if (!taken.has(base)) return base;
  for (let i = 2; ; i++) {
    const n = `${base}_${i}`;
    if (!taken.has(n)) return n;
  }
}

/** Whether a texture of the model already has that name (its file would get the same default path). */
export function textureNameTaken(doc: Doc, name: string): boolean {
  return doc.textures.some((t) => t.name === name);
}

/** Creates a texture; the ack's aliases map NEW_TEXTURE_ALIAS to its ID. */
export function createTextureOp(name: string, width: number, height: number): TexOp {
  return { op: 'create', name, width, height, as: NEW_TEXTURE_ALIAS };
}

export type ResizeMode = 'canvas' | 'scale';

/**
 * The server's default for resize's texture_size flag: canvas mode when the
 * texture's size equals the model's UV space, never in scale mode.
 */
export function defaultSyncUVSpace(mode: ResizeMode, tex: Pick<TextureMeta, 'width' | 'height'>, doc: Pick<Doc, 'texture_size'>): boolean {
  return mode === 'canvas' && tex.width === doc.texture_size[0] && tex.height === doc.texture_size[1];
}

export function resizeTextureOp(width: number, height: number, mode: ResizeMode, textureSize: boolean): TexOp {
  return { op: 'resize', width, height, mode, texture_size: textureSize };
}

/** Adds (or replaces) a named palette color. */
export function paletteSetOp(name: string, color: string): TexOp {
  return { op: 'palette', set: { [name]: color } };
}

export function paletteRemoveOp(name: string): TexOp {
  return { op: 'palette', remove: [name] };
}

/** A palette name not used yet in the palette ("color", "color_2", ...). */
export function suggestPaletteName(palette: readonly PaletteColor[], base = 'color'): string {
  const taken = new Set(palette.map((p) => p.name));
  if (!taken.has(base)) return base;
  for (let i = 2; ; i++) {
    const n = `${base}_${i}`;
    if (!taken.has(n)) return n;
  }
}

// ---- color strings ------------------------------------------------------------

/** Splits a color into the "#rrggbb" an <input type=color> takes and the alpha 0..255. */
export function splitColor(s: string): { hex: string; alpha: number } {
  const c = parseColor(s);
  if (!c) return { hex: '#000000', alpha: 255 };
  return { hex: formatColor([c[0], c[1], c[2], 255]), alpha: c[3] };
}

/**
 * Joins "#rrggbb" and an alpha into "#rrggbb" (opaque) or "#rrggbbaa". The
 * RGB is kept even when alpha is 0, so that raising the alpha again brings
 * the color back (the server stores fully transparent pixels as
 * (0,0,0,0) anyway).
 */
export function joinColor(hex: string, alpha: number): string {
  const c = parseColor(hex) ?? [0, 0, 0, 255];
  const a = Math.max(0, Math.min(255, Math.round(alpha)));
  const h = (n: number) => n.toString(16).padStart(2, '0');
  const rgb = `#${h(c[0])}${h(c[1])}${h(c[2])}`;
  return a === 255 ? rgb : `${rgb}${h(a)}`;
}

/** A CSS color for a swatch ("#rrggbbaa" is valid CSS). */
export function cssColor(s: string): string {
  const c = parseColor(s);
  if (!c) return 'transparent';
  return joinColor(formatColor([c[0], c[1], c[2], 255]), c[3]);
}

/** Whether two color strings mean the same pixel value (transparent colors are all equal). */
export function sameColor(a: string, b: string): boolean {
  const x = parseColor(a);
  const y = parseColor(b);
  if (!x || !y) return false;
  if (x[3] === 0 && y[3] === 0) return true;
  return x[0] === y[0] && x[1] === y[1] && x[2] === y[2] && x[3] === y[3];
}
