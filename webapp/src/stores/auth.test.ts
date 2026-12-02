import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { fakeBackend, freshPinia } from '../test/helpers';
import { useAuthStore } from './auth';

let backend: ReturnType<typeof fakeBackend>;

beforeEach(() => {
  localStorage.clear();
});
afterEach(() => backend?.restore());

describe('auth store', () => {
  it('starts logged in when a token was stored by an earlier visit', () => {
    localStorage.setItem('token', 'remembered');
    freshPinia();
    const auth = useAuthStore();
    expect(auth.token).toBe('remembered');
    expect(auth.isLoggedIn).toBe(true);
  });

  it('setToken logs in and persists, logout forgets both', () => {
    freshPinia();
    const auth = useAuthStore();
    expect(auth.isLoggedIn).toBe(false);
    auth.setToken('t1');
    expect(auth.isLoggedIn).toBe(true);
    expect(localStorage.getItem('token')).toBe('t1');
    auth.logout();
    expect(auth.isLoggedIn).toBe(false);
    expect(localStorage.getItem('token')).toBeNull();
  });

  it('checkStatus reports whether the server has an admin yet', async () => {
    backend = fakeBackend({
      'GET auth/status': { data: { initialized: true } },
    });
    freshPinia();
    const auth = useAuthStore();
    const pending = auth.checkStatus();
    expect(auth.loading).toBe(true);
    await pending;
    expect(auth.isInitialized).toBe(true);
    expect(auth.loading).toBe(false);
  });

  it('checkStatus leaves the state alone when the server cannot be reached', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {});
    backend = fakeBackend({ 'GET auth/status': { status: 502 } });
    freshPinia();
    const auth = useAuthStore();
    await auth.checkStatus();
    expect(auth.isInitialized).toBe(false);
    expect(auth.loading).toBe(false);
  });

  it('generateToken returns the new token and reloads the token list', async () => {
    const tokens = [{ id: 1, name: 'Old' }];
    backend = fakeBackend({
      'POST auth/tokens': (req) => {
        tokens.push({ id: 2, name: req.body.name });
        return { data: { token: 'device-token' } };
      },
      'GET auth/tokens': () => ({ data: [...tokens] }),
    });
    freshPinia();
    const auth = useAuthStore();
    await expect(auth.generateToken('Kitchen', 4)).resolves.toBe(
      'device-token'
    );
    expect(backend.calls('POST auth/tokens')[0].body).toEqual({
      name: 'Kitchen',
      device_id: 4,
    });
    expect(auth.tokens.map((t) => t.name)).toEqual(['Old', 'Kitchen']);
  });

  it('generateToken leaves an unbound token without a device id', async () => {
    backend = fakeBackend({
      'POST auth/tokens': { data: { token: 'x' } },
      'GET auth/tokens': { data: null },
    });
    freshPinia();
    const auth = useAuthStore();
    await auth.generateToken('Spare');
    expect(backend.calls('POST auth/tokens')[0].body).toEqual({
      name: 'Spare',
    });
    expect(auth.tokens).toEqual([]);
  });

  it('fetchTokens records the error message instead of throwing', async () => {
    backend = fakeBackend({ 'GET auth/tokens': { status: 500 } });
    freshPinia();
    const auth = useAuthStore();
    await auth.fetchTokens();
    expect(auth.error).toMatch(/500/);
  });

  it('updateTokenDevice and revokeToken refresh the list, and rethrow failures', async () => {
    let list = [{ id: 1, device_id: null as number | null }];
    backend = fakeBackend({
      'PUT auth/tokens/1': (req) => {
        list = [{ id: 1, device_id: req.body.device_id }];
        return { data: {} };
      },
      'DELETE auth/tokens/1': () => {
        list = [];
        return { data: {} };
      },
      'DELETE auth/tokens/9': { status: 404, data: { error: 'not found' } },
      'GET auth/tokens': () => ({ data: list }),
    });
    freshPinia();
    const auth = useAuthStore();
    await auth.updateTokenDevice(1, 7);
    expect(auth.tokens).toEqual([{ id: 1, device_id: 7 }]);
    await auth.revokeToken(1);
    expect(auth.tokens).toEqual([]);
    await expect(auth.revokeToken(9)).rejects.toMatchObject({
      response: { status: 404 },
    });
  });
});
