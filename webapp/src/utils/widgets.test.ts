import { describe, expect, it } from 'vitest';
import { addressOf, idFrom, newlyRead, originOf, sourceLink } from './widgets';

describe('widgets people add', () => {
  it('leads to the code that was installed', () => {
    const origin = {
      from: 'github',
      repo: 'Ann/widgets',
      ref: 'main',
      folder: 'my/clock',
      commit: 'abc',
    } as const;
    expect(sourceLink(origin)).toBe(
      'https://github.com/Ann/widgets/tree/abc/my/clock'
    );
    // For a newer one the branch, not that commit
    expect(addressOf(origin)).toBe(
      'https://github.com/Ann/widgets/tree/main/my/clock'
    );
    const alone = { from: 'github', repo: 'Ann/clock', commit: 'abc' } as const;
    expect(sourceLink(alone)).toBe('https://github.com/Ann/clock/tree/abc');
    expect(addressOf(alone)).toBe('https://github.com/Ann/clock');
    expect(sourceLink({ from: 'zip' })).toBe('');
    const odd = { ...origin, ref: 'v#2', folder: 'my clock/100%?' };
    expect(addressOf(odd)).toBe(
      'https://github.com/Ann/widgets/tree/v%232/my%20clock/100%25%3F'
    );
    expect(sourceLink(odd)).toContain('/tree/abc/my%20clock/100%25%3F');
  });

  it('says that nobody looked at those of others', () => {
    for (const from of ['github', 'zip', 'folder'] as const)
      expect(originOf({ from })).toContain('not reviewed');
    expect(originOf({ from: 'agent' })).toContain('your AI agent');
    expect(originOf({ from: 'copy' })).toBe('Yours');
  });

  it('makes an ID from a name', () => {
    expect(idFrom('  My Clock, 2nd! ')).toBe('my-clock-2nd');
    expect(idFrom('時鐘')).toBe('');
  });

  it('tells what an update wants to see besides', () => {
    expect(newlyRead(['a', 'b'], ['a'])).toEqual(['b']);
  });
});
