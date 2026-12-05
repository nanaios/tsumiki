// Client-side texture pixels. The server is authoritative; the editor keeps
// a copy per texture so that painting shows up at once, and applies the
// server's patches (exact RGBA) on top.
//
// Pixel layout: `data.data` is non-premultiplied RGBA, row 0 = the top row
// of the image. For three.js use
//   const tex = new THREE.DataTexture(buf.data.data, buf.width, buf.height);
//   tex.magFilter = tex.minFilter = THREE.NearestFilter; tex.flipY = false;
// and then a UV (u, v) in pixels samples at (u / width, v / height) with no
// flip. Set `tex.needsUpdate = true` when `buf.version` changes (the editor's
// reactive `texVersion` tells you when to look).

import { base64ToBytes, decodePNG } from './png';

export type RGBA = [number, number, number, number];

export class TextureBuffer {
  readonly id: string;
  width: number;
  height: number;
  /** Authoritative local pixels (exact values). */
  data: ImageData;
  /** Bumped on every change of the pixels or the size. */
  version = 0;
  private canvasEl: HTMLCanvasElement | null = null;
  private canvasVersion = -1;

  constructor(id: string, width: number, height: number, rgba?: Uint8ClampedArray) {
    this.id = id;
    this.width = width;
    this.height = height;
    this.data = rgba ? new ImageData(new Uint8ClampedArray(rgba), width, height) : new ImageData(width, height);
  }

  static async fromBase64PNG(id: string, b64: string): Promise<TextureBuffer> {
    const { width, height, rgba } = await decodePNG(base64ToBytes(b64));
    return new TextureBuffer(id, width, height, rgba);
  }

  /** Replaces the whole image (after a resize or a full update). */
  async replaceFromBase64PNG(b64: string): Promise<void> {
    const { width, height, rgba } = await decodePNG(base64ToBytes(b64));
    this.width = width;
    this.height = height;
    this.data = new ImageData(new Uint8ClampedArray(rgba), width, height);
    this.version++;
  }

  inside(x: number, y: number): boolean {
    return x >= 0 && y >= 0 && x < this.width && y < this.height;
  }

  getPixel(x: number, y: number): RGBA {
    if (!this.inside(x, y)) return [0, 0, 0, 0];
    const o = (y * this.width + x) * 4;
    const d = this.data.data;
    return [d[o], d[o + 1], d[o + 2], d[o + 3]];
  }

  /** Sets one pixel. Call `changed()` once after a batch of changes. */
  setPixel(x: number, y: number, c: RGBA): void {
    if (!this.inside(x, y)) return;
    const o = (y * this.width + x) * 4;
    const d = this.data.data;
    d[o] = c[0];
    d[o + 1] = c[1];
    d[o + 2] = c[2];
    d[o + 3] = c[3];
  }

  /** Writes a rectangle of RGBA bytes (w*h*4). */
  applyPatch(x: number, y: number, w: number, h: number, rgba: Uint8Array): void {
    const d = this.data.data;
    for (let row = 0; row < h; row++) {
      const ty = y + row;
      if (ty < 0 || ty >= this.height) continue;
      for (let col = 0; col < w; col++) {
        const tx = x + col;
        if (tx < 0 || tx >= this.width) continue;
        const s = (row * w + col) * 4;
        const o = (ty * this.width + tx) * 4;
        d[o] = rgba[s];
        d[o + 1] = rgba[s + 1];
        d[o + 2] = rgba[s + 2];
        d[o + 3] = rgba[s + 3];
      }
    }
    this.version++;
  }

  /** Copy of all pixels (for undoing a local preview). */
  snapshot(): Uint8ClampedArray {
    return new Uint8ClampedArray(this.data.data);
  }

  /** Restores pixels saved with snapshot(). */
  restore(pixels: Uint8ClampedArray): void {
    if (pixels.length === this.data.data.length) this.data.data.set(pixels);
    this.version++;
  }

  /** Marks the pixels as changed (after setPixel calls). */
  changed(): void {
    this.version++;
  }

  /** A canvas with the current pixels, for 2D drawing (kept in sync lazily). */
  canvas(): HTMLCanvasElement {
    if (!this.canvasEl) this.canvasEl = document.createElement('canvas');
    const c = this.canvasEl;
    if (c.width !== this.width || c.height !== this.height) {
      c.width = this.width;
      c.height = this.height;
      this.canvasVersion = -1;
    }
    if (this.canvasVersion !== this.version) {
      c.getContext('2d')!.putImageData(this.data, 0, 0);
      this.canvasVersion = this.version;
    }
    return c;
  }
}

/** Parses "#rgb", "#rgba", "#rrggbb", "#rrggbbaa" or "transparent". */
export function parseColor(s: string): RGBA | null {
  let t = s.trim().toLowerCase();
  if (t === 'transparent') return [0, 0, 0, 0];
  if (t.startsWith('#')) t = t.slice(1);
  if (t.length === 3 || t.length === 4) t = [...t].map((c) => c + c).join('');
  if (t.length === 6) t += 'ff';
  if (t.length !== 8 || !/^[0-9a-f]{8}$/.test(t)) return null;
  const v = parseInt(t, 16);
  return [(v >>> 24) & 255, (v >>> 16) & 255, (v >>> 8) & 255, v & 255];
}

/** Formats like the server: "#rrggbb", "#rrggbbaa" when not opaque, "#00000000" when clear. */
export function formatColor(c: RGBA): string {
  const h = (n: number) => n.toString(16).padStart(2, '0');
  if (c[3] === 0) return '#00000000';
  if (c[3] === 255) return `#${h(c[0])}${h(c[1])}${h(c[2])}`;
  return `#${h(c[0])}${h(c[1])}${h(c[2])}${h(c[3])}`;
}
