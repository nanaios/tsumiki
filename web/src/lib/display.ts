// Display settings of block and item models: the "display" object of
// Minecraft's model JSON, set with the set_display op (doc/contract.md §3).
// Pure functions (display.test.ts):
//   - resolveDisplay: the transform the game uses in every slot. A slot the
//     model does not set comes from its parent model (Minecraft's parents
//     are known here); an unset left-hand slot takes the right-hand slot of
//     the same model first, as the game reads the JSON;
//   - presets: Minecraft's block, item and tool parents written out;
//   - range checks of the values (Minecraft clamps them).
// The 3D preview of the slots is in viewport/displayscene.ts.

import { DISPLAY_SLOTS, type DisplaySlot, type DisplayTransform, type Doc, type Vec3 } from './types';

/** No turn, no move, scale 1: a slot without values. */
export const IDENTITY: DisplayTransform = { rotation: [0, 0, 0], translation: [0, 0, 0], scale: [1, 1, 1] };

/** Minecraft clamps translations to ±80 pixels and scales to ±4. */
export const MAX_TRANSLATION = 80;
export const MAX_SCALE = 4;

/** The parent Tsumiki's export writes when the model sets none. */
export const DEFAULT_PARENT = 'minecraft:block/block';

type SlotTable = Partial<Record<DisplaySlot, DisplayTransform>>;

function tr(rotation: Vec3, translation: Vec3, scale: number): DisplayTransform {
  return { rotation, translation, scale: [scale, scale, scale] };
}

/** What Minecraft's parent models set (their JSON), and their own parents. */
const KNOWN_PARENTS: Record<string, { parent?: string; display: SlotTable }> = {
  'minecraft:block/block': {
    display: {
      gui: tr([30, 225, 0], [0, 0, 0], 0.625),
      ground: tr([0, 0, 0], [0, 3, 0], 0.25),
      fixed: tr([0, 0, 0], [0, 0, 0], 0.5),
      thirdperson_righthand: tr([75, 45, 0], [0, 2.5, 0], 0.375),
      firstperson_righthand: tr([0, 45, 0], [0, 0, 0], 0.4),
      firstperson_lefthand: tr([0, 225, 0], [0, 0, 0], 0.4),
    },
  },
  'minecraft:item/generated': {
    display: {
      ground: tr([0, 0, 0], [0, 2, 0], 0.5),
      head: tr([0, 180, 0], [0, 13, 7], 1),
      thirdperson_righthand: tr([0, 0, 0], [0, 3, 1], 0.55),
      firstperson_righthand: tr([0, -90, 25], [1.13, 3.2, 1.13], 0.68),
      fixed: tr([0, 180, 0], [0, 0, 0], 1),
    },
  },
  'minecraft:item/handheld': {
    parent: 'minecraft:item/generated',
    display: {
      thirdperson_righthand: tr([0, -90, 55], [0, 4, 0.5], 0.85),
      thirdperson_lefthand: tr([0, 90, -55], [0, 4, 0.5], 0.85),
      firstperson_righthand: tr([0, -90, 25], [1.13, 3.2, 1.13], 0.68),
      firstperson_lefthand: tr([0, 90, -25], [1.13, 3.2, 1.13], 0.68),
    },
  },
};

/** A parent model name with its namespace ("block/block" -> "minecraft:block/block"; empty = DEFAULT_PARENT). */
export function parentName(parent: string | undefined): string {
  const p = (parent ?? '').trim();
  if (!p) return DEFAULT_PARENT;
  return p.includes(':') ? p : `minecraft:${p}`;
}

/**
 * The known model whose display a parent gives: itself, or for other
 * Minecraft models the parent most of them build on (block/block for
 * blocks, item/generated for items). null = unknown (a mod's model).
 */
function knownParent(name: string): string | null {
  if (KNOWN_PARENTS[name]) return name;
  if (name.startsWith('minecraft:block/')) return 'minecraft:block/block';
  if (name.startsWith('minecraft:item/')) return 'minecraft:item/generated';
  return null;
}

/** A model's own slots as the game reads its JSON: an unset left hand takes the right hand. */
function ownSlots(display: SlotTable): SlotTable {
  const out: SlotTable = { ...display };
  out.thirdperson_lefthand ??= display.thirdperson_righthand;
  out.firstperson_lefthand ??= display.firstperson_righthand;
  return out;
}

/** Where a slot's transform comes from. */
export type SlotSource = 'model' | 'right' | 'parent' | 'none';

export interface ResolvedSlot {
  transform: DisplayTransform;
  source: SlotSource;
}

export interface ResolvedDisplay {
  slots: Record<DisplaySlot, ResolvedSlot>;
  /** The parent model (with its namespace). */
  parent: string;
  /** Whether the parent's values are known (else unset slots show the identity). */
  known: boolean;
}

/** The transform the game uses in every slot of a block or item model. */
export function resolveDisplay(doc: Pick<Doc, 'display' | 'parent_model'>): ResolvedDisplay {
  const parent = parentName(doc.parent_model);
  const known = knownParent(parent);
  const own = doc.display ?? {};
  const chain: SlotTable[] = [];
  for (let p: string | undefined = known ?? undefined; p; p = KNOWN_PARENTS[p]?.parent) chain.push(ownSlots(KNOWN_PARENTS[p].display));
  const mine = ownSlots(own);
  const slots = {} as Record<DisplaySlot, ResolvedSlot>;
  for (const s of DISPLAY_SLOTS) {
    const fromParent = chain.find((t) => t[s])?.[s];
    if (own[s]) slots[s] = { transform: own[s], source: 'model' };
    else if (mine[s]) slots[s] = { transform: mine[s], source: 'right' };
    else if (fromParent) slots[s] = { transform: fromParent, source: 'parent' };
    else slots[s] = { transform: IDENTITY, source: 'none' };
  }
  return { slots, parent, known: known !== null };
}

/** Whether a slot is a left hand (the game mirrors those). */
export function isLeftHand(slot: DisplaySlot): boolean {
  return slot === 'thirdperson_lefthand' || slot === 'firstperson_lefthand';
}

/** The right hand of a left-hand slot (and the left hand of a right-hand one), or null. */
export function otherHand(slot: DisplaySlot): DisplaySlot | null {
  switch (slot) {
    case 'thirdperson_righthand':
      return 'thirdperson_lefthand';
    case 'thirdperson_lefthand':
      return 'thirdperson_righthand';
    case 'firstperson_righthand':
      return 'firstperson_lefthand';
    case 'firstperson_lefthand':
      return 'firstperson_righthand';
  }
  return null;
}

/** The presets: Minecraft's parents for blocks, flat items and tools. */
export type PresetId = 'block' | 'item' | 'handheld';
export const PRESETS: { id: PresetId; parent: string }[] = [
  { id: 'block', parent: 'minecraft:block/block' },
  { id: 'item', parent: 'minecraft:item/generated' },
  { id: 'handheld', parent: 'minecraft:item/handheld' },
];

/**
 * The slots a preset writes: every slot but on_shelf with the values the
 * preset's parent gives (on_shelf is left as it is: Minecraft's values for
 * it are not known here).
 */
export function presetSlots(id: PresetId): [DisplaySlot, DisplayTransform][] {
  const p = PRESETS.find((x) => x.id === id);
  if (!p) return [];
  const r = resolveDisplay({ parent_model: p.parent });
  return DISPLAY_SLOTS.filter((s) => s !== 'on_shelf').map((s) => [s, r.slots[s].transform]);
}

/** Why a value cannot be used for a field (null = fine). Rotations take any finite angle. */
export function displayValueError(field: keyof DisplayTransform, v: number): 'translation' | 'scale' | null {
  if (field === 'translation' && Math.abs(v) > MAX_TRANSLATION) return 'translation';
  if (field === 'scale' && Math.abs(v) > MAX_SCALE) return 'scale';
  return null;
}

/** A transform with one component of one field replaced. */
export function withComponent(t: DisplayTransform, field: keyof DisplayTransform, axis: number, v: number): DisplayTransform {
  const out: DisplayTransform = { rotation: [...t.rotation], translation: [...t.translation], scale: [...t.scale] };
  out[field][axis] = v;
  return out;
}
