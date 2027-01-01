import type { Page } from '@playwright/test';
import {
  choose,
  confirm,
  dialog,
  expect,
  openTab,
  snackbar,
  test,
} from './support/fixtures';
import { ADMIN } from './support/server';

async function openSecurity(page: Page) {
  await openTab(page, 'Settings', 'Security');
  await expect(
    page.getByRole('heading', { name: 'Active sessions' })
  ).toBeVisible();
}

const signedOut = async (page: Page) => {
  await expect(page.getByLabel('Username')).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem('token'))).toBeNull();
};

test('device tokens are generated once, bound to a frame and revoked', async ({
  app,
  server,
  frame,
}) => {
  const f = await frame({ name: 'Token Frame' });
  const device = await server.api('POST', 'devices', {
    host: f.host,
    enable_collage: false,
    show_date: false,
    show_weather: false,
    weather_lat: 0,
    weather_lon: 0,
  });
  await app.reload();
  await openSecurity(app);
  await expect(app.getByText('No active tokens found.')).toBeVisible();

  await app.getByRole('button', { name: 'Generate', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Please enter a name for the token.');

  await app.getByLabel('Token name (e.g. Living Room Frame)').fill('Hallway');
  await choose(app, app.getByLabel('Used by'), 'Token Frame');
  await app.getByRole('button', { name: 'Generate', exact: true }).click();
  await expect(
    app.locator('.v-alert').filter({ hasText: 'Token generated!' })
  ).toBeVisible();
  const token = await app.locator('.v-alert input[readonly]').inputValue();
  expect(token.length).toBeGreaterThan(20);

  const row = app.locator('tbody tr').filter({ hasText: 'Hallway' });
  await expect(row).toContainText('Token Frame');
  const [listed] = await server.api('GET', 'auth/tokens');
  expect(listed).toMatchObject({ name: 'Hallway', device_id: device.id });
  expect(JSON.stringify(listed)).not.toContain(token);

  // The token works for what a frame does.
  const sync = await fetch(`${server.url}/api/device-config/sync`, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'application/json',
    },
    body: '{}',
  });
  expect(sync.status).not.toBe(401);

  await row.getByRole('button', { name: 'Revoke' }).click();
  await confirm(app);
  await expect(snackbar(app)).toHaveText('Token revoked.');
  await expect(app.getByText('No active tokens found.')).toBeVisible();
  const after = await fetch(`${server.url}/api/device-config/sync`, {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${token}`,
      'Content-Type': 'application/json',
    },
    body: '{}',
  });
  expect(after.status).toBe(401);
});

test('a token for an agent builds pages and nothing else', async ({
  app,
  server,
}, testInfo) => {
  await openSecurity(app);
  await app.getByLabel('Token name (e.g. Living Room Frame)').fill('Agent');
  await choose(app, app.getByLabel('Used by'), 'AI agent, for pages');
  await expect(app.getByText("can't delete pages")).toBeVisible();
  await app.getByRole('button', { name: 'Generate', exact: true }).click();
  const token = await app.locator('.v-alert input[readonly]').inputValue();
  await expect(
    app.locator('tbody tr').filter({ hasText: 'Agent' })
  ).toContainText('AI agent, for pages');
  await testInfo.attach('token-for-pages', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  const ask = async (
    method: string,
    path: string,
    body?: object,
    key = token
  ) =>
    (
      await fetch(`${server.url}/api/${path}`, {
        method,
        headers: {
          Authorization: `Bearer ${key}`,
          'Content-Type': 'application/json',
        },
        body: body && JSON.stringify(body),
      })
    ).status;
  const page = { name: 'By an agent', layout: 'html', html: '<h1>Hi</h1>' };
  expect(await ask('POST', 'pages', page)).toBe(200);
  expect(await ask('GET', 'settings')).toBe(403);
  expect(await ask('DELETE', 'pages/3')).toBe(403);
  expect(await ask('GET', 'pages/choices')).toBe(403);

  // The other kind also knows what there is to show
  await app.getByLabel('Token name (e.g. Living Room Frame)').fill('Helper');
  await choose(
    app,
    app.getByLabel('Used by'),
    'AI agent, for pages and frames'
  );
  await expect(app.getByText('which page a frame shows')).toBeVisible();
  await app.getByRole('button', { name: 'Generate', exact: true }).click();
  await expect(
    app.locator('tbody tr').filter({ hasText: 'Helper' })
  ).toContainText('AI agent, for pages and frames');
  const other = await app.locator('.v-alert input[readonly]').inputValue();
  expect(other).not.toBe(token);
  expect(await ask('GET', 'pages/choices', undefined, other)).toBe(200);
  expect(await ask('GET', 'settings', undefined, other)).toBe(403);
  await app.getByRole('tab', { name: 'Pages' }).click();
  await expect(app.getByText('By an agent')).toBeVisible();
});

test('the account password changes only with the current one', async ({
  app,
  server,
}) => {
  await openSecurity(app);
  await app.getByRole('button', { name: 'Edit account' }).click();
  await app.getByLabel('New password', { exact: true }).fill('brand-new-pass');
  await app.getByLabel('Confirm new password').fill('brand-new-pass');
  await app.getByLabel('Current password (required)').fill('wrong-current');
  await app.getByRole('button', { name: 'Update account' }).click();
  await expect(snackbar(app)).toContainText('Failed:');

  await app.getByLabel('Current password (required)').fill(ADMIN.password);
  await app.getByRole('button', { name: 'Update account' }).click();
  await expect(snackbar(app)).toHaveText('Account updated successfully!');

  const login = (password: string) =>
    fetch(`${server.url}/api/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: ADMIN.username, password }),
    });
  expect((await login(ADMIN.password)).ok).toBe(false);
  expect((await login('brand-new-pass')).ok).toBe(true);
});

test('revoking the current session signs this browser out', async ({ app }) => {
  await openSecurity(app);
  const sessions = app.locator('.v-list').filter({ hasText: 'Expires' });
  await expect(sessions.locator('.v-list-item')).toHaveCount(1);
  app.once('dialog', (d) => d.accept());
  const revoked = app.waitForResponse(
    (r) =>
      r.request().method() === 'DELETE' &&
      /\/api\/auth\/sessions\/\d+$/.test(r.url())
  );
  await sessions.getByRole('button').first().click();
  expect((await revoked).ok()).toBe(true);
  // The session list is reloaded with the revoked session, which is refused,
  // and the page sends itself to the login form (no reload here: it would
  // race that navigation).
  await app.waitForURL(/\/login$/);
  await signedOut(app);
  // And it stays signed out across a reload.
  await app.reload();
  await signedOut(app);
});

test('regenerating the JWT secret signs everyone out', async ({
  app,
  server,
}) => {
  await openSecurity(app);
  await app.getByRole('button', { name: 'Regenerate' }).click();
  await expect(dialog(app)).toContainText('invalidates ALL access tokens');
  await confirm(app, 'Cancel');
  expect((await server.api('GET', 'settings')) !== undefined).toBe(true);

  await app.getByRole('button', { name: 'Regenerate' }).click();
  await confirm(app);
  await expect(snackbar(app)).toHaveText(
    'JWT secret regenerated. Signing out…'
  );
  await signedOut(app);
  await expect(server.api('GET', 'settings')).rejects.toThrow(/401/);
});
