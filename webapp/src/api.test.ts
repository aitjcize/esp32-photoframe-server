import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { fakeBackend } from './test/helpers';
import {
  addDevice,
  changeFramePassword,
  deleteDevice,
  deletePhoto,
  getDeviceConfig,
  getSettings,
  getStatus,
  listDevices,
  listPhotos,
  listSessions,
  pushToDevice,
  deletePage,
  getHomeEntities,
  savePage,
  showPage,
  refreshDevice,
  wakeDevice,
  revokeSession,
  rotateJWTSecret,
  setDeviceHttpPassword,
  updateAccount,
  updateDevice,
  updateDeviceConfig,
  updateSettings,
} from './api';

let backend: ReturnType<typeof fakeBackend>;

beforeEach(() => {
  localStorage.clear();
  window.history.replaceState({}, '', '/');
});
afterEach(() => backend?.restore());

describe('api request interceptor', () => {
  it('sends the stored session token as a bearer token', async () => {
    backend = fakeBackend({ 'GET settings': { data: {} } });
    localStorage.setItem('token', 'tok-123');
    await getSettings();
    expect(backend.seen[0].headers.Authorization).toBe('Bearer tok-123');
  });

  it('sends no Authorization header without a stored token', async () => {
    backend = fakeBackend({ 'GET status': { data: { version: 'v1' } } });
    await expect(getStatus()).resolves.toEqual({ version: 'v1' });
    expect(backend.seen[0].headers.Authorization).toBeUndefined();
  });
});

describe('api 401 handling', () => {
  const unauthorized = (error: string) => ({ status: 401, data: { error } });

  it('signs out on a dashboard token failure', async () => {
    backend = fakeBackend({
      'GET devices': unauthorized('invalid or expired authentication token'),
    });
    localStorage.setItem('token', 'stale');
    await expect(listDevices()).rejects.toMatchObject({
      response: { status: 401 },
    });
    expect(localStorage.getItem('token')).toBeNull();
  });

  it('keeps the session when a connection endpoint reports its NAS session expired', async () => {
    backend = fakeBackend({
      'GET connections/4/remote-albums': unauthorized(
        'synology: not logged in'
      ),
    });
    localStorage.setItem('token', 'good');
    await expect(
      import('./api').then(({ api }) => api.get('/connections/4/remote-albums'))
    ).rejects.toMatchObject({ response: { status: 401 } });
    expect(localStorage.getItem('token')).toBe('good');
  });

  it('signs out when a connection endpoint fails on the dashboard token itself', async () => {
    backend = fakeBackend({
      'GET connections/4': unauthorized('missing authentication token'),
    });
    localStorage.setItem('token', 'stale');
    const { api } = await import('./api');
    await expect(api.get('/connections/4')).rejects.toMatchObject({
      response: { status: 401 },
    });
    expect(localStorage.getItem('token')).toBeNull();
  });

  it('does not clear the token again while already on the login page', async () => {
    backend = fakeBackend({
      'GET settings': unauthorized('invalid authentication token'),
    });
    window.history.replaceState({}, '', '/login');
    localStorage.setItem('token', 'kept');
    await expect(getSettings()).rejects.toMatchObject({
      response: { status: 401 },
    });
    expect(window.location.pathname).toBe('/login');
    expect(localStorage.getItem('token')).toBe('kept');
  });

  it('leaves a refused login to the login form', async () => {
    backend = fakeBackend({
      'POST auth/login': unauthorized('Invalid credentials'),
    });
    window.history.replaceState({}, '', '/');
    localStorage.setItem('token', 'kept');
    const { api } = await import('./api');
    await expect(
      api.post('auth/login', { username: 'admin', password: 'x' })
    ).rejects.toMatchObject({ response: { status: 401 } });
    expect(window.location.pathname).toBe('/');
    expect(localStorage.getItem('token')).toBe('kept');
  });

  it('passes other errors through untouched', async () => {
    backend = fakeBackend({
      'GET devices': { status: 500, data: { error: 'boom' } },
    });
    localStorage.setItem('token', 'good');
    await expect(listDevices()).rejects.toMatchObject({
      response: { status: 500, data: { error: 'boom' } },
    });
    expect(localStorage.getItem('token')).toBe('good');
  });
});

describe('api endpoint wrappers', () => {
  it('updateSettings sends the values and the secrets to clear', async () => {
    backend = fakeBackend({ 'POST settings': { data: { ok: true } } });
    await updateSettings({ a: '1' }, ['openai_api_key']);
    await updateSettings({ b: '2' });
    expect(backend.seen.map((r) => r.body)).toEqual([
      { settings: { a: '1' }, clear: ['openai_api_key'] },
      { settings: { b: '2' }, clear: [] },
    ]);
  });

  it('updateDevice fills defaults for the optional fields', async () => {
    backend = fakeBackend({ 'PUT devices/7': { data: { id: 7 } } });
    await updateDevice(
      7,
      'Kitchen',
      'kitchen.local',
      'portrait',
      true,
      false,
      true,
      false,
      1.5,
      2.5
    );
    expect(backend.seen[0].body).toEqual({
      name: 'Kitchen',
      host: 'kitchen.local',
      orientation: 'portrait',
      enable_collage: true,
      show_date: false,
      show_photo_date: true,
      show_weather: false,
      weather_lat: 1.5,
      weather_lon: 2.5,
      ai_provider: '',
      ai_model: '',
      ai_prompt: '',
      layout: 'photo_overlay',
      display_mode: 'cover',
      show_calendar: false,
      calendar_id: '',
      date_format: '',
      source: '',
      image_connection_id: null,
      background_color: '',
      calendar_connection_id: null,
    });
  });

  it('updateDevice passes every optional field through when given', async () => {
    backend = fakeBackend({ 'PUT devices/3': { data: {} } });
    await updateDevice(
      3,
      'n',
      'h',
      'landscape',
      false,
      true,
      false,
      true,
      0,
      0,
      'openai',
      'gpt-image-2.6-flare',
      'a cat',
      'side_panel',
      'fit',
      true,
      'cal@x',
      '2006-01-02',
      'immich',
      'black',
      11,
      12,
      6,
      'oldest_first'
    );
    expect(backend.seen[0].body).toMatchObject({
      ai_provider: 'openai',
      ai_model: 'gpt-image-2.6-flare',
      ai_prompt: 'a cat',
      layout: 'side_panel',
      display_mode: 'fit',
      show_calendar: true,
      calendar_id: 'cal@x',
      date_format: '2006-01-02',
      source: 'immich',
      background_color: 'black',
      calendar_connection_id: 11,
      image_connection_id: 12,
      max_calendar_events: 6,
      rotation_order: 'oldest_first',
    });
  });

  it('listPhotos only sends the paging parameters that are set', async () => {
    backend = fakeBackend({ 'GET gallery/photos': { data: { photos: [] } } });
    await listPhotos();
    await listPhotos('immich', 24, 48);
    await listPhotos('gallery', 0, 0);
    expect(backend.seen.map((r) => r.query)).toEqual([
      {},
      { source: 'immich', limit: '24', offset: '48' },
      { source: 'gallery' },
    ]);
  });

  it.each([
    [
      'addDevice',
      () =>
        addDevice({
          host: 'f.local',
          enable_collage: false,
          show_date: false,
          show_weather: false,
          weather_lat: 0,
          weather_lon: 0,
          http_password: 'pw',
        }),
      'POST devices',
      { host: 'f.local', http_password: 'pw' },
    ],
    [
      'setDeviceHttpPassword',
      () => setDeviceHttpPassword(5, 'secret'),
      'PUT devices/5/http-password',
      { http_password: 'secret' },
    ],
    [
      'changeFramePassword',
      () => changeFramePassword(5, 'new', 'f.local'),
      'POST devices/5/frame-password',
      { password: 'new', host: 'f.local' },
    ],
    [
      'pushToDevice',
      () => pushToDevice(2, 99),
      'POST devices/2/push',
      { image_id: 99 },
    ],
    [
      'savePage of a new page',
      () => savePage(2, { name: 'A', layout: 'dashboard', items: [] }),
      'POST devices/2/pages',
      { name: 'A', layout: 'dashboard', items: [] },
    ],
    [
      'savePage of one there is',
      () => savePage(2, { id: 5, name: 'A', layout: 'dashboard', items: [] }),
      'PUT devices/2/pages/5',
      { name: 'A', layout: 'dashboard', items: [] },
    ],
    [
      'updateDeviceConfig',
      () => updateDeviceConfig(2, { config: { auto_rotate: true } }),
      'PUT devices/2/config',
      { config: { auto_rotate: true } },
    ],
    [
      'updateAccount',
      () => updateAccount('old', 'newuser', 'newpass'),
      'POST auth/account',
      { old_password: 'old', new_username: 'newuser', new_password: 'newpass' },
    ],
  ])(
    '%s sends its payload to the right endpoint',
    async (_n, call, key, body) => {
      const [method, path] = key.split(' ');
      backend = fakeBackend({ [key]: { data: { ok: true } } });
      await expect(call()).resolves.toEqual({ ok: true });
      expect(backend.seen).toHaveLength(1);
      expect(backend.seen[0]).toMatchObject({ method, path });
      expect(backend.seen[0].body).toMatchObject(body);
    }
  );

  it.each([
    ['wakeDevice', () => wakeDevice(4), 'POST devices/4/wake'],
    ['refreshDevice', () => refreshDevice(4), 'POST devices/4/refresh'],
    ['deleteDevice', () => deleteDevice(4), 'DELETE devices/4'],
    ['getDeviceConfig', () => getDeviceConfig(4), 'GET devices/4/config'],
    ['deletePhoto', () => deletePhoto(6), 'DELETE gallery/photos/6'],
    ['listSessions', () => listSessions(), 'GET auth/sessions'],
    ['revokeSession', () => revokeSession(3), 'DELETE auth/sessions/3'],
    ['rotateJWTSecret', () => rotateJWTSecret(), 'POST auth/rotate-secret'],
  ])('%s returns the response body of %s', async (_n, call, key) => {
    backend = fakeBackend({ [key]: { data: { from: key } } });
    await expect(call()).resolves.toEqual({ from: key });
    expect(backend.calls(key)).toHaveLength(1);
  });

  it('shows and deletes a page, and asks for entities of some kinds', async () => {
    const entities = [{ id: 'todo.a', name: 'A' }];
    backend = fakeBackend({
      'POST devices/2/push': { data: {} },
      'DELETE devices/2/pages/5': { data: {} },
      'GET home-assistant/entities': { data: { connected: true, entities } },
    });
    await showPage(2, 5);
    await deletePage(2, 5);
    await getHomeEntities(['todo', 'calendar']);
    await expect(getHomeEntities()).resolves.toEqual({
      connected: true,
      entities,
    });
    expect(backend.seen.map((r) => [r.method, r.path])).toEqual([
      ['POST', 'devices/2/push'],
      ['DELETE', 'devices/2/pages/5'],
      ['GET', 'home-assistant/entities'],
      ['GET', 'home-assistant/entities'],
    ]);
    expect(backend.seen[0].body).toEqual({ page_id: 5 });
    expect(backend.seen.slice(2).map((r) => r.query)).toEqual([
      { domain: 'todo,calendar' },
      {},
    ]);
  });
});
