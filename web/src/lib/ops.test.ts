import { describe, expect, it } from 'vitest';
import { t } from './i18n';
import {
  acceptsField,
  addCubeOp,
  addGroupOp,
  aliasesFor,
  ancestorsOf,
  autoUVOp,
  axisRotation,
  checkBlockBounds,
  checkCubeChange,
  checkModelName,
  checkPartName,
  checkTextureSize,
  childrenOf,
  defaultTextureSize,
  deleteOp,
  dropPlacement,
  dropPositionAt,
  duplicateOp,
  ensureEditable,
  fieldTargets,
  fmtNum,
  hiddenParts,
  insertionAt,
  insertionPoint,
  isWithin,
  mirrorCopyOp,
  modelHref,
  moveOps,
  newCubeOp,
  newGroupOp,
  outlineOrder,
  parentOf,
  parseNum,
  partLabel,
  placementUnchanged,
  rangeBetween,
  reparentOp,
  resolveAliases,
  rotationAxis,
  round4,
  selectionSummary,
  setModelOp,
  setOp,
  stepValue,
  targetLabel,
  textureSizeAfterKindChange,
  topLevel,
  treeKey,
  uvOffsetOps,
  vecComponent,
  visibleRows,
  wrapInGroupOps,
  type EditTarget,
} from './ops';
import { DIRS, type AckMessage, type Cube, type Dir, type Doc, type Face, type Group, type Kind, type Vec3 } from './types';

// ---- fixtures ------------------------------------------------------------------

function face(): Face {
  return { uv: [0, 0, 1, 1], texture: '', rotation: 0, cullface: '', tintindex: -1, enabled: true };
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

function group(id: string, parent: string, children: string[], origin: Vec3 = [0, 0, 0], extra: Partial<Group> = {}): Group {
  return { id, name: id, parent, origin, rotation: [0, 0, 0], visible: true, children, ...extra };
}

/**
 * root: g1 head (pivot 0,24,0) [c1 skull, g2 ears (pivot 0,32,0) [c2 ear]], c3 body
 */
function sample(kind: Kind = 'entity'): Doc {
  const groups: Record<string, Group> = {
    g1: group('g1', '', ['c1', 'g2'], [0, 24, 0]),
    g2: group('g2', 'g1', ['c2'], [0, 32, 0]),
  };
  const cubes: Record<string, Cube> = {
    c1: cube('c1', 'g1', [-4, 24, -4], [8, 8, 8]),
    c2: cube('c2', 'g2', [-3, 32, -1], [2, 3, 1]),
    c3: cube('c3', '', [-4, 12, -2], [8, 12, 4]),
  };
  return {
    id: `${kind}/sample`,
    name: 'sample',
    kind,
    uv_mode: kind === 'entity' ? 'box' : 'per_face',
    texture_size: kind === 'entity' ? [64, 64] : [16, 16],
    root: ['g1', 'c3'],
    groups,
    cubes,
    textures: [],
  };
}

function emptyDoc(kind: Kind): Doc {
  return { ...sample(kind), root: [], groups: {}, cubes: {} };
}

// ---- builders --------------------------------------------------------------------

describe('op builders', () => {
  it('drop undefined fields so that the strict server parser accepts them', () => {
    const op = addGroupOp('head', { parent: '', origin: undefined, index: undefined, as: '$h' });
    expect(op).toEqual({ op: 'add_group', name: 'head', parent: '', as: '$h' });
    expect(Object.keys(op)).not.toContain('origin');
    expect(JSON.parse(JSON.stringify(op))).toEqual(op);
  });

  it('copy vectors instead of sharing them', () => {
    const from: Vec3 = [1, 2, 3];
    const op = addCubeOp(from, [4, 5, 6], { name: 'c' });
    from[0] = 99;
    expect(op).toEqual({ op: 'add_cube', name: 'c', from: [1, 2, 3], size: [4, 5, 6] });
  });

  it('accept one id or a list', () => {
    expect(deleteOp('c1')).toEqual({ op: 'delete', ids: ['c1'] });
    expect(deleteOp(['c1', 'g2'])).toEqual({ op: 'delete', ids: ['c1', 'g2'] });
    expect(setOp('c1', { name: 'x', visible: undefined })).toEqual({ op: 'set', ids: ['c1'], name: 'x' });
    expect(duplicateOp(['c1'], { as: '$d0' })).toEqual({ op: 'duplicate', ids: ['c1'], as: '$d0' });
    expect(mirrorCopyOp('g1', { axis: 'x' })).toEqual({ op: 'mirror_copy', ids: ['g1'], axis: 'x' });
  });

  it('build reparent with and without index', () => {
    expect(reparentOp(['c1'], 'g2')).toEqual({ op: 'reparent', ids: ['c1'], parent: 'g2' });
    expect(reparentOp('c1', '', 0)).toEqual({ op: 'reparent', ids: ['c1'], parent: '', index: 0 });
  });

  it('build auto_uv and set_model', () => {
    expect(autoUVOp()).toEqual({ op: 'auto_uv' });
    expect(autoUVOp(['c1'])).toEqual({ op: 'auto_uv', ids: ['c1'] });
    expect(setModelOp({ texture_size: [32, 32] })).toEqual({ op: 'set_model', texture_size: [32, 32] });
  });

  it('patch one vector component', () => {
    expect(vecComponent(1, 5)).toEqual([null, 5, null]);
    expect(setOp(['c1', 'c2'], { from: vecComponent(0, -2) })).toEqual({ op: 'set', ids: ['c1', 'c2'], from: [-2, null, null] });
  });

  it('name and resolve aliases', () => {
    expect(aliasesFor('d', 1)).toBe('$d0');
    expect(aliasesFor('d', 3)).toEqual(['$d0', '$d1', '$d2']);
    expect(resolveAliases({ $d0: 'c5', $d1: 'c6' }, ['$d0', '$d1', '$zz'])).toEqual(['c5', 'c6']);
    expect(resolveAliases({ $new: 'g4' }, '$new')).toEqual(['g4']);
    expect(resolveAliases(undefined, '$new')).toEqual([]);
  });
});

// ---- tree helpers ------------------------------------------------------------------

describe('tree helpers', () => {
  const doc = sample();

  it('list parts in outliner order', () => {
    expect(outlineOrder(doc)).toEqual(['g1', 'c1', 'g2', 'c2', 'c3']);
  });

  it('survive cycles and dangling IDs', () => {
    const bad = sample();
    bad.groups.g2 = { ...bad.groups.g2, children: ['c2', 'g1', 'c99'] };
    expect(outlineOrder(bad)).toEqual(['g1', 'c1', 'g2', 'c2', 'c3']);
  });

  it('know parents and children', () => {
    expect(parentOf(doc, 'c2')).toBe('g2');
    expect(parentOf(doc, 'c3')).toBe('');
    expect(parentOf(doc, 'nope')).toBe('');
    expect(childrenOf(doc, '')).toEqual(['g1', 'c3']);
    expect(childrenOf(doc, 'g2')).toEqual(['c2']);
    expect(childrenOf(doc, 'c1')).toEqual([]);
  });

  it('test ancestry', () => {
    expect(isWithin(doc, 'c2', 'g1')).toBe(true);
    expect(isWithin(doc, 'g1', 'g1')).toBe(true);
    expect(isWithin(doc, 'c3', 'g1')).toBe(false);
  });

  it('keep only top-level parts, in outliner order', () => {
    expect(topLevel(doc, ['c3', 'c2', 'g1'])).toEqual(['g1', 'c3']);
    expect(topLevel(doc, ['c2', 'c1'])).toEqual(['c1', 'c2']);
    expect(topLevel(doc, ['nope'])).toEqual([]);
    expect(topLevel(doc, [])).toEqual([]);
  });

  it('label parts', () => {
    expect(partLabel(doc, 'c1')).toBe('c1 c1');
    expect(partLabel(doc, 'nope')).toBe('nope');
    expect(targetLabel([])).toBe('');
    expect(targetLabel(['c1'])).toBe('c1');
    expect(targetLabel(['c1', 'c2', 'c3'])).toBe(t('op.targets', { first: 'c1', n: 2 }));
  });
});

describe('outliner rows', () => {
  const doc = sample();

  it('list every part with depth and sibling position when all groups are open', () => {
    const rows = visibleRows(doc, new Set());
    expect(rows.map((r) => [r.id, r.depth, r.pos, r.size])).toEqual([
      ['g1', 0, 1, 2],
      ['c1', 1, 1, 2],
      ['g2', 1, 2, 2],
      ['c2', 2, 1, 1],
      ['c3', 0, 2, 2],
    ]);
    expect(rows[0]).toMatchObject({ group: true, hasChildren: true, open: true });
    expect(rows[1]).toMatchObject({ group: false, hasChildren: false, open: false });
  });

  it('hide the subtree of collapsed groups', () => {
    expect(visibleRows(doc, new Set(['g2'])).map((r) => r.id)).toEqual(['g1', 'c1', 'g2', 'c3']);
    expect(visibleRows(doc, new Set(['g1'])).map((r) => r.id)).toEqual(['g1', 'c3']);
    expect(visibleRows(doc, new Set(['g1']))[0]).toMatchObject({ open: false, hasChildren: true });
  });

  it('survive cycles, duplicates and dangling IDs', () => {
    const bad = sample();
    bad.groups.g2 = { ...bad.groups.g2, children: ['c2', 'g1', 'c99'] };
    bad.groups.g3 = group('g3', '', ['nope']);
    bad.root = ['g1', 'c3', 'c3', 'zz', 'g3'];
    const rows = visibleRows(bad, new Set());
    expect(rows.map((r) => r.id)).toEqual(['g1', 'c1', 'g2', 'c2', 'c3', 'g3']);
    expect(rows.find((r) => r.id === 'c3')).toMatchObject({ pos: 2, size: 3 });
    expect(rows.find((r) => r.id === 'g3')).toMatchObject({ hasChildren: false });
  });

  it('find ancestors, closest first', () => {
    expect(ancestorsOf(doc, 'c2')).toEqual(['g2', 'g1']);
    expect(ancestorsOf(doc, 'c3')).toEqual([]);
    const bad = sample();
    bad.groups.g1 = { ...bad.groups.g1, parent: 'g2' };
    expect(ancestorsOf(bad, 'c2')).toEqual(['g2', 'g1']);
  });

  it('select ranges starting at the anchor', () => {
    const order = ['a', 'b', 'c', 'd'];
    expect(rangeBetween(order, 'b', 'd')).toEqual(['b', 'c', 'd']);
    expect(rangeBetween(order, 'd', 'b')).toEqual(['d', 'c', 'b']);
    expect(rangeBetween(order, 'c', 'c')).toEqual(['c']);
    expect(rangeBetween(order, 'gone', 'c')).toEqual(['c']);
    expect(rangeBetween(order, 'a', 'gone')).toEqual([]);
  });

  it('turn the pointer height on a row into a drop position', () => {
    expect(dropPositionAt(0.2, false, false)).toBe('before');
    expect(dropPositionAt(0.7, false, false)).toBe('after');
    expect(dropPositionAt(0.1, true, true)).toBe('before');
    expect(dropPositionAt(0.5, true, true)).toBe('inside');
    expect(dropPositionAt(0.9, true, true)).toBe('first');
    expect(dropPositionAt(0.9, true, false)).toBe('after');
  });
});

describe('insertion point', () => {
  const doc = sample();

  it('goes to the root end without a selection', () => {
    expect(insertionPoint(doc, [])).toEqual({ parent: '' });
    expect(insertionPoint(doc, ['gone'])).toEqual({ parent: '' });
  });

  it('goes inside a selected group', () => {
    expect(insertionPoint(doc, ['g2', 'c3'])).toEqual({ parent: 'g2' });
  });

  it('goes right after a selected cube', () => {
    expect(insertionPoint(doc, ['c1'])).toEqual({ parent: 'g1', index: 1 });
    expect(insertionPoint(doc, ['c3'])).toEqual({ parent: '', index: 2 });
    expect(insertionAt(doc, 'c2')).toEqual({ parent: 'g2', index: 1 });
    expect(insertionAt(doc, null)).toEqual({ parent: '' });
  });
});

describe('drag and drop placement', () => {
  const doc = sample();

  it('drops before and after siblings (index without the moved parts)', () => {
    expect(dropPlacement(doc, ['c3'], 'g1', 'before')).toEqual({ parent: '', index: 0 });
    expect(dropPlacement(doc, ['g1'], 'c3', 'after')).toEqual({ parent: '', index: 1 });
    expect(dropPlacement(doc, ['c1'], 'c2', 'before')).toEqual({ parent: 'g2', index: 0 });
    expect(dropPlacement(doc, ['c1'], 'g2', 'after')).toEqual({ parent: 'g1', index: 1 });
  });

  it('drops inside groups, appended or first', () => {
    expect(dropPlacement(doc, ['c3'], 'g2', 'inside')).toEqual({ parent: 'g2', index: 1 });
    expect(dropPlacement(doc, ['c3'], 'g1', 'first')).toEqual({ parent: 'g1', index: 0 });
    expect(dropPlacement(doc, ['c1'], 'g1', 'inside')).toEqual({ parent: 'g1', index: 1 });
  });

  it('drops on the empty area at the root end', () => {
    expect(dropPlacement(doc, ['c1'], null, 'after')).toEqual({ parent: '', index: 2 });
    expect(dropPlacement(doc, ['c3'], null, 'after')).toEqual({ parent: '', index: 1 });
  });

  it('refuses impossible drops', () => {
    expect(dropPlacement(doc, ['g1'], 'g1', 'inside')).toBeNull();
    expect(dropPlacement(doc, ['g1'], 'c2', 'before')).toBeNull();
    expect(dropPlacement(doc, ['g1'], 'g2', 'inside')).toBeNull();
    expect(dropPlacement(doc, ['c3'], 'c1', 'inside')).toBeNull();
    expect(dropPlacement(doc, ['c3'], 'nope', 'before')).toBeNull();
  });

  it('detects drops that change nothing', () => {
    expect(placementUnchanged(doc, ['c3'], { parent: '', index: 1 })).toBe(true);
    expect(placementUnchanged(doc, ['g1'], { parent: '', index: 0 })).toBe(true);
    expect(placementUnchanged(doc, ['g1'], { parent: '', index: 1 })).toBe(false);
    expect(placementUnchanged(doc, ['c1'], { parent: 'g2', index: 0 })).toBe(false);
    expect(placementUnchanged(doc, [], { parent: '', index: 0 })).toBe(true);
  });

  it('builds reparent ops that do not depend on how the server counts the index', () => {
    // into another parent: one op with the index
    expect(moveOps(doc, ['c3'], { parent: 'g1', index: 1 })).toEqual([reparentOp(['c3'], 'g1', 1)]);
    // to the end: no index
    expect(moveOps(doc, ['g1'], { parent: '', index: 1 })).toEqual([reparentOp(['g1'], '')]);
    // reorder within the same parent: to the end first, then to the index
    expect(moveOps(doc, ['c3'], { parent: '', index: 0 })).toEqual([reparentOp(['c3'], ''), reparentOp(['c3'], '', 0)]);
  });
});

describe('planning new parts', () => {
  it('places an entity cube on the parent pivot', () => {
    const doc = sample('entity');
    expect(newCubeOp(doc, { parent: '' })).toEqual(addCubeOp([-2, 0, -2], [4, 4, 4], { name: 'cube', parent: '', as: '$new' }));
    expect(newCubeOp(doc, { parent: 'g1', index: 1 }, '$c')).toEqual(
      addCubeOp([-2, 24, -2], [4, 4, 4], { name: 'cube', parent: 'g1', index: 1, as: '$c' }),
    );
  });

  it('starts an empty block model with a full block', () => {
    expect(newCubeOp(emptyDoc('block'), { parent: '' })).toEqual(addCubeOp([0, 0, 0], [16, 16, 16], { name: 'cube', parent: '', as: '$new' }));
  });

  it('keeps new block cubes inside -16..32', () => {
    const doc = sample('block');
    expect(newCubeOp(doc, { parent: '' })).toEqual(addCubeOp([6, 0, 6], [4, 4, 4], { name: 'cube', parent: '', as: '$new' }));
    // g2's pivot y is 32: the cube is pulled down to 28
    const op = newCubeOp(doc, { parent: 'g2' });
    expect(op.from).toEqual([-2, 28, -2]);
    expect(checkBlockBounds(op.from, op.size)).toBeNull();
  });

  it('builds new groups', () => {
    expect(newGroupOp({ parent: 'g1', index: 0 })).toEqual({ op: 'add_group', name: 'group', parent: 'g1', index: 0, as: '$new' });
  });

  it('wraps parts into a new group where the first one was', () => {
    const doc = sample();
    expect(wrapInGroupOps(doc, ['c3', 'c2', 'c1'])).toEqual([
      addGroupOp('group', { parent: 'g1', index: 0, as: '$new' }),
      reparentOp(['c1', 'c2', 'c3'], '$new'),
    ]);
    expect(wrapInGroupOps(doc, [])).toEqual([newGroupOp({ parent: '' })]);
  });
});

describe('kind rules', () => {
  it('know which parts take which fields', () => {
    const e = sample('entity');
    expect(acceptsField(e, 'c1', 'rotation')).toBe(false);
    expect(acceptsField(e, 'g1', 'rotation')).toBe(true);
    expect(acceptsField(e, 'c1', 'inflate')).toBe(true);
    expect(acceptsField(e, 'c1', 'uv_offset')).toBe(true);
    expect(acceptsField(e, 'c1', 'mirror')).toBe(true);
    expect(acceptsField(e, 'g1', 'from')).toBe(false);
    expect(acceptsField(e, 'g1', 'name')).toBe(true);
    expect(acceptsField(e, 'nope', 'name')).toBe(false);
    const b = sample('block');
    expect(acceptsField(b, 'c1', 'rotation')).toBe(true);
    expect(acceptsField(b, 'g1', 'rotation')).toBe(false);
    expect(acceptsField(b, 'c1', 'inflate')).toBe(false);
    expect(acceptsField(b, 'c1', 'uv_offset')).toBe(false);
    expect(acceptsField(b, 'g1', 'origin')).toBe(true);
    expect(fieldTargets(e, ['g1', 'c1', 'g2'], 'rotation')).toEqual(['g1', 'g2']);
    expect(fieldTargets(b, ['g1', 'c1', 'c3'], 'rotation')).toEqual(['c1', 'c3']);
  });

  it('find the rotation axis of block cubes', () => {
    expect(rotationAxis([0, 22.5, 0])).toBe('y');
    expect(rotationAxis([0, 0, -45])).toBe('z');
    expect(rotationAxis([0, 0, 0])).toBeNull();
    expect(axisRotation('x', 45)).toEqual([45, 0, 0]);
  });

  it('check the block range', () => {
    expect(checkBlockBounds([-16, -16, -16], [48, 48, 48])).toBeNull();
    expect(checkBlockBounds([-17, 0, 0], [1, 1, 1])).toBe(t('prop.err.bounds', { min: -16, max: 32 }));
    expect(checkBlockBounds([30, 0, 0], [4, 1, 1])).not.toBeNull();
  });

  it('check cube changes before sending them', () => {
    const b = sample('block');
    expect(checkCubeChange(b, ['c1'], 'size', 0, -1)).toBe(t('prop.err.min', { min: 0 }));
    expect(checkCubeChange(b, ['c3'], 'from', 1, 0)).toBeNull();
    // c1 is 8 high at y 24: moving it to y 25 leaves the block range
    expect(checkCubeChange(b, ['c3', 'c1'], 'from', 1, 25)).not.toBeNull();
    expect(checkCubeChange(b, ['c1'], 'size', 1, 9)).not.toBeNull();
    expect(checkCubeChange(b, ['c1'], 'size', 1, Number.NaN)).toBe(t('prop.err.number'));
    const e = sample('entity');
    expect(checkCubeChange(e, ['c1'], 'from', 1, 500)).toBeNull();
  });

  it('change one UV offset component per cube', () => {
    const e = sample('entity');
    e.cubes.c1 = { ...e.cubes.c1, uv_offset: [0, 16] };
    e.cubes.c2 = { ...e.cubes.c2, uv_offset: [32, 8] };
    expect(uvOffsetOps(e, ['c1', 'g1', 'c2'], 0, 4)).toEqual([setOp('c1', { uv_offset: [4, 16] }), setOp('c2', { uv_offset: [4, 8] })]);
  });
});

describe('validation and formatting', () => {
  it('formats numbers like the server', () => {
    expect(fmtNum(1)).toBe('1');
    expect(fmtNum(0.1 + 0.2)).toBe('0.3');
    expect(fmtNum(-0)).toBe('0');
    expect(fmtNum(1.23456)).toBe('1.2346');
    expect(fmtNum(-22.5)).toBe('-22.5');
    expect(round4(0.1 + 0.2)).toBe(0.3);
    expect(Object.is(round4(-0.00001), 0)).toBe(true);
  });

  it('parses typed numbers', () => {
    expect(parseNum('1.5')).toBe(1.5);
    expect(parseNum(' -2 ')).toBe(-2);
    expect(parseNum('1,5')).toBe(1.5);
    expect(parseNum('.5')).toBe(0.5);
    expect(parseNum('+3')).toBe(3);
    expect(parseNum('1e2')).toBe(100);
    expect(parseNum('')).toBeNull();
    expect(parseNum('abc')).toBeNull();
    expect(parseNum('1.2.3')).toBeNull();
    expect(parseNum('Infinity')).toBeNull();
    expect(parseNum('1e999')).toBeNull();
  });

  it('checks part names', () => {
    expect(checkPartName('head')).toBeNull();
    expect(checkPartName('頭')).toBeNull();
    expect(checkPartName('')).toBe(t('prop.err.nameEmpty'));
    expect(checkPartName('   ')).toBe(t('prop.err.nameEmpty'));
    expect(checkPartName('x'.repeat(64))).toBeNull();
    expect(checkPartName('x'.repeat(65))).toBe(t('prop.err.nameLong', { n: 64 }));
  });

  it('checks model names like model.ValidResourceName', () => {
    for (const ok of ['wolf', 'big_wolf-2', 'a.b', '0']) expect(checkModelName(ok)).toBeNull();
    for (const bad of ['', 'Wolf', 'a b', 'a/b', 'a.', '.', '..', 'é']) expect(checkModelName(bad)).toBe(t('new.nameInvalid'));
    expect(checkModelName('a'.repeat(100))).toBeNull();
    expect(checkModelName('a'.repeat(101))).toBe(t('new.nameLong', { n: 100 }));
  });

  it('checks texture sizes', () => {
    expect(checkTextureSize(16, 16)).toBeNull();
    expect(checkTextureSize(1, 4096)).toBeNull();
    expect(checkTextureSize(0, 16)).not.toBeNull();
    expect(checkTextureSize(4097, 16)).not.toBeNull();
    expect(checkTextureSize(1.5, 16)).not.toBeNull();
    expect(checkTextureSize(Number.NaN, 16)).not.toBeNull();
  });

  it('knows the default texture sizes', () => {
    expect(defaultTextureSize('entity')).toEqual([64, 64]);
    expect(defaultTextureSize('block')).toEqual([16, 16]);
    expect(defaultTextureSize('item')).toEqual([16, 16]);
  });

  it('builds editor URLs', () => {
    expect(modelHref('entity/wolf')).toBe('?model=entity/wolf');
    expect(modelHref('block/a b')).toBe('?model=block/a%20b');
    expect(new URLSearchParams(modelHref('item/x&y')).get('model')).toBe('item/x&y');
  });
});

describe('ensureEditable', () => {
  function target(canEdit: boolean, holder: 'free' | 'claude' | 'human'): EditTarget & { notes: string[] } {
    const notes: string[] = [];
    return {
      notes,
      doc: sample(),
      selection: [],
      canEdit,
      lock: { holder, label: '', expires_in: 0, requested: false, request_note: '' },
      sendEdit: async (): Promise<AckMessage> => ({ t: 'ack', id: 1, ok: true }),
      select: () => {},
      notify: (text: string) => void notes.push(text),
    };
  }

  it('passes when editing is possible', () => {
    const ed = target(true, 'human');
    expect(ensureEditable(ed)).toBe(true);
    expect(ed.notes).toEqual([]);
  });

  it('explains why editing is not possible', () => {
    const claude = target(false, 'claude');
    expect(ensureEditable(claude)).toBe(false);
    expect(claude.notes).toEqual([t('error.LOCKED_BY_CLAUDE')]);
    const offline = target(false, 'free');
    expect(ensureEditable(offline)).toBe(false);
    expect(offline.notes).toEqual([t('error.DISCONNECTED')]);
  });
});

describe('view helpers', () => {
  it('summarizes the selection for the status bar', () => {
    const doc = sample();
    const sep = t('common.listSep');
    expect(selectionSummary(doc, [])).toBe('');
    expect(selectionSummary(doc, ['nope'])).toBe('');
    expect(selectionSummary(doc, ['c3'])).toBe('c3 c3');
    expect(selectionSummary(doc, ['g1', 'nope', 'c2'])).toBe(['g1 g1', 'c2 c2'].join(sep));
    expect(selectionSummary(doc, ['c1', 'c2', 'c3', 'g1', 'g2'], 2)).toBe(['c1 c1', 'c2 c2', t('status.more', { n: 3 })].join(sep));
  });

  it('finds parts hidden by themselves or by a hidden group', () => {
    const doc = sample();
    expect([...hiddenParts(doc)]).toEqual([]);
    doc.groups.g2 = { ...doc.groups.g2, visible: false };
    doc.cubes.c3 = { ...doc.cubes.c3, visible: false };
    expect([...hiddenParts(doc)].sort()).toEqual(['c2', 'c3', 'g2']);
    doc.groups.g1 = { ...doc.groups.g1, visible: false };
    expect([...hiddenParts(doc)].sort()).toEqual(['c1', 'c2', 'c3', 'g1', 'g2']);
  });

  it('steps numbers with the arrow keys', () => {
    expect(stepValue(1, true, false)).toBe(2);
    expect(stepValue(1, false, false)).toBe(0);
    expect(stepValue(0.2, true, true)).toBe(0.3);
    expect(stepValue(-0.1, true, true)).toBe(0);
    expect(stepValue(16, true, true, true)).toBe(17);
  });

  it('keeps the default texture size in step with the kind', () => {
    expect(textureSizeAfterKindChange('entity', 'block', [64, 64])).toEqual([16, 16]);
    expect(textureSizeAfterKindChange('block', 'item', [16, 16])).toEqual([16, 16]);
    expect(textureSizeAfterKindChange('item', 'entity', [16, 16])).toEqual([64, 64]);
    expect(textureSizeAfterKindChange('entity', 'block', [128, 64])).toEqual([128, 64]);
    expect(textureSizeAfterKindChange('block', 'entity', [32, 32])).toEqual([32, 32]);
  });

  it('navigates the outliner with the keyboard', () => {
    const doc = sample();
    const open = visibleRows(doc, new Set());
    // rows: g1, c1, g2, c2, c3
    expect(treeKey(doc, open, 'g1', 'ArrowDown')).toEqual({ type: 'focus', id: 'c1' });
    expect(treeKey(doc, open, 'c3', 'ArrowDown')).toBeNull();
    expect(treeKey(doc, open, 'g1', 'ArrowUp')).toBeNull();
    expect(treeKey(doc, open, 'c2', 'ArrowUp')).toEqual({ type: 'focus', id: 'g2' });
    expect(treeKey(doc, open, 'c2', 'Home')).toEqual({ type: 'focus', id: 'g1' });
    expect(treeKey(doc, open, 'g1', 'End')).toEqual({ type: 'focus', id: 'c3' });
    expect(treeKey(doc, open, 'g1', 'ArrowRight')).toEqual({ type: 'focus', id: 'c1' });
    expect(treeKey(doc, open, 'c1', 'ArrowRight')).toBeNull();
    expect(treeKey(doc, open, 'g2', 'ArrowLeft')).toEqual({ type: 'collapse', id: 'g2' });
    expect(treeKey(doc, open, 'c2', 'ArrowLeft')).toEqual({ type: 'focus', id: 'g2' });
    expect(treeKey(doc, open, 'c3', 'ArrowLeft')).toBeNull();
    expect(treeKey(doc, open, 'c1', 'Enter')).toBeNull();
    expect(treeKey(doc, open, 'nope', 'ArrowDown')).toBeNull();

    const closed = visibleRows(doc, new Set(['g2']));
    expect(treeKey(doc, closed, 'g2', 'ArrowRight')).toEqual({ type: 'expand', id: 'g2' });
    expect(treeKey(doc, closed, 'g2', 'ArrowLeft')).toEqual({ type: 'focus', id: 'g1' });
    expect(treeKey(doc, closed, 'g2', 'ArrowDown')).toEqual({ type: 'focus', id: 'c3' });
  });
});
