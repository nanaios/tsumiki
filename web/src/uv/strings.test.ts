import { describe, expect, it } from 'vitest';
import { _tables, tr, type StrKey } from './strings';

function placeholders(s: string): string[] {
  return [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort();
}

describe('UV panel strings', () => {
  it('has every key in Japanese and English with the same placeholders', () => {
    const { ja, en } = _tables;
    expect(Object.keys(en).sort()).toEqual(Object.keys(ja).sort());
    for (const k of Object.keys(ja) as StrKey[]) {
      expect(ja[k].trim(), k).not.toBe('');
      expect(en[k].trim(), k).not.toBe('');
      expect(placeholders(en[k]), k).toEqual(placeholders(ja[k]));
    }
  });

  it('fills placeholders', () => {
    const s = tr('label.resizeTexture', { tex: 't1', w: 32, h: 16 });
    expect(s).toContain('t1');
    expect(s).toContain('32');
    expect(s).toContain('16');
    expect(s).not.toContain('{');
  });
});
