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

// A page of widgets to show, with its name on the wall below it
interface Example {
  name: string;
  upright?: boolean;
  page: { layout: string; items: object[] };
}

test('screenshots', async ({ app, server, frame, track, context }) => {
  test.setTimeout(240_000);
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
      config: {
        display_orientation: orientation,
        auto_rotate: true,
        rotate_schedules: [
          {
            id: '0a1b2c3d',
            cron: ['0 8-20/4 *'],
            source: 'url',
            url: `${server.url}/image`,
          },
        ],
      },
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

  // Each page with a photo of its own: an album of one
  const albumOf = async (name: string) => {
    const { id } = await server.api('POST', 'gallery/albums', { name });
    const form = new FormData();
    form.append(
      'file',
      new Blob([new Uint8Array(photo(name))], { type: 'image/jpeg' }),
      `${name}.jpg`
    );
    form.append('album_id', String(id));
    const res = await fetch(`${server.url}/api/gallery/upload`, {
      method: 'POST',
      headers: { Authorization: `Bearer ${server.token}` },
      body: form,
    });
    expect(res.ok).toBe(true);
    return { source: 'gallery', album_ids: [id], rotation_order: 'random' };
  };
  const item = (zone: string, widget: string, more: object = {}) => ({
    zone,
    widget: `core/${widget}`,
    size: '',
    settings: {},
    ...more,
  });
  const card = (widget: string, size: string, more: object = {}) =>
    item('cards', widget, { size, ...more });
  const photosOfDay = { photos: await albumOf('57') };
  const day = [
    card('photo', 'large', { settings: photosOfDay }),
    card('date', 'short'),
    card('weather', 'short', { color: '#cce4fb', accent_color: 'blue' }),
    card('calendar', 'short', {
      color: '#fcdcd2',
      accent_color: 'red',
      settings: { max: 3 },
    }),
    card('ha-chart', 'short', {
      color: '#dbefda',
      accent_color: 'green',
      settings: { hours: 24 },
    }),
  ];
  const examples: Example[] = [
    {
      name: 'Day at a glance',
      page: { layout: 'dashboard', items: day },
    },
    {
      name: 'Photo with info overlay',
      page: {
        layout: 'photo_overlay',
        items: [
          item('photo', 'photo', {
            settings: { photos: await albumOf('62') },
          }),
          item('start', 'date'),
          item('start', 'calendar', { settings: { max: 3 } }),
          item('end', 'weather'),
        ],
      },
    },
    {
      name: 'Photo with info panel',
      page: {
        layout: 'side_panel',
        items: [
          item('photo', 'photo', {
            settings: { photos: await albumOf('28') },
          }),
          item('start', 'date'),
          item('start', 'weather'),
          item('body', 'calendar'),
        ],
      },
    },
    {
      name: 'A page of your own',
      page: {
        layout: 'dashboard',
        items: [
          card('ha-chart', 'wide', {
            color: '#dbefda',
            accent_color: 'green',
            settings: { hours: 24 },
          }),
          card('weather', '', { color: '#cce4fb', accent_color: 'blue' }),
          card('ha-todo', 'tall'),
          card('ha-values', 'tall'),
          card('photo', '', {
            settings: { photos: await albumOf('85') },
          }),
        ],
      },
    },
  ];
  // As they come to a 7.3" frame
  const drawn: { name: string; image: string }[] = [];
  for (const { name, page } of examples) {
    const { image } = await server.api('POST', 'layout-preview', {
      width: 800,
      height: 480,
      orientation: 'landscape',
      display_type: 'spectra6',
      page,
      fresh: true,
    });
    drawn.push({ name, image });
  }
  const wall = await context.newPage();
  await wall.setViewportSize({ width: 1280, height: 880 });
  await wall.setContent(`
    <style>
      body { margin: 0; padding: 40px 48px; box-sizing: border-box;
        display: grid; grid-template-columns: 1fr 1fr; gap: 32px 48px;
        background: #e9e6df; font: 17px/1.3 Roboto, Helvetica, Arial, sans-serif;
        color: #4b453e; }
      figure { margin: 0; text-align: center; }
      img { display: block; width: 100%; box-sizing: border-box;
        padding: 14px; background: #fbfbf9; border: 7px solid #2a2420;
        border-radius: 3px; box-shadow: 0 8px 18px rgb(0 0 0 / 25%); }
      figcaption { margin-top: 14px; }
    </style>
    ${drawn
      .map(
        ({ name, image }) =>
          `<figure><img src="data:image/jpeg;base64,${image}"><figcaption>${name}</figcaption></figure>`
      )
      .join('')}`);
  await wall.screenshot({
    path: join(OUT, 'page-examples.jpg'),
    type: 'jpeg',
    quality: 82,
    fullPage: true,
  });

  // With a photo in place of the drawing that stands for one
  await app.route('**/api/layout-preview', (route) => {
    const body = route.request().postDataJSON();
    const shown = body.page?.items?.find(
      (i: { widget: string }) => i.widget === 'core/photo'
    );
    if (shown) Object.assign(shown.settings, photosOfDay);
    return route.continue({ postData: JSON.stringify(body) });
  });

  // One of them in the editor, with a photo and colors to see
  await server.api('POST', 'pages', { name: 'Morning', ...examples[0].page });
  await openTab(app, 'Pages');
  await app.getByRole('button', { name: 'Edit Morning' }).click();
  await choose(app, app.getByLabel('Seen on'), 'Study');
  await expect(app.getByRole('button', { name: 'Edit Chart' })).toBeVisible({
    timeout: 30_000,
  });
  await shoot('pages', 760);
  await app.getByRole('button', { name: 'Cancel' }).click();

  // A frame, with the albums it shows
  await openTab(app, 'Frames');
  await app.getByRole('button', { name: 'Open Study' }).click();
  const view = app.locator('.frame-view');
  await choose(app, view.getByLabel('Source on this server'), 'Home');
  await view.getByText('Mountains', { exact: true }).click();
  await expect(view.locator('.photo img').first()).toBeVisible();
  await shoot('frame', 820);

  // On a phone
  const phones: string[] = [];
  const snap = async () => {
    await app.evaluate(() => window.scrollTo(0, 0));
    await app.waitForLoadState('networkidle');
    await app.waitForTimeout(600);
    phones.push((await app.screenshot()).toString('base64'));
  };
  await app.setViewportSize({ width: 390, height: 800 });
  await snap();
  await openTab(app, 'Photos');
  await snap();
  await openTab(app, 'Pages');
  await expect(app.locator('.page-tile img.picture').first()).toBeVisible({
    timeout: 30_000,
  });
  await expect(
    app.locator('.page-tile').first().getByRole('progressbar')
  ).toHaveCount(0, {
    timeout: 30_000,
  });
  await snap();
  await wall.setViewportSize({ width: 1280, height: 860 });
  await wall.setContent(`
    <style>
      body { margin: 0; padding: 44px 0; display: flex; justify-content: center;
        gap: 48px; background: #e9e6df; }
      img { display: block; width: 360px; border: 9px solid #1d1b1a;
        border-radius: 38px; box-shadow: 0 10px 26px rgb(0 0 0 / 28%); }
    </style>
    ${phones.map((p) => `<img src="data:image/png;base64,${p}">`).join('')}`);
  await wall.screenshot({
    path: join(OUT, 'phone.jpg'),
    type: 'jpeg',
    quality: 82,
    fullPage: true,
  });
});
