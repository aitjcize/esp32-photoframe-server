import type { Page } from '@playwright/test';
import {
  addFrame,
  choose,
  confirm,
  dialog,
  expect,
  frameTile,
  snackbar,
  test,
} from './support/fixtures';
import { HOME_TOKEN, startFakeHome } from './support/fakes';
import type { Backend } from './support/server';

test.use({ actionTimeout: 20_000 });

const schedules = (...sources: string[]) =>
  sources.map((source, i) => ({
    id: `0a1b2c3${i}`,
    cron: [`0 ${8 + i} *`],
    source,
    order: 'random',
    url: '',
    access_token: '',
    http_header_key: '',
    http_header_value: '',
    save_downloaded_images: true,
    manage_config: false,
  }));

const connectHome = (server: Backend, url: string) =>
  server.api('POST', 'settings', {
    settings: { home_assistant_url: url, home_assistant_token: HOME_TOKEN },
  });

const zone = (page: Page, title: string) =>
  dialog(page).locator('.zone').filter({ hasText: title });
const addWidget = async (page: Page, to: string, widget: string) => {
  await zone(page, to)
    .getByRole('button', { name: /Add widget/ })
    .click();
  await page
    .locator('.v-overlay--active .v-list-item')
    .filter({ hasText: widget })
    .first()
    .click();
};
const pickEntity = async (
  page: Page,
  to: string,
  field: string,
  typed: string
) => {
  await zone(page, to).getByLabel(field, { exact: true }).last().fill(typed);
  await page
    .locator('.v-overlay--active .v-list-item')
    .filter({ hasText: typed })
    .first()
    .click();
};

test('a dashboard with Home Assistant data is made, shown and put on a schedule', async ({
  app,
  server,
  frame,
  track,
}, testInfo) => {
  test.setTimeout(120_000);
  const home = await track(startFakeHome());
  await connectHome(server, home.url);
  const f = await frame({
    name: 'Kitchen',
    config: {
      auto_rotate: true,
      rotate_cron: ['0 8 *', '0 9 *'],
      rotate_schedules: schedules('storage', 'storage'),
    },
  });
  await addFrame(app, f.host);
  await expect(dialog(app).locator('.v-card-title')).toHaveText('Kitchen');
  await dialog(app).getByRole('tab', { name: 'Pages' }).click();
  await dialog(app).getByRole('button', { name: 'Add page' }).click();

  const editor = app.locator('.page-editor');
  await editor.getByLabel('Name', { exact: true }).fill('Morning');
  await addWidget(app, 'Cards', 'Value');
  // Not without what it needs
  await editor.getByRole('button', { name: 'Save page' }).click();
  await expect(editor.getByText('Not finished: Value')).toBeVisible();
  await expect(editor.getByText('Needed for this widget')).toBeVisible();

  await pickEntity(app, 'Cards', 'Entity', 'Living room');
  await addWidget(app, 'Cards', 'To-do list');
  await pickEntity(app, 'Cards', 'List', 'Shopping');
  await addWidget(app, 'Cards', 'Chart');
  await pickEntity(app, 'Cards', 'Entity', 'Living room');
  await choose(
    app,
    zone(app, 'Cards').getByLabel('Size of the card').last(),
    'Wide'
  );

  const preview = editor.frameLocator(
    'iframe[title="How the picture is laid out"]'
  );
  // Each is a picture of the widget, with what it says as its text
  await expect(preview.locator('img[alt*="21.4"]')).toHaveCount(2, {
    timeout: 30_000,
  });
  await expect(preview.locator('img[alt*="Milk"]')).toHaveCount(1);
  await testInfo.attach('editor', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await editor.getByRole('button', { name: 'Save page' }).click();
  await expect(editor).toBeHidden();

  const row = dialog(app).locator('.page-row').filter({ hasText: 'Morning' });
  await expect(row).toContainText('Dashboard: Date, Value, To-do list, Chart');
  await testInfo.attach('pages', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  // Opened again it is as it was saved, also the date without settings
  await row.getByTitle('Edit Morning').click();
  await expect(zone(app, 'Heading, left')).toContainText('Date');
  await expect(zone(app, 'Cards')).toContainText('todo.shopping');
  await editor.getByRole('button', { name: 'Cancel' }).click();
  await expect(editor).toBeHidden();
  await row.getByTitle('Show Morning on the frame').click();
  await expect(snackbar(app)).toHaveText('The frame shows the page.', {
    timeout: 60_000,
  });
  expect(f.requests('/api/display-image', 'POST')).toHaveLength(1);

  // The first schedule shows it, and needs no photo source
  await dialog(app).getByRole('tab', { name: 'Auto rotate' }).click();
  const schedule = app.locator('.schedule-dialog');
  await dialog(app).getByTitle('Edit schedule 1').click();
  await choose(app, schedule.getByLabel('Source'), 'This server');
  await expect(schedule.getByLabel('Source on this server')).toBeVisible();
  await choose(app, schedule.getByLabel('Page', { exact: true }), 'Morning');
  await expect(schedule.getByLabel('Source on this server')).toHaveCount(0);
  await testInfo.attach('schedule', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await schedule.getByRole('button', { name: 'Done' }).click();
  await expect(dialog(app).getByText('every day · Morning')).toBeVisible();
  await dialog(app).getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');

  const [device] = await server.api('GET', 'devices');
  const [page] = await server.api('GET', `devices/${device.id}/pages`);
  expect(device.page_id).toBeNull();
  expect(device.schedule_bindings).toEqual([
    expect.objectContaining({ schedule_id: '0a1b2c30', page_id: page.id }),
  ]);
  expect(page.items.map((i: any) => [i.widget, i.zone, i.size ?? ''])).toEqual([
    ['core/date', 'start', ''],
    ['core/ha-value', 'cards', ''],
    ['core/ha-todo', 'cards', ''],
    ['core/ha-chart', 'cards', 'wide'],
  ]);

  // Deleted, the schedule is back on the standard page
  await frameTile(app, 'Kitchen').click();
  await dialog(app).getByRole('tab', { name: 'Pages' }).click();
  await dialog(app).getByTitle('Delete Morning').click();
  await confirm(app);
  await expect(row).toHaveCount(0);
  await dialog(app).getByRole('tab', { name: 'Auto rotate' }).click();
  await expect(dialog(app).getByText('every day · Morning')).toHaveCount(0);
  await expect(
    dialog(app).getByRole('button', { name: 'Save', exact: true })
  ).toBeDisabled();
});

test('the standard page is customized, and looks the same', async ({
  app,
  server,
  frame,
}) => {
  const f = await frame({ name: 'Hall' });
  await addFrame(app, f.host);
  const d = dialog(app);
  await expect(d.locator('.v-card-title')).toHaveText('Hall');
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await d.getByLabel("Today's date").check();
  const frameOf = (from: ReturnType<typeof dialog>) =>
    from.frameLocator('iframe[title="How the picture is laid out"]');
  const date = frameOf(d).locator('img.widget');
  await expect(date).toHaveCount(1, { timeout: 30_000 });
  const before = await date.getAttribute('src');

  await d.getByRole('tab', { name: 'Pages' }).click();
  await d.getByRole('button', { name: 'Customize' }).click();
  const editor = app.locator('.page-editor');
  const own = editor
    .frameLocator('iframe[title="How the picture is laid out"]')
    .locator('img.widget');
  await expect(own).toHaveCount(1, { timeout: 30_000 });
  expect(await own.getAttribute('src')).toBe(before);
  await editor.getByRole('button', { name: 'Save page' }).click();
  await expect(d.getByText('Press Save below')).toBeVisible();
  await d.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');
  const [device] = await server.api('GET', 'devices');
  const [page] = await server.api('GET', `devices/${device.id}/pages`);
  expect(device.page_id).toBe(page.id);
});
