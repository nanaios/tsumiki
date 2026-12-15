import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';
import { _tables, hasKey, t } from './i18n';

const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();

/**
 * Source files of the editor (not tests), relative to src/. The in-chat
 * viewer (src/viewer/) is left out: it has its own typed string table.
 */
function sources(): { name: string; text: string }[] {
  const root = fileURLToPath(new URL('..', import.meta.url));
  const out: { name: string; text: string }[] = [];
  const walk = (dir: string) => {
    for (const entry of readdirSync(dir)) {
      const p = join(dir, entry);
      if (statSync(p).isDirectory()) {
        if (p !== join(root, 'viewer')) walk(p);
      }
      else if (/\.(ts|svelte)$/.test(entry) && !entry.endsWith('.test.ts')) {
        out.push({ name: p.slice(root.length), text: readFileSync(p, 'utf8') });
      }
    }
  };
  walk(root);
  return out;
}

describe('string tables', () => {
  it('have the same keys and placeholders in Japanese and English', () => {
    const { ja, en } = _tables;
    expect(Object.keys(en).sort()).toEqual(Object.keys(ja).sort());
    for (const key of Object.keys(ja) as (keyof typeof ja)[]) {
      expect(placeholders(en[key]), key).toEqual(placeholders(ja[key]));
      expect(ja[key].trim(), key).not.toBe('');
      expect(en[key].trim(), key).not.toBe('');
    }
  });

  it('contain the texts the spec prescribes', () => {
    expect(_tables.ja['lock.claudeWith']).toBe('Claude が編集中：{label}');
    expect(_tables.ja['lock.forceButton']).toBe('強制解除…');
    expect(_tables.ja['lock.giveToClaude']).toBe('Claude に渡す');
    expect(_tables.ja['lock.forceMessage']).toBe('Claude の作業を止めて編集権を取りますか？ Claude のこれまでの変更は残ります');
    expect(_tables.ja['notFound.title']).toBe('モデルが見つかりません');
  });

  it('fill placeholders and fall back to the key', () => {
    expect(t('status.more', { n: 3 })).toBe(t('status.more').replace('{n}', '3'));
    expect(t('no.such.key')).toBe('no.such.key');
    expect(hasKey('lock.free')).toBe(true);
    expect(hasKey('no.such.key')).toBe(false);
  });

  it('have every key the code asks for', () => {
    const missing: string[] = [];
    for (const { name, text } of sources()) {
      // t('key' ...) and t(cond ? 'a' : 'b' ...)
      for (const m of text.matchAll(/\bt\(\s*'([^']+)'/g)) if (!hasKey(m[1])) missing.push(`${name}: ${m[1]}`);
      for (const m of text.matchAll(/\bt\(\s*[^,()'`]*\?\s*'([^']+)'\s*:\s*'([^']+)'/g)) {
        for (const k of [m[1], m[2]]) if (!hasKey(k)) missing.push(`${name}: ${k}`);
      }
    }
    expect(missing).toEqual([]);
  });

  it('have the keys built at run time', () => {
    const dynamic = [
      ...['entity', 'block', 'item'].map((k) => `kind.${k}`),
      ...['box', 'per_face'].map((m) => `uvMode.${m}`),
      ...['free', 'claude', 'human'].map((h) => `holder.${h}`),
      ...['textured', 'solid', 'wireframe'].map((d) => `display.${d}`),
      ...['move', 'resize', 'rotate', 'pivot', 'pen', 'eraser', 'fill', 'gradient', 'picker', 'line', 'rect'].map((x) => `tool.${x}`),
      ...['edit', 'paint'].map((m) => `mode.${m}`),
    ];
    for (const k of dynamic) expect(hasKey(k), k).toBe(true);
  });
});
