// Typed builders for the edit operations the editor sends to the server
// (contract section 3, MCP help topic "edit.ops"), plus small pure helpers
// that plan them from the current document: which selected parts are
// top-level, where a new part goes, where a dragged part lands.
//
// Builders drop undefined fields, so the JSON matches the strict server
// parser (unknown or misspelled fields are rejected with INVALID_OP).
// Use them with `editor.sendEdit([...ops], label)`.

import { t } from './i18n';
import type { AckMessage, Dir, DisplaySlot, DisplayTransform, Doc, Kind, LockState, Vec3 } from './types';

/**
 * The part of the editor state that code sending edits needs (the `editor`
 * singleton satisfies it; tests pass fakes).
 */
export interface EditTarget {
  readonly doc: Doc | null;
  readonly selection: string[];
  /** Tools that change the model are enabled (connected, model loaded, Claude does not hold the lock). */
  readonly canEdit: boolean;
  readonly lock: LockState;
  sendEdit(ops: unknown[], label: string): Promise<AckMessage>;
  select(ids: string[], how?: 'set' | 'add' | 'toggle'): void;
  notify(text: string, kind?: 'info' | 'error' | 'request'): void;
}

/** Returns editor.canEdit; when false, tells the user why (Claude holds the lock, or not connected). */
export function ensureEditable(ed: EditTarget): boolean {
  if (ed.canEdit) return true;
  ed.notify(t(ed.lock.holder === 'claude' ? 'error.LOCKED_BY_CLAUDE' : 'error.DISCONNECTED'), 'error');
  return false;
}

/** A vector for `set`: null components keep the current value. */
export type VecPatch = [number | null, number | null, number | null];
export type Axis = 'x' | 'y' | 'z';
export const AXES: Axis[] = ['x', 'y', 'z'];

/** Partial face data for per-face models (`set.faces`, `add_cube.faces`). */
export interface FacePatch {
  uv?: [number, number, number, number];
  texture?: string;
  rotation?: number;
  cullface?: string;
  tintindex?: number;
  enabled?: boolean;
}
/** Faces by direction; the key "all" applies to all six. */
export type FacesPatch = Partial<Record<Dir | 'all', FacePatch>>;

export interface AddGroupOp {
  op: 'add_group';
  name: string;
  /** "" = root. */
  parent?: string;
  /** Default: the parent group's origin, or [0,0,0]. */
  origin?: Vec3;
  rotation?: Vec3;
  visible?: boolean;
  /** Position among the siblings; default = append. */
  index?: number;
  /** Alias ("$name") for later ops of the same batch and for the ack. */
  as?: string;
}

export interface AddCubeOp {
  op: 'add_cube';
  name?: string;
  parent?: string;
  from: Vec3;
  size: Vec3;
  origin?: Vec3;
  rotation?: Vec3;
  inflate?: number;
  mirror?: boolean;
  uv_offset?: [number, number];
  faces?: FacesPatch;
  visible?: boolean;
  index?: number;
  as?: string;
}

export interface DeleteOp {
  op: 'delete';
  ids: string[];
}

export interface DuplicateOp {
  op: 'duplicate';
  ids: string[];
  offset?: Vec3;
  parent?: string;
  /** One alias for one id, or an array aligned with ids. */
  as?: string | string[];
}

/** Fields `set` accepts. Groups accept only name, origin, rotation, visible and move. */
export interface SetFields {
  name?: string;
  from?: VecPatch;
  size?: VecPatch;
  origin?: VecPatch;
  rotation?: VecPatch;
  inflate?: number;
  mirror?: boolean;
  uv_offset?: [number, number];
  visible?: boolean;
  faces?: FacesPatch;
  /** Shifts cubes (from and origin) and groups (origin and every descendant). */
  move?: Vec3;
}

export interface SetOp extends SetFields {
  op: 'set';
  ids: string[];
}

export interface ReparentOp {
  op: 'reparent';
  ids: string[];
  /** "" = root. */
  parent: string;
  /**
   * Position in the new parent's child list, counted after the moved parts
   * have been taken out of it. Default = append.
   */
  index?: number;
}

export interface MirrorCopyOp {
  op: 'mirror_copy';
  ids: string[];
  axis?: Axis;
  /** Coordinate of the mirror plane (default 0). */
  center?: number;
  /** Swap left/right name tokens (default true). */
  rename?: boolean;
  as?: string | string[];
}

export interface AutoUVOp {
  op: 'auto_uv';
  ids?: string[];
}

export interface SetModelOp {
  op: 'set_model';
  name?: string;
  texture_size?: [number, number];
  /** Block and item models: the GUI light. */
  gui_light?: 'side' | 'front';
}

/** The display transform of one slot (block and item models), or `reset` to remove it. */
export interface SetDisplayOp {
  op: 'set_display';
  slot: DisplaySlot;
  rotation?: Vec3;
  translation?: Vec3;
  scale?: Vec3;
  reset?: true;
}

export type EditOp =
  | AddGroupOp
  | AddCubeOp
  | DeleteOp
  | DuplicateOp
  | SetOp
  | ReparentOp
  | MirrorCopyOp
  | AutoUVOp
  | SetModelOp
  | SetDisplayOp;

/** Removes undefined fields (the server rejects unknown fields; undefined would be dropped by JSON anyway). */
function compact<T extends object>(o: T): T {
  const out = {} as Record<string, unknown>;
  for (const [k, v] of Object.entries(o)) if (v !== undefined) out[k] = v;
  return out as T;
}

const list = (ids: string | string[]): string[] => (typeof ids === 'string' ? [ids] : [...ids]);

// ---- builders ----------------------------------------------------------------

export function addGroupOp(name: string, opts: Omit<AddGroupOp, 'op' | 'name'> = {}): AddGroupOp {
  return compact({ op: 'add_group', name, ...opts });
}

export function addCubeOp(from: Vec3, size: Vec3, opts: Omit<AddCubeOp, 'op' | 'from' | 'size'> = {}): AddCubeOp {
  return compact({ op: 'add_cube', ...opts, from: [...from], size: [...size] });
}

export function deleteOp(ids: string | string[]): DeleteOp {
  return { op: 'delete', ids: list(ids) };
}

export function duplicateOp(ids: string | string[], opts: Omit<DuplicateOp, 'op' | 'ids'> = {}): DuplicateOp {
  return compact({ op: 'duplicate', ids: list(ids), ...opts });
}

export function setOp(ids: string | string[], fields: SetFields): SetOp {
  return compact({ op: 'set', ids: list(ids), ...fields });
}

export function reparentOp(ids: string | string[], parent: string, index?: number): ReparentOp {
  return compact({ op: 'reparent', ids: list(ids), parent, index });
}

export function mirrorCopyOp(ids: string | string[], opts: Omit<MirrorCopyOp, 'op' | 'ids'> = {}): MirrorCopyOp {
  return compact({ op: 'mirror_copy', ids: list(ids), ...opts });
}

export function autoUVOp(ids?: string[]): AutoUVOp {
  return compact({ op: 'auto_uv', ids: ids ? [...ids] : undefined });
}

export function setModelOp(fields: Omit<SetModelOp, 'op'>): SetModelOp {
  return compact({ op: 'set_model', ...fields });
}

/** Sets all three values of a display slot. */
export function setDisplayOp(slot: DisplaySlot, t: DisplayTransform): SetDisplayOp {
  return { op: 'set_display', slot, rotation: [...t.rotation], translation: [...t.translation], scale: [...t.scale] };
}

/** Removes a display slot (the parent model's value applies again). */
export function resetDisplayOp(slot: DisplaySlot): SetDisplayOp {
  return { op: 'set_display', slot, reset: true };
}

/** A `set` patch that changes one component of a vector field and keeps the others. */
export function vecComponent(axis: number, value: number): VecPatch {
  const v: VecPatch = [null, null, null];
  v[axis] = value;
  return v;
}

/** Aliases for the results of an op over several ids ("$d0", "$d1", ... or one string for one id). */
export function aliasesFor(prefix: string, n: number): string | string[] {
  if (n === 1) return `$${prefix}0`;
  return Array.from({ length: n }, (_, i) => `$${prefix}${i}`);
}

/** Resolves aliases from an ack (`result.aliases`) to IDs, dropping unknown ones. */
export function resolveAliases(aliases: Record<string, string> | undefined, names: string | string[]): string[] {
  if (!aliases) return [];
  return list(names)
    .map((a) => aliases[a])
    .filter((id): id is string => typeof id === 'string' && id !== '');
}

// ---- tree helpers ------------------------------------------------------------

export function isGroup(doc: Doc, id: string): boolean {
  return doc.groups[id] !== undefined;
}

export function isCube(doc: Doc, id: string): boolean {
  return doc.cubes[id] !== undefined;
}

/** Parent group ID of a part ("" for the root or unknown parts). */
export function parentOf(doc: Doc, id: string): string {
  return doc.cubes[id]?.parent ?? doc.groups[id]?.parent ?? '';
}

/** Ordered children of a group ("" = the root list). */
export function childrenOf(doc: Doc, parent: string): string[] {
  if (parent === '') return doc.root;
  return doc.groups[parent]?.children ?? [];
}

/** Whether `id` is `ancestor` or lies inside it. */
export function isWithin(doc: Doc, id: string, ancestor: string): boolean {
  let cur = id;
  for (let guard = 0; cur !== '' && guard < 10000; guard++) {
    if (cur === ancestor) return true;
    cur = parentOf(doc, cur);
  }
  return false;
}

/** All part IDs in outliner order (pre-order). */
export function outlineOrder(doc: Doc): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  const rec = (ids: string[]) => {
    for (const id of ids) {
      if (seen.has(id) || (!doc.groups[id] && !doc.cubes[id])) continue;
      seen.add(id);
      out.push(id);
      const g = doc.groups[id];
      if (g) rec(g.children);
    }
  };
  rec(doc.root);
  return out;
}

/**
 * The parts among ids whose ancestors are not also listed (a group carries
 * its subtree), in outliner order. Unknown IDs are dropped.
 */
export function topLevel(doc: Doc, ids: string[]): string[] {
  const set = new Set(ids);
  if (set.size === 0) return [];
  return outlineOrder(doc).filter((id) => {
    if (!set.has(id)) return false;
    for (let p = parentOf(doc, id), guard = 0; p !== '' && guard < 10000; p = parentOf(doc, p), guard++) {
      if (set.has(p)) return false;
    }
    return true;
  });
}

/** The ancestors of a part, closest first (stops at cycles). */
export function ancestorsOf(doc: Doc, id: string): string[] {
  const out: string[] = [];
  for (let p = parentOf(doc, id); p !== '' && p !== id && !out.includes(p); p = parentOf(doc, p)) out.push(p);
  return out;
}

/** A visible row of the outliner. */
export interface OutlineRow {
  id: string;
  /** 0 for top-level parts. */
  depth: number;
  group: boolean;
  /** A group with at least one existing child. */
  hasChildren: boolean;
  /** A group whose children are shown (false for cubes). */
  open: boolean;
  /** 1-based position among its siblings, and the number of siblings (aria-posinset / aria-setsize). */
  pos: number;
  size: number;
}

/**
 * The outliner rows in order: every part whose ancestors are all expanded
 * (groups are open unless listed in `collapsed`). Dangling IDs and cycles
 * are skipped as in outlineOrder.
 */
export function visibleRows(doc: Doc, collapsed: ReadonlySet<string>): OutlineRow[] {
  const out: OutlineRow[] = [];
  const seen = new Set<string>();
  const exists = (id: string) => doc.groups[id] !== undefined || doc.cubes[id] !== undefined;
  const rec = (ids: string[], depth: number) => {
    const kids: string[] = [];
    for (const id of ids) if (exists(id) && !seen.has(id) && !kids.includes(id)) kids.push(id);
    kids.forEach((id, i) => {
      if (seen.has(id)) return;
      seen.add(id);
      const g = doc.groups[id];
      const open = g !== undefined && !collapsed.has(id);
      out.push({ id, depth, group: g !== undefined, hasChildren: g !== undefined && g.children.some(exists), open, pos: i + 1, size: kids.length });
      if (g && open) rec(g.children, depth + 1);
    });
  };
  rec(doc.root, 0);
  return out;
}

/**
 * The IDs from `from` to `to` inclusive in the order of `order`, starting
 * at `from` (Shift+click ranges keep the anchor first). [to] when `from` is
 * not in the order, [] when `to` is not.
 */
export function rangeBetween(order: string[], from: string, to: string): string[] {
  const j = order.indexOf(to);
  if (j < 0) return [];
  const i = order.indexOf(from);
  if (i < 0) return [to];
  return i <= j ? order.slice(i, j + 1) : order.slice(j, i + 1).reverse();
}

/** A place in the tree: a parent group ("" = root) and an optional index among its children. */
export interface Placement {
  parent: string;
  index?: number;
}

/**
 * Where a new part goes for the current selection: inside the first
 * selected group (appended), right after the first selected cube, or at
 * the end of the root.
 */
export function insertionPoint(doc: Doc, selection: string[]): Placement {
  const first = selection.find((id) => doc.groups[id] || doc.cubes[id]);
  if (!first) return { parent: '' };
  if (doc.groups[first]) return { parent: first };
  const parent = parentOf(doc, first);
  const i = childrenOf(doc, parent).indexOf(first);
  return i >= 0 ? { parent, index: i + 1 } : { parent };
}

/** Where a new part goes for a context-menu target (a group: inside; a cube: after it; null: root). */
export function insertionAt(doc: Doc, target: string | null): Placement {
  return insertionPoint(doc, target ? [target] : []);
}

/**
 * Where a drop lands relative to the target row: before or after it among
 * its siblings, inside it (a group; appended), or first inside it (a group;
 * index 0 — used for the gap right below an expanded group's row).
 */
export type DropPosition = 'before' | 'after' | 'inside' | 'first';

/**
 * Where parts dragged in the outliner land when dropped on `target`
 * (null = the empty area below the rows = end of the root). Returns null
 * when the drop is impossible (onto a dragged part or into its subtree).
 * The index is counted after the dragged parts are taken out (see
 * ReparentOp.index).
 */
export function dropPlacement(doc: Doc, moving: string[], target: string | null, pos: DropPosition): Required<Placement> | null {
  const mv = new Set(moving);
  let parent: string;
  let index: number;
  if (target === null) {
    parent = '';
    index = doc.root.filter((id) => !mv.has(id)).length;
  } else {
    if (mv.has(target)) return null;
    if (!doc.groups[target] && !doc.cubes[target]) return null;
    if (pos === 'inside' || pos === 'first') {
      if (!doc.groups[target]) return null;
      parent = target;
      index = pos === 'first' ? 0 : childrenOf(doc, target).filter((id) => !mv.has(id)).length;
    } else {
      parent = parentOf(doc, target);
      const siblings = childrenOf(doc, parent).filter((id) => !mv.has(id));
      const i = siblings.indexOf(target);
      if (i < 0) return null;
      index = pos === 'before' ? i : i + 1;
    }
  }
  for (const m of moving) {
    if (parent !== '' && isWithin(doc, parent, m)) return null;
  }
  return { parent, index };
}

/**
 * Where a drop lands on an outliner row from the pointer's height on it
 * (0 = top edge, 1 = bottom edge): cubes split in halves; groups take the
 * middle half as "inside", and the lower edge of an open group with
 * children means "first" (the gap above its first child).
 */
export function dropPositionAt(frac: number, group: boolean, openWithChildren: boolean): DropPosition {
  if (!group) return frac < 0.5 ? 'before' : 'after';
  if (frac < 0.25) return 'before';
  if (frac > 0.75) return openWithChildren ? 'first' : 'after';
  return 'inside';
}

/**
 * The reparent ops that move `ids` (in this order) to `place` (an index
 * counted without the moved parts, as dropPlacement returns it). When some
 * of the parts are already children of the target parent, they are first
 * moved to its end and then to the index: with the parts at the end, an
 * index means the same whether the server counts it before or after taking
 * them out. One batch = one undo step.
 */
export function moveOps(doc: Doc, ids: string[], place: Required<Placement>): ReparentOp[] {
  const current = childrenOf(doc, place.parent);
  const mv = new Set(ids);
  const rest = current.filter((id) => !mv.has(id));
  if (place.index >= rest.length) return [reparentOp(ids, place.parent)];
  if (!current.some((id) => mv.has(id))) return [reparentOp(ids, place.parent, place.index)];
  return [reparentOp(ids, place.parent), reparentOp(ids, place.parent, place.index)];
}

/** Whether moving `moving` to `place` would leave the tree as it is (no op needed). */
export function placementUnchanged(doc: Doc, moving: string[], place: Required<Placement>): boolean {
  if (moving.length === 0) return true;
  if (moving.some((id) => parentOf(doc, id) !== place.parent)) return false;
  const current = childrenOf(doc, place.parent);
  const mv = new Set(moving);
  const rest = current.filter((id) => !mv.has(id));
  const result = [...rest.slice(0, place.index), ...moving, ...rest.slice(place.index)];
  return result.length === current.length && result.every((id, i) => id === current[i]);
}

// ---- planning helpers ----------------------------------------------------------

/** Cube rotation angles allowed in block and item models (one axis only). */
export const BLOCK_ANGLES = [-45, -22.5, 0, 22.5, 45];
/** Block and item cubes must stay within this range on every axis. */
export const BLOCK_MIN = -16;
export const BLOCK_MAX = 32;

/** The rotated axis of a block/item cube (null when not rotated). */
export function rotationAxis(rot: Vec3): Axis | null {
  const i = rot.findIndex((v) => v !== 0);
  return i < 0 ? null : AXES[i];
}

/** A rotation vector turning `angle` degrees around one axis. */
export function axisRotation(axis: Axis, angle: number): Vec3 {
  const r: Vec3 = [0, 0, 0];
  r[AXES.indexOf(axis)] = angle;
  return r;
}

/** Checks a block/item cube against the -16..32 range; returns an error message or null. */
export function checkBlockBounds(from: Vec3, size: Vec3): string | null {
  for (let i = 0; i < 3; i++) {
    if (from[i] < BLOCK_MIN || from[i] + size[i] > BLOCK_MAX) {
      return t('prop.err.bounds', { min: BLOCK_MIN, max: BLOCK_MAX });
    }
  }
  return null;
}

/** The part fields the properties panel edits with `set`. */
export type PartField = 'name' | 'from' | 'size' | 'origin' | 'rotation' | 'inflate' | 'mirror' | 'uv_offset' | 'visible';

/**
 * Whether part `id` accepts `field` in a `set` op under the kind rules:
 * groups take only name, origin, rotation and visible; entity cubes cannot
 * rotate; groups of block/item models cannot rotate; inflate is entity-only;
 * mirror and uv_offset exist only in Box UV models.
 */
export function acceptsField(doc: Doc, id: string, field: PartField): boolean {
  const cube = doc.cubes[id] !== undefined;
  if (!cube && doc.groups[id] === undefined) return false;
  const entity = doc.kind === 'entity';
  switch (field) {
    case 'name':
    case 'origin':
    case 'visible':
      return true;
    case 'rotation':
      return cube ? !entity : entity;
    case 'from':
    case 'size':
      return cube;
    case 'inflate':
      return cube && entity;
    case 'mirror':
    case 'uv_offset':
      return cube && doc.uv_mode === 'box';
  }
}

/** The IDs among ids that accept field (see acceptsField), in the given order. */
export function fieldTargets(doc: Doc, ids: string[], field: PartField): string[] {
  return ids.filter((id) => acceptsField(doc, id, field));
}

/**
 * Checks changing one component (axis 0..2) of `from` or `size` of the given
 * cubes to value: sizes must be >= 0 and block/item cubes must stay within
 * -16..32. Returns an error message or null.
 */
export function checkCubeChange(doc: Doc, ids: string[], field: 'from' | 'size', axis: number, value: number): string | null {
  if (!Number.isFinite(value)) return t('prop.err.number');
  if (field === 'size' && value < 0) return t('prop.err.min', { min: 0 });
  if (doc.kind === 'entity') return null;
  for (const id of ids) {
    const c = doc.cubes[id];
    if (!c) continue;
    const from: Vec3 = [c.from[0], c.from[1], c.from[2]];
    const size: Vec3 = [c.size[0], c.size[1], c.size[2]];
    (field === 'from' ? from : size)[axis] = value;
    const err = checkBlockBounds(from, size);
    if (err) return err;
  }
  return null;
}

/**
 * `set` ops changing one component (0 = u, 1 = v) of the Box UV offset of
 * each cube while keeping its other component (one op per cube, because
 * every cube keeps its own other value).
 */
export function uvOffsetOps(doc: Doc, ids: string[], axis: 0 | 1, value: number): SetOp[] {
  const out: SetOp[] = [];
  for (const id of ids) {
    const c = doc.cubes[id];
    if (!c) continue;
    const uv: [number, number] = [c.uv_offset[0], c.uv_offset[1]];
    uv[axis] = value;
    out.push(setOp(id, { uv_offset: uv }));
  }
  return out;
}

/** Largest texture / UV space size. */
export const MAX_TEXTURE_SIZE = 4096;

/** Checks a texture size or UV space: whole numbers 1..4096. Returns an error message or null. */
export function checkTextureSize(w: number, h: number): string | null {
  const ok = (n: number) => Number.isInteger(n) && n >= 1 && n <= MAX_TEXTURE_SIZE;
  return ok(w) && ok(h) ? null : t('new.sizeInvalid');
}

/** Longest model name accepted for new models (model.ValidResourceName). */
export const MAX_MODEL_NAME = 100;

/**
 * Checks the name of a new model: a Minecraft resource name (lowercase
 * a-z, 0-9, "_", "-", "."), at most 100 characters, not "." or "..", and
 * not ending with "." (the model ID would be invalid). Returns an error
 * message or null.
 */
export function checkModelName(name: string): string | null {
  if (name === '' || !/^[a-z0-9_.-]+$/.test(name) || name === '.' || name === '..' || name.endsWith('.')) {
    return t('new.nameInvalid');
  }
  if (name.length > MAX_MODEL_NAME) return t('new.nameLong', { n: MAX_MODEL_NAME });
  return null;
}

/** The editor URL query for a model ID ("?model=entity/wolf"; segments are encoded, slashes kept). */
export function modelHref(id: string): string {
  return `?model=${id.split('/').map(encodeURIComponent).join('/')}`;
}

/**
 * The `add_cube` op for a new cube at `place`: a 4x4x4 cube standing on the
 * parent group's pivot (entity: [0,0,0] at the root; block/item: the
 * middle of the block floor). An empty block or item model starts with a
 * full 16x16x16 block.
 */
export function newCubeOp(doc: Doc, place: Placement, alias = '$new'): AddCubeOp {
  const g = place.parent ? doc.groups[place.parent] : undefined;
  const blockish = doc.kind !== 'entity';
  if (blockish && !g && Object.keys(doc.cubes).length === 0) {
    return addCubeOp([0, 0, 0], [16, 16, 16], { name: 'cube', parent: place.parent, index: place.index, as: alias });
  }
  const base: Vec3 = g ? [...g.origin] : blockish ? [8, 0, 8] : [0, 0, 0];
  let from: Vec3 = [base[0] - 2, base[1], base[2] - 2];
  if (blockish) {
    // Keep the new cube inside the -16..32 range.
    from = from.map((v) => Math.min(BLOCK_MAX - 4, Math.max(BLOCK_MIN, v))) as Vec3;
  }
  return addCubeOp(from, [4, 4, 4], { name: 'cube', parent: place.parent, index: place.index, as: alias });
}

/** The `add_group` op for a new empty group at `place`. */
export function newGroupOp(place: Placement, name = 'group', alias = '$new'): AddGroupOp {
  return addGroupOp(name, { parent: place.parent, index: place.index, as: alias });
}

/**
 * Ops that put the given parts into a new group created where the first of
 * them is (Ctrl+G with a selection). The group's alias is `alias`.
 */
export function wrapInGroupOps(doc: Doc, ids: string[], name = 'group', alias = '$new'): EditOp[] {
  const top = topLevel(doc, ids);
  if (top.length === 0) return [newGroupOp({ parent: '' }, name, alias)];
  const parent = parentOf(doc, top[0]);
  const index = childrenOf(doc, parent).indexOf(top[0]);
  return [addGroupOp(name, { parent, index: index >= 0 ? index : undefined, as: alias }), reparentOp(top, alias)];
}

// ---- formatting ----------------------------------------------------------------

/** Formats a number compactly like the server: integers without decimals, else up to 4 decimals. */
export function fmtNum(n: number): string {
  if (!Number.isFinite(n)) return String(n);
  const r = Math.round(n * 10000) / 10000;
  return String(Object.is(r, -0) ? 0 : r);
}

/** Rounds to 4 decimals (avoids 0.30000000000000004 after arrow-key steps). */
export function round4(n: number): number {
  const r = Math.round(n * 10000) / 10000;
  return Object.is(r, -0) ? 0 : r;
}

/** Parses a number typed by the user ("1.5", "-2", "1,5"); null when it is not a finite number. */
export function parseNum(s: string): number | null {
  const v = s.trim().replace(',', '.');
  if (v === '' || !/^[-+]?(\d+\.?\d*|\.\d+)(e[-+]?\d+)?$/i.test(v)) return null;
  const n = Number(v);
  return Number.isFinite(n) ? n : null;
}

/** Short target text for operation labels: "c3" or "c3 and 2 more". */
export function targetLabel(ids: string[]): string {
  if (ids.length === 0) return '';
  if (ids.length === 1) return ids[0];
  return t('op.targets', { first: ids[0], n: ids.length - 1 });
}

/** "c3 torso" for a part ID (just the ID when unknown). */
export function partLabel(doc: Doc, id: string): string {
  const n = doc.cubes[id]?.name ?? doc.groups[id]?.name;
  return n ? `${id} ${n}` : id;
}

/** Valid part name: non-empty and at most 64 characters. Returns an error message or null. */
export function checkPartName(name: string): string | null {
  if (name.trim() === '') return t('prop.err.nameEmpty');
  if ([...name].length > 64) return t('prop.err.nameLong', { n: 64 });
  return null;
}

/** Default texture space for a new model of the kind. */
export function defaultTextureSize(kind: Kind): [number, number] {
  return kind === 'entity' ? [64, 64] : [16, 16];
}

// ---- view helpers (outliner, status bar, forms) -------------------------------

/**
 * The selected parts for the status bar: "c3 torso、c4 legs" naming at most
 * `max` parts, then "ほか N 個" for the rest. Unknown IDs are skipped; ""
 * when none of the IDs exists.
 */
export function selectionSummary(doc: Doc, ids: string[], max = 3): string {
  const known = ids.filter((id) => doc.cubes[id] !== undefined || doc.groups[id] !== undefined);
  if (known.length === 0) return '';
  const items = known.slice(0, max).map((id) => partLabel(doc, id));
  if (known.length > max) items.push(t('status.more', { n: known.length - max }));
  return items.join(t('common.listSep'));
}

/** The parts that are not drawn: hidden themselves or inside a hidden group. */
export function hiddenParts(doc: Doc): Set<string> {
  const out = new Set<string>();
  const seen = new Set<string>();
  const rec = (ids: string[], hidden: boolean) => {
    for (const id of ids) {
      const part = doc.groups[id] ?? doc.cubes[id];
      if (!part || seen.has(id)) continue;
      seen.add(id);
      const h = hidden || !part.visible;
      if (h) out.add(id);
      const g = doc.groups[id];
      if (g) rec(g.children, h);
    }
  };
  rec(doc.root, false);
  return out;
}

/** The value after an arrow-key step in a number field: ±1, or ±0.1 with Shift (whole-number fields: always ±1). */
export function stepValue(base: number, up: boolean, fine: boolean, integer = false): number {
  const step = fine && !integer ? 0.1 : 1;
  return round4(base + (up ? step : -step));
}

/**
 * The texture size of the "new model" form after its kind changes from
 * `from` to `to`: the new kind's default while the size is still the old
 * kind's default, otherwise the size the user typed.
 */
export function textureSizeAfterKindChange(from: Kind, to: Kind, size: [number, number]): [number, number] {
  const d = defaultTextureSize(from);
  return size[0] === d[0] && size[1] === d[1] ? defaultTextureSize(to) : [size[0], size[1]];
}

/** What a navigation key does on an outliner row (see treeKey). */
export type TreeKeyAction = { type: 'focus'; id: string } | { type: 'expand'; id: string } | { type: 'collapse'; id: string };

/**
 * Keyboard navigation in the outliner (WAI-ARIA tree): ArrowUp / ArrowDown
 * move between the visible rows, Home / End go to the first / last row,
 * ArrowRight opens a closed group or moves into an open one, ArrowLeft
 * closes an open group or moves to the parent group. Null when the key does
 * nothing on that row.
 */
export function treeKey(doc: Doc, rows: OutlineRow[], id: string, key: string): TreeKeyAction | null {
  const i = rows.findIndex((r) => r.id === id);
  if (i < 0) return null;
  const row = rows[i];
  const focus = (j: number): TreeKeyAction | null =>
    j >= 0 && j < rows.length && j !== i ? { type: 'focus', id: rows[j].id } : null;
  switch (key) {
    case 'ArrowDown':
      return focus(i + 1);
    case 'ArrowUp':
      return focus(i - 1);
    case 'Home':
      return focus(0);
    case 'End':
      return focus(rows.length - 1);
    case 'ArrowRight':
      if (!row.group || !row.hasChildren) return null;
      return row.open ? focus(i + 1) : { type: 'expand', id };
    case 'ArrowLeft': {
      if (row.group && row.hasChildren && row.open) return { type: 'collapse', id };
      const parent = parentOf(doc, id);
      return parent !== '' && rows.some((r) => r.id === parent) ? { type: 'focus', id: parent } : null;
    }
    default:
      return null;
  }
}
