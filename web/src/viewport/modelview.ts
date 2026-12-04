// The model in the 3D scene. One pivot (THREE.Object3D) per group and per
// cube mirrors the outliner: a group pivot sits at the group origin relative
// to its parent group's origin and carries the group rotation (Euler order
// 'ZYX' = Rz·Ry·Rx, like the model); a cube pivot sits at the cube origin
// and carries the cube rotation, and the cube's mesh hangs below it with
// vertices relative to that origin (meshdata.ts).
//
// sync() brings the scene up to date with a document. Objects are keyed by
// part ID and reused; a cube's geometry is rebuilt only when its geometry
// key changes. The document is only read: drag previews call sync() with a
// preview document (preview.ts) and the editor's document is never changed.

import * as THREE from 'three';
import type { Dir, DisplayMode, Doc, Mode } from '../lib/types';
import { cubesOf } from './editops';
import { COLORS, lineMaterial, type Materials } from './materials';
import { DEG, solidColorIndex } from './math';
import {
  buildCubeMesh,
  cubeEdgeSegments,
  cubeGeometryKey,
  faceTextureId,
  localPosition,
  pixelGridSegments,
  pixelRectOutline,
  quadDir,
  type CubeMeshData,
} from './meshdata';
import { isolationSet } from './preview';

/** What the scene shows besides the model itself. */
export interface ViewState {
  display: DisplayMode;
  mode: Mode;
  /** Selected part IDs: outlined (a group outlines its cubes). */
  selection: string[];
  /** Parts kept visible by the isolation (key I), or null. */
  isolated: string[] | null;
  /** The pixel grid on textured faces. */
  pixelGrid: boolean;
  /** The cube under the pointer ("" = none). */
  hover: string;
}

/** A point of a cube's face under the pointer. */
export interface Hit {
  cube: string;
  dir: Dir;
  /** Texture coordinate normalized by the UV space (v = 0 at the top row), or null. */
  uv: [number, number] | null;
  /** The world point. */
  point: THREE.Vector3;
}

/** Inclusive-exclusive pixel rectangle [x0, x1) x [y0, y1) of a texture image. */
export interface PixelRect {
  x0: number;
  y0: number;
  x1: number;
  y1: number;
}

interface CubeEntry {
  id: string;
  pivot: THREE.Object3D;
  mesh: THREE.Mesh;
  data: CubeMeshData;
  key: string;
  /** The 12 edges, shared by the line objects below. */
  edges: THREE.BufferGeometry;
  wire: THREE.LineSegments | null;
  outline: THREE.LineSegments | null;
  xray: THREE.LineSegments | null;
  hover: THREE.LineSegments | null;
  highlight: THREE.LineSegments | null;
  grid: THREE.LineSegments | null;
  gridKey: string;
}

function setRotation(o: THREE.Object3D, r: [number, number, number]): void {
  o.rotation.set(r[0] * DEG, r[1] * DEG, r[2] * DEG, 'ZYX');
}

function noRaycast(): void {}

function makeGeometry(data: CubeMeshData): THREE.BufferGeometry {
  const g = new THREE.BufferGeometry();
  g.setAttribute('position', new THREE.BufferAttribute(data.positions, 3));
  g.setAttribute('normal', new THREE.BufferAttribute(data.normals, 3));
  g.setAttribute('uv', new THREE.BufferAttribute(data.uvs, 2));
  g.setIndex(new THREE.BufferAttribute(data.index, 1));
  data.groups.forEach((grp, i) => g.addGroup(grp.start, grp.count, i));
  g.computeBoundingBox();
  g.computeBoundingSphere();
  return g;
}

function lineGeometry(positions: Float32Array): THREE.BufferGeometry {
  const g = new THREE.BufferGeometry();
  g.setAttribute('position', new THREE.BufferAttribute(positions, 3));
  return g;
}

export class ModelView {
  /** Add this to the scene. */
  readonly root = new THREE.Group();
  private readonly groups = new Map<string, THREE.Object3D>();
  private readonly cubes = new Map<string, CubeEntry>();
  private doc: Doc | null = null;
  private state: ViewState = { display: 'textured', mode: 'edit', selection: [], isolated: null, pixelGrid: false, hover: '' };
  private readonly mats = {
    wire: lineMaterial(COLORS.wire),
    outline: lineMaterial(COLORS.selected),
    xray: lineMaterial(COLORS.selected, 0.35, false),
    hover: lineMaterial(COLORS.hover, 0.75),
    grid: lineMaterial(COLORS.pixelGrid, 0.3),
    cursor: lineMaterial(COLORS.paintCursor, 1, false),
  };
  private readonly cursor: THREE.LineLoop;

  constructor(private readonly materials: Materials) {
    this.root.name = 'model';
    this.cursor = new THREE.LineLoop(lineGeometry(new Float32Array(12)), this.mats.cursor);
    this.cursor.raycast = noRaycast;
    this.cursor.renderOrder = 10;
    this.cursor.visible = false;
  }

  /** The document last passed to sync. */
  get current(): Doc | null {
    return this.doc;
  }

  /** Brings the scene up to date with doc (null = empty). */
  sync(doc: Doc | null, state: ViewState): void {
    this.doc = doc;
    this.state = state;
    if (!doc) {
      this.clear();
      return;
    }
    const keep = isolationSet(doc, state.isolated);
    const shown = (id: string, visible: boolean) => visible && (!keep || keep.has(id));

    for (const g of Object.values(doc.groups)) {
      let pivot = this.groups.get(g.id);
      if (!pivot) {
        pivot = new THREE.Object3D();
        pivot.name = g.id;
        this.groups.set(g.id, pivot);
      }
      const p = localPosition(doc, g.origin, g.parent);
      pivot.position.set(p[0], p[1], p[2]);
      setRotation(pivot, g.rotation);
      pivot.visible = shown(g.id, g.visible);
    }
    for (const c of Object.values(doc.cubes)) {
      const key = cubeGeometryKey(doc, c);
      let e = this.cubes.get(c.id);
      if (!e) {
        const data = buildCubeMesh(doc, c);
        const pivot = new THREE.Object3D();
        pivot.name = c.id;
        const mesh = new THREE.Mesh(makeGeometry(data), []);
        mesh.userData.cube = c.id;
        pivot.add(mesh);
        e = {
          id: c.id,
          pivot,
          mesh,
          data,
          key,
          edges: lineGeometry(cubeEdgeSegments(c)),
          wire: null,
          outline: null,
          xray: null,
          hover: null,
          highlight: null,
          grid: null,
          gridKey: '',
        };
        this.cubes.set(c.id, e);
      } else if (e.key !== key) {
        e.data = buildCubeMesh(doc, c);
        e.mesh.geometry.dispose();
        e.mesh.geometry = makeGeometry(e.data);
        e.edges.dispose();
        e.edges = lineGeometry(cubeEdgeSegments(c));
        for (const l of [e.wire, e.outline, e.xray, e.hover, e.highlight]) if (l) l.geometry = e.edges;
        e.key = key;
      }
      const p = localPosition(doc, c.origin, c.parent);
      e.pivot.position.set(p[0], p[1], p[2]);
      setRotation(e.pivot, c.rotation);
      e.pivot.visible = shown(c.id, c.visible);
    }

    // Attach every pivot to its parent's pivot (the root for top-level parts).
    const parentObject = (parent: string) => (parent && this.groups.get(parent)) || this.root;
    for (const g of Object.values(doc.groups)) {
      const pivot = this.groups.get(g.id)!;
      const parent = parentObject(g.parent);
      if (pivot.parent !== parent) parent.add(pivot);
    }
    for (const c of Object.values(doc.cubes)) {
      const e = this.cubes.get(c.id)!;
      const parent = parentObject(c.parent);
      if (e.pivot.parent !== parent) parent.add(e.pivot);
    }

    // Parts that are gone.
    for (const [id, pivot] of this.groups) {
      if (doc.groups[id]) continue;
      pivot.removeFromParent();
      this.groups.delete(id);
    }
    for (const [id, e] of this.cubes) {
      if (doc.cubes[id]) continue;
      this.disposeCube(e);
      this.cubes.delete(id);
    }

    this.applyDisplay();
    this.applyOutlines();
    this.applyPixelGrid();
    this.root.updateMatrixWorld(true);
  }

  /** Re-applies the materials (after the textures changed). */
  refreshMaterials(): void {
    if (!this.doc) return;
    this.applyDisplay();
    this.applyPixelGrid();
  }

  private applyDisplay(): void {
    const { display } = this.state;
    for (const e of this.cubes.values()) {
      e.mesh.visible = display !== 'wireframe';
      if (display === 'solid') {
        const m = this.materials.solid(solidColorIndex(e.id));
        e.mesh.material = e.data.groups.map(() => m);
      } else {
        e.mesh.material = e.data.groups.map((g) => this.materials.texture(g.texture));
      }
      if (display === 'wireframe') this.line(e, 'wire', this.mats.wire).visible = true;
      else if (e.wire) e.wire.visible = false;
    }
  }

  private applyOutlines(): void {
    const doc = this.doc!;
    const selected = new Set(cubesOf(doc, this.state.selection));
    for (const e of this.cubes.values()) {
      const sel = selected.has(e.id);
      if (sel) {
        this.line(e, 'outline', this.mats.outline).visible = true;
        this.line(e, 'xray', this.mats.xray).visible = true;
      } else {
        if (e.outline) e.outline.visible = false;
        if (e.xray) e.xray.visible = false;
      }
      const hover = !sel && this.state.hover === e.id;
      if (hover) this.line(e, 'hover', this.mats.hover).visible = true;
      else if (e.hover) e.hover.visible = false;
    }
  }

  /** Changes only the hovered cube (cheaper than a full sync). */
  setHover(id: string): void {
    if (this.state.hover === id) return;
    this.state = { ...this.state, hover: id };
    if (this.doc) this.applyOutlines();
  }

  /** The line object of a kind on a cube, created on first use. */
  private line(e: CubeEntry, kind: 'wire' | 'outline' | 'xray' | 'hover', mat: THREE.LineBasicMaterial): THREE.LineSegments {
    let l = e[kind];
    if (!l) {
      l = new THREE.LineSegments(e.edges, mat);
      l.raycast = noRaycast;
      l.renderOrder = kind === 'xray' ? 5 : 1;
      e.pivot.add(l);
      e[kind] = l;
    }
    return l;
  }

  private applyPixelGrid(): void {
    const doc = this.doc!;
    const on = this.state.pixelGrid && this.state.display === 'textured';
    for (const e of this.cubes.values()) {
      const c = doc.cubes[e.id];
      if (!on || !c) {
        if (e.grid) e.grid.visible = false;
        continue;
      }
      const sizes: string[] = [];
      const parts: Float32Array[] = [];
      for (const d of e.data.quads) {
        const tex = faceTextureId(doc, c.faces[d]);
        const size = tex ? this.materials.imageSize(tex) : null;
        sizes.push(size ? `${size.width}x${size.height}` : '-');
        if (!size) continue;
        const seg = pixelGridSegments(c, d, doc.texture_size, size.width, size.height);
        if (seg) parts.push(seg);
      }
      const key = `${e.key}|${sizes.join(',')}`;
      if (e.gridKey !== key) {
        e.gridKey = key;
        const n = parts.reduce((a, p) => a + p.length, 0);
        const all = new Float32Array(n);
        let o = 0;
        for (const p of parts) {
          all.set(p, o);
          o += p.length;
        }
        if (e.grid) {
          e.grid.geometry.dispose();
          e.grid.geometry = lineGeometry(all);
        } else {
          e.grid = new THREE.LineSegments(lineGeometry(all), this.mats.grid);
          e.grid.raycast = noRaycast;
          e.grid.renderOrder = 2;
          e.pivot.add(e.grid);
        }
      }
      e.grid!.visible = true;
    }
  }

  /**
   * Fades the outlines of Claude's recent changes: highlights maps part IDs
   * to the time (performance.now) until which they are highlighted; a group
   * highlights its cubes. Returns whether any highlight is still visible
   * (the caller keeps rendering frames until it is not).
   */
  updateHighlights(now: number, highlights: Record<string, number>, fadeMs: number): boolean {
    const doc = this.doc;
    const level = new Map<string, number>();
    if (doc) {
      for (const [id, until] of Object.entries(highlights)) {
        const left = until - now;
        if (left <= 0) continue;
        const a = Math.min(1, (2 * left) / Math.max(fadeMs, 1));
        for (const c of cubesOf(doc, [id])) level.set(c, Math.max(level.get(c) ?? 0, a));
      }
    }
    for (const e of this.cubes.values()) {
      const a = level.get(e.id) ?? 0;
      if (a <= 0) {
        if (e.highlight) {
          e.highlight.removeFromParent();
          (e.highlight.material as THREE.Material).dispose();
          e.highlight = null;
        }
        continue;
      }
      if (!e.highlight) {
        e.highlight = new THREE.LineSegments(e.edges, lineMaterial(COLORS.highlight, a, false));
        e.highlight.raycast = noRaycast;
        e.highlight.renderOrder = 6;
        e.pivot.add(e.highlight);
      }
      (e.highlight.material as THREE.LineBasicMaterial).opacity = a;
    }
    return level.size > 0;
  }

  /**
   * Shows the outline of a pixel rectangle (the brush) on the face under
   * the pointer, or hides it (null).
   */
  setCursor(hit: Hit | null, rect: PixelRect | null): boolean {
    const doc = this.doc;
    const e = hit ? this.cubes.get(hit.cube) : undefined;
    const c = hit && doc ? doc.cubes[hit.cube] : undefined;
    let pts: Float32Array | null = null;
    if (hit && rect && doc && e && c) {
      const tex = faceTextureId(doc, c.faces[hit.dir]);
      const size = tex ? this.materials.imageSize(tex) : null;
      if (size) pts = pixelRectOutline(c, hit.dir, doc.texture_size, size.width, size.height, rect.x0, rect.y0, rect.x1, rect.y1);
    }
    if (!pts || !e) {
      const was = this.cursor.visible;
      this.cursor.visible = false;
      return was;
    }
    const attr = this.cursor.geometry.getAttribute('position') as THREE.BufferAttribute;
    (attr.array as Float32Array).set(pts);
    attr.needsUpdate = true;
    this.cursor.geometry.computeBoundingSphere();
    if (this.cursor.parent !== e.pivot) e.pivot.add(this.cursor);
    this.cursor.visible = true;
    return true;
  }

  /** Whether a cube or group is drawn (it and all its ancestors are visible). */
  shown(id: string): boolean {
    const pivot = this.pivot(id);
    if (!pivot) return false;
    for (let o: THREE.Object3D | null = pivot; o && o !== this.root; o = o.parent) if (!o.visible) return false;
    return true;
  }

  /** The face of a shown cube nearest along the ray, or null. */
  pick(raycaster: THREE.Raycaster): Hit | null {
    const meshes: THREE.Object3D[] = [];
    for (const e of this.cubes.values()) if (this.shown(e.id)) meshes.push(e.mesh);
    for (const h of raycaster.intersectObjects(meshes, false)) {
      const id = h.object.userData.cube as string | undefined;
      const e = id ? this.cubes.get(id) : undefined;
      if (!e || h.faceIndex == null) continue;
      const dir = quadDir(e.data, h.faceIndex);
      if (!dir) continue;
      return { cube: e.id, dir, uv: h.uv ? [h.uv.x, h.uv.y] : null, point: h.point.clone() };
    }
    return null;
  }

  /** The pivot of a group or cube. */
  pivot(id: string): THREE.Object3D | undefined {
    return this.groups.get(id) ?? this.cubes.get(id)?.pivot;
  }

  /** The object a part hangs from: its parent group's pivot, or the model root. */
  parentObject(id: string): THREE.Object3D {
    const doc = this.doc;
    const parent = doc ? (doc.cubes[id]?.parent ?? doc.groups[id]?.parent ?? '') : '';
    return (parent && this.groups.get(parent)) || this.root;
  }

  /**
   * The world bounding box of cubes (all shown cubes when ids is
   * undefined), or null when there are none or they are empty.
   */
  bounds(ids?: string[]): THREE.Box3 | null {
    const box = new THREE.Box3();
    const list = ids ?? [...this.cubes.keys()].filter((id) => this.shown(id));
    for (const id of list) {
      const e = this.cubes.get(id);
      if (!e || !e.mesh.geometry.boundingBox) continue;
      if (e.data.quads.length === 0) continue;
      box.union(e.mesh.geometry.boundingBox.clone().applyMatrix4(e.mesh.matrixWorld));
    }
    return box.isEmpty() ? null : box;
  }

  private disposeCube(e: CubeEntry): void {
    e.pivot.removeFromParent();
    if (this.cursor.parent === e.pivot) {
      e.pivot.remove(this.cursor);
      this.cursor.visible = false;
    }
    e.mesh.geometry.dispose();
    e.edges.dispose();
    e.grid?.geometry.dispose();
    if (e.highlight) (e.highlight.material as THREE.Material).dispose();
  }

  private clear(): void {
    for (const e of this.cubes.values()) this.disposeCube(e);
    this.cubes.clear();
    for (const p of this.groups.values()) p.removeFromParent();
    this.groups.clear();
  }

  dispose(): void {
    this.clear();
    this.cursor.geometry.dispose();
    for (const m of Object.values(this.mats)) m.dispose();
  }
}
