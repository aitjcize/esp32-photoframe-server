import { describe, it, expect } from 'vitest';
import { inUseMessage } from './inUse';

const inUse = (devices: { id: number; name: string }[]) => ({
  response: { status: 409, data: { code: 'in_use', devices } },
});

describe('inUseMessage', () => {
  it('names the one frame using it', () => {
    expect(
      inUseMessage(inUse([{ id: 1, name: 'Kitchen' }]), 'The album "A"')
    ).toBe(
      'The album "A" is used by the frame Kitchen. Change their Image Source under Settings → Devices first, then try again.'
    );
  });

  it('counts and lists several frames, with a custom hint', () => {
    expect(
      inUseMessage(
        inUse([
          { id: 1, name: 'Kitchen' },
          { id: 2, name: 'Hall' },
        ]),
        'The connection "NAS"',
        'Pick another.'
      )
    ).toBe(
      'The connection "NAS" is used by 2 frames: Kitchen, Hall. Pick another.'
    );
  });

  it('copes with a 409 that lists no devices', () => {
    expect(
      inUseMessage({ response: { status: 409, data: { code: 'in_use' } } }, 'X')
    ).toMatch(/^X is used by 0 frames: \./);
  });

  it.each([
    [{ response: { status: 409, data: { code: 'frame_auth_required' } } }],
    [{ response: { status: 400, data: { code: 'in_use' } } }],
    [{ message: 'Network Error' }],
    [undefined],
  ])('is null for any other error (%j)', (e) => {
    expect(inUseMessage(e, 'X')).toBeNull();
  });
});
