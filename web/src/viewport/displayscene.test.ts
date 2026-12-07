import * as THREE from 'three';
import { describe, expect, it } from 'vitest';
import { IDENTITY, resolveDisplay } from '../lib/display';
import type { DisplayTransform, Vec3 } from '../lib/types';
import { DisplayScene, firstPersonFov, HAND_FOV, slotMatrix, slotTransform, slotView } from './displayscene';
import { DEG } from './math';

/** A model point (pixels) where a matrix puts it. */
function at(m: THREE.Matrix4, p: Vec3): Vec3 {
  const v = new THREE.Vector3(...p).applyMatrix4(m);
  return [v.x, v.y, v.z];
}

function expectVec(v: Vec3, want: Vec3, digits = 6): void {
  for (let k = 0; k < 3; k++) expect(v[k]).toBeCloseTo(want[k], digits);
}

const blockDefaults = resolveDisplay({}).slots;

describe('slotTransform', () => {
  it('centers the model, then scales, turns and moves it', () => {
    expectVec(at(slotTransform('gui', IDENTITY), [8, 8, 8]), [0, 0, 0]);
    const t: DisplayTransform = { rotation: [0, 90, 0], translation: [1, 2, 3], scale: [2, 2, 2] };
    // The east face center (16,8,8): 8 px east of the center, doubled, turned 90° around Y (east -> north), moved.
    expectVec(at(slotTransform('gui', t), [16, 8, 8]), [1, 2, 3 - 16]);
  });

  it('mirrors left hands as the game does', () => {
    const t: DisplayTransform = { rotation: [0, 90, 0], translation: [5, 0, 0], scale: [1, 1, 1] };
    expectVec(at(slotTransform('thirdperson_righthand', t), [8, 8, 8]), [5, 0, 0]);
    expectVec(at(slotTransform('thirdperson_lefthand', t), [8, 8, 8]), [-5, 0, 0]);
    // The east face turns north in the right hand and south in the left hand.
    expectVec(at(slotTransform('thirdperson_righthand', t), [16, 8, 8]), [5, 0, -8]);
    expectVec(at(slotTransform('thirdperson_lefthand', t), [16, 8, 8]), [-5, 0, 8]);
  });
});

describe('slotMatrix', () => {
  it('shows the inventory icon of a block from the south, top and two sides in view', () => {
    const m = slotMatrix('gui', blockDefaults.gui.transform);
    expectVec(at(m, [8, 8, 8]), [0, 0, 0]);
    const toward = (p: Vec3) => at(m, p)[2];
    expect(toward([8, 16, 8])).toBeGreaterThan(0); // the top face comes toward the viewer
    expect(toward([8, 8, 0])).toBeGreaterThan(0); // the north face is seen (on the right)
    expect(at(m, [8, 8, 0])[0]).toBeGreaterThan(0);
    expect(toward([16, 8, 8])).toBeGreaterThan(0); // and the east face (on the left)
    expect(toward([8, 8, 16])).toBeLessThan(0);
    // A block is 0.625 of the 16 px slot.
    const width = Math.hypot(...(at(m, [0, 0, 0]).map((v, k) => v - at(m, [16, 0, 0])[k]) as Vec3));
    expect(width).toBeCloseTo(10, 6);
  });

  it('puts first-person items at the lower right (left) of the eye', () => {
    expectVec(at(slotMatrix('firstperson_righthand', IDENTITY), [8, 8, 8]), [8.96, -8.32, -11.52]);
    expectVec(at(slotMatrix('firstperson_lefthand', IDENTITY), [8, 8, 8]), [-8.96, -8.32, -11.52]);
  });

  it('puts head items around the head, their north side forward', () => {
    const m = slotMatrix('head', IDENTITY);
    expectVec(at(m, [8, 8, 8]), [0, 28, 0]);
    expectVec(at(m, [8, 8, 0]), [0, 28, 5]); // the player faces +Z
    expectVec(at(m, [8, 16, 8]), [0, 33, 0]);
  });

  it('puts items in the frame at half size, turned to face out', () => {
    const m = slotMatrix('fixed', IDENTITY);
    expectVec(at(m, [8, 8, 8]), [0, 0, -7]);
    expectVec(at(m, [8, 8, 0]), [0, 0, -3]); // the north side faces the room (+Z)
  });

  it('floats dropped items above the ground', () => {
    const t = blockDefaults.ground.transform;
    expectVec(at(slotMatrix('ground', t), [8, 8, 8]), [0, 1.6 + 4 * 0.25 + 3, 0]);
  });

  it('holds third-person items in front of the hand', () => {
    const right = at(slotMatrix('thirdperson_righthand', blockDefaults.thirdperson_righthand.transform), [8, 8, 8]);
    const left = at(slotMatrix('thirdperson_lefthand', blockDefaults.thirdperson_lefthand.transform), [8, 8, 8]);
    // The right hand is on the west side (-X) of a player facing south (+Z), at hip height.
    expect(right[0]).toBeLessThan(-3);
    expect(right[1]).toBeGreaterThan(8);
    expect(right[1]).toBeLessThan(18);
    expect(right[2]).toBeGreaterThan(2);
    expectVec(left, [-right[0], right[1], right[2]]);
  });
});

describe('cameras and stand-ins', () => {
  it('keeps the width of the game screen in first person', () => {
    expect(firstPersonFov(16 / 9)).toBe(HAND_FOV);
    expect(firstPersonFov(2.5)).toBe(HAND_FOV);
    const fov = firstPersonFov(1);
    expect(Math.tan((fov / 2) * DEG)).toBeCloseTo(Math.tan((HAND_FOV / 2) * DEG) * (16 / 9), 9);
    expect(slotView('firstperson_righthand')).toMatchObject({ firstPerson: true, locked: true });
    expect(slotView('gui')).toMatchObject({ ortho: true, locked: true });
    expect(slotView('ground').locked).toBe(false);
  });

  it('builds the stand-ins of every slot', () => {
    const s = new DisplayScene();
    s.show('thirdperson_righthand');
    expect(s.root.children.length).toBe(6); // head, body, two legs, two arms
    s.show('gui');
    expect(s.root.children.length).toBe(10); // the panel and nine slots
    s.show('firstperson_lefthand');
    expect(s.root.children.length).toBe(0);
    s.dispose();
  });
});
