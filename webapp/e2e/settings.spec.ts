import type { Page } from '@playwright/test';
import {
  addFrame,
  choose,
  confirm,
  dialog,
  expect,
  openTab,
  snackbar,
  test,
} from './support/fixtures';

const removeButton = (page: Page, label: string) =>
  page
    .locator('.v-input')
    .filter({ has: page.getByLabel(label, { exact: true }) })
    .locator('.mdi-delete-outline');

test.describe('secret settings are write-only', () => {
  test('an AI key is stored, never shown again, and removed on request', async ({
    app,
    server,
  }) => {
    await openTab(app, 'Settings');
    const key = app.getByLabel('OpenAI API key', { exact: true });
    await expect(key).not.toHaveAttribute('placeholder');
    await expect(removeButton(app, 'OpenAI API key')).toHaveCount(0);

    await key.fill('sk-test-123');
    await app.getByRole('button', { name: 'Save API keys' }).click();
    await expect(snackbar(app)).toHaveText('Settings saved successfully');
    await expect(key).toHaveValue('');
    await expect(key).toHaveAttribute('placeholder', '(unchanged)');

    let settings = await server.api('GET', 'settings');
    expect(settings.has_openai_api_key).toBe(true);
    expect(JSON.stringify(settings)).not.toContain('sk-test-123');

    // A reload shows it as stored, still without the value.
    await app.reload();
    await expect(key).toHaveValue('');
    await expect(key).toHaveAttribute('placeholder', '(unchanged)');

    // Saving again with the field blank keeps it.
    await app.getByRole('button', { name: 'Save API keys' }).click();
    await expect(snackbar(app)).toHaveText('Settings saved successfully');
    expect((await server.api('GET', 'settings')).has_openai_api_key).toBe(true);

    await removeButton(app, 'OpenAI API key').click();
    await expect(dialog(app)).toContainText('Remove the stored key?');
    await confirm(app, 'Cancel');
    expect((await server.api('GET', 'settings')).has_openai_api_key).toBe(true);
    await removeButton(app, 'OpenAI API key').click();
    await confirm(app);
    await expect(snackbar(app)).toHaveText('Key removed');
    await expect(key).not.toHaveAttribute('placeholder');
    settings = await server.api('GET', 'settings');
    expect(settings.has_openai_api_key).toBe(false);
  });

  test('the Google client secret has its own remove button in the general settings', async ({
    app,
    server,
  }) => {
    await openTab(app, 'Settings');
    await app
      .getByLabel('Client ID', { exact: true })
      .fill('cid.apps.googleusercontent.com');
    await app
      .getByLabel('Client secret', { exact: true })
      .fill('client-secret');
    await app.getByRole('button', { name: 'Save credentials' }).click();
    await expect(
      app.getByLabel('Client secret', { exact: true })
    ).toHaveAttribute('placeholder', '(unchanged)');
    let settings = await server.api('GET', 'settings');
    expect(settings).toMatchObject({
      google_client_id: 'cid.apps.googleusercontent.com',
      has_google_client_secret: true,
    });
    expect(JSON.stringify(settings)).not.toContain('client-secret');

    await removeButton(app, 'Client secret').click();
    await confirm(app);
    await expect(snackbar(app)).toHaveText('Key removed');
    settings = await server.api('GET', 'settings');
    expect(settings.has_google_client_secret).toBe(false);
    // The client id is not a secret and stays.
    expect(settings.google_client_id).toBe('cid.apps.googleusercontent.com');
  });

  test('the browser never talks to an AI provider itself', async ({
    app,
    frame,
    outsideRequests,
  }) => {
    const providerCalls: string[] = [];
    for (const host of [
      'api.openai.com',
      'generativelanguage.googleapis.com',
    ]) {
      await app.route(`https://${host}/**`, (route) => {
        providerCalls.push(route.request().url());
        return route.fulfill({ status: 500, body: '{}' });
      });
    }
    await openTab(app, 'Settings');
    await app.getByLabel('OpenAI API key', { exact: true }).fill('sk-x');
    await app
      .getByLabel('Google Gemini API key', { exact: true })
      .fill('AIza-y');
    await app.getByRole('button', { name: 'Save API keys' }).click();
    await expect(snackbar(app)).toHaveText('Settings saved successfully');

    const f = await frame({ name: 'AI Frame' });
    await openTab(app, 'Frames');
    await addFrame(app, f.host);
    const d = dialog(app);
    await d.getByRole('tab', { name: 'AI generation' }).click();
    await choose(app, d.getByLabel('AI provider'), 'Google Gemini');
    await d.getByLabel('Prompt').fill('Snowy forest');
    await d.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(snackbar(app)).toContainText('Frame saved');

    expect(providerCalls).toEqual([]);
    expect(outsideRequests).toEqual([]);
  });
});

test('the device-facing server URL is saved and put in the frame image URL', async ({
  app,
  frame,
  server,
}) => {
  await openTab(app, 'Settings');
  const base = app.getByLabel('Server URL for frames', { exact: true });
  await expect(base).toHaveAttribute(
    'placeholder',
    /^http:\/\/127\.0\.0\.1:9607$/
  );
  await base.fill('http://frames.example:9607/');
  await expect
    .poll(
      async () => (await server.api('GET', 'settings')).device_image_base_url
    )
    .toBe('http://frames.example:9607/');
  // Back on the same tab
  await app.reload();
  await expect(base).toHaveValue('http://frames.example:9607/');

  await openTab(app, 'Frames');
  const f = await frame({ name: 'Fetcher' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await d.getByLabel('Auto rotate').check();
  await choose(app, d.getByLabel('Source'), 'This server');
  await choose(
    app,
    d.getByLabel('Source on this server'),
    'Fractal (Mandelbrot zoom)'
  );
  await d.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');

  expect(f.state.config.rotation_mode).toBe('url');
  // The trailing slash is dropped.
  expect(f.state.config.image_url).toBe('http://frames.example:9607/image');
  const [device] = await server.api('GET', 'devices');
  expect(device.source).toBe('fractal');
});

test('the Calendar tab waits for the Google client before adding accounts', async ({
  app,
  server,
}) => {
  await openTab(app, 'Settings', 'Calendar');
  await expect(
    app.getByText('Enter the Google API client ID and secret')
  ).toBeVisible();
  await expect(
    app.getByRole('button', { name: 'Add Google account' })
  ).toBeDisabled();

  await server.api('POST', 'settings', {
    settings: { google_client_id: 'cid', google_client_secret: 'sec' },
    clear: [],
  });
  await app.reload();
  await openTab(app, 'Settings', 'Calendar');
  await expect(
    app.getByText('No Google account connected for calendars yet.')
  ).toBeVisible();
  await app.getByRole('button', { name: 'Add Google account' }).click();
  // One provider only: straight to its form.
  await expect(dialog(app).locator('.v-card-title')).toContainText(
    'Add Google Calendar'
  );
  await expect(
    dialog(app).getByRole('button', { name: 'Sign in with Google' })
  ).toBeEnabled();
});

test('the tabs are at the bottom of a phone', async ({
  app,
  server,
}, testInfo) => {
  const look = async (name: string) =>
    testInfo.attach(name, {
      body: await app.screenshot(),
      contentType: 'image/png',
    });
  for (let i = 1; i <= 4; i++) {
    await server.api('POST', 'devices', {
      name: `Frame ${i}`,
      host: `127.0.0.1:${i}`,
    });
  }
  const bar = app.getByRole('tablist').first();
  for (const width of [390, 320]) {
    await app.setViewportSize({ width, height: 700 });
    await app.reload();
    const tabs = bar.getByRole('tab');
    await expect(tabs).toHaveCount(5);
    const box = (await bar.boundingBox())!;
    expect(box.y + box.height).toBeCloseTo(700, 0);
    for (const tab of await tabs.all()) {
      // All in sight, with their names whole
      const at = (await tab.boundingBox())!;
      expect(at.x + at.width).toBeLessThanOrEqual(width + 0.5);
      expect(
        await tab.evaluate((t) => t.scrollWidth - t.clientWidth)
      ).toBeLessThanOrEqual(0);
    }
    await look(`bar-${width}`);

    // The end of the page is above the bar, and another tab starts at its top
    await expect(async () => {
      await app.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
      const end = (await app.getByText('Star on GitHub').boundingBox())!;
      expect(end.y + end.height).toBeLessThan(box.y);
    }).toPass({ timeout: 10_000 });
    await look(`bar-end-${width}`);
    await openTab(app, 'Settings');
    await expect.poll(() => app.evaluate(() => window.scrollY)).toBe(0);
    await openTab(app, 'Frames');
  }
  await app.setViewportSize({ width: 1280, height: 900 });
  await expect
    .poll(async () => (await bar.boundingBox())?.y ?? Infinity)
    .toBeLessThan(200);
});
