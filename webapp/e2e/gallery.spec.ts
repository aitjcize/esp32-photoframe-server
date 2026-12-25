import { join } from 'node:path';
import type { Page } from '@playwright/test';
import {
  confirm,
  dialog,
  expect,
  openSource,
  snackbar,
  test,
} from './support/fixtures';
import { FIXTURES_DIR } from './support/paths';

const PHOTOS = [
  join(FIXTURES_DIR, 'photo.jpg'),
  join(FIXTURES_DIR, 'photo2.jpg'),
];

const albumList = (page: Page) =>
  page.locator('.v-list').filter({ has: page.locator('.mdi-folder-outline') });
const albumItem = (page: Page, name: string) =>
  albumList(page).locator('.v-list-item').filter({ hasText: name });
const chip = (page: Page, name: string | RegExp) =>
  page.locator('.v-chip').filter({ hasText: name });

test.beforeEach(({ app }) => openSource(app, 'Gallery'));

async function createAlbum(page: Page, name: string) {
  await page.getByLabel('New album').fill(name);
  await page.getByLabel('New album').press('Enter');
  await expect(albumItem(page, name)).toBeVisible();
}

test('uploads land in the gallery and a photo can be deleted', async ({
  app,
  server,
}) => {
  await expect(app.getByRole('heading', { name: 'No photos' })).toBeVisible();
  await app.locator('input[type="file"]').setInputFiles(PHOTOS);
  await expect(app.getByText('Uploaded 2 photos.')).toBeVisible();
  await expect(app.getByText('2 photos total')).toBeVisible();
  await expect(app.locator('.photo-card')).toHaveCount(2);

  // Thumbnails are served to the page with its session token.
  const thumb = await app
    .locator('.photo-card img')
    .first()
    .getAttribute('src');
  expect(thumb).toMatch(/token=/);

  await app.locator('.photo-card').first().hover();
  await app
    .locator('.photo-card')
    .first()
    .getByRole('button', { name: 'Delete photo' })
    .click();
  await dialog(app).getByRole('button', { name: 'Delete' }).click();
  await expect(app.getByText('1 photo total')).toBeVisible();
  const listed = await server.api('GET', 'gallery/photos?source=gallery');
  expect(listed.total).toBe(1);
});

test('albums are created, renamed, filled and filtered', async ({
  app,
  server,
}) => {
  await createAlbum(app, 'Family');
  await createAlbum(app, 'Art');
  await expect(albumItem(app, 'Family')).toContainText('0 photos');

  // Rename inline.
  await albumItem(app, 'Art').getByRole('button', { name: 'Rename' }).click();
  const field = albumList(app).locator('input');
  await field.fill('Paintings');
  await field.press('Enter');
  await expect(albumItem(app, 'Paintings')).toBeVisible();

  // Uploading with an album selected files the photos there.
  await chip(app, /^Family/).click();
  await expect(
    app.getByRole('button', { name: 'Upload to Family' })
  ).toBeVisible();
  await app.locator('input[type="file"]').setInputFiles(PHOTOS[0]);
  await expect(chip(app, 'Family(1)')).toBeVisible();
  await expect(albumItem(app, 'Family')).toContainText('1 photo');

  // An unfiled upload under "All".
  await chip(app, /^\s*All\s*$/).click();
  await app.locator('input[type="file"]').setInputFiles(PHOTOS[1]);
  await expect(app.getByText('2 photos total')).toBeVisible();
  await chip(app, /^Paintings/).click();
  await expect(app.getByRole('heading', { name: 'No photos' })).toBeVisible();

  const albums = await server.api('GET', 'albums?source=gallery');
  expect(albums.map((a: any) => [a.name, a.asset_count]).sort()).toEqual([
    ['Family', 1],
    ['Paintings', 0],
  ]);
});

test('a photo moves between albums', async ({ app }) => {
  await createAlbum(app, 'Trips');
  await app.locator('input[type="file"]').setInputFiles(PHOTOS[0]);
  await expect(app.locator('.photo-card')).toHaveCount(1);
  await app.locator('.photo-card').hover();
  await app.getByRole('button', { name: 'Move to album' }).click();
  const d = dialog(app);
  await d.getByLabel('Trips').check();
  await d.getByRole('button', { name: 'Move' }).click();
  await expect(chip(app, 'Trips(1)')).toBeVisible();

  await chip(app, /^Trips/).click();
  await app.locator('.photo-card').hover();
  await app.getByRole('button', { name: 'Move to album' }).click();
  await dialog(app).getByLabel('No album').check();
  await dialog(app).getByRole('button', { name: 'Move' }).click();
  await expect(chip(app, 'Trips(0)')).toBeVisible();
});

test('selected photos are moved and deleted together', async ({
  app,
  server,
}) => {
  await createAlbum(app, 'Trips');
  await app.locator('input[type="file"]').setInputFiles(PHOTOS);
  await expect(app.locator('.photo-card')).toHaveCount(2);
  const bar = app.getByRole('toolbar', { name: 'Selected photos' });
  await app.getByRole('button', { name: 'Select', exact: true }).click();
  await app.locator('.photo-card').first().click();
  await app.getByLabel('Select photo').nth(1).check();
  await expect(bar).toContainText('2 selected');
  // It stays below the title bar while the photos scroll
  await app.setViewportSize({ width: 800, height: 400 });
  await app
    .locator('.photo-card')
    .first()
    .evaluate((card) =>
      window.scrollBy(0, card.getBoundingClientRect().top - 20)
    );
  await expect.poll(async () => (await bar.boundingBox())!.y).toBe(48);
  await bar.getByRole('button', { name: 'Move to album' }).click();
  await dialog(app).getByLabel('Trips').check();
  await dialog(app).getByRole('button', { name: 'Move' }).click();
  await expect(chip(app, 'Trips(2)')).toBeVisible();
  await expect(bar).toHaveCount(0);

  await app.getByRole('button', { name: 'Select', exact: true }).click();
  await bar.getByRole('button', { name: 'Select all on this page' }).click();
  await bar.getByRole('button', { name: 'Delete' }).click();
  await expect(dialog(app)).toContainText('Delete 2 photos?');
  await dialog(app).getByRole('button', { name: 'Delete' }).click();
  await expect(app.getByRole('heading', { name: 'No photos' })).toBeVisible();
  await expect(chip(app, 'Trips(0)')).toBeVisible();
  expect((await server.api('GET', 'gallery/photos')).total).toBe(0);
});

test('deleting an album keeps its photos unless asked to delete them too', async ({
  app,
  server,
}) => {
  await createAlbum(app, 'Keep');
  await createAlbum(app, 'Drop');
  for (const name of ['Keep', 'Drop']) {
    await chip(app, new RegExp(`^${name}`)).click();
    await app.locator('input[type="file"]').setInputFiles(PHOTOS[0]);
    await expect(chip(app, `${name}(1)`)).toBeVisible();
  }

  await albumItem(app, 'Keep')
    .getByRole('button', { name: 'Delete album' })
    .click();
  await app.getByText('Delete album, keep its photos').click();
  await expect(dialog(app)).toContainText(
    'Its 1 photo stay in the gallery, unfiled.'
  );
  await confirm(app);
  await expect(snackbar(app)).toHaveText('Album deleted.');

  await albumItem(app, 'Drop')
    .getByRole('button', { name: 'Delete album' })
    .click();
  await app.getByText('Delete album and its photos').click();
  await confirm(app);
  await expect(snackbar(app)).toHaveText('Album and photos deleted.');
  await expect(albumList(app)).toHaveCount(0);

  const photos = await server.api('GET', 'gallery/photos?source=gallery');
  expect(photos.total).toBe(1);
});

test('an album a frame is limited to cannot be deleted', async ({
  app,
  server,
  frame,
}) => {
  await createAlbum(app, 'Bound');
  const f = await frame({ name: 'Bound Frame' });
  const device = await server.api('POST', 'devices', {
    host: f.host,
    enable_collage: false,
    show_date: false,
    show_weather: false,
    weather_lat: 0,
    weather_lon: 0,
  });
  const [album] = await server.api('GET', 'albums?source=gallery');
  await server.api('PUT', `devices/${device.id}`, {
    name: 'Bound Frame',
    host: f.host,
    orientation: 'landscape',
    source: 'gallery',
  });
  await server.api('PUT', `devices/${device.id}/albums`, {
    source: 'gallery',
    album_ids: [album.id],
  });

  await albumItem(app, 'Bound')
    .getByRole('button', { name: 'Delete album' })
    .click();
  await app.getByText('Delete album, keep its photos').click();
  await confirm(app);
  await expect(dialog(app)).toContainText('Album in use');
  await expect(dialog(app)).toContainText('is used by the frame Bound Frame');
  await confirm(app, 'OK');
  await expect(albumItem(app, 'Bound')).toBeVisible();
});
