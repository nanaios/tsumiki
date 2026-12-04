// Copy, cut and paste of model parts (cubes, and groups with their whole
// subtree), within one model and across models.
//
// The copied parts are kept in memory and in localStorage under
// CLIPBOARD_KEY, so another editor tab (another model) can paste them; the
// newest copy wins. Pasting recreates the parts with add_group / add_cube
// operations in one batch (one undo step): every new part gets an "as"
// alias ("$p0", "$p1", ...) and children name their new parent by that
// alias. The pasted top-level parts go inside the selected group, right
// after the selected cube, or at the end of the root.
//
// Parts are adapted to the target model's kind, because the server
// rejects batches that break its rules:
// - entity (box UV): cubes are not rotated; uv_offset and mirror are kept
//   when the source was box UV too (otherwise the server places the UVs);
//   per-face data is dropped.
// - block / item (per-face UV): groups are not rotated; cube rotations
//   that are not one allowed angle on one axis are dropped; inflate is
//   dropped; per-face UVs are scaled to the target's texture space and
//   texture references are mapped by texture name (then position).
// Every dropped value is reported as a warning.
//
// Cut = copy + delete (one undo step for the delete).

import { t } from './i18n';
import {
  addCubeOp,
  addGroupOp,
  BLOCK_ANGLES,
  deleteOp,
  ensureEditable,
  insertionPoint,
  resolveAliases,
  round4,
  targetLabel,
  topLevel,
  type EditOp,
  type EditTarget,
  type FacePatch,
  type FacesPatch,
  type Placement,
} from './ops';
import { DIRS, type Dir, type Doc, type Face, type Kind, type UVMode, type Vec3 } from './types';

/** localStorage key of the shared clipboard. */
export const CLIPBOARD_KEY = 'tsumiki.clipboard';

export interface ClipCube {
  type: 'cube';
  name: string;
  from: Vec3;
  size: Vec3;
  origin: Vec3;
  rotation: Vec3;
  inflate: number;
  mirror: boolean;
  uv_offset: [number, number];
  visible: boolean;
  faces: Record<Dir, Face>;
}

export interface ClipGroup {
  type: 'group';
  name: string;
  origin: Vec3;
  rotation: Vec3;
  visible: boolean;
  children: ClipNode[];
}

export type ClipNode = ClipCube | ClipGroup;

/** What is on the clipboard: top-level parts with their subtrees, and where they came from. */
export interface ClipData {
  format: 'tsumiki.parts';
  version: 1;
  /** ID of the model the parts were copied from. */
  model: string;
  kind: Kind;
  uv_mode: UVMode;
  texture_size: [number, number];
  /** The source model's textures (ID and name), to map per-face texture references. */
  textures: { id: string; name: string }[];
  nodes: ClipNode[];
  /** Number of parts (groups and cubes, all levels). */
  count: number;
  /** When it was copied (ms since the epoch); the newest copy wins across tabs. */
  time: number;
}

const vec3 = (v: Vec3): Vec3 => [v[0], v[1], v[2]];
const nonZero = (v: Vec3): boolean => v[0] !== 0 || v[1] !== 0 || v[2] !== 0;

function cloneFaces(faces: Record<Dir, Face>): Record<Dir, Face> {
  const out = {} as Record<Dir, Face>;
  for (const d of DIRS) {
    const f = faces[d];
    out[d] = {
      uv: [f.uv[0], f.uv[1], f.uv[2], f.uv[3]],
      texture: f.texture,
      rotation: f.rotation,
      cullface: f.cullface,
      tintindex: f.tintindex,
      enabled: f.enabled,
    };
  }
  return out;
}

/**
 * Copies parts of doc: the top-level ones among ids (a selected group
 * carries its subtree), in outliner order. Returns null when none of the
 * IDs exists.
 */
export function copyParts(doc: Doc, ids: string[], now: number = Date.now()): ClipData | null {
  const top = topLevel(doc, ids);
  if (top.length === 0) return null;
  let count = 0;
  const seen = new Set<string>();
  const node = (id: string): ClipNode | null => {
    if (seen.has(id)) return null;
    seen.add(id);
    const c = doc.cubes[id];
    if (c) {
      count++;
      return {
        type: 'cube',
        name: c.name,
        from: vec3(c.from),
        size: vec3(c.size),
        origin: vec3(c.origin),
        rotation: vec3(c.rotation),
        inflate: c.inflate,
        mirror: c.mirror,
        uv_offset: [c.uv_offset[0], c.uv_offset[1]],
        visible: c.visible,
        faces: cloneFaces(c.faces),
      };
    }
    const g = doc.groups[id];
    if (g) {
      count++;
      return {
        type: 'group',
        name: g.name,
        origin: vec3(g.origin),
        rotation: vec3(g.rotation),
        visible: g.visible,
        children: g.children.map(node).filter((n): n is ClipNode => n !== null),
      };
    }
    return null;
  };
  const nodes = top.map(node).filter((n): n is ClipNode => n !== null);
  return {
    format: 'tsumiki.parts',
    version: 1,
    model: doc.id,
    kind: doc.kind,
    uv_mode: doc.uv_mode,
    texture_size: [doc.texture_size[0], doc.texture_size[1]],
    textures: doc.textures.map((x) => ({ id: x.id, name: x.name })),
    nodes,
    count,
    time: now,
  };
}

/** The ops that paste a clipboard, the aliases of the pasted top-level parts, and warnings. */
export interface PastePlan {
  ops: EditOp[];
  /** Aliases of the top-level pasted parts, in order (resolve them with the ack's result.aliases). */
  roots: string[];
  /** Values that had to be dropped for the target kind (already translated). */
  warnings: string[];
}

/** Maps texture IDs of the clipboard's model to texture IDs of doc ("" = no texture). */
function textureMapper(clip: ClipData, doc: Doc): (id: string) => string {
  const ids = new Set(doc.textures.map((x) => x.id));
  if (clip.model === doc.id) return (id) => (ids.has(id) ? id : '');
  return (id) => {
    if (id === '') return '';
    const i = clip.textures.findIndex((x) => x.id === id);
    if (i >= 0) {
      const byName = doc.textures.find((x) => x.name === clip.textures[i].name);
      if (byName) return byName.id;
      if (i < doc.textures.length) return doc.textures[i].id;
    }
    return doc.textures[0]?.id ?? '';
  };
}

/** Whether a rotation is valid for a block/item cube: one axis, one of the allowed angles. */
function validBlockRotation(r: Vec3): boolean {
  const axes = r.filter((v) => v !== 0);
  return axes.length === 0 || (axes.length === 1 && BLOCK_ANGLES.includes(axes[0]));
}

/**
 * Plans pasting clip into doc at place: add_group/add_cube ops recreating
 * the copied subtrees, adapted to doc's kind (see the file comment).
 */
export function pasteOps(clip: ClipData, doc: Doc, place: Placement): PastePlan {
  const ops: EditOp[] = [];
  const roots: string[] = [];
  const warnings = new Set<string>();
  const entity = doc.kind === 'entity';
  const boxTarget = doc.uv_mode === 'box';
  const boxSource = clip.uv_mode === 'box';
  const mapTexture = textureMapper(clip, doc);
  const sx = clip.texture_size[0] > 0 ? doc.texture_size[0] / clip.texture_size[0] : 1;
  const sy = clip.texture_size[1] > 0 ? doc.texture_size[1] / clip.texture_size[1] : 1;
  let n = 0;

  const faces = (src: Record<Dir, Face>): FacesPatch => {
    const out: FacesPatch = {};
    for (const d of DIRS) {
      const f = src[d];
      const p: FacePatch = {
        uv: [round4(f.uv[0] * sx), round4(f.uv[1] * sy), round4(f.uv[2] * sx), round4(f.uv[3] * sy)],
        texture: mapTexture(f.texture),
        rotation: f.rotation,
        cullface: f.cullface,
        tintindex: f.tintindex,
        enabled: f.enabled,
      };
      out[d] = p;
    }
    return out;
  };

  const emit = (node: ClipNode, parent: string, index: number | undefined, top: boolean): void => {
    const alias = `$p${n++}`;
    if (top) roots.push(alias);
    const visible = node.visible ? undefined : false;
    if (node.type === 'group') {
      let rotation: Vec3 | undefined = nonZero(node.rotation) ? vec3(node.rotation) : undefined;
      if (rotation && !entity) {
        warnings.add(t('clip.warn.groupRotation'));
        rotation = undefined;
      }
      ops.push(addGroupOp(node.name, { parent, origin: vec3(node.origin), rotation, visible, index, as: alias }));
      for (const child of node.children) emit(child, alias, undefined, false);
      return;
    }
    const c = node;
    let rotation: Vec3 | undefined;
    let inflate: number | undefined;
    let mirror: boolean | undefined;
    let uvOffset: [number, number] | undefined;
    let facePatch: FacesPatch | undefined;
    if (entity) {
      if (nonZero(c.rotation)) warnings.add(t('clip.warn.cubeRotation'));
      if (c.inflate !== 0) inflate = c.inflate;
      if (boxSource && boxTarget) {
        uvOffset = [c.uv_offset[0], c.uv_offset[1]];
        if (c.mirror) mirror = true;
      }
    } else {
      if (nonZero(c.rotation)) {
        if (validBlockRotation(c.rotation)) rotation = vec3(c.rotation);
        else warnings.add(t('clip.warn.blockRotation'));
      }
      if (c.inflate !== 0) warnings.add(t('clip.warn.inflate'));
      if (!boxSource && !boxTarget) facePatch = faces(c.faces);
    }
    ops.push(
      addCubeOp(c.from, c.size, {
        name: c.name,
        parent,
        origin: vec3(c.origin),
        rotation,
        inflate,
        mirror,
        uv_offset: uvOffset,
        faces: facePatch,
        visible,
        index,
        as: alias,
      }),
    );
  };

  clip.nodes.forEach((node, i) => emit(node, place.parent, place.index === undefined ? undefined : place.index + i, true));
  return { ops, roots, warnings: [...warnings] };
}

// ---- storage ---------------------------------------------------------------------

/** The subset of the Web Storage API the clipboard uses. */
export interface ClipStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

const isNum = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
const isVec = (v: unknown, n: number): boolean => Array.isArray(v) && v.length === n && v.every(isNum);

function isFace(v: unknown): v is Face {
  if (!v || typeof v !== 'object') return false;
  const f = v as Record<string, unknown>;
  return (
    isVec(f.uv, 4) &&
    typeof f.texture === 'string' &&
    isNum(f.rotation) &&
    typeof f.cullface === 'string' &&
    isNum(f.tintindex) &&
    typeof f.enabled === 'boolean'
  );
}

function isTextureRef(v: unknown): boolean {
  if (!v || typeof v !== 'object') return false;
  const o = v as Record<string, unknown>;
  return typeof o.id === 'string' && typeof o.name === 'string';
}

function isNode(v: unknown, depth = 0): v is ClipNode {
  if (!v || typeof v !== 'object' || depth > 500) return false;
  const o = v as Record<string, unknown>;
  if (typeof o.name !== 'string' || !isVec(o.origin, 3) || !isVec(o.rotation, 3) || typeof o.visible !== 'boolean') return false;
  const children: unknown = o.children;
  if (o.type === 'group') return Array.isArray(children) && (children as unknown[]).every((c) => isNode(c, depth + 1));
  if (o.type !== 'cube') return false;
  if (!isVec(o.from, 3) || !isVec(o.size, 3) || !isNum(o.inflate) || typeof o.mirror !== 'boolean' || !isVec(o.uv_offset, 2)) return false;
  const faces = o.faces as Record<string, unknown> | undefined;
  return !!faces && typeof faces === 'object' && DIRS.every((d) => isFace(faces[d]));
}

/** Parses and checks clipboard JSON (it may come from another tab or an older version); null if unusable. */
export function parseClipData(json: string): ClipData | null {
  let v: unknown;
  try {
    v = JSON.parse(json);
  } catch {
    return null;
  }
  if (!v || typeof v !== 'object') return null;
  const o = v as Record<string, unknown>;
  if (o.format !== 'tsumiki.parts' || o.version !== 1) return null;
  if (typeof o.model !== 'string' || !['entity', 'block', 'item'].includes(o.kind as string)) return null;
  if (o.uv_mode !== 'box' && o.uv_mode !== 'per_face') return null;
  if (!isVec(o.texture_size, 2) || !isNum(o.count) || !isNum(o.time)) return null;
  const textures: unknown = o.textures;
  if (!Array.isArray(textures) || !(textures as unknown[]).every(isTextureRef)) return null;
  const nodes: unknown = o.nodes;
  if (!Array.isArray(nodes) || nodes.length === 0 || !(nodes as unknown[]).every((x) => isNode(x))) return null;
  return o as unknown as ClipData;
}

function defaultStorage(): ClipStorage | null {
  try {
    return typeof localStorage !== 'undefined' ? localStorage : null;
  } catch {
    return null; // storage disabled
  }
}

/** The parts clipboard: memory plus shared storage (another tab can paste). */
export class PartClipboard {
  private mem: ClipData | null = null;

  constructor(private readonly storage: ClipStorage | null = defaultStorage()) {}

  /** Stores a copy. Returns false when it could only be kept in this tab (storage full or disabled). */
  set(data: ClipData): boolean {
    this.mem = data;
    if (!this.storage) return false;
    try {
      this.storage.setItem(CLIPBOARD_KEY, JSON.stringify(data));
      return true;
    } catch {
      return false;
    }
  }

  /** The newest copy of this tab or any other tab, or null. */
  get(): ClipData | null {
    let shared: ClipData | null = null;
    try {
      const s = this.storage?.getItem(CLIPBOARD_KEY);
      if (s) shared = parseClipData(s);
    } catch {
      shared = null;
    }
    if (shared && (!this.mem || shared.time >= this.mem.time)) return shared;
    return this.mem;
  }
}

/** The clipboard of this page. */
export const clipboard = new PartClipboard();

// ---- editor commands -----------------------------------------------------------------

/** Copies the selected parts (Ctrl+C). Returns what was copied. */
export function copySelection(ed: EditTarget, cb: PartClipboard = clipboard): ClipData | null {
  const doc = ed.doc;
  if (!doc) return null;
  const data = copyParts(doc, ed.selection);
  if (!data) {
    ed.notify(t('clip.nothingSelected'));
    return null;
  }
  const shared = cb.set(data);
  ed.notify(t(shared ? 'clip.copied' : 'clip.copiedLocal', { n: data.count }));
  return data;
}

/** Cuts the selected parts (Ctrl+X): copies them, then deletes them. Resolves true when deleted. */
export async function cutSelection(ed: EditTarget, cb: PartClipboard = clipboard): Promise<boolean> {
  const doc = ed.doc;
  if (!doc || !ensureEditable(ed)) return false;
  const top = topLevel(doc, ed.selection);
  const data = copyParts(doc, top);
  if (!data) {
    ed.notify(t('clip.nothingSelected'));
    return false;
  }
  cb.set(data);
  const ack = await ed.sendEdit([deleteOp(top)], t('op.cut', { target: targetLabel(top) }));
  return ack.ok;
}

/**
 * Pastes the clipboard (Ctrl+V) inside the selected group, after the
 * selected cube, or at the root, and selects the pasted parts. Resolves
 * with their new IDs (empty when nothing was pasted).
 */
export async function pasteClipboard(ed: EditTarget, cb: PartClipboard = clipboard): Promise<string[]> {
  const doc = ed.doc;
  if (!doc || !ensureEditable(ed)) return [];
  const data = cb.get();
  if (!data) {
    ed.notify(t('clip.empty'));
    return [];
  }
  const plan = pasteOps(data, doc, insertionPoint(doc, ed.selection));
  const ack = await ed.sendEdit(plan.ops, t('op.paste', { n: data.count }));
  if (!ack.ok) return [];
  const ids = resolveAliases(ack.result?.aliases, plan.roots);
  if (ids.length > 0) ed.select(ids);
  for (const w of plan.warnings) ed.notify(w);
  return ids;
}
