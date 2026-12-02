import { describe, it, expect } from 'vitest';
import { matchesAlbum, sortCheckedFirst } from './albums';

describe('matchesAlbum', () => {
  it.each([
    ['Family 2024', '', true],
    ['Family 2024', 'fam', true],
    ['Family 2024', 'FAMILY', true],
    ['Family 2024', '2025', false],
    ['', 'x', false],
    [undefined as any, 'x', false],
    [undefined as any, '', true],
  ])('%j against %j is %s', (name, q, want) => {
    expect(matchesAlbum(name, q)).toBe(want);
  });
});

describe('sortCheckedFirst', () => {
  it('puts checked albums first, each group alphabetical regardless of case', () => {
    const checked = new Set(['zoo', 'Beach']);
    const albums = [
      { name: 'zoo' },
      { name: 'apple' },
      { name: 'Beach' },
      { name: 'Cars' },
      { name: undefined },
    ];
    const sorted = [...albums].sort(
      sortCheckedFirst('name', (a) => checked.has(a.name))
    );
    expect(sorted.map((a) => a.name)).toEqual([
      'Beach',
      'zoo',
      undefined,
      'apple',
      'Cars',
    ]);
  });
});
