// Small documents for the viewport's unit tests (not used by the app).

import { boxUVRects } from '../lib/boxuv';
import { DIRS, type Cube, type Dir, type Doc, type Face, type Group, type Kind, type Vec3 } from '../lib/types';

export function face(uv: [number, number, number, number], texture = 't1', rotation = 0): Face {
  return { uv, texture, rotation, cullface: '', tintindex: -1, enabled: true };
}

export function cube(id: string, from: Vec3, size: Vec3, opts: Partial<Cube> = {}): Cube {
  const faces = {} as Record<Dir, Face>;
  for (const d of DIRS) faces[d] = face([0, 0, 16, 16]);
  return {
    id,
    name: id,
    parent: '',
    from,
    size,
    origin: [from[0] + size[0] / 2, from[1] + size[1] / 2, from[2] + size[2] / 2],
    rotation: [0, 0, 0],
    inflate: 0,
    mirror: false,
    uv_offset: [0, 0],
    visible: true,
    faces,
    ...opts,
  };
}

/** A cube with Box UV faces (as the server's SyncBoxUV makes them). */
export function boxCube(id: string, from: Vec3, size: Vec3, uvOffset: [number, number], opts: Partial<Cube> = {}): Cube {
  const c = cube(id, from, size, { uv_offset: uvOffset, ...opts });
  const rects = boxUVRects(size, uvOffset, c.mirror);
  for (const d of DIRS) c.faces[d] = face(rects[d], '');
  return c;
}

export function group(id: string, origin: Vec3, children: string[], opts: Partial<Group> = {}): Group {
  return { id, name: id, parent: '', origin, rotation: [0, 0, 0], visible: true, children, ...opts };
}

/** A document from groups and cubes; parents are filled in from the groups' children. */
export function doc(kind: Kind, root: string[], parts: (Cube | Group)[], textureSize: [number, number] = [16, 16]): Doc {
  const d: Doc = {
    id: `${kind}/test`,
    name: 'test',
    kind,
    uv_mode: kind === 'entity' ? 'box' : 'per_face',
    texture_size: textureSize,
    root,
    groups: {},
    cubes: {},
    textures: [{ id: 't1', name: 'test', path: 'test.png', width: textureSize[0], height: textureSize[1], palette: [] }],
  };
  for (const p of parts) {
    if ('children' in p) d.groups[p.id] = p;
    else d.cubes[p.id] = p;
  }
  for (const g of Object.values(d.groups)) for (const c of g.children) {
    const n = d.cubes[c] ?? d.groups[c];
    if (n) n.parent = g.id;
  }
  return d;
}
