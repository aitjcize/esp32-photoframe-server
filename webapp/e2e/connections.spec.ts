import type { Page } from '@playwright/test';
import {
  allSources,
  choose,
  confirm,
  dialog,
  expect,
  openedSource,
  openSource,
  openTab,
  snackbar,
  sourceBox,
  test,
} from './support/fixtures';
import {
  startFakeImmich,
  startFakeNextcloud,
  startFakeSynology,
  startImageHost,
} from './support/fakes';

async function openAdd(page: Page, provider: string) {
  await allSources(page);
  await page.getByRole('button', { name: 'Add source' }).click();
  await dialog(page)
    .locator('.v-list-item')
    .filter({ hasText: new RegExp(`^${provider}`) })
    .first()
    .click();
  await expect(dialog(page).locator('.v-card-title')).toContainText(
    `Add ${provider}`
  );
  // The Name field takes focus once the step is shown (autofocus); typing
  // into another field before then can land in Name instead.
  await expect(dialog(page).getByLabel('Name', { exact: true })).toBeFocused();
}

const card = (page: Page) => page.locator('.connection-card');

test.describe('Immich', () => {
  test('connects, syncs a ticked album and shows its photos', async ({
    app,
    track,
    server,
  }) => {
    const immich = await track(startFakeImmich({ apiKey: 'k-123' }));
    await openAdd(app, 'Immich');
    const d = dialog(app);
    await d.getByLabel('Name').fill('Home Immich');
    await d.getByLabel('Immich Server URL').fill(immich.url);
    await d.getByLabel('API Key').fill('k-123');
    await d.getByRole('button', { name: 'Connect' }).click();

    await expect(card(app)).toContainText(
      `Connected to Immich (${immich.url})`
    );
    await expect(openedSource(app)).toHaveText('Home Immich');
    await expect(card(app).getByLabel('Holidays')).toBeVisible();
    await expect(card(app).getByLabel('Pets')).toBeVisible();
    expect(immich.requests('/api/users/me')[0].headers['x-api-key']).toBe(
      'k-123'
    );

    const saved = app.waitForResponse((r) => r.url().includes('/sync-albums'));
    await card(app).getByLabel('Holidays').check();
    await saved;
    await card(app).getByRole('button', { name: 'Sync Now' }).click();
    await expect(snackbar(app)).toHaveText(
      'Sync started — importing in the background.'
    );
    await expect(app.locator('.photo-card')).toHaveCount(2, {
      timeout: 20_000,
    });
    await expect(
      app.locator('.v-chip').filter({ hasText: 'Holidays(2)' })
    ).toBeVisible();
    // The card's count follows once the sync is done, without a reload.
    await expect(card(app)).toContainText('2 photos synced', {
      timeout: 20_000,
    });

    // Among the other sources it shows a photo of its own and how many.
    await app.getByRole('button', { name: 'All sources' }).click();
    const kind = app.getByRole('region', { name: 'Immich' });
    const box = kind.locator('.box');
    await expect(box).toContainText('Home Immich');
    await expect(box).toContainText('2 photos');
    await expect
      .poll(() =>
        box.locator('img').evaluate((i: HTMLImageElement) => i.naturalWidth)
      )
      .toBeGreaterThan(0);
    await app.goBack();
    await expect(app.locator('.photo-card')).toHaveCount(2);

    // The secret is never handed back.
    const [conn] = await server.api('GET', 'connections');
    expect(
      (await server.api('GET', `connections/${conn.id}/count`)).count
    ).toBe(2);
    expect(conn.config.has_api_key).toBe(true);
    expect(JSON.stringify(conn)).not.toContain('k-123');
  });

  test('a wrong key is refused and nothing is left behind on cancel', async ({
    app,
    track,
    server,
  }) => {
    const immich = await track(startFakeImmich({ apiKey: 'right' }));
    await openAdd(app, 'Immich');
    const d = dialog(app);
    await d.getByLabel('Immich Server URL').fill(immich.url);
    await d.getByLabel('API Key').fill('wrong');
    await d.getByRole('button', { name: 'Connect' }).click();
    await expect(d.locator('.v-alert')).toContainText(
      /Connection failed: .*invalid API key/i
    );
    await d.getByRole('button', { name: 'Cancel' }).click();
    await expect(dialog(app)).toHaveCount(0);
    expect(await server.api('GET', 'connections')).toEqual([]);
  });

  test('a connection is renamed and deleted from its card', async ({
    app,
    track,
    server,
  }) => {
    const immich = await track(startFakeImmich());
    await openAdd(app, 'Immich');
    await dialog(app).getByLabel('Immich Server URL').fill(immich.url);
    await dialog(app).getByLabel('API Key').fill('immich-key');
    await dialog(app).getByRole('button', { name: 'Connect' }).click();
    await expect(card(app)).toContainText('Connected to Immich');

    await card(app).getByRole('button', { name: 'Rename' }).click();
    await card(app)
      .locator('.connection-name-field input')
      .fill('Basement NAS');
    await card(app).locator('.connection-name-field input').press('Enter');
    await expect(card(app)).toContainText('Basement NAS');
    expect((await server.api('GET', 'connections'))[0].name).toBe(
      'Basement NAS'
    );

    await card(app)
      .getByRole('button', { name: 'Delete this connection and its photos' })
      .click();
    await confirm(app);
    await expect(card(app)).toHaveCount(0);
    await expect(sourceBox(app, 'Gallery')).toBeVisible();
    await expect(app.locator('.box')).toHaveCount(1);
    expect(await server.api('GET', 'connections')).toEqual([]);
  });
});

test('Nextcloud signs in through the login flow, syncs and signs out', async ({
  app,
  track,
  server,
}) => {
  const nc = await track(startFakeNextcloud());
  await openAdd(app, 'Nextcloud Memories');
  const d = dialog(app);
  await d.getByLabel('Nextcloud URL').fill(nc.url);
  // The sign-in page opens in a new tab; visiting it grants access.
  const tab = app.context().waitForEvent('page');
  await d.getByRole('button', { name: 'Sign in with Nextcloud' }).click();
  await expect((await tab).getByText('Access granted')).toBeVisible();
  await expect(card(app)).toContainText(`alice @ ${nc.url}`, {
    timeout: 20_000,
  });

  const saved = app.waitForResponse((r) => r.url().includes('/sync-albums'));
  await card(app).getByLabel('Trip').check();
  await saved;
  await card(app).getByRole('button', { name: 'Sync Now' }).click();
  await expect(app.locator('.photo-card')).toHaveCount(2, { timeout: 20_000 });

  // The app password is never handed back.
  const [conn] = await server.api('GET', 'connections');
  expect(conn.config.username).toBe('alice');
  expect(JSON.stringify(conn)).not.toContain('app-pw');

  await card(app).getByRole('button', { name: 'Sign out' }).click();
  await confirm(app);
  await expect(snackbar(app)).toHaveText('Signed out.');
  expect(nc.revoked).toEqual(['app-pw-1']);
});

test('Synology asks for the one-time code and lists shared albums', async ({
  app,
  track,
}) => {
  const nas = await track(startFakeSynology({ otp: '246810' }));
  await openAdd(app, 'Synology Photos');
  const d = dialog(app);
  await d.getByLabel('NAS URL').fill(nas.url);
  await d.getByLabel('Account').fill('me');
  await d.getByLabel('Password').fill('nas-pass');
  await d.getByRole('button', { name: 'Connect' }).click();
  await expect(d.locator('.v-alert')).toContainText(
    '2FA required: enter the OTP code'
  );

  await d.getByLabel('OTP Code (2FA)').fill('000000');
  await d.getByRole('button', { name: 'Connect' }).click();
  await expect(d.locator('.v-alert')).toContainText(
    'The OTP code was not accepted'
  );

  await d.getByLabel('OTP Code (2FA)').fill('246810');
  await d.getByRole('button', { name: 'Connect' }).click();
  await expect(card(app)).toContainText(
    `Connected to Synology Photos (me @ ${nas.url})`
  );
  await expect(card(app).getByLabel('Trips')).toBeVisible();
  const shared = card(app)
    .locator('.v-list-item')
    .filter({ hasText: "Grandma's garden" });
  await expect(shared).toContainText('Shared with me');

  // The password went in a POST body, never in a URL.
  for (const r of nas.seen) expect(r.query.get('passwd')).toBeNull();

  await card(app).getByRole('button', { name: 'Disconnect' }).click();
  await confirm(app);
  await expect(snackbar(app)).toHaveText('Disconnected.');
  await expect(card(app)).toContainText('Not connected');
});

test('Synology syncs a folder with its subfolders', async ({ app, track }) => {
  const nas = await track(startFakeSynology());
  await openAdd(app, 'Synology Photos');
  const d = dialog(app);
  await d.getByLabel('NAS URL').fill(nas.url);
  await d.getByLabel('Account').fill('me');
  await d.getByLabel('Password').fill('nas-pass');
  await d.getByRole('button', { name: 'Connect' }).click();
  await expect(card(app)).toContainText('Connected to Synology Photos');
  await expect(card(app).getByLabel('/Family/2025')).toBeVisible();

  const saved = app.waitForResponse((r) => r.url().includes('/sync-albums'));
  await card(app).getByLabel('/Family', { exact: true }).check();
  await saved;
  await card(app).getByRole('button', { name: 'Sync Now' }).click();
  await expect(app.locator('.photo-card')).toHaveCount(2, {
    timeout: 20_000,
  });
  await expect(
    app.locator('.v-chip').filter({ hasText: '/Family(2)' })
  ).toBeVisible();
});

for (const provider of ['Unsplash', 'Pexels']) {
  test(`${provider} keys are checked server-side, which cannot reach the real service here`, async ({
    app,
    server,
  }) => {
    await openAdd(app, provider);
    const d = dialog(app);
    await d
      .getByLabel(
        provider === 'Unsplash' ? 'Unsplash Access Key' : 'Pexels API Key'
      )
      .fill('test-key');
    await d.getByRole('button', { name: 'Connect' }).click();
    // The backend's only route out is a proxy that is not there.
    await expect(d.locator('.v-alert')).toContainText('Connection failed:');
    const [conn] = await server.api('GET', 'connections');
    expect(conn.source).toBe(provider.toLowerCase());
    expect(conn.config.has_api_key).toBe(true);
    expect(JSON.stringify(conn)).not.toContain('test-key');
    // Given up on, the unverified connection is removed again.
    await d.getByRole('button', { name: 'Cancel' }).click();
    await expect.poll(() => server.api('GET', 'connections')).toEqual([]);
  });
}

test('Google sign-in waits for the OAuth client, then goes to Google consent', async ({
  app,
  server,
}) => {
  await openAdd(app, 'Google Photos');
  const d = dialog(app);
  await expect(d).toContainText('Enter the Google API client ID and secret');
  await expect(
    d.getByRole('button', { name: 'Sign in with Google' })
  ).toBeDisabled();
  await d.getByRole('button', { name: 'Open' }).click();
  await expect(app.getByRole('tab', { name: 'General' })).toHaveAttribute(
    'aria-selected',
    'true'
  );

  await app
    .getByLabel('Client ID')
    .fill('client-123.apps.googleusercontent.com');
  await app.getByLabel('Client Secret').fill('shh');
  await app.getByRole('button', { name: 'Save Credentials' }).click();
  await expect(snackbar(app)).toHaveText('Settings saved successfully');

  let consent = '';
  await app.route('https://accounts.google.com/**', (route) => {
    consent = route.request().url();
    return route.fulfill({
      contentType: 'text/html',
      body: '<h1>Fake consent</h1>',
    });
  });
  // Closed for the settings, the dialog starts over at the provider list.
  await openAdd(app, 'Google Photos');
  await dialog(app)
    .getByRole('button', { name: 'Sign in with Google' })
    .click();
  await expect(
    app.getByRole('heading', { name: 'Fake consent' })
  ).toBeVisible();
  const u = new URL(consent);
  expect(u.searchParams.get('client_id')).toBe(
    'client-123.apps.googleusercontent.com'
  );
  expect(u.searchParams.get('redirect_uri')).toMatch(
    /\/api\/auth\/google\/callback$/
  );
  expect(u.searchParams.get('scope')).toContain('photospicker');
  expect(u.searchParams.get('state')).toBeTruthy();

  const [conn] = await server.api('GET', 'connections');
  expect(conn).toMatchObject({ source: 'google_photos', connected: false });
});

test.describe('Gallery Telegram bot', () => {
  test('the token is write-only; the bot is disconnected on request', async ({
    app,
    server,
  }) => {
    await openSource(app, 'Gallery');
    await app.getByLabel('Telegram Bot Token').fill('123:secret-token');
    await app.getByRole('button', { name: 'Save Token' }).click();
    await expect(app.getByText('Telegram Bot Configured')).toBeVisible();
    const settings = await server.api('GET', 'settings');
    expect(settings.has_telegram_bot_token).toBe(true);
    expect(JSON.stringify(settings)).not.toContain('secret-token');

    await app.getByLabel('Allowed chats').fill('12345, -100777');
    await app.getByLabel('Allowed chats').blur();
    await expect
      .poll(
        async () =>
          (await server.api('GET', 'settings')).telegram_allowed_chat_ids
      )
      .toBe('12345, -100777');

    await app.getByRole('button', { name: 'Disconnect' }).click();
    await confirm(app);
    await expect(snackbar(app)).toHaveText('Telegram bot disconnected.');
    await expect(app.getByLabel('Telegram Bot Token')).toBeVisible();
    expect((await server.api('GET', 'settings')).has_telegram_bot_token).toBe(
      false
    );
  });

  test('photos from the bot can be pushed to chosen frames and filed in an album', async ({
    app,
    server,
    frame,
  }) => {
    const f = await frame({ name: 'Telegram Frame' });
    await server.api('POST', 'devices', {
      host: f.host,
      enable_collage: false,
      show_date: false,
      show_weather: false,
      weather_lat: 0,
      weather_lon: 0,
    });
    await server.api('POST', 'gallery/albums', { name: 'From phone' });
    await app.reload();
    await openSource(app, 'Gallery');
    await app.getByLabel('Telegram Bot Token').fill('123:abc');
    await app.getByRole('button', { name: 'Save Token' }).click();

    await choose(app, app.getByLabel('Upload to album'), 'From phone');
    await app.getByLabel('Enable Push to Device').check();
    await choose(app, app.getByLabel('Target Devices'), 'Telegram Frame');
    await expect
      .poll(async () => {
        const s = await server.api('GET', 'settings');
        return [
          s.telegram_push_enabled,
          s.telegram_target_device_id,
          s.telegram_album_id,
        ];
      })
      .toEqual([
        'true',
        expect.stringMatching(/^\d+$/),
        expect.stringMatching(/^\d+$/),
      ]);
  });
});

test('URL proxy sources are added, bound to frames, edited and deleted', async ({
  app,
  server,
  frame,
  track,
}) => {
  const host = await track(startImageHost());
  const f = await frame({ name: 'URL Frame' });
  const device = await server.api('POST', 'devices', {
    host: f.host,
    enable_collage: false,
    show_date: false,
    show_weather: false,
    weather_lat: 0,
    weather_lon: 0,
  });
  await app.reload();
  await openTab(app, 'Settings', 'URL Proxy');

  await app.getByRole('button', { name: 'Add URL Source' }).click();
  const d = dialog(app);
  await d.getByRole('button', { name: 'Save' }).click();
  await expect(snackbar(app)).toHaveText('URL is required');
  await d.getByLabel('Image URL').fill(`${host.url}/a.jpg`);
  await choose(app, d.getByLabel('Bind to Devices (Optional)'), 'URL Frame');
  await app.keyboard.press('Escape');
  await d.getByRole('button', { name: 'Save' }).click();
  await expect(snackbar(app)).toHaveText('URL source added');

  const row = app.locator('tbody tr').filter({ hasText: `${host.url}/a.jpg` });
  await expect(row).toContainText('URL Frame');
  let [src] = await server.api('GET', 'gallery/urls');
  expect(src).toMatchObject({
    url: `${host.url}/a.jpg`,
    device_ids: [device.id],
  });

  await row.getByRole('button').first().click();
  await expect(dialog(app).locator('.v-card-title')).toHaveText(
    'Edit URL Source'
  );
  await dialog(app).getByLabel('Image URL').fill(`${host.url}/b.jpg`);
  await dialog(app).getByRole('button', { name: 'Save' }).click();
  await expect(snackbar(app)).toHaveText('URL source updated');
  [src] = await server.api('GET', 'gallery/urls');
  expect(src.url).toBe(`${host.url}/b.jpg`);

  await app
    .locator('tbody tr')
    .filter({ hasText: 'b.jpg' })
    .getByRole('button')
    .nth(1)
    .click();
  await confirm(app);
  await expect(snackbar(app)).toHaveText('URL source deleted');
  await expect(
    app.locator('tbody tr').filter({ hasText: 'b.jpg' })
  ).toHaveCount(0);
  expect(await server.api('GET', 'gallery/urls')).toEqual([]);
  await expect(app.getByText('No URL sources added.')).toBeVisible();
});

test('an empty URL proxy list shows its empty-state row', async ({ app }) => {
  const listed = app.waitForResponse((r) =>
    r.url().endsWith('/api/gallery/urls')
  );
  await openTab(app, 'Settings', 'URL Proxy');
  expect(await (await listed).json()).toEqual([]);
  await expect(app.getByText('No URL sources added.')).toBeVisible();
});
