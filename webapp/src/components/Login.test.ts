import { describe, it, expect, afterEach, beforeEach } from 'vitest';
import Login from './Login.vue';
import Setup from './Setup.vue';
import { useAuthStore } from '../stores/auth';
import {
  bodyText,
  fakeBackend,
  flushPromises,
  inputByLabel,
  mountWithVuetify,
  typeInto,
} from '../test/helpers';

let wrapper: ReturnType<typeof mountWithVuetify>;
let backend: ReturnType<typeof fakeBackend>;
beforeEach(() => localStorage.clear());
afterEach(() => {
  wrapper?.unmount();
  backend?.restore();
});

async function submit() {
  await wrapper.find('form').trigger('submit');
  await flushPromises();
}

describe('Login', () => {
  it('stores the token of a successful login', async () => {
    backend = fakeBackend({ 'POST auth/login': { data: { token: 'jwt' } } });
    wrapper = mountWithVuetify(Login);
    await typeInto(inputByLabel('Username'), 'admin');
    await typeInto(inputByLabel('Password'), 'pw');
    await submit();
    expect(backend.seen[0].body).toEqual({ username: 'admin', password: 'pw' });
    expect(useAuthStore().isLoggedIn).toBe(true);
    expect(localStorage.getItem('token')).toBe('jwt');
  });

  it('shows the server error and stays logged out', async () => {
    backend = fakeBackend({
      'POST auth/login': {
        status: 401,
        data: { error: 'Invalid credentials' },
      },
    });
    window.history.replaceState({}, '', '/login');
    wrapper = mountWithVuetify(Login);
    await submit();
    expect(bodyText()).toContain('Invalid credentials');
    expect(useAuthStore().isLoggedIn).toBe(false);
  });

  it('falls back to a generic message without one from the server', async () => {
    backend = fakeBackend({ 'POST auth/login': { status: 500 } });
    wrapper = mountWithVuetify(Login);
    await submit();
    expect(bodyText()).toContain('Login failed');
  });
});

describe('Setup', () => {
  it('registers the admin, logs in and rechecks the status', async () => {
    backend = fakeBackend({
      'POST auth/register': { data: { token: 'first' } },
      'GET auth/status': { data: { initialized: true } },
    });
    wrapper = mountWithVuetify(Setup);
    await typeInto(inputByLabel('Username'), 'owner');
    await typeInto(inputByLabel('Password'), 'secret1');
    await submit();
    expect(backend.calls('POST auth/register')[0].body).toEqual({
      username: 'owner',
      password: 'secret1',
    });
    const auth = useAuthStore();
    expect(auth.token).toBe('first');
    expect(auth.isInitialized).toBe(true);
  });

  it('shows why registration failed', async () => {
    backend = fakeBackend({
      'POST auth/register': {
        status: 403,
        data: { error: 'Admin already exists' },
      },
    });
    wrapper = mountWithVuetify(Setup);
    await submit();
    expect(bodyText()).toContain('Admin already exists');
    expect(useAuthStore().isLoggedIn).toBe(false);
  });

  it('does not log in when the server returns no token', async () => {
    backend = fakeBackend({ 'POST auth/register': { data: {} } });
    wrapper = mountWithVuetify(Setup);
    await submit();
    expect(useAuthStore().isLoggedIn).toBe(false);
    expect(backend.calls('GET auth/status')).toHaveLength(0);
  });
});
