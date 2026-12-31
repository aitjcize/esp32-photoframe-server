import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { choose, expect, openTab, test } from './support/fixtures';
import {
  startFakeImmich,
  startFakeNextcloud,
  startFakeSynology,
} from './support/fakes';
import { WEBAPP_DIR } from './support/paths';

// The README's screenshots: the real server and dashboard, with made-up
// frames and photo services. SCREENSHOT_PHOTOS is the companion app's
// scripts/screenshots/photos (CONTRIBUTING.md).
const PHOTOS = process.env.SCREENSHOT_PHOTOS;
const OUT = resolve(WEBAPP_DIR, '../docs/images');

test.skip(!PHOTOS, 'takes the README screenshots; needs SCREENSHOT_PHOTOS');
test.use({
  viewport: { width: 1280, height: 800 },
  deviceScaleFactor: 2,
});

test('screenshots', async ({ app, server, frame, track }) => {
  test.setTimeout(180_000);
  const photo = (name: string) => readFileSync(join(PHOTOS!, `${name}.jpg`));
  const shoot = async (name: string, height: number) => {
    await app.setViewportSize({ width: 1280, height });
    await app.mouse.move(0, 0);
    // Every picture there, and the menus' and tabs' animations over
    await app.waitForLoadState('networkidle');
    await app.waitForTimeout(500);
    await app.screenshot({
      path: join(OUT, `${name}.jpg`),
      type: 'jpeg',
      quality: 82,
    });
  };

  const upload = async (name: string): Promise<number> => {
    const form = new FormData();
    form.append(
      'file',
      new Blob([new Uint8Array(photo(name))], { type: 'image/jpeg' }),
      `${name}.jpg`
    );
    const res = await fetch(`${server.url}/api/gallery/upload`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${server.token}` },
      body: form,
    });
    expect(res.ok).toBe(true);
    const { photos } = await server.api(
      'GET',
      'gallery/photos?source=gallery&limit=100'
    );
    return Math.max(...photos.map((p: { id: number }) => p.id));
  };

  for (const [name, board, picture, width, height, orientation] of [
    ['Living room', 'Seeed Studio XIAO EE02', '82p', 1200, 1600, 'portrait'],
    ['Study', 'Seeed Studio reTerminal E1002', 'taipei', 800, 480, 'landscape'],
    ['Kitchen', 'Waveshare PhotoPainter', '49', 800, 480, 'landscape'],
    ['Hallway', 'Seeed Studio reTerminal E1002', '102', 800, 480, 'landscape'],
    ['Bedroom', 'Bloomin8 Canvas 13.3" Gen 2', '15p', 1200, 1600, 'portrait'],
    ['Office', 'Waveshare PhotoPainter', '13', 800, 480, 'landscape'],
  ] as const) {
    const f = await frame({
      name,
      board,
      width,
      height,
      version: 'v2.27.0',
      config: { display_orientation: orientation, auto_rotate: true },
    });
    const id = await upload(picture);
    await server.api('POST', 'devices', { host: f.host });
    const devices = await server.api('GET', 'devices');
    const { id: device } = devices.find(
      (d: { name: string }) => d.name === name
    );
    await server.api('POST', `devices/${device}/push`, { image_id: id });
  }

  const connect = async (
    source: string,
    name: string,
    config: object,
    albums: object
  ) => {
    const { id } = await server.api('POST', 'connections', {
      source,
      name,
      config,
    });
    if (source === 'nextcloud_memories') {
      const login = `connections/${id}/nextcloud/login`;
      await fetch((await server.api('POST', login)).login_url);
      await expect
        .poll(async () => (await server.api('GET', login)).state, {
          timeout: 20_000,
        })
        .toBe('done');
    } else {
      await server.api('POST', `connections/${id}/test`, {});
      if (source === 'synology_photos') {
        // Names the folder that is picked
        await server.api('GET', `connections/${id}/remote-folders`);
      }
    }
    await server.api('POST', `connections/${id}/sync-albums`, albums);
    await server.api('POST', `connections/${id}/sync`);
    await expect
      .poll(
        async () => (await server.api('GET', `connections/${id}/count`)).count,
        { timeout: 20_000 }
      )
      .toBeGreaterThan(0);
  };

  const asset = (id: string) => photo(id.replace('as-', ''));
  const home = await track(
    startFakeImmich({
      photo: asset,
      albums: [
        {
          id: 'alb-1',
          albumName: 'Mountains',
          assets: ['as-10', 'as-16', 'as-28', 'as-29', 'as-54', 'as-57'],
        },
        {
          id: 'alb-2',
          albumName: 'Summer in Greece',
          assets: ['as-49', 'as-62', 'as-74', 'as-77', 'as-84', 'as-85'],
        },
      ],
    })
  );
  await connect(
    'immich',
    'Home',
    { url: home.url, api_key: 'immich-key' },
    { album_ids: ['alb-1', 'alb-2'] }
  );
  const family = await track(
    startFakeImmich({
      photo: asset,
      albums: [
        { id: 'alb-1', albumName: 'Garden', assets: ['as-106', 'as-110'] },
      ],
    })
  );
  await connect(
    'immich',
    'Grandparents',
    { url: family.url, api_key: 'immich-key' },
    { album_ids: ['alb-1'] }
  );
  const nas = await track(startFakeSynology({ photo: () => photo('112') }));
  await connect(
    'synology_photos',
    'NAS',
    { url: nas.url, account: 'me', password: 'nas-pass' },
    { album_ids: ['folder:30'] }
  );
  const cloud = await track(startFakeNextcloud({ photo: () => photo('76') }));
  await connect(
    'nextcloud_memories',
    'Cloud',
    { url: cloud.url },
    { album_ids: ['1'] }
  );

  await app.reload();
  await expect(app.locator('.frame-tile img')).toHaveCount(6);
  await shoot('frames', 900);

  await openTab(app, 'Photos');
  await expect(app.locator('.box img')).toHaveCount(5);
  await shoot('photos', 560);

  const card = (widget: string, size = '', color = '') => ({
    zone: 'cards',
    widget: `core/${widget}`,
    size,
    color,
    settings: {},
  });
  await server.api('POST', 'pages', {
    name: 'Morning',
    layout: 'dashboard',
    items: [
      card('photo', 'large'),
      card('date'),
      card('weather'),
      card('calendar', 'tall'),
      card('ha-todo', 'tall', 'yellow'),
    ],
  });
  await openTab(app, 'Pages');
  await app.getByRole('button', { name: 'Edit Morning' }).click();
  await choose(app, app.getByLabel('Seen on'), 'Study');
  await expect(
    app.getByRole('button', { name: 'Edit To-do list' })
  ).toBeVisible({ timeout: 30_000 });
  await shoot('pages', 760);
});
