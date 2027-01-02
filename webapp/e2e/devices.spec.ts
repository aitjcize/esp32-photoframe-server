import type { Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  addFrame,
  choose,
  confirm,
  frameTile,
  dialog,
  editFrame,
  expect,
  openSource,
  openTab,
  snackbar,
  test,
} from './support/fixtures';
import { startImageHost } from './support/fakes';
import { FIXTURES_DIR } from './support/paths';

const save = (page: Page) =>
  dialog(page).getByRole('button', { name: 'Save', exact: true }).click();

test('adding a frame reads its name and model, and opens it for editing', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Living Room', board: 'reTerminal E1002' });
  await addFrame(app, f.host);
  await expect(snackbar(app)).toHaveText('Frame added, with its settings.');
  const d = dialog(app);
  await expect(d.locator('.v-card-title')).toHaveText('Living Room');
  await d.getByRole('tab', { name: 'Network' }).click();
  await expect(d.getByLabel('Host / IP')).toHaveValue(f.host);
  // A color panel: palette calibration, no grayscale tab.
  await expect(d.getByRole('tab', { name: 'Palette' })).toBeVisible();
  await expect(d.getByRole('tab', { name: 'Grayscale' })).toHaveCount(0);
  await d.getByRole('button', { name: 'Cancel' }).click();

  const row = frameTile(app, 'Living Room');
  await expect(row).toContainText('reTerminal E1002');
  await expect(row.getByTitle('Wake via server Bluetooth')).toHaveCount(0);
  await expect(row).not.toContainText('Grayscale');
  expect(f.requests('/api/system-info').length).toBeGreaterThan(0);
  expect(f.requests('/api/settings/palette').length).toBeGreaterThan(0);
});

test('saving pushes the edited name, schedule and processing to the frame', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Hall' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await expect(d.locator('.v-card-title')).toHaveText('Hall');

  await d.getByLabel('Frame name').fill('Entry Hall');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await d.getByLabel('Auto rotate').check();
  // Each schedule is edited in a dialog of its own
  const schedule = app.locator('.schedule-dialog');
  await d.getByTitle('Edit schedule 1').click();
  await schedule.getByRole('button', { name: 'Weekdays' }).click();
  await schedule.getByRole('button', { name: 'Done' }).click();
  await expect(d.getByText('Rotate every 12 hours, weekdays')).toBeVisible();
  await d.getByRole('button', { name: 'Add schedule' }).click();
  await schedule.getByRole('button', { name: 'At specific times' }).click();
  await schedule.getByRole('button', { name: 'Done' }).click();
  await expect(schedule).toBeHidden();
  await d.getByRole('tab', { name: 'Image processing' }).click();
  await choose(app, d.getByLabel('Tone mapping'), 'S-curve');
  await save(app);

  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');
  expect(f.state.config.device_name).toBe('Entry Hall');
  expect(f.state.config.auto_rotate).toBe(true);
  expect(f.state.config.rotate_cron).toEqual(['0 */12 1-5', '0 8 *']);
  expect(f.state.processing.toneMode).toBe('scurve');
  await expect(frameTile(app, 'Entry Hall')).toBeVisible();
});

test('a schedule fetches from this server with a photo source of its own', async ({
  app,
  server,
  frame,
  track,
}) => {
  const morning = {
    id: '0a1b2c3d',
    cron: ['0 */12 *'],
    source: 'storage',
    order: 'random',
    url: '',
    access_token: '',
    http_header_key: '',
    http_header_value: '',
    save_downloaded_images: true,
    manage_config: false,
  };
  const f = await frame({
    name: 'Kitchen',
    config: {
      auto_rotate: true,
      rotate_cron: ['0 */12 *'],
      rotate_schedules: [morning],
    },
  });
  await addFrame(app, f.host);
  const d = dialog(app);
  await expect(d.locator('.v-card-title')).toHaveText('Kitchen');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await expect(d.getByText('every day · Storage')).toBeVisible();
  // The source settings are the schedules' own
  await expect(d.getByLabel('Source')).toHaveCount(0);

  const schedule = app.locator('.schedule-dialog');
  await d.getByTitle('Edit schedule 1').click();
  await choose(app, schedule.getByLabel('Source'), 'This server');
  await choose(
    app,
    schedule.getByLabel('Source on this server'),
    'Fractal (Mandelbrot zoom)'
  );
  await schedule.getByRole('button', { name: 'Done' }).click();
  await expect(schedule).toBeHidden();
  await expect(
    d.getByText('every day · Fractal (Mandelbrot zoom)')
  ).toBeVisible();

  // A new schedule starts with the settings of the one before, but on the
  // gallery rather than its photo source
  await d.getByRole('button', { name: 'Add schedule' }).click();
  await expect(
    schedule.locator('.v-select', { hasText: /This server/ })
  ).toBeVisible();
  await expect(
    schedule.locator('.v-select', { hasText: 'Source on this server' })
  ).toContainText('Gallery');
  await schedule.getByRole('button', { name: 'Cancel' }).click();
  await save(app);

  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');
  const [pushed] = f.state.config.rotate_schedules;
  expect(pushed).toMatchObject({
    ...morning,
    source: 'url',
    url: expect.stringContaining('/image'),
    access_token: expect.stringMatching(/.+/),
    manage_config: true,
  });
  // Nothing device-wide was sent
  expect(f.state.config.image_url).toBe('');
  expect(f.state.config.rotation_mode).toBe('storage');
  const [device] = await server.api('GET', 'devices');
  expect(device.schedule_bindings).toEqual([
    expect.objectContaining({ schedule_id: '0a1b2c3d', source: 'fractal' }),
  ]);

  // At another address than the dashboard's, its token still names this
  // server
  f.state.config.rotate_schedules[0].url = pushed.url.replace(
    '127.0.0.1',
    'localhost'
  );
  await editFrame(app, 'Kitchen');
  await app.getByRole('button', { name: 'Sync from frame' }).click();
  await expect(snackbar(app)).toHaveText('Settings synced from the frame');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await d.getByTitle('Edit schedule 1').click();
  await expect(
    schedule.locator('.v-select', { hasText: /This server/ })
  ).toBeVisible();
  await expect(schedule.getByLabel('Access token')).toHaveCount(0);

  // AI Generation makes what the schedule describes, not what the frame does
  await schedule.getByRole('button', { name: 'Cancel' }).click();
  await d.getByRole('button', { name: 'Cancel' }).click();
  await server.api('POST', 'settings', {
    settings: { google_api_key: 'AIza-x' },
    clear: [],
  });
  await app.reload();
  await editFrame(app, 'Kitchen');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await d.getByTitle('Edit schedule 1').click();
  await choose(
    app,
    schedule.getByLabel('Source on this server'),
    'AI generation'
  );
  const done = schedule.getByRole('button', { name: 'Done' });
  await expect(done).toBeDisabled();
  await choose(app, schedule.getByLabel('AI provider'), 'Google Gemini');
  await schedule.getByLabel('Prompt').fill('A lighthouse at dusk');
  await done.click();
  await save(app);
  await expect(snackbar(app)).toContainText('Frame saved');
  const [saved] = await server.api('GET', 'devices');
  expect(saved.schedule_bindings).toEqual([
    expect.objectContaining({
      source: 'ai_generation',
      ai_provider: 'google',
      ai_model: 'gemini-nano-banana-3',
      ai_prompt: 'A lighthouse at dusk',
    }),
  ]);
  expect(saved.ai_prompt).toBeFalsy();

  // A picture elsewhere on the web, which the server gets for the frame
  const host = await track(startImageHost());
  await editFrame(app, 'Kitchen');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await d.getByTitle('Edit schedule 1').click();
  await choose(
    app,
    schedule.getByLabel('Source on this server'),
    'Web addresses'
  );
  await expect(done).toBeDisabled();
  await schedule.getByLabel('Addresses').fill('example.com/a.jpg');
  await expect(schedule).toContainText('http:// or https://');
  await expect(done).toBeDisabled();
  await schedule.getByLabel('Addresses').fill(`${host.url}/a.jpg`);
  await done.click();
  await save(app);
  await expect
    .poll(async () => (await server.api('GET', 'devices'))[0])
    .toMatchObject({
      image_urls: [],
      schedule_bindings: [
        { source: 'url_proxy', image_urls: [`${host.url}/a.jpg`] },
      ],
    });
});

test('the frame dialog stays compact across tabs and fits shorter windows', async ({
  app,
  frame,
}) => {
  await app.setViewportSize({ width: 1280, height: 1000 });
  const f = await frame({ name: 'Tall' });
  await addFrame(app, f.host);
  const card = dialog(app);
  // Rounded: the dialog grows into place as it opens
  const height = async () =>
    Math.round((await card.boundingBox())!.height / 10) * 10;
  await expect.poll(height).toBe(540);
  // Power is a short tab: the dialog keeps its size
  await card.getByRole('tab', { name: 'Power' }).click();
  await expect.poll(height).toBe(540);
  // Enable rotation without opening the separate schedule editor.
  // The previews above the picture settings need more
  await card.getByRole('tab', { name: 'Auto rotate' }).click();
  await card.getByLabel('Auto rotate').check();
  await expect.poll(height).toBe(860);
  await card.getByRole('tab', { name: 'Image processing' }).click();
  await expect.poll(height).toBe(860);
  await card.getByRole('tab', { name: 'Power' }).click();
  await expect.poll(height).toBe(540);
  await app.setViewportSize({ width: 1280, height: 600 });
  await expect.poll(height).toBe(480);
  await card.getByRole('tab', { name: 'Image processing' }).click();
  await expect.poll(height).toBe(550);
  const body = card.locator(':scope > .v-card-text');
  await expect
    .poll(() => body.evaluate((el) => el.scrollHeight > el.clientHeight))
    .toBe(true);
  await body.evaluate((el) => (el.scrollTop = el.scrollHeight));
  await expect(
    card.getByRole('button', { name: 'Save', exact: true })
  ).toBeInViewport();
  await expect(card.getByRole('button', { name: 'Cancel' })).toBeInViewport();
  const tab = card.getByRole('tab', { name: 'Auto rotate' });
  const bar = (await card.locator('.v-tabs').boundingBox())!;
  expect(bar.height).toBeGreaterThanOrEqual((await tab.boundingBox())!.height);
});

test('the processing settings are previewed on a photo', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Hall' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Image processing' }).click();
  const preview = d.getByRole('region', { name: 'Preview' });
  const picture = preview.locator('canvas').last();
  const slider = preview.getByRole('slider');
  // Its size, how many colors it has and how bright it is
  const look = () =>
    picture.evaluate((el) => {
      const { width, height } = el as HTMLCanvasElement;
      const { data } = (el as HTMLCanvasElement)
        .getContext('2d')!
        .getImageData(0, 0, width, height);
      const colors = new Set<number>();
      let light = 0;
      for (let i = 0; i < data.length; i += 4) {
        colors.add((data[i] << 16) | (data[i + 1] << 8) | data[i + 2]);
        light += data[i] + data[i + 1] + data[i + 2];
      }
      return { width, height, colors: colors.size, light: light / data.length };
    });
  await expect(picture).toBeVisible();
  const sample = await look();
  expect(sample).toMatchObject({ width: 800, height: 480 });
  expect(sample.colors).toBeLessThanOrEqual(6);

  // Dragged halfway, the left half shows the original
  const box = (await slider.boundingBox())!;
  await app.mouse.move(box.x + 5, box.y + 20);
  await app.mouse.down();
  await app.mouse.move(box.x + box.width / 2, box.y + 20);
  await app.mouse.up();
  await app.mouse.move(box.x + box.width, box.y + 20);
  await expect(slider).toHaveAttribute('aria-valuenow', '50');

  if (process.env.SHOTS) {
    await app.screenshot({ path: `${process.env.SHOTS}/usual.png` });
  }
  await slider.press('Home');
  await expect(slider).toHaveAttribute('aria-valuenow', '0');
  // The slider goes to its lowest value
  await d
    .locator('.proc-slider', { hasText: 'Exposure' })
    .getByRole('slider')
    .press('Home');
  await expect
    .poll(async () => (await look()).light)
    .toBeLessThan(sample.light - 5);

  const dark = await look();
  await preview
    .getByLabel('Photo to preview')
    .setInputFiles('e2e/fixtures/photo.jpg');
  await expect.poll(async () => (await look()).light).not.toBe(dark.light);
  expect((await look()).colors).toBeLessThanOrEqual(6);
  await preview.getByRole('button', { name: 'Sample' }).click();
  await expect.poll(async () => (await look()).light).toBe(dark.light);

  // In sight at the end of the settings too, also on a phone
  for (const width of [1280, 390]) {
    await app.setViewportSize({ width, height: 700 });
    await d
      .locator('.v-card-text')
      .first()
      .evaluate((el) => (el.scrollTop = el.scrollHeight));
    await expect(picture).toBeInViewport({ ratio: 1 });
    if (process.env.SHOTS) {
      await app.screenshot({ path: `${process.env.SHOTS}/end_${width}.png` });
      await d
        .locator('.v-card-text')
        .first()
        .evaluate((el) => (el.scrollTop = 0));
      await app.screenshot({ path: `${process.env.SHOTS}/top_${width}.png` });
    }
  }
});

test('palette calibration of a color frame is stored for the frame', async ({
  app,
  frame,
  server,
}) => {
  const f = await frame({ name: 'Color' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Palette' }).click();
  const red = d.locator('.v-card').filter({
    has: app.locator('.text-subtitle-2', { hasText: /^\s*red\s*$/ }),
  });
  await red.getByLabel('R').fill('201');
  await save(app);
  await expect(snackbar(app)).toContainText('Frame saved');

  const [device] = await server.api('GET', 'devices');
  const stored = await server.api('GET', `devices/${device.id}/config`);
  expect(stored.color_palette.red).toEqual({ r: 201, g: 19, b: 0 });
  expect(stored.color_palette).not.toHaveProperty('black_y');
});

for (const displayType of ['gc16', 'gc4', 'bw']) {
  test(`a ${displayType} frame is calibrated by luminance, not by palette`, async ({
    app,
    frame,
    server,
  }) => {
    const f = await frame({
      name: `Gray ${displayType}`,
      displayType,
      palette: { black_y: 0.009, white_y: 0.65 },
    });
    await addFrame(app, f.host);
    const d = dialog(app);
    await expect(d.getByRole('tab', { name: 'Grayscale' })).toBeVisible();
    await expect(d.getByRole('tab', { name: 'Palette' })).toHaveCount(0);

    // Saturation means nothing on a gray panel.
    await d.getByRole('tab', { name: 'Image processing' }).click();
    await expect(d.getByText('Exposure')).toBeVisible();
    await expect(d.getByText('Saturation')).toHaveCount(0);

    await d.getByRole('tab', { name: 'Grayscale' }).click();
    await expect(d.getByLabel('White luminance (Y)')).toHaveValue('0.65');
    await d.getByLabel('Black luminance (Y)').fill('0.02');
    await d.getByLabel('White luminance (Y)').fill('0.71');
    await d.getByLabel('Mid-tone gamma').fill('1.3');
    await save(app);
    await expect(snackbar(app)).toContainText('Frame saved');

    await expect(frameTile(app, `Gray ${displayType}`)).toContainText(
      'Grayscale'
    );
    const [device] = await server.api('GET', 'devices');
    const stored = await server.api('GET', `devices/${device.id}/config`);
    expect(stored.color_palette).toEqual({
      black_y: 0.02,
      white_y: 0.71,
      gamma: 1.3,
    });
  });
}

test('the reset button restores the grayscale defaults', async ({
  app,
  frame,
}) => {
  const f = await frame({
    displayType: 'gc16',
    palette: { black_y: 0.1, white_y: 0.5 },
  });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Grayscale' }).click();
  await expect(d.getByLabel('Black luminance (Y)')).toHaveValue('0.1');
  await d.getByRole('button', { name: 'Reset to defaults' }).click();
  await expect(d.getByLabel('Black luminance (Y)')).toHaveValue('0.009');
  await expect(d.getByLabel('White luminance (Y)')).toHaveValue('0.65');
  await expect(d.getByLabel('Mid-tone gamma')).toHaveValue('1.42');
});

test('a frame that cannot be reached is added with defaults and saved for later', async ({
  app,
}) => {
  const host = '127.0.0.1:9';
  await addFrame(app, host);
  const d = dialog(app);
  await expect(d.locator('.v-card-title')).toHaveText(host);
  await d.getByLabel('Frame name').fill('Attic');
  await save(app);
  await expect(snackbar(app)).toHaveText(
    'Frame saved. It is offline and gets its settings with its next picture.'
  );
  await expect(frameTile(app, 'Attic')).toContainText('800x480');
});

test('a frame with a password asks for it, and works once it is entered', async ({
  app,
  frame,
  server,
}) => {
  const f = await frame({ name: 'Locked', password: 'frame-secret' });
  await addFrame(app, f.host);
  const d = dialog(app);
  // It could not be read without the password: placeholder name, a notice.
  await expect(d.locator('.v-card-title')).toHaveText(f.host);
  await expect(
    d.getByText('This frame refuses the password the server has for it')
  ).toBeVisible();
  await d.getByRole('button', { name: 'Enter password' }).click();

  const prompt = dialog(app);
  await expect(prompt).toContainText('now requires a password');
  await prompt.getByLabel('Frame password').fill('wrong');
  await prompt.getByRole('button', { name: 'Save' }).click();
  await expect(prompt.locator('.v-messages')).toContainText(
    /reject|refus|password/i
  );
  await prompt.getByLabel('Frame password').fill('frame-secret');
  await prompt.getByRole('button', { name: 'Save' }).click();
  await expect(snackbar(app)).toContainText('accepted the password');
  await expect(app.getByText('This frame refuses the password')).toHaveCount(0);

  // Sync from the frame now reads it with the stored password.
  await app.getByRole('button', { name: 'Sync from frame' }).click();
  await expect(snackbar(app)).toHaveText('Settings synced from the frame');
  await expect(dialog(app).locator('.v-card-title')).toHaveText('Locked');
  const [device] = await server.api('GET', 'devices');
  expect(device.http_password_set).toBe(true);
  expect(device).not.toHaveProperty('http_password');
  expect(device.auth_required).toBe(false);
});

test('a password entered when adding is used to read the frame', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Den', password: 'den-pass' });
  await addFrame(app, f.host, 'den-pass');
  await expect(dialog(app).locator('.v-card-title')).toHaveText('Den');
  const auth = f.requests('/api/system-info')[0].headers.authorization!;
  expect(Buffer.from(auth.split(' ')[1], 'base64').toString()).toBe(
    'photoframe:den-pass'
  );
});

test('changing the password on the frame changes it there and on the server', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Office' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Network' }).click();
  await d.getByRole('button', { name: 'Set a password' }).click();
  await d.getByLabel('New frame password', { exact: true }).fill('new-pass');
  await d.getByLabel('Repeat new frame password').fill('other');
  await d.getByRole('button', { name: 'Change on the frame' }).click();
  await expect(d.getByText('The two passwords do not match.')).toBeVisible();
  expect(f.state.password).toBe('');

  await d.getByLabel('Repeat new frame password').fill('new-pass');
  await d.getByRole('button', { name: 'Change on the frame' }).click();
  await expect(
    d.locator('.v-alert').filter({ hasText: 'Done.' })
  ).toBeVisible();
  expect(f.state.password).toBe('new-pass');
  await expect(
    d.getByLabel('Frame password (set — blank keeps it)')
  ).toBeVisible();
});

test('switches the release channel independently of config sync', async ({
  app,
  frame,
}) => {
  const f = await frame({ channel: 'stable', config: { auto_update: false } });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Firmware' }).click();
  await choose(app, d.getByLabel('Release channel'), 'Dev');
  await expect.poll(() => f.state.channel).toBe('dev');
  // The channel is saved already
  const saves = d.getByRole('button', { name: 'Save', exact: true });
  await expect(saves).toBeDisabled();
  await d.getByLabel('Update firmware automatically').check();
  await save(app);
  await expect(snackbar(app)).toContainText('Frame saved');
  expect(f.requests('/api/ota/channel')).toHaveLength(1);
  expect(f.state.config).not.toHaveProperty('channel');
});

// Older firmware reports a display_mirror setting (#161); the panel choice
// replaced it, and the server neither shows it nor sends it back.
test('the mirror setting older firmware reports is neither shown nor sent', async ({
  app,
  frame,
}) => {
  const f = await frame({
    name: 'Hall',
    config: { display_mirror: true, auto_update: false },
  });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Firmware' }).click();
  const autoUpdate = d.getByLabel('Update firmware automatically');
  await expect(autoUpdate).toBeVisible();
  await expect(d.getByLabel('Release channel')).toHaveCount(0);
  await expect(d.getByText('Mirror', { exact: false })).toHaveCount(0);

  await autoUpdate.check();
  await save(app);
  await expect(snackbar(app)).toContainText('Frame saved');
  const pushes = f
    .requests('/api/config')
    .filter((r) => r.method !== 'GET')
    .map((r) => JSON.parse(r.body.toString()));
  expect(pushes.length).toBeGreaterThan(0);
  for (const body of pushes) expect(body).not.toHaveProperty('display_mirror');
  expect(f.state.config.auto_update).toBe(true);
});

test('syncing from the frame picks up what was changed on it', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Kitchen' });
  await addFrame(app, f.host);
  f.state.name = 'Kitchen Wall';
  f.state.config.device_name = 'Kitchen Wall';
  await app.getByRole('button', { name: 'Sync from frame' }).click();
  await expect(snackbar(app)).toHaveText('Settings synced from the frame');
  await expect(dialog(app).locator('.v-card-title')).toHaveText('Kitchen Wall');
});

test('a frame is deleted only after confirmation', async ({
  app,
  frame,
  server,
}) => {
  const f = await frame({ name: 'Spare' });
  await addFrame(app, f.host);
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();
  const remove = async () => {
    await app.getByRole('button', { name: 'More for Spare' }).click();
    await app.locator('.v-list-item').filter({ hasText: 'Remove' }).click();
  };

  await remove();
  await confirm(app, 'Cancel');
  await expect(frameTile(app, 'Spare')).toBeVisible();

  await remove();
  await confirm(app);
  await expect(snackbar(app)).toHaveText('Frame removed');
  await expect(app.getByText('No frames yet')).toBeVisible();
  expect(await server.api('GET', 'devices')).toEqual([]);
});

test('a gallery photo is converted and pushed to the frame', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Push Target', version: 'v2.21.0' });
  await addFrame(app, f.host);
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();

  await openSource(app, 'Gallery');
  await app
    .locator('input[type="file"]')
    .setInputFiles(join(FIXTURES_DIR, 'photo.jpg'));
  await expect(app.getByText('Uploaded 1 photo.')).toBeVisible();
  await app.locator('.photo-card').first().click();

  const d = dialog(app);
  await expect(d).toContainText('Show now');
  await expect(d.getByLabel(/Push Target/)).toBeChecked();
  await d.getByRole('button', { name: 'Show now', exact: true }).click();
  await expect(app.getByText('The frame shows the photo')).toBeVisible({
    timeout: 30_000,
  });

  const [push] = f.displayed();
  const body = push.body.toString('latin1');
  expect(push.headers['content-type']).toMatch(/^multipart\/form-data/);
  // Firmware 2.21 takes the compressed format, with a thumbnail alongside.
  expect(body).toContain('name="image"; filename="image.epdgz"');
  expect(body).toContain('name="thumbnail"; filename="thumbnail.jpg"');
  // The image is gzip-compressed panel data and the thumbnail a JPEG.
  const image = formPart(push.body, 'image');
  expect(image.subarray(0, 2).toString('hex')).toBe('1f8b');
  expect(image.length).toBeGreaterThan(1000);
  const thumb = formPart(push.body, 'thumbnail');
  expect(thumb.subarray(0, 3).toString('hex')).toBe('ffd8ff');

  // The frame's tile has the new picture, without a reload.
  await openTab(app, 'Frames');
  const picture = frameTile(app, 'Push Target').locator('img');
  await expect
    .poll(() => picture.evaluate((i: HTMLImageElement) => i.naturalWidth))
    .toBeGreaterThan(0);
});

// The bytes of one part of a multipart/form-data body.
function formPart(body: Buffer, name: string): Buffer {
  const header = body.indexOf(`name="${name}"`);
  expect(header, `no form part "${name}"`).toBeGreaterThanOrEqual(0);
  const start = body.indexOf('\r\n\r\n', header) + 4;
  const end = body.indexOf('\r\n--', start);
  return body.subarray(start, end);
}

test('an old frame is sent a PNG', async ({ app, frame }) => {
  const f = await frame({ name: 'Old', version: 'v1.0.0' });
  await addFrame(app, f.host);
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();
  await openSource(app, 'Gallery');
  await app
    .locator('input[type="file"]')
    .setInputFiles(join(FIXTURES_DIR, 'photo.jpg'));
  await app.locator('.photo-card').first().click();
  await dialog(app)
    .getByRole('button', { name: 'Show now', exact: true })
    .click();
  await expect(app.getByText('The frame shows the photo')).toBeVisible({
    timeout: 30_000,
  });
  const body = f.displayed()[0].body;
  expect(body.toString('latin1')).toContain('filename="image.epdgz"');
  // The payload itself is a PNG, whatever the part is named.
  const start = body.indexOf('\r\n\r\n') + 4;
  expect(body.subarray(start, start + 8).toString('latin1')).toBe(
    '\x89PNG\r\n\x1a\n'
  );
});

test('AI generation settings of a frame are stored on the server', async ({
  app,
  frame,
  server,
}) => {
  const f = await frame({ name: 'Artsy' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'AI generation' }).click();
  await choose(app, d.getByLabel('AI provider'), 'Google Gemini');
  await expect(d.getByLabel('Model')).toBeVisible();
  await expect(
    d.locator('.v-select').filter({ hasText: 'Nano Banana 3' })
  ).toBeVisible();
  await choose(app, d.getByLabel('AI provider'), 'OpenAI');
  await expect(
    d.locator('.v-select').filter({ hasText: 'GPT Image 2.6 Flare (fast)' })
  ).toBeVisible();
  await choose(app, d.getByLabel('Model'), 'GPT Image 2.6 Sunburst (detail)');
  await d.getByLabel('Prompt').fill('A lighthouse at dusk, woodcut');
  await save(app);
  await expect(snackbar(app)).toContainText('Frame saved');

  const [device] = await server.api('GET', 'devices');
  expect(device).toMatchObject({
    ai_provider: 'openai',
    ai_model: 'gpt-image-2.6-sunburst',
    ai_prompt: 'A lighthouse at dusk, woodcut',
  });
});

test('Bluetooth wake uses the server from the tile of a frame, on a phone too', async ({
  app,
  frame,
}) => {
  const f = await frame({
    name: 'Sleeper',
    btWake: { mode: 'link', mac: 'AA:BB:CC:DD:EE:FF' },
  });
  await addFrame(app, f.host);
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();
  let posts = 0;
  await app.route('**/api/devices/*/wake', (route) => {
    expect(route.request().method()).toBe('POST');
    expect(route.request().postData()).toBeNull();
    posts++;
    return posts === 1
      ? route.fulfill({ json: { status: 'sent' } })
      : route.fulfill({
          status: 503,
          json: { error: 'Bluetooth unavailable' },
        });
  });
  const button = app.getByRole('button', { name: 'Wake', exact: true });
  await button.click();
  await expect(snackbar(app)).toHaveText('Wake signal sent to Sleeper');
  await app.setViewportSize({ width: 390, height: 844 });
  // Lined up with the text above it, not indented by the button's padding
  const name = await frameTile(app, 'Sleeper').locator('.name').boundingBox();
  const icon = await button.locator('.v-icon').boundingBox();
  expect(Math.abs(icon!.x - (name!.x + 16))).toBeLessThanOrEqual(4);
  await button.click();
  await expect(snackbar(app)).toHaveText('Bluetooth unavailable');
  expect(posts).toBe(2);
});

test('frames of one panel are as large upright as lying', async ({ app }) => {
  const panel = { width: 800, height: 480, host: 'frame.local' };
  const at = '2026-12-25T11:00:00Z';
  await app.route('**/api/devices', (route) =>
    route.fulfill({
      json: [
        { ...panel, id: 1, name: 'Upright blank', orientation: 'portrait' },
        { ...panel, id: 2, name: 'Lying blank', orientation: 'landscape' },
        { ...panel, id: 3, name: 'Upright photo', picture_at: at },
        { ...panel, id: 4, name: 'Lying photo', picture_at: at },
      ],
    })
  );
  await app.route('**/api/devices/*/picture*', (route) => {
    const upright = route.request().url().includes('/3/');
    const [w, h] = upright ? [480, 800] : [800, 480];
    return route.fulfill({
      contentType: 'image/svg+xml',
      body: `<svg xmlns="http://www.w3.org/2000/svg" width="${w}" height="${h}"><rect width="100%" height="100%" fill="teal"/></svg>`,
    });
  });
  await app.reload();
  for (const viewport of [
    { width: 1280, height: 900 },
    { width: 390, height: 844 },
    { width: 250, height: 844 },
  ]) {
    await app.setViewportSize(viewport);
    for (const kind of ['blank', 'photo']) {
      const size = async (name: string) => {
        const shown = frameTile(app, name).locator('.mat > *');
        await expect
          .poll(async () => (await shown.boundingBox())?.height)
          .toBeGreaterThan(50);
        return (await shown.boundingBox())!;
      };
      const upright = await size(`Upright ${kind}`);
      const lying = await size(`Lying ${kind}`);
      expect(lying.width).toBeCloseTo(upright.height, 0);
      expect(lying.height).toBeCloseTo(upright.width, 0);
    }
  }
});

test('the Home Assistant URL set here reaches the frame', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Hall', config: { ha_url: '' } });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Network' }).click();
  await d.getByLabel('Home Assistant URL').fill('http://ha.local:8123');
  await save(app);
  await expect(snackbar(app)).toContainText('Frame saved');
  expect(f.state.config.ha_url).toBe('http://ha.local:8123');
});

const fromStorage = {
  auto_rotate: true,
  rotate_cron: ['0 8 *'],
  rotation_mode: 'storage',
};
const showPage = async (app: Page, name: string) => {
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await choose(app, d.getByLabel('Source', { exact: true }), 'This server');
  await choose(app, d.getByLabel('Source on this server'), 'Page');
  await choose(app, d.getByLabel('Page', { exact: true }), name);
};

test('the weather is for a town found by name', async ({ app, frame }) => {
  // Not the real place search
  await app.route('**/api/weather/places?*', (route) =>
    route.fulfill({
      json: [
        {
          name: 'Taipei',
          region: 'Taipei City',
          country: 'Taiwan',
          lat: 25.05,
          lon: 121.53,
        },
      ],
    })
  );
  const f = await frame({ name: 'Hall', config: fromStorage });
  await addFrame(app, f.host);
  const d = dialog(app);
  const weather = d.locator('.widget').filter({ hasText: 'Weather' });
  await showPage(app, 'Photo with info overlay');
  // It is opened, as it needs a place
  await weather.getByLabel('Weather on this frame').click();
  await d.getByLabel('Weather for').fill('taip');
  await app.getByRole('option', { name: 'Taipei, Taipei City' }).click();
  await expect(d.getByLabel('Weather for')).toHaveValue(/Taipei City, Taiwan/);
  await save(app);
  await expect(d).toBeHidden();
  await editFrame(app, 'Hall');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await weather.locator('.name').click();
  await expect(d.getByText('Taipei', { exact: true })).toBeVisible();
});

test('a page is previewed as the server lays it out', async ({
  app,
  frame,
}) => {
  const f = await frame({ name: 'Hall', config: fromStorage });
  await addFrame(app, f.host);
  const d = dialog(app);
  const preview = d.locator('img.picture');
  await showPage(app, 'Photo with info overlay');
  await expect(preview).toBeVisible();
  const first = await preview.getAttribute('src');
  await choose(
    app,
    d.getByLabel('Page', { exact: true }),
    'Photo with info panel'
  );
  await expect(preview).not.toHaveAttribute('src', first!);

  // All of it, also on a phone
  const whole = async () => {
    const box = d.locator('.layout-preview-box');
    await box.evaluate((el) => el.scrollIntoView({ block: 'center' }));
    await expect(box).toBeInViewport({ ratio: 0.99 });
    const page = (await preview.boundingBox())!;
    const { width, height } = (await box.boundingBox())!;
    expect(Math.abs(page.width - width)).toBeLessThan(2);
    expect(Math.abs(page.height - height)).toBeLessThan(2);
    return width;
  };
  expect(await whole()).toBeGreaterThan(380);
  await app.setViewportSize({ width: 390, height: 700 });
  await expect.poll(whole).toBeLessThan(390);
});

test('the picture style is previewed on a photo sent since the page was opened', async ({
  app,
  server,
  frame,
}) => {
  const f = await frame({ name: 'Hall' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await expect(d.locator('.v-card-title')).toHaveText('Hall');
  // Only for what an older app puts on photos: pages do that now
  const [added] = await server.api('GET', 'devices');
  await server.api('PUT', `devices/${added.id}`, { ...added, show_date: true });
  await app.reload();
  const shown: string[] = [];
  app.on('request', (request) => {
    if (request.url().endsWith('/api/layout-preview')) {
      shown.push(request.postDataJSON().photo);
    }
  });
  let sent = false;
  await app.route('**/api/devices/*/photo?*', async (route) => {
    await route.fulfill(
      sent
        ? { path: 'e2e/fixtures/photo.jpg', contentType: 'image/jpeg' }
        : { status: 404 }
    );
  });
  const preview = d.frameLocator('iframe[title="How the picture is laid out"]');
  await editFrame(app, 'Hall');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await expect(preview.locator('.photo > img')).toBeVisible();
  await app.keyboard.press('Escape');
  await expect(d).toBeHidden();

  sent = true;
  await editFrame(app, 'Hall');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await expect(preview.locator('.photo > img')).toBeVisible();
  expect(shown).toHaveLength(2);
  expect(shown[1]).not.toBe(shown[0]);
});

test('cover keeps the face of a photo in view', async ({ app, frame }) => {
  const f = await frame({ name: 'Hall' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Image processing' }).click();
  const preview = d.getByRole('region', { name: 'Preview' });
  const asked = app.waitForResponse('**/api/crop-position');
  await preview
    .getByLabel('Photo to preview')
    .setInputFiles('../backend/pkg/faces/testdata/portrait.jpg');
  // Above the center, which would cut the head
  const at = await (await asked).json();
  expect(at.x).toBe(0.5);
  expect(at.y).toBeLessThan(0.35);

  // The top of the original is that part of the photo, not of its center
  const [shown, kept, center] = await Promise.all([
    preview
      .locator('canvas')
      .first()
      .evaluate(async (el) => {
        // Drawn once the crop is known
        await new Promise((done) => setTimeout(done, 1000));
        const canvas = el as HTMLCanvasElement;
        const { data } = canvas
          .getContext('2d')!
          .getImageData(0, 0, canvas.width, 1);
        return data.reduce((sum, v) => sum + v, 0) / data.length;
      }),
    ...[at.y, 0.5].map((y) =>
      app.evaluate(
        async ({ y, photo }) => {
          const image = new Image();
          image.src = `data:image/jpeg;base64,${photo}`;
          await image.decode();
          const canvas = document.createElement('canvas');
          [canvas.width, canvas.height] = [image.width, image.height];
          const context = canvas.getContext('2d')!;
          context.drawImage(image, 0, 0);
          const cut = image.height - image.width * (480 / 800);
          const { data } = context.getImageData(
            0,
            Math.round(cut * y),
            image.width,
            1
          );
          return data.reduce((sum, v) => sum + v, 0) / data.length;
        },
        {
          y,
          photo: readFileSync(
            '../backend/pkg/faces/testdata/portrait.jpg'
          ).toString('base64'),
        }
      )
    ),
  ]);
  expect(Math.abs(shown - kept)).toBeLessThan(Math.abs(shown - center));
  if (process.env.SHOTS) {
    await app.screenshot({ path: `${process.env.SHOTS}/smart.png` });
  }
});

test("a frame's own view picks its albums and shows one of their photos", async ({
  app,
  frame,
  server,
}, testInfo) => {
  const look = async (name: string) => {
    await app.waitForTimeout(400);
    await testInfo.attach(name, {
      body: await app.screenshot(),
      contentType: 'image/png',
    });
  };
  for (const name of ['Trips', 'Family']) {
    await server.api('POST', 'gallery/albums', { name });
  }
  await openSource(app, 'Gallery');
  await app
    .locator('input[type="file"]')
    .setInputFiles(join(FIXTURES_DIR, 'photo.jpg'));
  await expect(app.locator('.photo-card')).toHaveCount(1);
  const f = await frame({
    name: 'Hall',
    config: {
      auto_rotate: true,
      rotate_cron: ['0 8 *'],
      rotate_schedules: [
        {
          id: '0a1b2c3d',
          cron: ['0 8 *'],
          source: 'url',
          url: `${server.url}/image`,
        },
        { id: 'e4f5a6b7', cron: ['0 20 *'], source: 'storage' },
      ],
    },
  });
  await openTab(app, 'Frames');
  await addFrame(app, f.host);
  const d = dialog(app);
  await d.getByRole('button', { name: 'Cancel' }).click();
  await expect(d).toBeHidden();

  await app.getByRole('button', { name: 'Open Hall' }).click();
  const view = app.locator('.frame-view');
  await expect(view.getByText('What this frame shows')).toBeVisible();
  await look('view');
  const saveIt = view.getByRole('button', { name: 'Save' });
  const photos = view.locator('.photo');
  await expect(photos).toHaveCount(1);
  await view.getByText('Trips', { exact: true }).click();
  await expect(photos).toHaveCount(0);
  await saveIt.click();
  await expect(snackbar(app)).toContainText('from its next picture on');
  await expect(saveIt).toBeDisabled();
  await look('view-album');
  await view.getByText('All photos', { exact: true }).click();
  await photos.first().click();
  await expect(d).toContainText('Show on Hall');
  await d.getByRole('button', { name: 'Show now', exact: true }).click();
  await expect(d).toBeHidden({ timeout: 30_000 });
  expect(f.displayed()).toHaveLength(1);
  await expect
    .poll(() =>
      view.locator('.mat img').evaluate((i: HTMLImageElement) => i.naturalWidth)
    )
    .toBeGreaterThan(0);

  // The address is the view's own
  await app.reload();
  await expect(view.getByText('What this frame shows')).toBeVisible();
  await app.setViewportSize({ width: 390, height: 844 });
  await look('view-phone');
});
