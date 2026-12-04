import { describe, expect, it } from 'vitest';
import {
  CLIPBOARD_KEY,
  copyParts,
  copySelection,
  cutSelection,
  parseClipData,
  PartClipboard,
  pasteClipboard,
  pasteOps,
  type ClipData,
  type ClipStorage,
} from './clipboard';
import { t } from './i18n';
import { deleteOp, type AddCubeOp, type AddGroupOp, type EditTarget } from './ops';
import { DIRS, type AckMessage, type Cube, type Dir, type Doc, type Face, type Group, type Kind, type Vec3 } from './types';

// ---- fixtures ------------------------------------------------------------------

function face(texture = '', uv: [number, number, number, number] = [0, 0, 8, 8]): Face {
  return { uv, texture, rotation: 0, cullface: '', tintindex: -1, enabled: true };
}

function cube(id: string, parent: string, from: Vec3, size: Vec3, extra: Partial<Cube> = {}): Cube {
  const faces = {} as Record<Dir, Face>;
  for (const d of DIRS) faces[d] = face();
  return {
    id,
    name: id,
    parent,
    from,
    size,
    origin: [0, 0, 0],
    rotation: [0, 0, 0],
    inflate: 0,
    mirror: false,
    uv_offset: [0, 0],
    visible: true,
    faces,
    ...extra,
  };
}

function group(id: string, parent: string, children: string[], extra: Partial<Group> = {}): Group {
  return { id, name: id, parent, origin: [0, 0, 0], rotation: [0, 0, 0], visible: true, children, ...extra };
}

/** Entity: g1 head [c1 skull, g2 ears [c2 ear_l]], c3 body. */
function entityDoc(): Doc {
  return {
    id: 'entity/wolf',
    name: 'wolf',
    kind: 'entity',
    uv_mode: 'box',
    texture_size: [64, 64],
    root: ['g1', 'c3'],
    groups: {
      g1: group('g1', '', ['c1', 'g2'], { name: 'head', origin: [0, 24, 0], rotation: [10, 0, 0] }),
      g2: group('g2', 'g1', ['c2'], { name: 'ears', origin: [0, 32, 0] }),
    },
    cubes: {
      c1: cube('c1', 'g1', [-4, 24, -4], [8, 8, 8], { name: 'skull', uv_offset: [0, 0], inflate: 0.5, origin: [0, 24, 0] }),
      c2: cube('c2', 'g2', [-3, 32, -1], [2, 3, 1], { name: 'ear_l', uv_offset: [24, 0], mirror: true }),
      c3: cube('c3', '', [-4, 12, -2], [8, 12, 4], { name: 'body', uv_offset: [16, 16], visible: false }),
    },
    textures: [{ id: 't1', name: 'wolf', path: 'a/wolf.png', width: 64, height: 64, palette: [] }],
  };
}

/** Block: c1 base (rotated 22.5 on y, faces on t1/t2), g1 top [c2 knob (rotated on two axes)]. */
function blockDoc(id = 'block/lamp', texSize: [number, number] = [16, 16]): Doc {
  const base = cube('c1', '', [0, 0, 0], [16, 8, 16], { name: 'base', rotation: [0, 22.5, 0], origin: [8, 4, 8] });
  base.faces.north = face('t1', [0, 8, 16, 16]);
  base.faces.up = face('t2', [0, 0, 16, 16]);
  base.faces.down = { ...face('t1'), enabled: false };
  return {
    id,
    name: 'lamp',
    kind: 'block',
    uv_mode: 'per_face',
    texture_size: texSize,
    root: ['c1', 'g1'],
    groups: { g1: group('g1', '', ['c2'], { name: 'top' }) },
    cubes: {
      c1: base,
      c2: cube('c2', 'g1', [6, 8, 6], [4, 4, 4], { name: 'knob', rotation: [22.5, 45, 0] }),
    },
    textures: [
      { id: 't1', name: 'lamp_side', path: 'a/lamp_side.png', width: 16, height: 16, palette: [] },
      { id: 't2', name: 'lamp_top', path: 'a/lamp_top.png', width: 16, height: 16, palette: [] },
    ],
  };
}

function emptyDoc(kind: Kind, id: string): Doc {
  return {
    id,
    name: 'empty',
    kind,
    uv_mode: kind === 'entity' ? 'box' : 'per_face',
    texture_size: kind === 'entity' ? [64, 64] : [16, 16],
    root: [],
    groups: {},
    cubes: {},
    textures: [],
  };
}

class MemStorage implements ClipStorage {
  data = new Map<string, string>();
  failWrites = false;
  getItem(key: string): string | null {
    return this.data.get(key) ?? null;
  }
  setItem(key: string, value: string): void {
    if (this.failWrites) throw new Error('quota exceeded');
    this.data.set(key, value);
  }
}

interface FakeEditor extends EditTarget {
  sent: { ops: unknown[]; label: string }[];
  notes: { text: string; kind?: string }[];
  selected: string[] | null;
}

function fakeEditor(doc: Doc, selection: string[], opts: { canEdit?: boolean; ack?: Partial<AckMessage> } = {}): FakeEditor {
  const canEdit = opts.canEdit ?? true;
  const ed: FakeEditor = {
    sent: [],
    notes: [],
    selected: null,
    doc,
    selection,
    canEdit,
    lock: { holder: canEdit ? 'human' : 'claude', label: '', expires_in: 0, requested: false, request_note: '' },
    async sendEdit(ops: unknown[], label: string): Promise<AckMessage> {
      ed.sent.push({ ops, label });
      return { t: 'ack', id: 1, ok: true, rev: 2, ...opts.ack };
    },
    select(ids: string[]) {
      ed.selected = ids;
    },
    notify(text: string, kind?: 'info' | 'error' | 'request') {
      ed.notes.push({ text, kind });
    },
  };
  return ed;
}

// ---- copying -------------------------------------------------------------------------

describe('copyParts', () => {
  it('copies the top-level parts with their subtrees', () => {
    const doc = entityDoc();
    const clip = copyParts(doc, ['c2', 'g1', 'nope'], 1234)!;
    expect(clip.format).toBe('tsumiki.parts');
    expect(clip.model).toBe('entity/wolf');
    expect(clip.kind).toBe('entity');
    expect(clip.uv_mode).toBe('box');
    expect(clip.texture_size).toEqual([64, 64]);
    expect(clip.textures).toEqual([{ id: 't1', name: 'wolf' }]);
    expect(clip.time).toBe(1234);
    expect(clip.count).toBe(4);
    expect(clip.nodes).toHaveLength(1);
    const head = clip.nodes[0];
    expect(head.type).toBe('group');
    if (head.type !== 'group') return;
    expect(head.name).toBe('head');
    expect(head.rotation).toEqual([10, 0, 0]);
    expect(head.children.map((c) => c.name)).toEqual(['skull', 'ears']);
  });

  it('keeps outliner order and is independent of the document', () => {
    const doc = entityDoc();
    const clip = copyParts(doc, ['c3', 'c1'])!;
    expect(clip.nodes.map((n) => n.name)).toEqual(['skull', 'body']);
    doc.cubes.c1.from[0] = 99;
    doc.cubes.c1.faces.north.uv[0] = 99;
    const skull = clip.nodes[0];
    expect(skull.type === 'cube' && skull.from[0]).toBe(-4);
    expect(skull.type === 'cube' && skull.faces.north.uv[0]).toBe(0);
  });

  it('returns null when nothing exists', () => {
    expect(copyParts(entityDoc(), [])).toBeNull();
    expect(copyParts(entityDoc(), ['c42'])).toBeNull();
  });
});

// ---- pasting ---------------------------------------------------------------------------

describe('pasteOps', () => {
  it('recreates the subtree with aliases (same kind)', () => {
    const src = entityDoc();
    const clip = copyParts(src, ['g1'])!;
    const plan = pasteOps(clip, emptyDoc('entity', 'entity/fox'), { parent: '' });
    expect(plan.roots).toEqual(['$p0']);
    expect(plan.warnings).toEqual([]);
    expect(plan.ops).toEqual([
      { op: 'add_group', name: 'head', parent: '', origin: [0, 24, 0], rotation: [10, 0, 0], as: '$p0' },
      { op: 'add_cube', name: 'skull', parent: '$p0', origin: [0, 24, 0], inflate: 0.5, uv_offset: [0, 0], as: '$p1', from: [-4, 24, -4], size: [8, 8, 8] },
      { op: 'add_group', name: 'ears', parent: '$p0', origin: [0, 32, 0], as: '$p2' },
      { op: 'add_cube', name: 'ear_l', parent: '$p2', origin: [0, 0, 0], mirror: true, uv_offset: [24, 0], as: '$p3', from: [-3, 32, -1], size: [2, 3, 1] },
    ]);
  });

  it('inserts several top-level parts at consecutive indexes and keeps hidden parts hidden', () => {
    const src = entityDoc();
    const clip = copyParts(src, ['c1', 'c3'])!;
    const plan = pasteOps(clip, src, { parent: 'g1', index: 1 });
    expect(plan.roots).toEqual(['$p0', '$p1']);
    const [a, b] = plan.ops as AddCubeOp[];
    expect([a.parent, a.index, a.visible]).toEqual(['g1', 1, undefined]);
    expect([b.parent, b.index, b.visible]).toEqual(['g1', 2, false]);
  });

  it('adapts entity parts to a block model', () => {
    const clip = copyParts(entityDoc(), ['g1'])!;
    const plan = pasteOps(clip, emptyDoc('block', 'block/x'), { parent: '' });
    const head = plan.ops[0] as AddGroupOp;
    expect(head.rotation).toBeUndefined();
    const skull = plan.ops[1] as AddCubeOp;
    expect(skull.inflate).toBeUndefined();
    expect(skull.uv_offset).toBeUndefined();
    expect(skull.mirror).toBeUndefined();
    expect(skull.faces).toBeUndefined(); // the server gives default UVs
    expect(plan.warnings.sort()).toEqual([t('clip.warn.groupRotation'), t('clip.warn.inflate')].sort());
  });

  it('adapts block parts to an entity model', () => {
    const clip = copyParts(blockDoc(), ['c1'])!;
    const plan = pasteOps(clip, emptyDoc('entity', 'entity/x'), { parent: '' });
    const base = plan.ops[0] as AddCubeOp;
    expect(base.rotation).toBeUndefined();
    expect(base.faces).toBeUndefined();
    expect(base.uv_offset).toBeUndefined(); // placed by the server
    expect(plan.warnings).toEqual([t('clip.warn.cubeRotation')]);
  });

  it('keeps per-face data between block models, scaling UVs and mapping textures by name', () => {
    const clip = copyParts(blockDoc(), ['c1', 'g1'])!;
    const target = blockDoc('block/other', [32, 32]);
    // the target has the same texture names in another order
    target.textures = [
      { id: 't1', name: 'lamp_top', path: 'b/top.png', width: 32, height: 32, palette: [] },
      { id: 't2', name: 'lamp_side', path: 'b/side.png', width: 32, height: 32, palette: [] },
    ];
    const plan = pasteOps(clip, target, { parent: '' });
    const base = plan.ops[0] as AddCubeOp;
    expect(base.rotation).toEqual([0, 22.5, 0]);
    expect(base.faces?.north).toEqual({ uv: [0, 16, 32, 32], texture: 't2', rotation: 0, cullface: '', tintindex: -1, enabled: true });
    expect(base.faces?.up?.texture).toBe('t1');
    expect(base.faces?.down?.enabled).toBe(false);
    // the knob's two-axis rotation is not valid in block models
    const knob = plan.ops[2] as AddCubeOp;
    expect(knob.parent).toBe('$p1');
    expect(knob.rotation).toBeUndefined();
    expect(plan.warnings).toEqual([t('clip.warn.blockRotation')]);
  });

  it('keeps texture IDs within the same model and drops missing ones', () => {
    const doc = blockDoc();
    const clip = copyParts(doc, ['c1'])!;
    doc.textures = doc.textures.slice(0, 1); // t2 was deleted since
    const base = pasteOps(clip, doc, { parent: '' }).ops[0] as AddCubeOp;
    expect(base.faces?.north?.texture).toBe('t1');
    expect(base.faces?.up?.texture).toBe('');
  });
});

// ---- storage ------------------------------------------------------------------------------

describe('parseClipData', () => {
  it('reads what copyParts writes', () => {
    const clip = copyParts(blockDoc(), ['g1', 'c1'])!;
    expect(parseClipData(JSON.stringify(clip))).toEqual(clip);
  });

  it('rejects anything else', () => {
    const good = JSON.parse(JSON.stringify(copyParts(entityDoc(), ['c1'])!)) as Record<string, unknown>;
    const bad = (patch: Record<string, unknown>) => JSON.stringify({ ...good, ...patch });
    expect(parseClipData('not json')).toBeNull();
    expect(parseClipData('null')).toBeNull();
    expect(parseClipData('[]')).toBeNull();
    expect(parseClipData(bad({ format: 'other' }))).toBeNull();
    expect(parseClipData(bad({ version: 2 }))).toBeNull();
    expect(parseClipData(bad({ kind: 'mesh' }))).toBeNull();
    expect(parseClipData(bad({ nodes: [] }))).toBeNull();
    expect(parseClipData(bad({ nodes: [{ type: 'cube', name: 'x' }] }))).toBeNull();
    expect(parseClipData(bad({ texture_size: [16] }))).toBeNull();
    const node = (good.nodes as Record<string, unknown>[])[0];
    expect(parseClipData(bad({ nodes: [{ ...node, faces: {} }] }))).toBeNull();
    expect(parseClipData(bad({ nodes: [{ ...node, from: [0, 0, 'x'] }] }))).toBeNull();
    expect(parseClipData(JSON.stringify(good))).not.toBeNull();
  });
});

describe('PartClipboard', () => {
  const at = (time: number, model = 'entity/wolf'): ClipData => ({ ...copyParts(entityDoc(), ['c1'], time)!, model });

  it('shares copies through storage', () => {
    const storage = new MemStorage();
    const a = new PartClipboard(storage);
    const b = new PartClipboard(storage);
    expect(b.get()).toBeNull();
    expect(a.set(at(1))).toBe(true);
    expect(storage.data.has(CLIPBOARD_KEY)).toBe(true);
    expect(b.get()?.time).toBe(1);
  });

  it('returns the newest copy of this tab or another', () => {
    const storage = new MemStorage();
    const a = new PartClipboard(storage);
    const b = new PartClipboard(storage);
    a.set(at(1, 'entity/a'));
    b.set(at(2, 'entity/b'));
    expect(a.get()?.model).toBe('entity/b');
    storage.failWrites = true;
    expect(a.set(at(3, 'entity/a'))).toBe(false); // kept in memory only
    expect(a.get()?.model).toBe('entity/a');
    expect(b.get()?.model).toBe('entity/b');
  });

  it('ignores broken storage contents and works without storage', () => {
    const storage = new MemStorage();
    storage.data.set(CLIPBOARD_KEY, '{broken');
    const cb = new PartClipboard(storage);
    expect(cb.get()).toBeNull();
    const local = new PartClipboard(null);
    expect(local.set(at(5))).toBe(false);
    expect(local.get()?.time).toBe(5);
  });
});

// ---- editor commands ----------------------------------------------------------------------------

describe('editor commands', () => {
  it('copy tells how many parts were copied', () => {
    const cb = new PartClipboard(new MemStorage());
    const ed = fakeEditor(entityDoc(), ['g1']);
    expect(copySelection(ed, cb)?.count).toBe(4);
    expect(ed.notes).toEqual([{ text: t('clip.copied', { n: 4 }), kind: undefined }]);
    expect(ed.sent).toEqual([]);
  });

  it('copy without a selection says so', () => {
    const cb = new PartClipboard(new MemStorage());
    const ed = fakeEditor(entityDoc(), []);
    expect(copySelection(ed, cb)).toBeNull();
    expect(ed.notes[0].text).toBe(t('clip.nothingSelected'));
    expect(cb.get()).toBeNull();
  });

  it('cut copies and deletes the top-level parts in one batch', async () => {
    const cb = new PartClipboard(new MemStorage());
    const ed = fakeEditor(entityDoc(), ['c2', 'g1', 'c3']);
    expect(await cutSelection(ed, cb)).toBe(true);
    expect(cb.get()?.count).toBe(5);
    expect(ed.sent).toEqual([{ ops: [deleteOp(['g1', 'c3'])], label: t('op.cut', { target: t('op.targets', { first: 'g1', n: 1 }) }) }]);
  });

  it('cut does nothing while Claude holds the lock', async () => {
    const cb = new PartClipboard(new MemStorage());
    const ed = fakeEditor(entityDoc(), ['c1'], { canEdit: false });
    expect(await cutSelection(ed, cb)).toBe(false);
    expect(ed.sent).toEqual([]);
    expect(cb.get()).toBeNull();
    expect(ed.notes[0]).toEqual({ text: t('error.LOCKED_BY_CLAUDE'), kind: 'error' });
  });

  it('paste goes into the selected group and selects the new parts', async () => {
    const cb = new PartClipboard(new MemStorage());
    cb.set(copyParts(entityDoc(), ['c1', 'c3'])!);
    const ed = fakeEditor(entityDoc(), ['g2'], { ack: { result: { aliases: { $p0: 'c4', $p1: 'c5' } } } });
    expect(await pasteClipboard(ed, cb)).toEqual(['c4', 'c5']);
    expect(ed.selected).toEqual(['c4', 'c5']);
    expect(ed.sent).toHaveLength(1);
    expect(ed.sent[0].label).toBe(t('op.paste', { n: 2 }));
    expect((ed.sent[0].ops as AddCubeOp[]).map((o) => [o.op, o.parent, o.as])).toEqual([
      ['add_cube', 'g2', '$p0'],
      ['add_cube', 'g2', '$p1'],
    ]);
  });

  it('paste after a selected cube, across models, with warnings', async () => {
    const cb = new PartClipboard(new MemStorage());
    cb.set(copyParts(entityDoc(), ['g1'])!);
    const target = blockDoc();
    const ed = fakeEditor(target, ['c1'], { ack: { result: { aliases: { $p0: 'g7' } } } });
    expect(await pasteClipboard(ed, cb)).toEqual(['g7']);
    const first = ed.sent[0].ops[0] as AddGroupOp;
    expect([first.parent, first.index]).toEqual(['', 1]);
    expect(ed.notes.map((n) => n.text).sort()).toEqual([t('clip.warn.groupRotation'), t('clip.warn.inflate')].sort());
  });

  it('paste with an empty clipboard says so', async () => {
    const ed = fakeEditor(entityDoc(), []);
    expect(await pasteClipboard(ed, new PartClipboard(new MemStorage()))).toEqual([]);
    expect(ed.notes[0].text).toBe(t('clip.empty'));
    expect(ed.sent).toEqual([]);
  });

  it('paste selects nothing when the server refuses', async () => {
    const cb = new PartClipboard(new MemStorage());
    cb.set(copyParts(entityDoc(), ['c1'])!);
    const ed = fakeEditor(entityDoc(), [], { ack: { ok: false, error: { code: 'INVALID_OP', message: 'no' } } });
    expect(await pasteClipboard(ed, cb)).toEqual([]);
    expect(ed.selected).toBeNull();
  });
});
