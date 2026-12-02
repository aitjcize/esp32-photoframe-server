import { describe, it, expect } from 'vitest';
import { getApiError } from './errors';

describe('getApiError', () => {
  it.each([
    [
      { response: { data: { error: 'server says no' } }, message: 'm' },
      'server says no',
    ],
    [{ response: { data: {} }, message: 'Network Error' }, 'Network Error'],
    [{ message: 'timeout' }, 'timeout'],
    [{}, 'Request failed'],
    [undefined, 'Request failed'],
    [null, 'Request failed'],
  ])('%j reads as %j', (e, want) => {
    expect(getApiError(e)).toBe(want);
  });

  it('uses the given fallback', () => {
    expect(getApiError({}, 'Could not save')).toBe('Could not save');
  });
});
