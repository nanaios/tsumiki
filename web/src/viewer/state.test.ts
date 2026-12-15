import { describe, expect, it } from 'vitest';
import { Election, modelOfText, newer, pollDelay, renderInfo, resultImage, resultText, viewerState, type Channel, type Ticket } from './state';
import { KEYS, TABLES } from './strings';

describe('render results', () => {
  const res = {
    content: [
      { type: 'text', text: '[entity/wolf] rendered iso 512px (texture)' },
      { type: 'image', data: 'iVBORw0K', mimeType: 'image/png' },
    ],
    structuredContent: { model: 'entity/wolf', kind: 'entity', view: 'iso', show: 'texture', yaw: 45, pitch: 30, at: 1700000000000, seq: 3 },
  };

  it('reads the structured content, the text and the image', () => {
    expect(renderInfo(res)).toEqual({ model: 'entity/wolf', kind: 'entity', view: 'iso', show: 'texture', yaw: 45, pitch: 30, at: 1700000000000, seq: 3 });
    expect(resultText(res)).toBe('[entity/wolf] rendered iso 512px (texture)');
    expect(resultImage(res)).toBe('data:image/png;base64,iVBORw0K');
  });

  it('has no camera for the UV sheet', () => {
    const info = renderInfo({ ...res, structuredContent: { model: 'block/box', kind: 'block', show: 'uv', at: 1, seq: 1 } });
    expect(info).toEqual({ model: 'block/box', kind: 'block', view: '', show: 'uv', at: 1, seq: 1 });
  });

  it('falls back to the model ID of the text when the host drops the structured content', () => {
    expect(renderInfo({ content: res.content })).toEqual({ model: 'entity/wolf', kind: '', view: '', show: '', at: 0, seq: 0 });
    expect(modelOfText('[block/Old Chest] rendered')).toBe('block/Old Chest');
    expect(modelOfText('NO_MODEL_SELECTED: no model')).toBe('');
  });

  it('has nothing for errors', () => {
    expect(renderInfo({ isError: true, content: [{ type: 'text', text: '[entity/wolf] INVALID_OP: x' }] })).toBeNull();
    expect(renderInfo(null)).toBeNull();
    expect(resultImage({ content: [{ type: 'text', text: 'x' }] })).toBeNull();
  });
});

describe('viewer states', () => {
  const doc = { id: 'entity/wolf', name: 'wolf', kind: 'entity', uv_mode: 'box', texture_size: [64, 64], root: [], groups: {}, cubes: {}, textures: [] };

  it('reads a full state', () => {
    const st = viewerState({
      structuredContent: { model: 'entity/wolf', version: 'ab.2', rev: 2, doc, textures: { t1: 'AAAA', bad: 3 }, lock: { holder: 'claude', label: 'Paint' }, saved: false, editor: 'http://127.0.0.1:47300/?model=entity/wolf' },
    });
    expect(st).toEqual({
      model: 'entity/wolf',
      version: 'ab.2',
      rev: 2,
      unchanged: false,
      doc,
      textures: { t1: 'AAAA' },
      lock: { holder: 'claude', label: 'Paint' },
      saved: false,
      editor: 'http://127.0.0.1:47300/?model=entity/wolf',
    });
  });

  it('reads an unchanged state', () => {
    expect(viewerState({ structuredContent: { model: 'entity/wolf', version: 'ab.2', rev: 2, unchanged: true } })).toEqual({ model: 'entity/wolf', version: 'ab.2', rev: 2, unchanged: true });
  });

  it('only keeps http editor links', () => {
    const st = viewerState({ structuredContent: { model: 'm', version: 'v', rev: 0, doc, editor: 'javascript:alert(1)' } });
    expect(st.editor).toBeUndefined();
  });

  it('throws the text of errors and malformed answers', () => {
    expect(() => viewerState({ isError: true, content: [{ type: 'text', text: '[entity/x] NOT_FOUND: no model' }] })).toThrow('NOT_FOUND');
    expect(() => viewerState({ content: [] })).toThrow('no state');
    expect(() => viewerState({ structuredContent: { model: 'm', version: 'v', doc: { cubes: {} } } })).toThrow('no model');
  });
});

/** Channels that deliver to every other member, like a BroadcastChannel. */
function bus() {
  const members: Channel[] = [];
  const queue: [Channel, unknown][] = [];
  return {
    channel(): Channel {
      const ch: Channel = {
        onmessage: null,
        postMessage: (data) => {
          for (const m of members) if (m !== ch) queue.push([m, structuredClone(data)]);
        },
        close: () => {
          members.splice(members.indexOf(ch), 1);
        },
      };
      members.push(ch);
      return ch;
    },
    deliver() {
      while (queue.length > 0) {
        const [m, data] = queue.shift()!;
        m.onmessage?.({ data });
      }
    },
  };
}

describe('Election', () => {
  it('orders tickets by time, then number, then ID', () => {
    const t = (id: string, at: number, seq: number): Ticket => ({ id, at, seq });
    expect(newer(t('a', 2, 0), t('b', 1, 9))).toBe(true);
    expect(newer(t('a', 1, 2), t('b', 1, 1))).toBe(true);
    expect(newer(t('b', 1, 1), t('a', 1, 1))).toBe(true);
    expect(newer(t('a', 1, 1), t('a', 1, 1))).toBe(false);
  });

  it('supersedes every view but the newest, in any order of joining', () => {
    const b = bus();
    const out: string[] = [];
    const views = ['old', 'new', 'mid'].map((name) => ({ name, e: new Election(b.channel(), () => out.push(name)) }));
    // The newest mounts first (a reopened conversation mounts lazily).
    views[1].e.join({ id: 'n', at: 300, seq: 3 });
    b.deliver();
    views[0].e.join({ id: 'o', at: 100, seq: 1 });
    b.deliver();
    views[2].e.join({ id: 'm', at: 200, seq: 2 });
    b.deliver();
    expect(out.sort()).toEqual(['mid', 'old']);
    expect(views.map((v) => v.e.superseded)).toEqual([true, false, true]);
    // A newer render later supersedes the live one.
    const latest = new Election(b.channel(), () => out.push('latest'));
    latest.join({ id: 'l', at: 400, seq: 4 });
    b.deliver();
    expect(views[1].e.superseded).toBe(true);
    expect(latest.superseded).toBe(false);
  });

  it('works alone and without a channel', () => {
    const e = new Election(null, () => {
      throw new Error('superseded');
    });
    e.join({ id: 'x', at: 1, seq: 1 });
    expect(e.superseded).toBe(false);
    e.close();
  });
});

describe('pollDelay', () => {
  it('polls every second while the model changes, then less often', () => {
    expect([0, 59_999, 60_000, 599_999, 600_000, 3_600_000].map((ms) => pollDelay(0, ms))).toEqual([1000, 1000, 3000, 3000, 10_000, 10_000]);
  });
  it('backs off after failures', () => {
    expect([1, 2, 3, 4, 5, 20].map((f) => pollDelay(f, 0))).toEqual([2000, 4000, 8000, 15000, 15000, 15000]);
  });
});

describe('viewer strings', () => {
  it('has every key in both languages, with text', () => {
    for (const k of KEYS) {
      expect(TABLES.ja[k], k).toBeTruthy();
      expect(TABLES.en[k], k).toBeTruthy();
    }
    expect(Object.keys(TABLES.en).sort()).toEqual([...KEYS].sort());
  });
});
