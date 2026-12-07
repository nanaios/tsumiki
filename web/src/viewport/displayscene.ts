// The display tab's 3D preview (block and item models): where the game draws
// the model in each display slot, the camera that shows it, and plain
// stand-ins for what is around it (a player, an item frame, inventory
// slots, the ground, a shelf board). No game textures are used.
//
// slotMatrix follows the game's renderers (doc/decisions.md, "見え方"): the
// model is centered on (8,8,8), turned, scaled and moved by the slot's
// transform (left hands mirrored), and placed like the item-in-hand, head,
// item frame, dropped item and inventory renderers do. Units are pixels
// (16 = one block), Y up; the player stands on y = 0 facing south (+Z), and
// the first-person eye is at the origin looking north (-Z), as the game's
// hand camera does. The shelf is approximate (its renderer is not modeled).

import * as THREE from 'three';
import { isLeftHand } from '../lib/display';
import type { DisplaySlot, DisplayTransform, Vec3 } from '../lib/types';
import { DEG } from './math';

const T = (x: number, y: number, z: number) => new THREE.Matrix4().makeTranslation(x, y, z);
const S = (x: number, y = x, z = x) => new THREE.Matrix4().makeScale(x, y, z);
const Rx = (deg: number) => new THREE.Matrix4().makeRotationX(deg * DEG);
const Ry = (deg: number) => new THREE.Matrix4().makeRotationY(deg * DEG);

/** The arm of a player holding an item is raised by 18° (the game's item pose). */
export const ARM_HOLD_DEG = -18;

/** The game's first-person hand camera: a vertical field of view of 70° on a 16:9 screen. */
export const HAND_FOV = 70;
const GAME_ASPECT = 16 / 9;

/**
 * A slot's transform as the game applies it to the model: centered on
 * (8,8,8), scaled, turned (R = Rx·Ry·Rz) and moved. Left hands are mirrored
 * (translation x and the turns around Y and Z change sign).
 */
export function slotTransform(slot: DisplaySlot, t: DisplayTransform): THREE.Matrix4 {
  const k = isLeftHand(slot) ? -1 : 1;
  const [rx, ry, rz] = t.rotation;
  const rot = new THREE.Matrix4().makeRotationFromEuler(new THREE.Euler(rx * DEG, k * ry * DEG, k * rz * DEG, 'XYZ'));
  return T(k * t.translation[0], t.translation[1], t.translation[2])
    .multiply(rot)
    .multiply(S(t.scale[0], t.scale[1], t.scale[2]))
    .multiply(T(-8, -8, -8));
}

/** The player's model space (Y down, origin at the neck) in the scene: standing on y = 0, facing +Z. */
function playerSpace(): THREE.Matrix4 {
  return T(0, 24, 0).multiply(S(1, -1, -1));
}

/** The world matrix of the model in a slot: the place the game puts it times the slot's transform. */
export function slotMatrix(slot: DisplaySlot, t: DisplayTransform): THREE.Matrix4 {
  const d = slotTransform(slot, t);
  switch (slot) {
    case 'thirdperson_righthand':
    case 'thirdperson_lefthand': {
      // The arm's pivot and pose, then the item-in-hand layer's turn and offset.
      const k = slot === 'thirdperson_lefthand' ? -1 : 1;
      return playerSpace()
        .multiply(T(-5 * k, 2, 0))
        .multiply(Rx(ARM_HOLD_DEG))
        .multiply(Rx(-90))
        .multiply(Ry(180))
        .multiply(T(k, 2, -10))
        .multiply(d);
    }
    case 'firstperson_righthand':
      return T(8.96, -8.32, -11.52).multiply(d);
    case 'firstperson_lefthand':
      return T(-8.96, -8.32, -11.52).multiply(d);
    case 'head':
      // Centered on the head, 0.625 of a block, turned to face where the player looks.
      return T(0, 28, 0).multiply(Ry(180)).multiply(S(0.625)).multiply(d);
    case 'gui':
      // A 16x16 slot around the origin, seen from the south.
      return d;
    case 'ground':
      // A dropped item floats 0.1 block (the middle of its bobbing) plus a quarter of its height.
      return T(0, 1.6 + 4 * t.scale[1], 0).multiply(d);
    case 'fixed':
      // In front of the frame's back plate, at half size; the frame turns it to face out.
      return Ry(180).multiply(T(0, 0, 7)).multiply(S(0.5)).multiply(d);
    case 'on_shelf':
      return d;
  }
}

/** How the camera shows a slot. */
export interface SlotView {
  /** The game's first-person hand camera (eye at the origin, looking north). */
  firstPerson: boolean;
  target: Vec3;
  /** From the target to the camera (any length). */
  dir: Vec3;
  /** The radius around the target that fits on screen. */
  radius: number;
  ortho: boolean;
  /** The mouse does not move the camera (the game's fixed views). */
  locked: boolean;
}

/** The camera of a slot. */
export function slotView(slot: DisplaySlot): SlotView {
  const v = (target: Vec3, dir: Vec3, radius: number, extra: Partial<SlotView> = {}): SlotView => ({
    firstPerson: false,
    target,
    dir,
    radius,
    ortho: false,
    locked: false,
    ...extra,
  });
  switch (slot) {
    case 'thirdperson_righthand':
      return v([-5, 15, 4], [-0.7, 0.35, 1], 15);
    case 'thirdperson_lefthand':
      return v([5, 15, 4], [0.7, 0.35, 1], 15);
    case 'firstperson_righthand':
    case 'firstperson_lefthand':
      return v([0, 0, -16], [0, 0, 1], 0, { firstPerson: true, locked: true });
    case 'head':
      return v([0, 28, 0], [0.6, 0.3, 1], 9);
    case 'gui':
      return v([0, 0, 0], [0, 0, 1], 9, { ortho: true, locked: true });
    case 'ground':
      return v([0, 4, 0], [0.6, 0.5, 1], 10);
    case 'fixed':
      return v([0, 0, -7], [0.35, 0.2, 1], 8);
    case 'on_shelf':
      return v([0, -2, 0], [0.35, 0.25, 1], 10);
  }
}

/**
 * The vertical field of view for the first-person camera on a view of this
 * aspect: the game's 70° on a 16:9 screen, widened on narrower views so the
 * width the game shows still fits (the hand is near the right edge).
 */
export function firstPersonFov(aspect: number): number {
  const a = Math.max(aspect, 0.1);
  if (a >= GAME_ASPECT) return HAND_FOV;
  const halfWidth = Math.tan((HAND_FOV / 2) * DEG) * GAME_ASPECT;
  return (2 * Math.atan(halfWidth / a)) / DEG;
}

/** A box between two corners. */
function box(min: Vec3, max: Vec3, material: THREE.Material): THREE.Mesh {
  const g = new THREE.BoxGeometry(max[0] - min[0], max[1] - min[1], max[2] - min[2]);
  const m = new THREE.Mesh(g, material);
  m.position.set((min[0] + max[0]) / 2, (min[1] + max[1]) / 2, (min[2] + max[2]) / 2);
  m.raycast = () => {};
  return m;
}

/** The stand-ins around the model for one slot. */
export class DisplayScene {
  readonly root = new THREE.Group();
  private readonly mats = {
    head: new THREE.MeshLambertMaterial({ color: 0x8d95a8 }),
    body: new THREE.MeshLambertMaterial({ color: 0x6c7487 }),
    arm: new THREE.MeshLambertMaterial({ color: 0x7b8396 }),
    leg: new THREE.MeshLambertMaterial({ color: 0x585f6e }),
    frame: new THREE.MeshLambertMaterial({ color: 0x8a6a45 }),
    plate: new THREE.MeshLambertMaterial({ color: 0xa5845a }),
    ground: new THREE.MeshLambertMaterial({ color: 0x5f7f3e }),
    shelf: new THREE.MeshLambertMaterial({ color: 0x9a7650 }),
    panel: new THREE.MeshBasicMaterial({ color: 0xc6c6c6 }),
    slot: new THREE.MeshBasicMaterial({ color: 0x8b8b8b }),
  };

  constructor() {
    this.root.name = 'display-scene';
  }

  /** Builds the stand-ins of a slot. */
  show(slot: DisplaySlot): void {
    this.clear();
    const m = this.mats;
    switch (slot) {
      case 'thirdperson_righthand':
      case 'thirdperson_lefthand':
      case 'head':
        this.player(slot === 'thirdperson_righthand' ? 'right' : slot === 'thirdperson_lefthand' ? 'left' : null);
        break;
      case 'gui': {
        // Inventory slots (16x16, 18 apart) on the inventory's gray, behind the item.
        this.add(box([-29, -29, -17], [29, 29, -16], m.panel));
        for (let i = -1; i <= 1; i++) for (let j = -1; j <= 1; j++) this.add(box([i * 18 - 8, j * 18 - 8, -16], [i * 18 + 8, j * 18 + 8, -15.9], m.slot));
        break;
      }
      case 'ground':
        this.add(box([-24, -1, -24], [24, 0, 24], m.ground));
        break;
      case 'fixed':
        // The item frame's back plate and border (on a wall to the north, facing south).
        this.add(box([-5, -5, -8], [5, 5, -7.5], m.plate));
        this.add(box([-6, -6, -8], [6, -5, -7], m.frame));
        this.add(box([-6, 5, -8], [6, 6, -7], m.frame));
        this.add(box([-6, -5, -8], [-5, 5, -7], m.frame));
        this.add(box([5, -5, -8], [6, 5, -7], m.frame));
        break;
      case 'on_shelf':
        this.add(box([-8, -9, -4], [8, -8, 4], m.shelf));
        break;
    }
  }

  /** A player standing on y = 0, facing +Z; `holding` raises that arm. */
  private player(holding: 'right' | 'left' | null): void {
    const m = this.mats;
    this.add(box([-4, 24, -4], [4, 32, 4], m.head));
    this.add(box([-4, 12, -2], [4, 24, 2], m.body));
    this.add(box([-4, 0, -2], [0, 12, 2], m.leg));
    this.add(box([0, 0, -2], [4, 12, 2], m.leg));
    // The right arm is on the west side (-X) of a player facing south.
    for (const side of ['right', 'left'] as const) {
      const k = side === 'right' ? -1 : 1;
      const pivot = new THREE.Group();
      pivot.position.set(5 * k, 22, 0);
      if (holding === side) pivot.rotation.x = ARM_HOLD_DEG * DEG;
      pivot.add(box(k < 0 ? [-3, -10, -2] : [-1, -10, -2], k < 0 ? [1, 2, 2] : [3, 2, 2], m.arm));
      this.add(pivot);
    }
  }

  private add(o: THREE.Object3D): void {
    this.root.add(o);
  }

  private clear(): void {
    this.root.traverse((o) => {
      if (o instanceof THREE.Mesh) o.geometry.dispose();
    });
    this.root.clear();
  }

  dispose(): void {
    this.clear();
    for (const m of Object.values(this.mats)) m.dispose();
  }
}
