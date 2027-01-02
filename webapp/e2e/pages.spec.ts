import { readFileSync } from 'node:fs';
import type { Locator, Page } from '@playwright/test';
import {
  addFrame,
  choose,
  confirm,
  dialog,
  expect,
  frameTile,
  openTab,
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

const editorOf = (page: Page) => page.locator('.page-editor');
const pageTile = (page: Page, name: string) =>
  page.locator('.page-tile').filter({ hasText: name });
const menuItem = (page: Page, text: string) =>
  page
    .locator('.v-overlay--active .v-list-item')
    .filter({ hasText: text })
    .first();
const addWidget = async (page: Page, widget: string) => {
  await editorOf(page).getByRole('button', { name: 'Add widget' }).click();
  await menuItem(page, widget).click();
};
const previewIn = (from: Locator) => from.locator('img.picture');

test('a page is made once, and each frame has its own on it', async ({
  app,
  server,
  frame,
  track,
}, testInfo) => {
  test.setTimeout(120_000);
  const look = async (name: string) =>
    testInfo.attach(name, {
      body: await app.screenshot(),
      contentType: 'image/png',
    });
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
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();

  // Three come with the server
  await app.getByRole('tab', { name: 'Pages' }).click();
  await expect(app.locator('.page-tile')).toHaveCount(3);
  await expect(app.locator('.page-tile').first()).toContainText(
    'Day at a glance'
  );
  await expect(previewIn(pageTile(app, 'Photo with info overlay'))).toBeVisible(
    {
      timeout: 30_000,
    }
  );
  await expect(previewIn(pageTile(app, 'Photo with info panel'))).toBeVisible({
    timeout: 30_000,
  });
  await look('pages');
  // One can go, and a new page can start as it
  await pageTile(app, 'Day at a glance')
    .getByLabel(/^More for/)
    .click();
  await menuItem(app, 'Delete').click();
  await dialog(app).getByRole('button', { name: 'Confirm' }).click();
  await expect(app.locator('.page-tile')).toHaveCount(2);

  await app.getByRole('button', { name: 'Add page' }).click();
  // Side by side, also where one has more words below it
  const templates = app.locator('.template');
  await expect(templates).toHaveCount(6);
  await expect(async () => {
    const tops = await templates.evaluateAll((all) =>
      all.map((t) => [
        Math.round(t.getBoundingClientRect().top),
        Math.round(t.querySelector('.look')!.getBoundingClientRect().top),
      ])
    );
    expect(new Set(tops.map(([, look]) => look)).size).toBe(2);
    for (const [top, look] of tops) expect(look).toBe(top);
  }).toPass({ timeout: 5_000 });
  await expect(templates.locator('img')).toHaveCount(6);
  await look('templates');
  await app.getByRole('button', { name: /^Day at a glance/ }).click();
  const editor = editorOf(app);
  await editor.locator('.item').filter({ hasText: 'Chart' }).click();
  await expect(editor.getByRole('button', { name: 'Edit Chart' })).toBeVisible({
    timeout: 30_000,
  });
  const before = await previewIn(editor).getAttribute('src');
  await editor
    .getByRole('group', { name: 'Chart color' })
    .getByTitle('Green')
    .click();
  await editor
    .getByRole('group', { name: 'Text color' })
    .getByTitle('Blue')
    .click();
  await expect(previewIn(editor)).not.toHaveAttribute('src', before!, {
    timeout: 30_000,
  });
  await look('editor-colors');
  await editor.getByRole('button', { name: 'All widgets' }).click();
  await editor.getByLabel('Name', { exact: true }).fill('Morning');
  await addWidget(app, 'To-do list');
  await expect(
    editor.getByText('Chosen on each frame that shows the page: list')
  ).toBeVisible();
  await editor.getByRole('button', { name: 'Tall' }).click();
  const card = editor.getByRole('group', { name: 'Card color' });
  await card.getByTitle('Another color').click();
  await app.locator('.v-color-picker-edit__input input').fill('#8ecae6');
  await app.locator('.v-color-picker-edit__input input').press('Enter');
  await look('editor-color');
  await app.keyboard.press('Escape');
  await expect(card.getByTitle('Another color')).toHaveAttribute(
    'aria-pressed',
    'true'
  );
  await card.getByTitle('Yellow').click();
  await expect(
    editor.getByRole('button', { name: 'Edit To-do list' })
  ).toBeVisible({ timeout: 30_000 });
  await look('editor-widget');
  await editor.getByRole('button', { name: 'All widgets' }).click();
  await addWidget(app, 'Value');
  await editor.getByRole('button', { name: 'All widgets' }).click();
  await look('editor');
  // Dragged on the preview, and in the list
  const rows = editor.locator('.item .v-list-item-title');
  const order = await rows.allTextContents();
  expect(order[0]).toBe('Photo');
  const spot = (name: string) =>
    editor.getByRole('button', { name: `Edit ${name}` });
  await expect(spot('Value')).toBeVisible({ timeout: 30_000 });
  const was = (await spot('Photo').boundingBox())!;
  await spot('Photo').dragTo(spot('Value'));
  await expect(rows.last()).toHaveText('Photo');
  await expect(async () => {
    const now = (await spot('Photo').boundingBox())!;
    expect([now.x, now.y]).not.toEqual([was.x, was.y]);
  }).toPass({ timeout: 30_000 });
  await look('editor-dragged');
  await rows.last().dragTo(rows.first());
  await expect(rows).toHaveText(order);
  await editor.getByRole('button', { name: 'Save page' }).click();
  await expect(editor).toBeHidden();
  await expect(pageTile(app, 'Morning')).toContainText('Not on a frame yet');

  // On a schedule, with what this frame is to show there
  await app.getByRole('tab', { name: 'Frames' }).click();
  await frameTile(app, 'Kitchen').click();
  await dialog(app).getByRole('tab', { name: 'Auto rotate' }).click();
  await dialog(app).getByTitle('Edit schedule 1').click();
  const schedule = app.locator('.schedule-dialog');
  await choose(app, schedule.getByLabel('Source'), 'This server');
  // Two photos together is set with the photos, here and on a page
  await choose(app, schedule.getByLabel('Source on this server'), 'Gallery');
  await schedule.getByLabel('Collage').check();
  await look('collage-schedule');
  await choose(app, schedule.getByLabel('Source on this server'), 'Page');
  await choose(app, schedule.getByLabel('Page', { exact: true }), 'Morning');
  const row = (name: string) =>
    schedule.locator('.widget').filter({ hasText: name });
  const open = (name: string) => row(name).locator('.name').click();
  await expect(row('Weather')).toHaveClass(/off/);
  await expect(row('To-do list')).toContainText('to be chosen');
  const done = schedule.getByRole('button', { name: 'Done' });
  await expect(done).toBeDisabled();
  await open('Photo');
  await choose(app, schedule.getByLabel('Photos from'), 'Gallery');
  await schedule.getByLabel('Collage').check();
  await look('collage-page');
  await open('Photo');
  await open('To-do list');
  await schedule.getByLabel('List', { exact: true }).fill('Shopping');
  await menuItem(app, 'Shopping').click();
  await open('Value');
  await schedule.getByLabel('Entity', { exact: true }).fill('Living room');
  await menuItem(app, 'Living room').click();
  await expect(previewIn(schedule)).toHaveAttribute('alt', /Milk/, {
    timeout: 30_000,
  });
  await look('setup-widget');
  await open('Value');
  await expect(row('Value')).toContainText('sensor.');
  await expect(done).toBeDisabled();
  await open('Chart');
  await schedule.getByLabel('Entity', { exact: true }).fill('Living room');
  await menuItem(app, 'Living room').click();
  await open('Chart');
  // The picture is beside the settings, all of which are in view
  const picture = (await previewIn(schedule).boundingBox())!;
  const list = (await row('Value').boundingBox())!;
  expect(picture.x).toBeGreaterThan(list.x + list.width);
  await look('setup');
  await app.setViewportSize({ width: 390, height: 844 });
  await expect(previewIn(schedule)).toBeVisible();
  const narrow = (await previewIn(schedule).boundingBox())!;
  expect(narrow.y + narrow.height).toBeLessThan(
    (await row('Photo').boundingBox())!.y
  );
  await look('setup-phone');
  await app.setViewportSize({ width: 1280, height: 900 });
  await done.click();
  await expect(dialog(app).getByText('every day · Morning')).toBeVisible();
  await dialog(app).getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');

  const [device] = await server.api('GET', 'devices');
  const page = (await server.api('GET', 'pages')).find(
    (one: any) => one.name === 'Morning'
  );
  expect(device.schedule_bindings).toEqual([
    expect.objectContaining({
      schedule_id: '0a1b2c30',
      source: 'page',
      page_id: page.id,
    }),
  ]);
  const spots = device.page_setups[0].spots;
  const spotOf = (widget: string) =>
    spots[page.items.find((i: any) => i.widget === widget).id];
  expect(spotOf('core/weather')).toEqual({ widget: 'none' });
  expect(spotOf('core/ha-todo').settings).toEqual({
    entity: 'todo.shopping',
  });
  expect(spotOf('core/ha-value').settings.entity).toBe('sensor.living_room');
  expect(page.items.map((i: any) => i.widget)).toContain('core/ha-value');
  expect(JSON.stringify(page.items)).not.toContain('todo.shopping');

  // The page says who shows it, and can be shown there at once
  await app.getByRole('tab', { name: 'Pages' }).click();
  await expect(pageTile(app, 'Morning')).toContainText('On Kitchen');
  await pageTile(app, 'Morning')
    .getByRole('button', { name: 'Kitchen' })
    .click();
  await expect(dialog(app).getByText('every day · Morning')).toBeVisible();
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();
  await app.getByRole('tab', { name: 'Pages' }).click();
  await app.getByRole('button', { name: 'More for Morning' }).click();
  await menuItem(app, 'Kitchen').click();
  await expect(snackbar(app)).toHaveText('Kitchen shows the page.', {
    timeout: 60_000,
  });
  expect(f.requests('/api/display-image', 'POST')).toHaveLength(1);

  // It stays as long as a frame shows it
  await app.getByRole('button', { name: 'More for Morning' }).click();
  await menuItem(app, 'Delete').click();
  await confirm(app);
  await expect(
    app.getByText('The page “Morning” is used by the frame Kitchen.')
  ).toBeVisible();
});

test('a frame without schedules moves its overlay to a page', async ({
  app,
  server,
  frame,
}, testInfo) => {
  const f = await frame({
    name: 'Hall',
    config: {
      auto_rotate: true,
      rotate_cron: ['0 8 *'],
      rotation_mode: 'storage',
    },
  });
  await addFrame(app, f.host);
  await expect(dialog(app).locator('.v-card-title')).toHaveText('Hall');
  // As an older app sets it
  const [added] = await server.api('GET', 'devices');
  await server.api('PUT', `devices/${added.id}`, {
    ...added,
    show_date: true,
    show_weather: true,
    weather_lat: 25.5,
    weather_lon: 121.5,
  });
  await app.reload();
  await frameTile(app, 'Hall').click();
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await expect(
    d.getByText('still puts the date and the weather on its photos')
  ).toBeVisible();
  await testInfo.attach('old', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await choose(app, d.getByLabel('Source', { exact: true }), 'This server');
  const add = d.getByRole('button', { name: 'Add date, weather or events' });
  await add.scrollIntoViewIfNeeded();
  await testInfo.attach('old-photos', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await add.click();
  await expect(d.getByText('still puts')).toHaveCount(0);
  await expect(
    d.locator('.v-select').filter({ hasText: 'Photo with info overlay' })
  ).toBeVisible();
  const calendar = d.locator('.widget').filter({ hasText: 'Calendar' });
  await expect(calendar).toHaveClass(/off/);
  await expect(previewIn(d)).toBeVisible({
    timeout: 30_000,
  });
  await testInfo.attach('old-page', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await d.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');
  const [device] = await server.api('GET', 'devices');
  expect(device).toMatchObject({
    source: 'page',
    page_id: 1,
  });
  expect(device.page_setups).toEqual([
    {
      device_id: device.id,
      schedule_id: '',
      page_id: 1,
      spots: {
        photo: {
          settings: { photos: expect.objectContaining({ source: 'gallery' }) },
        },
        'photo-date': { widget: 'none' },
        weather: { settings: { place: { lat: 25.5, lon: 121.5 } } },
        calendar: { widget: 'none' },
      },
    },
  ]);
});

test('a page of HTML has placeholders that each frame fills', async ({
  app,
  server,
  frame,
}, testInfo) => {
  test.setTimeout(90_000);
  const look = async (name: string) =>
    testInfo.attach(name, {
      body: await app.screenshot(),
      contentType: 'image/png',
    });
  const f = await frame({
    name: 'Hall',
    config: {
      auto_rotate: true,
      rotate_cron: ['0 8 *'],
      rotation_mode: 'storage',
    },
  });
  await addFrame(app, f.host);
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();
  await app.getByRole('tab', { name: 'Pages' }).click();
  await app.getByRole('button', { name: 'Add page' }).click();
  await app.getByRole('button', { name: /^Your own HTML/ }).click();
  const editor = editorOf(app);
  const html = editor.getByLabel('HTML of the page');
  const place = editor.getByRole('button', { name: 'Edit Beside the photo' });
  await expect(place).toBeVisible({ timeout: 30_000 });
  await look('html');
  await place.click();
  const selected = () =>
    html.evaluate((field: HTMLTextAreaElement) =>
      field.value.slice(field.selectionStart, field.selectionEnd)
    );
  expect(await selected()).toMatch(/^<placeholder id="side"/);

  // What is wrong is said with its line, and the last picture stays
  const good = await html.inputValue();
  await html.fill(`${good}<widget type="core/clock"></widget>`);
  const wrong = editor.getByRole('button', {
    name: /^Line \d+: there is no widget/,
  });
  await expect(wrong).toHaveCount(2); // With the preview, and by the HTML
  await expect(previewIn(editor)).toBeVisible();
  await wrong.last().click();
  expect(await selected()).toContain('<widget type="core/clock"></widget>');
  // Its number and the band behind it are beside the line, also scrolled there
  const sideBySide = async () => {
    const number = (await editor.locator('.lines b').boundingBox())!;
    const band = (await editor.locator('.band').boundingBox())!;
    const area = (await html.boundingBox())!;
    const line = await html.evaluate((field: HTMLTextAreaElement) => {
      const style = getComputedStyle(field);
      const tall =
        field.scrollHeight -
        parseFloat(style.paddingTop) -
        parseFloat(style.paddingBottom);
      const lines = field.value.split('\n').length;
      return { tall: tall / lines, scrolled: field.scrollTop, lines };
    });
    const top = area.y + 12 + (line.lines - 1) * 20 - line.scrolled;
    expect(band.y).toBeCloseTo(top, 0);
    expect(number.y + number.height / 2).toBeCloseTo(top + 10, -0.5);
    return line;
  };
  await look('html-problem');
  await expect(sideBySide).toPass({ timeout: 5_000 });
  await html.fill(
    `${good}${'<p></p>\n'.repeat(60)}<widget type="core/clock"></widget>`
  );
  const last = good.split('\n').length + 60;
  await expect(wrong.last()).toContainText(`Line ${last}:`);
  await wrong.last().click();
  await expect(sideBySide).toPass({ timeout: 5_000 });
  const line = await sideBySide();
  expect(line.tall).toBeCloseTo(20, 1);
  expect(line.scrolled).toBeGreaterThan(0);
  await look('html-problem-far');
  // On a small screen it is with the preview, which stays in view
  const large = app.viewportSize()!;
  await app.setViewportSize({ width: 390, height: 800 });
  await expect(wrong.filter({ visible: true })).toHaveCount(1);
  await wrong.filter({ visible: true }).click();
  // Between the preview and the buttons
  await expect(async () => {
    const band = (await editor.locator('.band').boundingBox())!;
    const stage = (await editor.locator('.stage').boundingBox())!;
    const save = (await editor
      .getByRole('button', { name: 'Save page' })
      .boundingBox())!;
    expect(band.y).toBeGreaterThan(stage.y + stage.height);
    expect(band.y + band.height).toBeLessThan(save.y);
  }).toPass({ timeout: 5_000 });
  await look('html-problem-small');
  await app.setViewportSize(large);
  await html.fill(good.replace('Hello', 'Good morning'));
  await expect(editor.getByText(/^Line \d+:/)).toHaveCount(0, {
    timeout: 30_000,
  });
  // A setting of the page itself goes in where the cursor is
  await html.evaluate((field: HTMLTextAreaElement) =>
    field.setSelectionRange(0, 0)
  );
  await editor.getByRole('button', { name: 'Insert' }).click();
  await menuItem(app, 'Setting').click();
  await expect(html).toHaveValue(/^<setting id="heading"/);
  await html.fill(
    `${await html.inputValue()}<style>[data-heading="Large"] h1 { font-size: var(--value-size); }</style>`
  );
  await editor.getByLabel('Name', { exact: true }).fill('Mine');
  await editor.getByRole('button', { name: 'Save page' }).click();
  await expect(editor).toBeHidden();

  // Opened again it has a list of what is in it, which changes only the tags
  await app.getByRole('button', { name: 'Edit Mine' }).click();
  await expect(html).toBeHidden();
  const row = (name: string) =>
    editor.locator('.item').filter({ hasText: name });
  await expect(row('Beside the photo')).toBeVisible();
  await expect(previewIn(editor)).toBeVisible({ timeout: 30_000 });
  await look('html-widgets');
  await editor.getByRole('button', { name: 'Edit Beside the photo' }).click();
  await choose(app, editor.getByLabel('Starts with'), 'Weather');
  await editor
    .getByRole('group', { name: 'Card color' })
    .getByTitle('Blue', { exact: true })
    .click();
  await choose(app, editor.getByLabel('Text size'), '150%');
  await look('html-widget');
  await editor.getByRole('button', { name: 'Show in the HTML' }).click();
  expect(await selected()).toBe(
    '<placeholder id="side" label="Beside the photo" type="core/weather" color="blue" scale="1.5">'
  );
  await editor.getByRole('button', { name: 'Widgets' }).click();
  await row('Beside the photo').click();
  await choose(app, editor.getByLabel('Starts with'), 'Nothing');
  await editor.getByRole('button', { name: 'Save page' }).click();
  await expect(editor).toBeHidden();
  const mine = (await server.api('GET', 'pages')).find(
    (p: { name: string }) => p.name === 'Mine'
  );
  expect(mine.html).toContain(
    '<placeholder id="side" label="Beside the photo" color="blue" scale="1.5"></placeholder>'
  );

  await app.getByRole('tab', { name: 'Frames' }).click();
  await frameTile(app, 'Hall').click();
  const d = dialog(app);
  await d.getByRole('tab', { name: 'Auto rotate' }).click();
  await choose(app, d.getByLabel('Source', { exact: true }), 'This server');
  await choose(app, d.getByLabel('Source on this server'), 'Page');
  await choose(app, d.getByLabel('Page', { exact: true }), 'Mine');
  const side = d.locator('.widget').filter({ hasText: 'Beside the photo' });
  await expect(side).toContainText('Nothing yet');
  await side.locator('.name').click();
  await choose(app, d.getByLabel('Show', { exact: true }), 'Date');
  await expect(side).toContainText('Date');
  await expect(previewIn(d)).toHaveAttribute('alt', /\d/, { timeout: 30_000 });
  const small = await previewIn(d).getAttribute('src');
  await choose(app, d.getByLabel('Heading', { exact: true }), 'Large');
  await expect(previewIn(d)).not.toHaveAttribute('src', small!, {
    timeout: 30_000,
  });
  await look('placeholder');
  await d.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(snackbar(app)).toHaveText('Frame saved and its settings sent.');
  const [device] = await server.api('GET', 'devices');
  const { spots } = device.page_setups[0];
  expect(spots.side.widget).toBe('core/date');
  expect(spots['*']).toEqual({ settings: { heading: 'Large' } });
});

test('Home Assistant is connected where its widgets would be', async ({
  app,
  server,
  track,
}, testInfo) => {
  const home = await track(startFakeHome());
  await app.getByRole('tab', { name: 'Pages' }).click();
  await app.getByRole('button', { name: 'Add page' }).click();
  await app.getByRole('button', { name: /^Empty page/ }).click();
  const editor = editorOf(app);
  await editor.getByLabel('Name', { exact: true }).fill('Home');
  const add = editor.getByRole('button', { name: 'Add widget' });
  await add.click();
  await expect(menuItem(app, 'Weather')).toBeVisible();
  await expect(
    app.locator('.v-list-item-title').getByText('Chart', { exact: true })
  ).toHaveCount(0);
  await testInfo.attach('without-home', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await menuItem(app, 'Connect Home Assistant').click();
  await app.getByLabel('Home Assistant address').fill(home.url);
  await app.getByLabel('Access token', { exact: true }).fill('wrong');
  await app.getByRole('button', { name: 'Save and check' }).click();
  await expect(snackbar(app)).toContainText('refused the access token');
  await testInfo.attach('connect-home', {
    body: await app.screenshot(),
    contentType: 'image/png',
  });
  await app.getByLabel('Access token', { exact: true }).fill(HOME_TOKEN);
  await app.getByRole('button', { name: 'Save and check' }).click();
  await expect(snackbar(app)).toContainText('so pages can show it');
  await expect(app.getByLabel('Access token', { exact: true })).toBeHidden();
  await expect(menuItem(app, 'Connect Home Assistant')).toBeHidden();

  // On with the page, which is as it was
  await expect(editor.getByLabel('Name', { exact: true })).toHaveValue('Home');
  await addWidget(app, 'Chart');
  await expect(
    editor.getByText('Chosen on each frame that shows the page')
  ).toBeVisible();
  expect((await server.api('GET', 'widgets')).home_assistant).toBe(true);
});

test('a widget of one’s own is copied, downloaded and installed', async ({
  app,
}, testInfo) => {
  const look = async (name: string) =>
    testInfo.attach(name, {
      body: await app.screenshot(),
      contentType: 'image/png',
    });
  await openTab(app, 'Pages');
  await app.getByRole('button', { name: 'Widgets', exact: true }).click();
  const library = app.locator('.widget-library');
  await look('widgets-none');

  await library.getByRole('button', { name: 'Copy a widget' }).click();
  await choose(app, library.getByLabel('Widget to copy').first(), /^Date$/);
  await library.getByLabel('Name of the copy').fill('Our Date');
  await look('widgets-copy');
  await library.getByRole('button', { name: 'Make a copy' }).click();
  const ours = library.locator('.added').filter({ hasText: 'local/our-date' });
  await expect(ours).toContainText('Our Date');
  await expect(ours).toContainText('Not on a page yet');

  await ours.getByRole('button', { name: /^More for/ }).click();
  const downloading = app.waitForEvent('download');
  await menuItem(app, 'Download as a zip').click();
  const zip = await (await downloading).path();
  await ours.getByRole('button', { name: /^More for/ }).click();
  await menuItem(app, 'Remove').click();
  await confirm(app);
  await expect(ours).toHaveCount(0);

  await library.getByLabel('Zip with a widget').setInputFiles({
    name: 'our-date.zip',
    mimeType: 'application/zip',
    buffer: readFileSync(zip),
  });
  await expect(library.locator('.looked')).toContainText('local/our-date');
  await look('widgets-looked');
  await library.getByRole('button', { name: 'Install', exact: true }).click();
  await expect(ours).toBeVisible();
  await look('widgets-installed');

  await library.getByLabel('Zip with a widget').setInputFiles({
    name: 'broken.zip',
    mimeType: 'application/zip',
    buffer: Buffer.from('not a zip'),
  });
  await expect(library.locator('.problem')).toBeVisible();
  await look('widgets-problem');
});
