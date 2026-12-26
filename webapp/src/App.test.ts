import { describe, it, expect, afterEach, beforeEach } from 'vitest';
import App from './App.vue';
import { useAuthStore } from './stores/auth';
import { useFramePasswordPrompt } from './composables/useFramePasswordPrompt';
import {
  bodyText,
  click,
  fakeBackend,
  findButton,
  flushPromises,
  freshPinia,
  mountWithVuetify,
} from './test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;

beforeEach(() => localStorage.clear());
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

async function mountApp(initialized: boolean, token?: string) {
  if (token) localStorage.setItem('token', token);
  backend = fakeBackend({
    'GET status': { data: { version: 'v1.20.0' } },
    'GET auth/status': { data: { initialized } },
  });
  const pinia = freshPinia();
  wrapper = mountWithVuetify(App, {
    pinia,
    global: {
      stubs: { Settings: { template: '<div class="settings-stub" />' } },
    },
  });
  await flushPromises();
}

describe('App', () => {
  it('asks for an admin account on a fresh server', async () => {
    await mountApp(false);
    expect(bodyText()).toContain('Create an admin account to get started');
    expect(bodyText()).toContain('ESP32 PhotoFrame Server v1.20.0');
  });

  it('links to the project next to the version', async () => {
    await mountApp(true);
    const link = [...document.querySelectorAll('a')].find(
      (a) => a.textContent === 'Star on GitHub'
    );
    expect(link?.href).toBe('https://github.com/aitjcize/esp32-photoframe');
    // In a tab of its own: the dashboard stays open
    expect(link?.target).toBe('_blank');
  });

  it('asks to log in once the server has an admin', async () => {
    await mountApp(true);
    expect(bodyText()).toContain('Login');
    expect(document.querySelector('.settings-stub')).toBeNull();
  });

  it('shows the settings when logged in, and Logout signs out', async () => {
    await mountApp(true, 'tok');
    expect(document.querySelector('.settings-stub')).not.toBeNull();
    await click(findButton('Logout'));
    expect(useAuthStore().isLoggedIn).toBe(false);
    expect(localStorage.getItem('token')).toBeNull();
    expect(document.querySelector('.settings-stub')).toBeNull();
  });

  it('drops an open frame password prompt on logout', async () => {
    await mountApp(true, 'tok');
    const prompt = useFramePasswordPrompt();
    void prompt.promptFramePassword({ id: 1, name: 'A', host: 'a' } as any);
    await flushPromises();
    prompt.state.password = 'typed';
    useAuthStore().logout();
    await flushPromises();
    expect(prompt.state.show).toBe(false);
    expect(prompt.state.password).toBe('');
    expect(prompt.state.device).toBeNull();
  });

  it('omits the version footer when the status call fails', async () => {
    backend = fakeBackend({
      'GET status': { status: 500 },
      'GET auth/status': { data: { initialized: true } },
    });
    wrapper = mountWithVuetify(App, { pinia: freshPinia() });
    await flushPromises();
    expect(bodyText()).not.toContain('ESP32 PhotoFrame Server v');
  });
});
