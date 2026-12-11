import type { Page } from '@playwright/test';
import {
  addFrame,
  choose,
  confirm,
  dialog,
  expect,
  pickSource,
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
    await pickSource(app, 'AI Generation');
    const key = app.getByLabel('OpenAI API Key', { exact: true });
    await expect(key).not.toHaveAttribute('placeholder');
    await expect(removeButton(app, 'OpenAI API Key')).toHaveCount(0);

    await key.fill('sk-test-123');
    await app.getByRole('button', { name: 'Save API Keys' }).click();
    await expect(snackbar(app)).toHaveText('Settings saved successfully');
    await expect(key).toHaveValue('');
    await expect(key).toHaveAttribute('placeholder', '(unchanged)');

    let settings = await server.api('GET', 'settings');
    expect(settings.has_openai_api_key).toBe(true);
    expect(JSON.stringify(settings)).not.toContain('sk-test-123');

    // A reload shows it as stored, still without the value.
    await app.reload();
    await expect(app.locator('.source-picker')).toContainText('AI Generation');
    await expect(key).toHaveValue('');
    await expect(key).toHaveAttribute('placeholder', '(unchanged)');

    // Saving again with the field blank keeps it.
    await app.getByRole('button', { name: 'Save API Keys' }).click();
    await expect(snackbar(app)).toHaveText('Settings saved successfully');
    expect((await server.api('GET', 'settings')).has_openai_api_key).toBe(true);

    await removeButton(app, 'OpenAI API Key').click();
    await expect(dialog(app)).toContainText('Remove the stored key?');
    await confirm(app, 'Cancel');
    expect((await server.api('GET', 'settings')).has_openai_api_key).toBe(true);
    await removeButton(app, 'OpenAI API Key').click();
    await confirm(app);
    await expect(snackbar(app)).toHaveText('Key removed');
    await expect(key).not.toHaveAttribute('placeholder');
    settings = await server.api('GET', 'settings');
    expect(settings.has_openai_api_key).toBe(false);
  });

  test('the Google client secret has its own remove button on the System tab', async ({
    app,
    server,
  }) => {
    await app.getByRole('tab', { name: 'System' }).click();
    await app
      .getByLabel('Client ID', { exact: true })
      .fill('cid.apps.googleusercontent.com');
    await app
      .getByLabel('Client Secret', { exact: true })
      .fill('client-secret');
    await app.getByRole('button', { name: 'Save Credentials' }).click();
    await expect(
      app.getByLabel('Client Secret', { exact: true })
    ).toHaveAttribute('placeholder', '(unchanged)');
    let settings = await server.api('GET', 'settings');
    expect(settings).toMatchObject({
      google_client_id: 'cid.apps.googleusercontent.com',
      has_google_client_secret: true,
    });
    expect(JSON.stringify(settings)).not.toContain('client-secret');

    await removeButton(app, 'Client Secret').click();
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
    await pickSource(app, 'AI Generation');
    await app.getByLabel('OpenAI API Key', { exact: true }).fill('sk-x');
    await app
      .getByLabel('Google Gemini API Key', { exact: true })
      .fill('AIza-y');
    await app.getByRole('button', { name: 'Save API Keys' }).click();
    await expect(snackbar(app)).toHaveText('Settings saved successfully');

    const f = await frame({ name: 'AI Frame' });
    await addFrame(app, f.host);
    const d = dialog(app);
    await d.getByRole('tab', { name: 'AI Generation' }).click();
    await choose(app, d.getByLabel('AI Provider'), 'Google Gemini');
    await d.getByLabel('Prompt').fill('Snowy forest');
    await d.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(snackbar(app)).toContainText('Device saved');

    expect(providerCalls).toEqual([]);
    expect(outsideRequests).toEqual([]);
  });
});

test('the device-facing server URL is saved and put in the frame image URL', async ({
  app,
  frame,
  server,
}) => {
  await app.getByRole('tab', { name: 'System' }).click();
  const base = app.getByLabel('Server URL for devices', { exact: true });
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
  await app.reload();
  await app.getByRole('tab', { name: 'System' }).click();
  await expect(base).toHaveValue('http://frames.example:9607/');

  await app.getByRole('tab', { name: 'Devices' }).click();
  const f = await frame({ name: 'Fetcher' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Auto Rotate' }).click();
  await d.getByLabel('Enable Auto-Rotate').check();
  await choose(app, d.getByLabel('Rotation Mode'), 'URL');
  // A frame with no image URL yet does not point at this server.
  await expect(
    d.getByLabel('Use this server as image source')
  ).not.toBeChecked();
  await d.getByLabel('Use this server as image source').check();
  await choose(
    app,
    d.getByLabel('Source on this server'),
    'Fractal (Mandelbrot zoom)'
  );
  await d.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText(
    'Device saved and config pushed to device.'
  );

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
  await app.getByRole('tab', { name: 'Calendar' }).click();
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
  await app.getByRole('tab', { name: 'Calendar' }).click();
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
