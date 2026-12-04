// Materials of the 3D viewport: one material per texture (a DataTexture on
// the editor's local pixels, see the header of lib/textures.ts), the
// neutral material for faces without a texture, the flat colors of the
// "solid" display mode and the line materials of outlines and overlays.
//
// Every face material uses a polygon offset, so lines drawn exactly on a
// face (outlines, the pixel grid) win the depth test against it.

import * as THREE from 'three';
import type { TextureBuffer } from '../lib/textures';
import type { Doc } from '../lib/types';
import { SOLID_COLORS } from './math';

/** Colors of the viewport (sRGB). */
export const COLORS = {
  background: 0x25262c,
  /** Faces without a texture (or before it has loaded). */
  neutral: 0x8d9099,
  /** Edges in the wireframe display mode. */
  wire: 0xb4b8c4,
  /** Selection outline (--accent). */
  selected: 0x3e90ff,
  /** Claude's recent changes (--highlight). */
  highlight: 0xffb02e,
  /** The part under the pointer. */
  hover: 0xffffff,
  gridMajor: 0x3d3f48,
  gridCenter: 0x555865,
  gridMinor: 0x2f3037,
  blockOutline: 0x6a6e7c,
  axisX: 0xe5534b,
  axisZ: 0x3e90ff,
  pixelGrid: 0x000000,
  paintCursor: 0xffffff,
} as const;

/** Alpha below which texture pixels are not drawn (transparent pixels). */
const ALPHA_TEST = 0.05;

function faceMaterial(params: THREE.MeshLambertMaterialParameters): THREE.MeshLambertMaterial {
  return new THREE.MeshLambertMaterial({
    side: THREE.FrontSide,
    polygonOffset: true,
    polygonOffsetFactor: 1,
    polygonOffsetUnits: 1,
    ...params,
  });
}

interface TexEntry {
  material: THREE.MeshLambertMaterial;
  texture: THREE.DataTexture | null;
  /** The pixel array the texture was created on (a replaced image needs a new texture). */
  pixels: Uint8ClampedArray | null;
  width: number;
  height: number;
  version: number;
}

/**
 * The materials of the faces. Textures are uploaded from the editor's
 * TextureBuffers; sync() is called whenever editor.texVersion or the
 * document changes and re-uploads only the textures whose pixels changed.
 */
export class Materials {
  private readonly entries = new Map<string, TexEntry>();
  /** Faces without a texture. */
  readonly neutral = faceMaterial({ color: COLORS.neutral });
  /** Flat colors of the solid display mode. */
  private readonly solids = SOLID_COLORS.map((c) =>
    faceMaterial({ color: new THREE.Color().setRGB(c[0], c[1], c[2], THREE.SRGBColorSpace) }),
  );

  /** The material of faces showing texture `id` ("" = no texture). */
  texture(id: string): THREE.Material {
    if (!id) return this.neutral;
    return this.entry(id).material;
  }

  /** The flat material of the solid display mode with color index i. */
  solid(i: number): THREE.Material {
    return this.solids[((i % this.solids.length) + this.solids.length) % this.solids.length];
  }

  /** The size of a texture's image, or null when its pixels have not arrived. */
  imageSize(id: string): { width: number; height: number } | null {
    const e = this.entries.get(id);
    if (!e || !e.texture) return null;
    return { width: e.width, height: e.height };
  }

  /**
   * Brings the textures up to date with the document and the editor's
   * pixel buffers. Returns whether anything visible changed.
   */
  sync(doc: Doc | null, buffers: ReadonlyMap<string, TextureBuffer>): boolean {
    let changed = false;
    const ids = new Set(doc ? doc.textures.map((t) => t.id) : []);
    for (const [id, e] of this.entries) {
      if (ids.has(id)) continue;
      e.texture?.dispose();
      e.material.dispose();
      this.entries.delete(id);
      changed = true;
    }
    for (const id of ids) {
      const e = this.entry(id);
      const buf = buffers.get(id);
      if (!buf || buf.width <= 0 || buf.height <= 0) {
        if (e.texture) {
          this.setMap(e, null);
          changed = true;
        }
        continue;
      }
      const pixels = buf.data.data;
      if (!e.texture || e.pixels !== pixels || e.width !== buf.width || e.height !== buf.height) {
        const tex = new THREE.DataTexture(pixels, buf.width, buf.height, THREE.RGBAFormat, THREE.UnsignedByteType);
        tex.magFilter = THREE.NearestFilter;
        tex.minFilter = THREE.NearestFilter;
        tex.generateMipmaps = false;
        tex.flipY = false;
        tex.colorSpace = THREE.SRGBColorSpace;
        tex.needsUpdate = true;
        this.setMap(e, tex);
        e.pixels = pixels;
        e.width = buf.width;
        e.height = buf.height;
        e.version = buf.version;
        changed = true;
      } else if (e.version !== buf.version) {
        e.texture.needsUpdate = true;
        e.version = buf.version;
        changed = true;
      }
    }
    return changed;
  }

  dispose(): void {
    for (const e of this.entries.values()) {
      e.texture?.dispose();
      e.material.dispose();
    }
    this.entries.clear();
    this.neutral.dispose();
    for (const m of this.solids) m.dispose();
  }

  private entry(id: string): TexEntry {
    let e = this.entries.get(id);
    if (!e) {
      // Until the pixels arrive the faces look like faces without a texture.
      // Semi-transparent pixels blend; fully transparent ones are cut out.
      e = {
        material: faceMaterial({ color: COLORS.neutral, transparent: true, alphaTest: ALPHA_TEST }),
        texture: null,
        pixels: null,
        width: 0,
        height: 0,
        version: -1,
      };
      this.entries.set(id, e);
    }
    return e;
  }

  private setMap(e: TexEntry, tex: THREE.DataTexture | null): void {
    const old = e.texture;
    e.texture = tex;
    e.material.map = tex;
    e.material.color.set(tex ? 0xffffff : COLORS.neutral);
    e.material.needsUpdate = true;
    if (!tex) {
      e.pixels = null;
      e.width = 0;
      e.height = 0;
      e.version = -1;
    }
    old?.dispose();
  }
}

/** A line material; depthTest false draws it through other geometry (x-ray). */
export function lineMaterial(color: number, opacity = 1, depthTest = true): THREE.LineBasicMaterial {
  return new THREE.LineBasicMaterial({
    color,
    transparent: opacity < 1 || !depthTest,
    opacity,
    depthTest,
    depthWrite: depthTest && opacity >= 1,
    toneMapped: false,
  });
}
