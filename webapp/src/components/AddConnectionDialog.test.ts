import { describe, it, expect, afterEach, vi } from 'vitest';
import AddConnectionDialog from './AddConnectionDialog.vue';
import { useConnectionsStore } from '../stores/connections';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

const row = (id: number, source: string, name: string, connected = false) => ({
  id,
  source,
  name,
  connected,
  enabled: true,
  config: {},
  created_at: '',
});

function mountDialog(
  routes: Record<string, any>,
  props: Record<string, any> = {},
  existing: any[] = []
) {
  backend = fakeBackend(routes);
  const pinia = freshPinia();
  const store = useConnectionsStore();
  store.connections = existing;
  wrapper = mountWithVuetify(AddConnectionDialog, {
    pinia,
    props: {
      modelValue: true,
      googleReady: false,
      'onUpdate:modelValue': (v: boolean) =>
        wrapper.setProps({ modelValue: v }),
      ...props,
    },
  });
  return store;
}

const chooseProvider = async (label: string) => {
  const item = Array.from(document.querySelectorAll('.v-list-item')).find(
    (i) => i.querySelector('.v-list-item-title')?.textContent?.trim() === label
  ) as HTMLElement;
  await click(item);
};

describe('AddConnectionDialog', () => {
  it('draws the logos of Immich and Nextcloud', async () => {
    mountDialog({});
    await flushPromises();
    const drawn = [...document.querySelectorAll('.v-list-item')]
      .filter((i) => i.querySelector('.v-icon svg path[d]'))
      .map((i) => i.querySelector('.v-list-item-title')!.textContent!.trim());
    expect(drawn).toEqual(['Immich', 'Nextcloud Memories']);
  });

  it('lists the photo providers and names a second connection with a number', async () => {
    mountDialog({}, {}, [row(1, 'immich', 'Immich')]);
    await flushPromises();
    for (const label of [
      'Immich',
      'Synology Photos',
      'Google Photos',
      'Unsplash',
      'Pexels',
    ]) {
      expect(bodyText()).toContain(label);
    }
    await chooseProvider('Immich');
    expect(bodyText()).toContain('Add Immich');
    expect(inputByLabel('Name').value).toBe('Immich 2');
  });

  it('creates, configures and verifies a connection, then closes', async () => {
    const store = mountDialog({
      'POST connections': (req: any) => ({
        data: row(5, req.body.source, req.body.name),
      }),
      'PUT connections/5': { data: row(5, 'immich', 'Home') },
      'POST connections/5/test': { data: row(5, 'immich', 'Home', true) },
    });
    await chooseProvider('Immich');
    expect(findButton('Connect').disabled).toBe(true);
    await typeInto(inputByLabel('Name'), '  Home ');
    await typeInto(inputByLabel('Immich server URL'), 'http://immich:2283');
    await typeInto(inputByLabel('API key'), 'k');
    await click(findButton('Connect'));
    expect(backend.calls('POST connections')[0].body).toEqual({
      source: 'immich',
      name: 'Home',
    });
    expect(backend.calls('PUT connections/5')[0].body).toEqual({
      config: { url: 'http://immich:2283', api_key: 'k' },
    });
    expect(wrapper.emitted('created')?.[0]?.[0]).toMatchObject({
      id: 5,
      connected: true,
    });
    expect(wrapper.emitted('update:modelValue')).toEqual([[false]]);
    expect(store.byId(5)?.connected).toBe(true);
  });

  it('removes the row again when the user cancels after a failed attempt', async () => {
    const store = mountDialog({
      'POST connections': { data: row(6, 'pexels', 'Pexels') },
      'PUT connections/6': { data: row(6, 'pexels', 'Pexels') },
      'POST connections/6/test': {
        status: 400,
        data: { error: 'invalid key' },
      },
      'DELETE connections/6': { data: {} },
    });
    await chooseProvider('Pexels');
    await typeInto(inputByLabel('Pexels API key'), 'bad');
    await click(findButton('Connect'));
    expect(bodyText()).toContain('Connection failed: invalid key');
    // A retry reuses the row instead of creating another.
    await click(findButton('Connect'));
    expect(backend.calls('POST connections')).toHaveLength(1);
    await click(findButton('Cancel'));
    expect(backend.calls('DELETE connections/6')).toHaveLength(1);
    expect(store.connections).toEqual([]);
    expect(wrapper.emitted('created')).toBeUndefined();
  });

  it('renames the row on a retry with a new name', async () => {
    mountDialog({
      'POST connections': { data: row(7, 'unsplash', 'Unsplash') },
      'PUT connections/7': (req: any) => ({
        data: row(7, 'unsplash', req.body.name ?? 'Unsplash'),
      }),
      'POST connections/7/test': { status: 400, data: { error: 'no' } },
    });
    await chooseProvider('Unsplash');
    await typeInto(inputByLabel('Unsplash Access Key'), 'k');
    await click(findButton('Connect'));
    await typeInto(inputByLabel('Name'), 'Stock');
    await click(findButton('Connect'));
    expect(backend.calls('PUT connections/7').map((r) => r.body)).toEqual([
      { config: { api_key: 'k' } },
      { name: 'Stock' },
      { config: { api_key: 'k' } },
    ]);
  });

  it.each([
    [
      'login failed with code: 403',
      '2FA required: enter the OTP code and connect again.',
    ],
    [
      'login failed with code: 404',
      'The OTP code was not accepted: enter the current code and connect again.',
    ],
  ])('asks for a Synology one-time code on %s', async (err, msg) => {
    mountDialog({
      'POST connections': {
        data: row(9, 'synology_photos', 'Synology Photos'),
      },
      'PUT connections/9': { data: row(9, 'synology_photos', 'x') },
      'POST connections/9/test': { status: 400, data: { error: err } },
    });
    await chooseProvider('Synology Photos');
    expect(() => inputByLabel('OTP code (2FA)')).toThrow();
    await typeInto(inputByLabel('NAS URL'), 'https://nas:5001');
    await typeInto(inputByLabel('Account'), 'me');
    await typeInto(inputByLabel('Password'), 'pw');
    await click(findButton('Connect'));
    expect(bodyText()).toContain(msg);
    await typeInto(inputByLabel('OTP code (2FA)'), '654321');
    await click(findButton('Connect'));
    expect(backend.calls('POST connections/9/test')[1].body).toEqual({
      otp_code: '654321',
    });
  });

  it('back returns to the provider list and discards the attempt', async () => {
    mountDialog({
      'POST connections': { data: row(3, 'pexels', 'Pexels') },
      'PUT connections/3': { status: 500 },
      'DELETE connections/3': { data: {} },
    });
    await chooseProvider('Pexels');
    await typeInto(inputByLabel('Pexels API key'), 'k');
    await click(findButton('Connect'));
    await click(document.querySelector('button[title="Back"]')!);
    expect(backend.calls('DELETE connections/3')).toHaveLength(1);
    expect(bodyText()).toContain('Add a photo source');
  });

  it('points to the System tab until the Google client is configured', async () => {
    mountDialog({});
    await chooseProvider('Google Photos');
    expect(bodyText()).toContain('Enter the Google API client ID and secret');
    expect(findButton('Sign in with Google').disabled).toBe(true);
    await click(findButton('Open'));
    expect(wrapper.emitted('openSystem')).toHaveLength(1);
  });

  it('starts over at the provider list when the parent closes it', async () => {
    mountDialog({});
    await chooseProvider('Google Photos');
    expect(bodyText()).toContain('Add Google Photos');
    // As Settings does for "Open": it closes the dialog itself.
    await wrapper.setProps({ modelValue: false });
    await flushPromises();
    await wrapper.setProps({ modelValue: true });
    await flushPromises();
    expect(bodyText()).toContain('Add a photo source');
    expect(bodyText()).not.toContain('Add Google Photos');
  });

  it('goes straight to the calendar form and on to Google consent', async () => {
    const before = vi.fn(async () => {});
    mountDialog(
      {
        'POST connections': {
          data: row(11, 'google_calendar', 'Google Calendar'),
        },
        'GET connections/11/google/login': {
          data: { url: 'https://consent.example/x' },
        },
      },
      {
        sources: ['google_calendar'],
        googleReady: true,
        beforeGoogleConnect: before,
      }
    );
    await flushPromises();
    expect(bodyText()).toContain('Add Google Calendar');
    expect(bodyText()).toContain('calendar this account should offer');
    await click(findButton('Sign in with Google'));
    expect(before).toHaveBeenCalledTimes(1);
    expect(backend.calls('GET connections/11/google/login')).toHaveLength(1);
    expect(wrapper.emitted('created')?.[0]?.[0]).toMatchObject({ id: 11 });
  });

  describe('Nextcloud Memories', () => {
    afterEach(() => {
      vi.useRealTimers();
      vi.restoreAllMocks();
    });

    it('saves the URL, sends the tab to the sign-in page and closes once access is granted', async () => {
      const tab = {
        closed: false,
        opener: {},
        location: { href: '' },
        close: vi.fn(),
      };
      vi.spyOn(window, 'open').mockReturnValue(tab as any);
      const states = ['pending', 'done'];
      mountDialog({
        'POST connections': { data: row(5, 'nextcloud_memories', 'Cloud') },
        'PUT connections/5': { data: row(5, 'nextcloud_memories', 'Cloud') },
        'POST connections/5/nextcloud/login': {
          data: { login_url: 'https://cloud.example/login/v2/flow/x' },
        },
        'GET connections/5/nextcloud/login': () => ({
          data: { state: states.shift() },
        }),
        'POST connections/5/test': {
          data: {
            ...row(5, 'nextcloud_memories', 'Cloud', true),
            config: { username: 'alice' },
          },
        },
      });
      await chooseProvider('Nextcloud Memories');
      await typeInto(inputByLabel('Nextcloud URL'), 'https://cloud.example');
      vi.useFakeTimers();
      await click(findButton('Sign in with Nextcloud'));
      await vi.advanceTimersByTimeAsync(0);
      expect(backend.calls('PUT connections/5')[0].body).toEqual({
        config: { url: 'https://cloud.example' },
      });
      expect(tab.opener).toBeNull();
      expect(tab.location.href).toBe('https://cloud.example/login/v2/flow/x');
      expect(bodyText()).toContain('Waiting for you to sign in');
      await vi.advanceTimersByTimeAsync(4000);
      expect(wrapper.emitted('created')?.[0]?.[0]).toMatchObject({
        id: 5,
        connected: true,
      });
      expect(wrapper.emitted('update:modelValue')).toEqual([[false]]);
    });

    it('closes the tab and shows why when the sign-in cannot start', async () => {
      const tab = { closed: false, location: { href: '' }, close: vi.fn() };
      vi.spyOn(window, 'open').mockReturnValue(tab as any);
      mountDialog({
        'POST connections': { data: row(6, 'nextcloud_memories', 'Cloud') },
        'PUT connections/6': { data: row(6, 'nextcloud_memories', 'Cloud') },
        'POST connections/6/nextcloud/login': {
          status: 400,
          data: { error: 'not a Nextcloud' },
        },
      });
      await chooseProvider('Nextcloud Memories');
      await typeInto(inputByLabel('Nextcloud URL'), 'https://example.com');
      await click(findButton('Sign in with Nextcloud'));
      await flushPromises();
      expect(tab.close).toHaveBeenCalled();
      expect(bodyText()).toContain('Connection failed: not a Nextcloud');
    });
  });
});
