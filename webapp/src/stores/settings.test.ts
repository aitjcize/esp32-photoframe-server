import { describe, it, expect, afterEach } from 'vitest';
import { fakeBackend, freshPinia } from '../test/helpers';
import { useSettingsStore } from './settings';

let backend: ReturnType<typeof fakeBackend>;
afterEach(() => backend?.restore());

describe('settings store', () => {
  it('fetchSettings loads the settings and clears loading', async () => {
    backend = fakeBackend({
      'GET settings': {
        data: { orientation: 'portrait', has_openai_api_key: true },
      },
    });
    freshPinia();
    const store = useSettingsStore();
    const pending = store.fetchSettings();
    expect(store.loading).toBe(true);
    await pending;
    expect(store.loading).toBe(false);
    expect(store.settings).toEqual({
      orientation: 'portrait',
      has_openai_api_key: true,
    });
  });

  it('fetchSettings records a failure', async () => {
    backend = fakeBackend({ 'GET settings': { status: 500 } });
    freshPinia();
    const store = useSettingsStore();
    await store.fetchSettings();
    expect(store.error).toMatch(/500/);
    expect(store.loading).toBe(false);
  });

  it('never keeps a saved secret, only whether one is stored', async () => {
    backend = fakeBackend({ 'POST settings': { data: {} } });
    freshPinia();
    const store = useSettingsStore();
    store.settings = { orientation: 'landscape', has_google_api_key: true };
    await store.saveSettings({
      orientation: 'portrait',
      openai_api_key: 'sk-new',
      telegram_bot_token: '',
    });
    expect(store.settings).toEqual({
      orientation: 'portrait',
      has_openai_api_key: true,
      has_google_api_key: true,
    });
    expect(backend.seen[0].body).toEqual({
      settings: {
        orientation: 'portrait',
        openai_api_key: 'sk-new',
        telegram_bot_token: '',
      },
      clear: [],
    });
  });

  it('a blank secret keeps the stored flag; clearing one drops it', async () => {
    backend = fakeBackend({ 'POST settings': { data: {} } });
    freshPinia();
    const store = useSettingsStore();
    store.settings = {
      has_google_client_secret: true,
      has_telegram_bot_token: true,
    };
    await store.saveSettings(
      { google_client_secret: '', telegram_bot_token: '' },
      ['telegram_bot_token']
    );
    expect(store.settings.has_google_client_secret).toBe(true);
    expect(store.settings.has_telegram_bot_token).toBe(false);
    expect('google_client_secret' in store.settings).toBe(false);
    expect(backend.seen[0].body.clear).toEqual(['telegram_bot_token']);
  });

  it('a failed save keeps the old settings and rethrows', async () => {
    backend = fakeBackend({
      'POST settings': { status: 400, data: { error: 'bad' } },
    });
    freshPinia();
    const store = useSettingsStore();
    store.settings = { orientation: 'landscape' };
    await expect(
      store.saveSettings({ orientation: 'portrait' })
    ).rejects.toMatchObject({ response: { status: 400 } });
    expect(store.settings).toEqual({ orientation: 'landscape' });
    expect(store.error).toMatch(/400/);
  });
});
