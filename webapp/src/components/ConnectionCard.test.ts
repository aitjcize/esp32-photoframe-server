import { describe, it, expect, afterEach, vi } from 'vitest';
import ConnectionCard from './ConnectionCard.vue';
import { useConnectionsStore, type Connection } from '../stores/connections';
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

const immich = (over: Partial<Connection> = {}): Connection => ({
  id: 3,
  source: 'immich',
  name: 'Home Immich',
  enabled: true,
  connected: false,
  config: {},
  created_at: '',
  ...over,
});
const synology = (over: Partial<Connection> = {}): Connection =>
  immich({ id: 4, source: 'synology_photos', name: 'NAS', ...over });
const nextcloud = (over: Partial<Connection> = {}): Connection =>
  immich({ id: 8, source: 'nextcloud_memories', name: 'Cloud', ...over });

function mountCard(
  connection: Connection,
  routes: Record<string, any> = {},
  answers: boolean[] = []
) {
  backend = fakeBackend(routes);
  const pinia = freshPinia();
  const store = useConnectionsStore();
  store.connections = [connection];
  const props = {
    confirm: vi.fn(async () => answers.shift() ?? true),
    showMessage: vi.fn(),
    inform: vi.fn(async () => {}),
  };
  wrapper = mountWithVuetify(ConnectionCard, {
    pinia,
    props: { connection, ...props },
  });
  // The card renders the store's copy, as Settings passes it.
  store.$subscribe(() => {
    const c = store.byId(connection.id);
    if (c) wrapper.setProps({ connection: c });
  });
  return { store, ...props };
}

const connectedImmichRoutes = (over: Record<string, any> = {}) => ({
  'GET connections/3/count': { data: { count: 42 } },
  'GET connections/3/remote-albums': {
    data: [
      { id: 'a1', albumName: 'Holidays' },
      { id: 'a2', albumName: 'Pets' },
    ],
  },
  'GET albums': {
    data: [
      { external_id: '__favorites__', sync_enabled: true, kind: 'favorites' },
      { external_id: 'a1', sync_enabled: true, kind: 'album' },
      { external_id: 'a2', sync_enabled: false, kind: 'album' },
    ],
  },
  'POST connections/3/sync-albums': { data: {} },
  ...over,
});

describe('ConnectionCard credentials', () => {
  it('connects an Immich server once URL and key are entered', async () => {
    const { showMessage } = mountCard(immich(), {
      'PUT connections/3': (req: any) => ({
        data: immich({
          config: { url: req.body.config.url, has_api_key: true },
        }),
      }),
      'POST connections/3/test': {
        data: immich({
          connected: true,
          config: { url: 'http://immich:2283', has_api_key: true },
        }),
      },
      ...connectedImmichRoutes(),
    });
    await flushPromises();
    expect(findButton('Connect').disabled).toBe(true);
    await typeInto(inputByLabel('Immich Server URL'), 'http://immich:2283');
    expect(findButton('Connect').disabled).toBe(true);
    await typeInto(inputByLabel('API Key'), 'key-1');
    await click(findButton('Connect'));
    expect(backend.calls('PUT connections/3')[0].body).toEqual({
      config: { url: 'http://immich:2283', api_key: 'key-1' },
      enabled: true,
    });
    expect(backend.calls('POST connections/3/test')[0].body).toEqual({});
    expect(showMessage).toHaveBeenCalledWith('Connection Successful!');
    await flushPromises();
    expect(bodyText()).toContain('Connected to Immich (http://immich:2283)');
    expect(bodyText()).toContain('42 photos synced');
  });

  it('keeps a stored key on the same server, but asks again for a new one', async () => {
    mountCard(
      immich({ config: { url: 'http://immich:2283', has_api_key: true } })
    );
    await flushPromises();
    const key = inputByLabel('API Key');
    expect(key.placeholder).toBe('(unchanged)');
    expect(findButton('Connect').disabled).toBe(false);
    await typeInto(inputByLabel('Immich Server URL'), 'http://IMMICH:2283/');
    expect(findButton('Connect').disabled).toBe(false);
    await typeInto(inputByLabel('Immich Server URL'), 'http://other:2283');
    expect(findButton('Connect').disabled).toBe(true);
    expect(bodyText()).toContain('Enter it again for the new server address');
  });

  it('asks for the one-time code when Synology wants 2FA', async () => {
    const { showMessage } = mountCard(synology(), {
      'PUT connections/4': { data: synology() },
      'POST connections/4/test': {
        status: 400,
        data: { error: 'login failed with code: 403' },
      },
    });
    await flushPromises();
    await typeInto(inputByLabel('NAS URL'), 'https://nas:5001');
    await typeInto(inputByLabel('Account'), 'me');
    await typeInto(inputByLabel('Password'), 'pw');
    await click(inputByLabel('Skip Certificate Verification (Insecure)'));
    await click(findButton('Connect'));
    expect(backend.calls('PUT connections/4')[0].body.config).toEqual({
      url: 'https://nas:5001',
      account: 'me',
      password: 'pw',
      skip_cert: true,
    });
    expect(showMessage).toHaveBeenCalledWith(
      '2FA Required! Please enter OTP code and Connect again.',
      true
    );
    await typeInto(inputByLabel('OTP Code (If 2FA enabled)'), '123456');
    await click(findButton('Connect'));
    expect(backend.calls('POST connections/4/test')[1].body).toEqual({
      otp_code: '123456',
    });
  });

  it('reports any other connection failure', async () => {
    const { showMessage } = mountCard(immich(), {
      'PUT connections/3': { status: 400, data: { error: 'bad url' } },
    });
    await flushPromises();
    await typeInto(inputByLabel('Immich Server URL'), 'x');
    await typeInto(inputByLabel('API Key'), 'k');
    await click(findButton('Connect'));
    expect(showMessage).toHaveBeenCalledWith(
      'Connection Failed: bad url',
      true
    );
  });
});

describe('ConnectionCard albums', () => {
  it('ticks what is synced and saves a new selection after a pause', async () => {
    mountCard(
      immich({ connected: true, config: { url: 'u' } }),
      connectedImmichRoutes()
    );
    await flushPromises();
    expect(inputByLabel('Favorites').checked).toBe(true);
    expect(inputByLabel('Holidays').checked).toBe(true);
    expect(inputByLabel('Pets').checked).toBe(false);
    expect(backend.calls('POST connections/3/sync-albums')).toHaveLength(0);
    await click(inputByLabel('Pets'));
    await vi.waitFor(
      () =>
        expect(backend.calls('POST connections/3/sync-albums')).toHaveLength(1),
      { timeout: 2000 }
    );
    expect(backend.calls('POST connections/3/sync-albums')[0].body).toEqual({
      album_ids: ['a1', 'a2'],
      favorites: true,
      all: false,
      memories: false,
    });
  });

  it('picks Synology folders and All Photos next to the albums', async () => {
    let selectionLoadedFirst = false;
    mountCard(synology({ connected: true, config: { url: 'https://nas' } }), {
      'GET connections/4/count': { data: { count: 3 } },
      'GET connections/4/remote-albums': {
        data: [{ id: 7, name: 'Trip album' }],
      },
      // A slow folder walk must not run before the saved selection is in
      'GET connections/4/remote-folders': () => {
        selectionLoadedFirst = backend.calls('GET albums').length > 0;
        return {
          data: [
            { id: 'folder:10', name: '/2023' },
            { id: 'folder:20', name: '/2024' },
          ],
        };
      },
      'GET albums': {
        data: [
          { external_id: '__all__', sync_enabled: true, kind: 'virtual' },
          { external_id: '7', sync_enabled: true, kind: 'album' },
          { external_id: 'folder:10', sync_enabled: true, kind: 'folder' },
        ],
      },
      'POST connections/4/sync-albums': { data: {} },
    });
    await flushPromises();
    expect(bodyText()).toContain('Folders to sync');
    expect(selectionLoadedFirst).toBe(true);
    expect(inputByLabel('All Photos (entire Personal Space)').checked).toBe(
      true
    );
    expect(inputByLabel('Trip album').checked).toBe(true);
    expect(inputByLabel('/2023').checked).toBe(true);
    expect(inputByLabel('/2024').checked).toBe(false);
    // Synology has no favorites or memories
    expect(bodyText()).not.toContain('Favorites');

    await click(inputByLabel('/2024'));
    await vi.waitFor(
      () =>
        expect(backend.calls('POST connections/4/sync-albums')).toHaveLength(1),
      { timeout: 2000 }
    );
    expect(backend.calls('POST connections/4/sync-albums')[0].body).toEqual({
      album_ids: ['7', 'folder:10', 'folder:20'],
      favorites: false,
      all: true,
      memories: false,
    });
  });

  it('still lists Synology albums when the folder listing fails', async () => {
    mountCard(synology({ connected: true, config: { url: 'https://nas' } }), {
      'GET connections/4/count': { data: { count: 0 } },
      'GET connections/4/remote-albums': {
        data: [{ id: 7, name: 'Trip album' }],
      },
      'GET albums': { data: [] },
    });
    const error = vi.spyOn(console, 'error').mockImplementation(() => {});
    await flushPromises();
    expect(inputByLabel('Trip album').checked).toBe(false);
    expect(bodyText()).toContain('No folders found.');
    expect(error).toHaveBeenCalledWith(
      'Failed to load folders',
      expect.anything()
    );
    error.mockRestore();
  });

  it('offers to sync a changed selection when the user moves on', async () => {
    const { confirm, showMessage } = mountCard(
      immich({ connected: true, config: { url: 'u' } }),
      connectedImmichRoutes({ 'POST connections/3/sync': { data: {} } })
    );
    await flushPromises();
    const card = wrapper.vm as any;
    await card.promptIfDirty();
    expect(confirm).not.toHaveBeenCalled();
    await click(inputByLabel('All Photos (entire library)'));
    await card.promptIfDirty();
    expect(confirm).toHaveBeenCalledWith(
      'You changed which albums Home Immich syncs. Sync now to apply the changes?'
    );
    expect(backend.calls('POST connections/3/sync')).toHaveLength(1);
    expect(showMessage).toHaveBeenCalledWith(
      'Sync started — importing in the background.'
    );
    expect(wrapper.emitted('synced')).toEqual([['immich']]);
    // Asked once only.
    await card.promptIfDirty();
    expect(confirm).toHaveBeenCalledTimes(1);
  });

  it('puts an unticked album back when a frame still uses it', async () => {
    const { inform } = mountCard(
      immich({ connected: true, config: { url: 'u' } }),
      connectedImmichRoutes({
        'GET albums': () => ({
          data: [{ external_id: 'a1', sync_enabled: true, kind: 'album' }],
        }),
        'POST connections/3/sync-albums': {
          status: 409,
          data: { code: 'in_use', devices: [{ id: 1, name: 'Kitchen' }] },
        },
      })
    );
    await flushPromises();
    await click(inputByLabel('Holidays'));
    expect(inputByLabel('Holidays').checked).toBe(false);
    await vi.waitFor(() => expect(inform).toHaveBeenCalled(), {
      timeout: 2000,
    });
    expect(inform).toHaveBeenCalledWith(
      expect.stringContaining(
        'An album you unticked is used by the frame Kitchen.'
      ),
      'Album in use'
    );
    await flushPromises();
    expect(inputByLabel('Holidays').checked).toBe(true);
  });

  it('refreshes the album list on request and says when the session expired', async () => {
    const { showMessage } = mountCard(
      immich({ connected: true, config: { url: 'u' } }),
      connectedImmichRoutes()
    );
    await flushPromises();
    await click(findButton('Refresh albums'));
    expect(showMessage).toHaveBeenCalledWith('Albums loaded!');
    backend.routes['GET connections/3/remote-albums'] = {
      status: 401,
      data: { error: 'session expired' },
    };
    backend.routes['GET connections/3'] = {
      data: immich({ connected: false }),
    };
    await click(findButton('Refresh albums'));
    expect(showMessage).toHaveBeenCalledWith(
      'Session expired or Unauthorized. Please connect again.',
      true
    );
    await flushPromises();
    expect(bodyText()).toContain('Not connected');
  });

  it('saves the memory and auto-sync options', async () => {
    mountCard(
      immich({
        connected: true,
        config: {
          url: 'u',
          auto_sync_enabled: false,
          auto_sync_interval_minutes: 180,
        },
      }),
      connectedImmichRoutes({
        'PUT connections/3': {
          data: immich({ connected: true, config: { url: 'u' } }),
        },
      })
    );
    await flushPromises();
    await click(inputByLabel('Auto Sync Album'));
    expect(backend.calls('PUT connections/3')[0].body).toEqual({
      config: {
        memory_mode: 'all',
        auto_sync_enabled: true,
        auto_sync_interval_minutes: 180,
      },
    });
  });
});

describe('ConnectionCard actions', () => {
  it('renames on Enter, and ignores an unchanged or empty name', async () => {
    mountCard(immich(), {
      'PUT connections/3': (req: any) => ({
        data: immich({ name: req.body.name }),
      }),
    });
    await flushPromises();
    const rename = () =>
      click(document.querySelector('button[title="Rename"]')!);
    await rename();
    const field = document.querySelector(
      '.connection-name-field input'
    ) as HTMLInputElement;
    await typeInto(field, '  Family server ');
    field.dispatchEvent(
      new KeyboardEvent('keyup', { key: 'Enter', bubbles: true })
    );
    await flushPromises();
    expect(backend.calls('PUT connections/3')[0].body).toEqual({
      name: 'Family server',
    });
    expect(bodyText()).toContain('Family server');
    await rename();
    const again = document.querySelector(
      '.connection-name-field input'
    ) as HTMLInputElement;
    await typeInto(again, '   ');
    again.dispatchEvent(
      new KeyboardEvent('keyup', { key: 'Enter', bubbles: true })
    );
    await flushPromises();
    expect(backend.calls('PUT connections/3')).toHaveLength(1);
  });

  it('deletes after confirmation and tells Settings', async () => {
    const { confirm, store } = mountCard(
      immich(),
      { 'DELETE connections/3': { data: {} } },
      [false, true]
    );
    await flushPromises();
    const del = document.querySelector(
      'button[title="Delete this connection and its photos"]'
    )!;
    await click(del);
    expect(backend.calls('DELETE connections/3')).toHaveLength(0);
    await click(del);
    expect(confirm).toHaveBeenLastCalledWith(
      'Delete the connection "Home Immich"? Its synced photos and album selections are removed from this server.'
    );
    expect(backend.calls('DELETE connections/3')).toHaveLength(1);
    expect(store.connections).toEqual([]);
    expect(wrapper.emitted('deleted')).toEqual([[3]]);
    expect(wrapper.emitted('synced')).toEqual([['immich']]);
  });

  it('names the frames when the connection is in use', async () => {
    const { inform, store } = mountCard(immich(), {
      'DELETE connections/3': {
        status: 409,
        data: { code: 'in_use', devices: [{ id: 1, name: 'Hall' }] },
      },
    });
    await flushPromises();
    await click(
      document.querySelector(
        'button[title="Delete this connection and its photos"]'
      )!
    );
    expect(inform).toHaveBeenCalledWith(
      'The connection "Home Immich" is used by the frame Hall. Change their Image Source under Settings → Devices first, then try again.',
      'Connection in use'
    );
    expect(store.connections).toHaveLength(1);
    expect(wrapper.emitted('deleted')).toBeUndefined();
  });

  it('clears the photos and disconnects a Synology account', async () => {
    const { showMessage, store } = mountCard(
      synology({
        connected: true,
        config: { url: 'https://nas', account: 'me' },
      }),
      {
        'GET connections/4/count': { data: { count: 3 } },
        'GET connections/4/remote-albums': {
          data: [{ id: 7, name: 'Shared trip', shared_with_me: true }],
        },
        'GET albums': { data: [] },
        'DELETE gallery/photos': { data: {} },
        'POST connections/4/logout': { data: {} },
        'GET connections/4': { data: synology({ connected: false }) },
      }
    );
    await flushPromises();
    expect(bodyText()).toContain(
      'Connected to Synology Photos (me @ https://nas)'
    );
    expect(bodyText()).toContain('Shared with me');
    await click(findButton('Clear All Photos'));
    expect(backend.calls('DELETE gallery/photos')[0].query).toEqual({
      connection_id: '4',
    });
    expect(store.counts[4]).toBe(0);
    expect(showMessage).toHaveBeenCalledWith('All photos deleted.');
    await click(findButton('Disconnect'));
    expect(backend.calls('POST connections/4/logout')).toHaveLength(1);
    expect(showMessage).toHaveBeenCalledWith('Disconnected.');
    await flushPromises();
    expect(bodyText()).toContain('Not connected');
  });

  it('reports a sync that fails on an expired session', async () => {
    const { showMessage } = mountCard(
      immich({ connected: true, config: { url: 'u' } }),
      connectedImmichRoutes({
        'POST connections/3/sync': { status: 401, data: { error: 'x' } },
      })
    );
    await flushPromises();
    await click(findButton('Sync Now'));
    expect(showMessage).toHaveBeenCalledWith(
      'Session expired. Please connect again.',
      true
    );
    backend.routes['POST connections/3/sync'] = {
      status: 500,
      data: { error: 'busy' },
    };
    await click(findButton('Sync Now'));
    expect(showMessage).toHaveBeenCalledWith('Sync Failed: busy', true);
  });
});

describe('ConnectionCard Nextcloud', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  const signedIn = nextcloud({
    connected: true,
    config: { url: 'https://cloud.example', username: 'alice' },
  });
  const albumRoutes = {
    'GET connections/8/count': { data: { count: 2 } },
    'GET connections/8/remote-albums': {
      data: [
        { id: 'bob/Party', name: 'Party', owner: 'bob', shared_with_me: true },
      ],
    },
    'GET albums': { data: [] },
  };

  it('signs in through the login flow and reports the account', async () => {
    const tab = { closed: false, location: { href: '' }, close: vi.fn() };
    vi.spyOn(window, 'open').mockReturnValue(tab as any);
    const states = ['done'];
    const { showMessage } = mountCard(nextcloud(), {
      'PUT connections/8': (req: any) => ({
        data: nextcloud({ config: { url: req.body.config.url } }),
      }),
      'POST connections/8/nextcloud/login': {
        data: { login_url: 'https://cloud.example/login/v2/flow/x' },
      },
      'GET connections/8/nextcloud/login': () => ({
        data: { state: states.shift() },
      }),
      'POST connections/8/test': { data: signedIn },
      ...albumRoutes,
    });
    await flushPromises();
    expect(findButton('Sign in with Nextcloud').disabled).toBe(true);
    await typeInto(inputByLabel('Nextcloud URL'), 'https://cloud.example');
    vi.useFakeTimers();
    await click(findButton('Sign in with Nextcloud'));
    await vi.advanceTimersByTimeAsync(0);
    expect(backend.calls('PUT connections/8')[0].body).toEqual({
      config: { url: 'https://cloud.example' },
      enabled: true,
    });
    expect(tab.location.href).toBe('https://cloud.example/login/v2/flow/x');
    await vi.advanceTimersByTimeAsync(2000);
    vi.useRealTimers();
    await flushPromises();
    expect(showMessage).toHaveBeenCalledWith('Signed in as alice.');
  });

  it('reports a failed sign-in and closes the tab', async () => {
    const tab = { closed: false, location: { href: '' }, close: vi.fn() };
    vi.spyOn(window, 'open').mockReturnValue(tab as any);
    const { showMessage } = mountCard(nextcloud(), {
      'PUT connections/8': { data: nextcloud() },
      'POST connections/8/nextcloud/login': {
        data: { login_url: 'javascript:alert(1)' },
      },
    });
    await flushPromises();
    await typeInto(inputByLabel('Nextcloud URL'), 'https://cloud.example');
    await click(findButton('Sign in with Nextcloud'));
    await flushPromises();
    expect(tab.location.href).toBe('');
    expect(tab.close).toHaveBeenCalled();
    expect(showMessage).toHaveBeenCalledWith(
      'Sign-in failed: Nextcloud returned an invalid sign-in link.',
      true
    );
  });

  it('shows the account and its shared albums, and signs out', async () => {
    const { showMessage } = mountCard(signedIn, {
      ...albumRoutes,
      'POST connections/8/logout': { data: {} },
      'GET connections/8': {
        data: nextcloud({ config: { url: 'https://cloud.example' } }),
      },
    });
    await flushPromises();
    expect(bodyText()).toContain('alice @ https://cloud.example');
    expect(bodyText()).toContain('Party');
    await click(findButton('Sign out'));
    expect(backend.calls('POST connections/8/logout')).toHaveLength(1);
    expect(showMessage).toHaveBeenCalledWith('Signed out.');
  });
});
