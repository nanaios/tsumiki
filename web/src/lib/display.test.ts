import { describe, expect, it } from 'vitest';
import { displayValueError, IDENTITY, otherHand, parentName, presetSlots, resolveDisplay, withComponent } from './display';
import type { DisplayTransform } from './types';

const gui: DisplayTransform = { rotation: [30, 225, 0], translation: [0, 0, 0], scale: [0.625, 0.625, 0.625] };

describe('resolveDisplay', () => {
  it("takes unset slots from Tsumiki's default parent, block/block", () => {
    const r = resolveDisplay({});
    expect(r.parent).toBe('minecraft:block/block');
    expect(r.known).toBe(true);
    expect(r.slots.gui).toEqual({ transform: gui, source: 'parent' });
    // block/block sets no third-person left hand: the game uses its right hand (and mirrors it).
    expect(r.slots.thirdperson_lefthand.transform).toEqual(r.slots.thirdperson_righthand.transform);
    expect(r.slots.thirdperson_lefthand.source).toBe('parent');
    expect(r.slots.firstperson_lefthand.transform.rotation).toEqual([0, 225, 0]);
    expect(r.slots.head).toEqual({ transform: IDENTITY, source: 'none' });
    expect(r.slots.on_shelf.source).toBe('none');
  });

  it("uses the model's slots, and its right hand for an unset left hand", () => {
    const hand: DisplayTransform = { rotation: [0, 90, 0], translation: [1, 2, 3], scale: [0.5, 0.5, 0.5] };
    const r = resolveDisplay({ display: { gui: IDENTITY, thirdperson_righthand: hand } });
    expect(r.slots.gui).toEqual({ transform: IDENTITY, source: 'model' });
    expect(r.slots.thirdperson_righthand.source).toBe('model');
    expect(r.slots.thirdperson_lefthand).toEqual({ transform: hand, source: 'right' });
    // The first-person hands still come from the parent.
    expect(r.slots.firstperson_lefthand.source).toBe('parent');
  });

  it("follows Minecraft's parents, and knows when it cannot", () => {
    const tool = resolveDisplay({ parent_model: 'item/handheld' });
    expect(tool.parent).toBe('minecraft:item/handheld');
    expect(tool.slots.thirdperson_righthand.transform.rotation).toEqual([0, -90, 55]);
    expect(tool.slots.ground.transform.translation).toEqual([0, 2, 0]); // from item/generated
    expect(tool.slots.gui.source).toBe('none');
    expect(resolveDisplay({ parent_model: 'minecraft:block/cube_all' }).slots.gui.transform).toEqual(gui);
    const mod = resolveDisplay({ parent_model: 'mymod:item/base' });
    expect(mod.known).toBe(false);
    expect(mod.slots.gui).toEqual({ transform: IDENTITY, source: 'none' });
    expect(parentName('  ')).toBe('minecraft:block/block');
  });
});

describe('presets and values', () => {
  it('writes every slot but the shelf', () => {
    const block = presetSlots('block');
    expect(block.map(([s]) => s)).not.toContain('on_shelf');
    expect(block).toHaveLength(8);
    expect(Object.fromEntries(block).gui).toEqual(gui);
    const item = Object.fromEntries(presetSlots('item'));
    expect(item.gui).toEqual(IDENTITY);
    expect(item.firstperson_lefthand).toEqual(item.firstperson_righthand);
  });

  it('checks the ranges the game clamps to', () => {
    expect(displayValueError('translation', 80)).toBeNull();
    expect(displayValueError('translation', -80.5)).toBe('translation');
    expect(displayValueError('scale', -4)).toBeNull();
    expect(displayValueError('scale', 4.01)).toBe('scale');
    expect(displayValueError('rotation', 720)).toBeNull();
  });

  it('replaces one component without changing the input', () => {
    const t = withComponent(gui, 'scale', 1, 2);
    expect(t.scale).toEqual([0.625, 2, 0.625]);
    expect(gui.scale).toEqual([0.625, 0.625, 0.625]);
    expect(otherHand('firstperson_lefthand')).toBe('firstperson_righthand');
    expect(otherHand('gui')).toBeNull();
  });
});
