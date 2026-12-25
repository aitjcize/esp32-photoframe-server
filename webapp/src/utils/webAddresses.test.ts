import { describe, expect, it } from 'vitest';
import { addressesIn, addressProblem } from './webAddresses';

describe('web addresses', () => {
  it('are read one from each line', () => {
    expect(addressesIn(' http://a/1.jpg \n\nhttps://b/2.png\n')).toEqual([
      'http://a/1.jpg',
      'https://b/2.png',
    ]);
    expect(addressesIn('')).toEqual([]);
  });

  it('must be there, and all be of the web', () => {
    expect(addressProblem('http://a/1.jpg\nhttps://b')).toBe('');
    expect(addressProblem(' \n')).toContain('Enter');
    for (const bad of ['cam/x.jpg', 'ftp://a/x.jpg', 'http://a\nfile:///x']) {
      expect(addressProblem(bad)).toContain('Each line');
    }
  });
});
