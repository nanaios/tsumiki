// The edit gizmo of the viewport: arrows for move and pivot, rings for
// rotate and small boxes on the faces for resize. It only draws and picks
// handles; the viewport turns drags on them into `set` operations
// (editops.ts). The gizmo keeps the same size on screen (place() gets the
// world size of one gizmo unit) and is drawn over the model.

import * as THREE from 'three';
import type { Vec3 } from '../lib/types';
import type { Axis, EditKind, Side } from './editops';

/** A grabbable part of the gizmo. */
export interface Handle {
  kind: EditKind;
  axis: Axis;
  /** Resize: the face that moves (+1 = max face, -1 = min face). Others: +1. */
  side: Side;
}

/** Colors of the X, Y and Z handles. */
export const AXIS_COLORS = [0xe5534b, 0x5fbf5a, 0x3e90ff] as const;
const ACTIVE_COLOR = 0xffd84a;
const PIVOT_COLOR = 0xf2f3f5;
/** Length of the arrows and radius of the rings on screen, in pixels. */
export const GIZMO_PX = 86;
/** Distance of the resize handles from the faces, in gizmo units. */
const RESIZE_GAP = 0.16;

const UP = new THREE.Vector3(0, 1, 0);
const Z = new THREE.Vector3(0, 0, 1);
const UNIT = [new THREE.Vector3(1, 0, 0), new THREE.Vector3(0, 1, 0), new THREE.Vector3(0, 0, 1)];

interface Part {
  handle: Handle;
  color: number;
  visuals: THREE.Mesh<THREE.BufferGeometry, THREE.MeshBasicMaterial>[];
  picker: THREE.Mesh;
  /** The group the part's meshes are in (oriented along its axis). */
  holder: THREE.Object3D;
}

/** Extra placement data: the resize box and the rotate rings' axes. */
export interface Placement {
  /** Resize: the box in the gizmo's frame, relative to the gizmo position. */
  box?: { min: Vec3; max: Vec3 };
  /** Rotate: the axis of each ring in the gizmo's frame. */
  ringAxes?: [Vec3, Vec3, Vec3];
}

function overlayMaterial(color: number): THREE.MeshBasicMaterial {
  return new THREE.MeshBasicMaterial({ color, depthTest: false, depthWrite: false, transparent: true, opacity: 0.95, toneMapped: false });
}

export class Gizmo {
  /** Add this to the scene. It sits at the anchor with the frame's orientation. */
  readonly root = new THREE.Group();
  /** Arrows and rings, scaled to the screen size. */
  private readonly scaled = new THREE.Group();
  private readonly pickerMaterial = new THREE.MeshBasicMaterial({ visible: false, side: THREE.DoubleSide });
  private parts: Part[] = [];
  private extras: THREE.Mesh<THREE.BufferGeometry, THREE.MeshBasicMaterial>[] = [];
  private kind: EditKind | null = null;
  private axes = '';
  private hovered: Handle | null = null;
  private active: Handle | null = null;

  constructor() {
    this.root.name = 'gizmo';
    this.root.add(this.scaled);
    this.root.visible = false;
  }

  get visible(): boolean {
    return this.root.visible;
  }

  /** Builds the handles of a kind for the allowed axes (nothing happens when they are already built). */
  setLayout(kind: EditKind, axes: [boolean, boolean, boolean]): void {
    const key = axes.map((a) => (a ? 1 : 0)).join('');
    if (kind === this.kind && key === this.axes) return;
    this.clear();
    this.kind = kind;
    this.axes = key;
    for (const axis of [0, 1, 2] as Axis[]) {
      if (!axes[axis]) continue;
      if (kind === 'move' || kind === 'pivot') this.addArrow(axis);
      else if (kind === 'rotate') this.addRing(axis);
      else {
        this.addBoxHandle(axis, 1);
        this.addBoxHandle(axis, -1);
      }
    }
    if (kind === 'pivot') {
      const dot = new THREE.Mesh(new THREE.SphereGeometry(0.075, 16, 12), overlayMaterial(PIVOT_COLOR));
      dot.renderOrder = 1001;
      this.scaled.add(dot);
      this.extras.push(dot);
    }
    this.paint();
  }

  private addArrow(axis: Axis): void {
    const holder = new THREE.Group();
    holder.quaternion.setFromUnitVectors(UP, UNIT[axis]);
    const color = AXIS_COLORS[axis];
    const shaft = new THREE.Mesh(new THREE.CylinderGeometry(0.02, 0.02, 0.74, 8), overlayMaterial(color));
    shaft.position.y = 0.16 + 0.37;
    const head = new THREE.Mesh(new THREE.ConeGeometry(0.07, 0.22, 16), overlayMaterial(color));
    head.position.y = 0.9 + 0.11;
    const picker = new THREE.Mesh(new THREE.CylinderGeometry(0.1, 0.1, 1.04, 8), this.pickerMaterial);
    picker.position.y = 0.08 + 0.52;
    for (const m of [shaft, head]) m.renderOrder = 1000;
    holder.add(shaft, head, picker);
    this.scaled.add(holder);
    this.register({ kind: this.kind!, axis, side: 1 }, color, [shaft, head], picker, holder);
  }

  private addRing(axis: Axis): void {
    const holder = new THREE.Group();
    const color = AXIS_COLORS[axis];
    const ring = new THREE.Mesh(new THREE.TorusGeometry(0.9, 0.016, 6, 72), overlayMaterial(color));
    ring.renderOrder = 1000;
    const picker = new THREE.Mesh(new THREE.TorusGeometry(0.9, 0.085, 6, 48), this.pickerMaterial);
    holder.add(ring, picker);
    this.scaled.add(holder);
    this.register({ kind: 'rotate', axis, side: 1 }, color, [ring], picker, holder);
  }

  private addBoxHandle(axis: Axis, side: Side): void {
    const holder = new THREE.Group();
    const color = AXIS_COLORS[axis];
    const box = new THREE.Mesh(new THREE.BoxGeometry(0.13, 0.13, 0.13), overlayMaterial(color));
    box.renderOrder = 1000;
    const picker = new THREE.Mesh(new THREE.BoxGeometry(0.28, 0.28, 0.28), this.pickerMaterial);
    holder.add(box, picker);
    this.root.add(holder);
    this.register({ kind: 'resize', axis, side }, color, [box], picker, holder);
  }

  private register(handle: Handle, color: number, visuals: Part['visuals'], picker: THREE.Mesh, holder: THREE.Object3D): void {
    picker.userData.handle = handle;
    this.parts.push({ handle, color, visuals, picker, holder });
  }

  /**
   * Shows the gizmo at a world position with the orientation of its frame;
   * unit is the world size of one gizmo unit (from the screen size).
   */
  place(position: THREE.Vector3, quaternion: THREE.Quaternion, unit: number, extra: Placement = {}): void {
    this.root.visible = this.parts.length > 0;
    this.root.position.copy(position);
    this.root.quaternion.copy(quaternion);
    this.scaled.scale.setScalar(unit);
    for (const p of this.parts) {
      const { axis, side } = p.handle;
      if (p.handle.kind === 'resize' && extra.box) {
        const { min, max } = extra.box;
        const at = new THREE.Vector3((min[0] + max[0]) / 2, (min[1] + max[1]) / 2, (min[2] + max[2]) / 2);
        at.setComponent(axis, side > 0 ? max[axis] + RESIZE_GAP * unit : min[axis] - RESIZE_GAP * unit);
        p.holder.position.copy(at);
        p.holder.scale.setScalar(unit);
      } else if (p.handle.kind === 'rotate' && extra.ringAxes) {
        const a = extra.ringAxes[axis];
        p.holder.quaternion.setFromUnitVectors(Z, new THREE.Vector3(a[0], a[1], a[2]).normalize());
      }
    }
    this.root.updateMatrixWorld(true);
  }

  hide(): void {
    this.root.visible = false;
    this.hovered = null;
  }

  /** The handle under a ray, or null. */
  pick(raycaster: THREE.Raycaster): Handle | null {
    if (!this.root.visible) return null;
    const hits = raycaster.intersectObjects(
      this.parts.map((p) => p.picker),
      false,
    );
    return hits.length > 0 ? (hits[0].object.userData.handle as Handle) : null;
  }

  /** Highlights the handle under the pointer. Returns whether that changed. */
  setHover(h: Handle | null): boolean {
    if (sameHandle(h, this.hovered)) return false;
    this.hovered = h;
    this.paint();
    return true;
  }

  /** Highlights the handle being dragged (null when the drag ends). */
  setActive(h: Handle | null): void {
    this.active = h;
    this.paint();
  }

  private paint(): void {
    for (const p of this.parts) {
      const lit = sameHandle(p.handle, this.active) || (!this.active && sameHandle(p.handle, this.hovered));
      for (const v of p.visuals) v.material.color.set(lit ? ACTIVE_COLOR : p.color);
    }
  }

  private clear(): void {
    for (const p of this.parts) {
      p.holder.removeFromParent();
      for (const v of p.visuals) {
        v.geometry.dispose();
        v.material.dispose();
      }
      p.picker.geometry.dispose();
    }
    for (const m of this.extras) {
      m.removeFromParent();
      m.geometry.dispose();
      m.material.dispose();
    }
    this.parts = [];
    this.extras = [];
    this.kind = null;
    this.axes = '';
    this.hovered = null;
  }

  dispose(): void {
    this.clear();
    this.pickerMaterial.dispose();
  }
}

/** Whether two handles are the same (null equals null). */
export function sameHandle(a: Handle | null, b: Handle | null): boolean {
  if (!a || !b) return a === b;
  return a.kind === b.kind && a.axis === b.axis && a.side === b.side;
}
