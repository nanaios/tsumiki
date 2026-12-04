import { describe, expect, it } from 'vitest';
import { _tables, tr, type StringKey } from './strings';

function placeholders(s: string): string[] {
  return [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
}

describe('viewport strings', () => {
  it('has the same keys and placeholders in Japanese and English', () => {
    const { ja, en } = _tables;
    expect(Object.keys(ja).sort()).toEqual(Object.keys(en).sort());
    for (const k of Object.keys(ja) as StringKey[]) {
      expect(ja[k].length, k).toBeGreaterThan(0);
      expect(en[k].length, k).toBeGreaterThan(0);
      expect(placeholders(ja[k]), k).toEqual(placeholders(en[k]));
    }
  });

  it('fills placeholders', () => {
    const s = tr('move', { target: 'c3' });
    expect(s).toContain('c3');
    expect(s).not.toContain('{target}');
  });
});
