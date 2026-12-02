import { describe, it, expect, afterEach } from 'vitest';
import FramePasswordPrompt from './FramePasswordPrompt.vue';
import { useFramePasswordPrompt } from '../composables/useFramePasswordPrompt';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
  useFramePasswordPrompt().reset();
});

const device = (over: Record<string, any> = {}) =>
  ({
    id: 3,
    name: 'Study',
    host: 'study.local',
    auth_required: true,
    auth_failed_at: '2026-10-01T10:00:00Z',
    http_password_set: false,
    ...over,
  }) as any;

describe('FramePasswordPrompt', () => {
  it('says the server has no password and stores the one typed', async () => {
    backend = fakeBackend({
      'PUT devices/3/http-password': {
        data: {
          http_password_set: true,
          verified: true,
          auth_required: false,
          auth_failed_at: null,
        },
      },
    });
    wrapper = mountWithVuetify(FramePasswordPrompt);
    const d = device();
    const result = useFramePasswordPrompt().promptFramePassword(d);
    await flushPromises();
    expect(bodyText()).toContain('Study now requires a password');
    expect(bodyText()).toContain('this server has none for it');
    expect(bodyText()).toContain('Refusing since');
    expect(findButton('Save').disabled).toBe(true);
    await typeInto(inputByLabel('Frame password'), 'pw');
    await click(findButton('Save'));
    await expect(result).resolves.toEqual({ saved: true, verified: true });
    expect(d.auth_required).toBe(false);
    expect(backend.seen[0].body).toEqual({ http_password: 'pw' });
  });

  it('shows the frame rejecting a password in place, and Not now closes it', async () => {
    backend = fakeBackend({
      'PUT devices/3/http-password': {
        status: 409,
        data: { code: 'frame_auth_required', error: 'The frame rejected it.' },
      },
    });
    wrapper = mountWithVuetify(FramePasswordPrompt);
    const result = useFramePasswordPrompt().promptFramePassword(
      device({ http_password_set: true, name: '' })
    );
    await flushPromises();
    expect(bodyText()).toContain('study.local now requires a password');
    expect(bodyText()).toContain('refuses the password this server has');
    await typeInto(inputByLabel('Frame password'), 'wrong');
    await click(findButton('Save'));
    expect(bodyText()).toContain('The frame rejected it.');
    await click(findButton('Not now'));
    await expect(result).resolves.toEqual({ saved: false });
  });
});
