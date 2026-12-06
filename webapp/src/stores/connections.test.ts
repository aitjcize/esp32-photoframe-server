import { describe, it, expect, afterEach, vi } from 'vitest';
import { fakeBackend, freshPinia } from '../test/helpers';
import {
  connectionSubtitle,
  useConnectionsStore,
  type Connection,
} from './connections';

let backend: ReturnType<typeof fakeBackend>;
afterEach(() => backend?.restore());

const conn = (over: Partial<Connection>): Connection => ({
  id: 1,
  source: 'immich',
  name: 'Immich',
  enabled: true,
  connected: true,
  config: {},
  created_at: '',
  ...over,
});

describe('connectionSubtitle', () => {
  it.each([
    ['immich', { url: 'http://nas:2283' }, 'http://nas:2283'],
    ['immich', {}, ''],
    [
      'synology_photos',
      { account: 'me', url: 'https://nas:5001' },
      'me @ https://nas:5001',
    ],
    ['synology_photos', { url: 'https://nas:5001' }, 'https://nas:5001'],
    ['synology_photos', { account: 'me' }, ''],
    [
      'nextcloud_memories',
      { username: 'alice', url: 'https://cloud' },
      'alice @ https://cloud',
    ],
    ['nextcloud_memories', { url: 'https://cloud' }, 'https://cloud'],
    ['google_photos', { email: 'a@b.c' }, 'a@b.c'],
    ['google_calendar', { email: 'cal@b.c' }, 'cal@b.c'],
    ['unsplash', { has_api_key: true }, ''],
  ])('%s with %j reads %j', (source, config, want) => {
    expect(connectionSubtitle(conn({ source, config }))).toBe(want);
  });

  it('copes with a connection without a config', () => {
    expect(
      connectionSubtitle(conn({ source: 'immich', config: undefined as any }))
    ).toBe('');
  });
});

describe('connections store', () => {
  const list = [
    conn({ id: 1, source: 'immich', name: 'A' }),
    conn({ id: 2, source: 'immich', name: 'B', connected: false }),
    conn({ id: 3, source: 'google_photos', name: 'G1' }),
    conn({ id: 4, source: 'google_photos', name: 'G2', connected: false }),
    conn({ id: 5, source: 'unsplash', name: 'U' }),
  ];

  it('fetch loads the list and the getters look into it', async () => {
    backend = fakeBackend({ 'GET connections': { data: list } });
    freshPinia();
    const store = useConnectionsStore();
    expect(store.loaded).toBe(false);
    await store.fetch();
    expect(store.loaded).toBe(true);
    expect(store.loading).toBe(false);
    expect(store.byId(3)?.name).toBe('G1');
    expect(store.byId(99)).toBeUndefined();
    expect(store.bySource('immich').map((c) => c.id)).toEqual([1, 2]);
    expect(store.hasSeveral('immich')).toBe(true);
    expect(store.hasSeveral('unsplash')).toBe(false);
    expect(store.googleConnected().map((c) => c.id)).toEqual([3]);
  });

  it('fetch treats a null body as no connections and resets loading on failure', async () => {
    backend = fakeBackend({ 'GET connections': { data: null } });
    freshPinia();
    const store = useConnectionsStore();
    await store.fetch();
    expect(store.connections).toEqual([]);
    backend.routes['GET connections'] = { status: 500 };
    await expect(store.fetch()).rejects.toMatchObject({
      response: { status: 500 },
    });
    expect(store.loading).toBe(false);
  });

  it('create, update, test and refreshOne upsert the returned connection', async () => {
    backend = fakeBackend({
      'POST connections': { data: conn({ id: 10, name: 'New' }) },
      'PUT connections/10': (req) => ({
        data: conn({ id: 10, name: req.body.name ?? 'New' }),
      }),
      'POST connections/10/test': { data: conn({ id: 10, name: 'Tested' }) },
      'GET connections/10': { data: conn({ id: 10, name: 'Fresh' }) },
    });
    freshPinia();
    const store = useConnectionsStore();
    await store.create({ source: 'immich', name: 'New' });
    expect(store.connections).toHaveLength(1);
    await store.update(10, { name: 'Renamed' });
    expect(store.byId(10)?.name).toBe('Renamed');
    await store.test(10);
    expect(store.byId(10)?.name).toBe('Tested');
    await store.refreshOne(10);
    expect(store.connections).toHaveLength(1);
    expect(store.byId(10)?.name).toBe('Fresh');
  });

  it('test sends the one-time code only when one is given', async () => {
    backend = fakeBackend({
      'POST connections/2/test': { data: conn({ id: 2 }) },
    });
    freshPinia();
    const store = useConnectionsStore();
    await store.test(2);
    await store.test(2, '123456');
    expect(backend.seen.map((r) => r.body)).toEqual([
      {},
      { otp_code: '123456' },
    ]);
  });

  it('remove drops the connection and its count', async () => {
    backend = fakeBackend({ 'DELETE connections/1': { data: {} } });
    freshPinia();
    const store = useConnectionsStore();
    store.connections = [conn({ id: 1 }), conn({ id: 2 })];
    store.counts = { 1: 5, 2: 6 };
    await store.remove(1);
    expect(store.connections.map((c) => c.id)).toEqual([2]);
    expect(store.counts).toEqual({ 2: 6 });
  });

  it('logout refreshes the connection afterwards', async () => {
    backend = fakeBackend({
      'POST connections/1/logout': { data: {} },
      'GET connections/1': { data: conn({ id: 1, connected: false }) },
    });
    freshPinia();
    const store = useConnectionsStore();
    store.connections = [conn({ id: 1, connected: true })];
    await store.logout(1);
    expect(store.byId(1)?.connected).toBe(false);
  });

  it('fetchCount stores the count, and keeps the old one on failure', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    backend = fakeBackend({
      'GET connections/1/count': { data: { count: 12 } },
      'GET connections/2/count': { data: {} },
      'GET connections/3/count': { status: 500 },
    });
    freshPinia();
    const store = useConnectionsStore();
    store.counts = { 3: 4 };
    await store.fetchCount(1);
    await store.fetchCount(2);
    await store.fetchCount(3);
    expect(store.counts).toEqual({ 1: 12, 2: 0, 3: 4 });
  });

  it('syncStatus normalizes what the server reports', async () => {
    backend = fakeBackend({
      'GET connections/1/sync-status': {
        data: { running: 1, last_error: 'timeout' },
      },
      'GET connections/2/sync-status': { data: { last_error: 42 } },
      'GET connections/3/sync-status': { data: null },
    });
    freshPinia();
    const store = useConnectionsStore();
    await expect(store.syncStatus(1)).resolves.toEqual({
      running: true,
      last_error: 'timeout',
    });
    await expect(store.syncStatus(2)).resolves.toEqual({
      running: false,
      last_error: '',
    });
    await expect(store.syncStatus(3)).resolves.toEqual({
      running: false,
      last_error: '',
    });
  });

  it('topics and setTopics read the topic list, empty when absent', async () => {
    backend = fakeBackend({
      'GET connections/5/topics': { data: { topics: ['sea', 'sky'] } },
      'POST connections/5/topics': (req) => ({
        data: { topics: req.body.topics.slice(0, 1) },
      }),
      'GET connections/6/topics': { data: {} },
    });
    freshPinia();
    const store = useConnectionsStore();
    await expect(store.topics(5)).resolves.toEqual(['sea', 'sky']);
    await expect(store.setTopics(5, ['a', 'b'])).resolves.toEqual(['a']);
    await expect(store.topics(6)).resolves.toEqual([]);
  });

  it('the album helpers hit their endpoints and default to empty lists', async () => {
    backend = fakeBackend({
      'GET connections/1/remote-albums': { data: null },
      'GET connections/1/remote-folders': { data: null },
      'GET albums': { data: [{ id: 1 }] },
      'POST connections/1/sync-albums': { data: {} },
      'GET connections/1/calendars': { data: null },
      'GET connections/1/google/login': { data: { url: 'https://consent' } },
      'POST connections/1/sync': { data: {} },
    });
    freshPinia();
    const store = useConnectionsStore();
    await expect(store.remoteAlbums(1)).resolves.toEqual([]);
    await expect(store.remoteFolders(1)).resolves.toEqual([]);
    await expect(store.syncedAlbums(1)).resolves.toEqual([{ id: 1 }]);
    expect(backend.calls('GET albums')[0].query).toEqual({
      connection_id: '1',
    });
    await store.saveSyncAlbums(1, { album_ids: ['x'], favorites: true });
    expect(backend.calls('POST connections/1/sync-albums')[0].body).toEqual({
      album_ids: ['x'],
      favorites: true,
    });
    await expect(store.calendars(1)).resolves.toEqual([]);
    await expect(store.googleLoginUrl(1)).resolves.toBe('https://consent');
    await store.sync(1);
    expect(backend.calls('POST connections/1/sync')).toHaveLength(1);
  });

  it('starts a Nextcloud sign-in and reads its progress', async () => {
    backend = fakeBackend({
      'POST connections/8/nextcloud/login': {
        data: { login_url: 'https://cloud/flow' },
      },
      'GET connections/8/nextcloud/login': { data: { state: 'pending' } },
    });
    freshPinia();
    const store = useConnectionsStore();
    await expect(store.nextcloudLoginStart(8)).resolves.toBe(
      'https://cloud/flow'
    );
    await expect(store.nextcloudLoginStatus(8)).resolves.toEqual({
      state: 'pending',
    });
  });

  it('clearPhotos turns sync off; clearPhotosKeepSync leaves it on; both zero the count', async () => {
    backend = fakeBackend({
      'DELETE gallery/photos': { data: {} },
      'POST connections/2/clear': { data: {} },
    });
    freshPinia();
    const store = useConnectionsStore();
    store.counts = { 1: 9, 2: 8 };
    await store.clearPhotos(1);
    await store.clearPhotosKeepSync(2);
    expect(backend.calls('DELETE gallery/photos')[0].query).toEqual({
      connection_id: '1',
    });
    expect(backend.calls('POST connections/2/clear')).toHaveLength(1);
    expect(store.counts).toEqual({ 1: 0, 2: 0 });
  });
});
