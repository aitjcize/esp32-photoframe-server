// The demo's made-up frames and photos. The frames are those the firmware's
// web UI is tested against (webapp/e2e/mock-frame in the firmware repo).
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const here = import.meta.dirname;
const FIRMWARE =
  process.env.DEMO_FIRMWARE_DIR ?? resolve(here, '../../esp32-photoframe');
const PHOTOS =
  process.env.DEMO_PHOTOS_DIR ??
  resolve(here, '../../esp32-photoframe-app/scripts/screenshots/photos');

const mock = (name) =>
  import(pathToFileURL(join(FIRMWARE, 'webapp/e2e/mock-frame', name)));
const { createMockFrame } = await mock('server.mjs');
const { boundaryOf, parseMultipart } = await mock('multipart.mjs');

export const photo = (name) => readFileSync(join(PHOTOS, `${name}.jpg`));

// The server's gallery
export const ALBUMS = {
  Seaside: ['10', '13', '16', '74', '77'],
  Mountains: ['29', '54', '28', '15p'],
  Cities: ['49', '57', '84', 'taipei'],
  Countryside: ['82', '110', '112', '85', '76', '62', '95', '106'],
};

// `shows` is the photo on it, `albums` those its schedule draws from, and
// `stored` what is on the frame itself. One that sleeps is only up while the
// demo is prepared.
export const FRAMES = [
  {
    host: 'living-room.local',
    name: 'Living room',
    profile: 'ee02-flash',
    shows: '29',
    albums: ['Mountains', 'Countryside'],
    stored: { Default: ['82', '106', '76'], Trips: ['49', '77', '54'] },
  },
  {
    host: 'kitchen.local',
    name: 'Kitchen',
    profile: 'e1002',
    shows: '77',
    albums: ['Seaside'],
    settings: { show_date: true, layout: 'photo_overlay' },
    stored: { Default: ['110', '85'], Holidays: ['16', '13', '74'] },
  },
  {
    host: 'study.local',
    name: 'Study',
    profile: 'e1003',
    shows: '84',
    albums: ['Cities'],
    stored: { Default: ['57', '84', 'taipei'] },
  },
  {
    host: 'hallway.local',
    name: 'Hallway',
    profile: 'e1002',
    shows: '49',
    albums: [],
    sleeps: true,
  },
  {
    host: 'bedroom.local',
    name: 'Bedroom',
    profile: 'ee02-flash',
    orientation: 'portrait',
    shows: '82p',
    albums: ['Countryside'],
    sleeps: true,
  },
];

const VERSION = '2.27.0';

function stored(albums) {
  return Object.fromEntries(
    Object.entries({ Default: [], ...albums }).map(([name, photos]) => [
      name,
      {
        enabled: true,
        images: photos.map((p) => ({
          filename: `photo-${p}.png`,
          album: name,
          data: photo(p),
          thumbnail: { filename: `photo-${p}.jpg`, data: photo(p) },
        })),
      },
    ])
  );
}

// Has the frame keep a picture, which the mock one doesn't: the thumbnail of
// what it was last told to show, or of what it fetched from the server.
function withPicture(frame) {
  // `ready` settles once the rest is set: the server answers before that
  const own = { picture: null, fetch: null, ready: null };
  const [answer] = frame.server.listeners('request');
  frame.server.removeAllListeners('request');
  frame.server.on('request', async (req, res) => {
    const key = `${req.method} ${req.url.split('?')[0]}`;
    if (key === 'GET /api/current_image') {
      await own.ready;
      res.writeHead(own.picture ? 200 : 404, { 'Content-Type': 'image/jpeg' });
      return res.end(own.picture ?? undefined);
    }
    if (key === 'POST /api/rotate') {
      await own.ready;
      try {
        if (own.fetch) own.picture = await own.fetch();
      } catch (e) {
        console.error(`rotating: ${e.message}`);
      }
    }
    if (key === 'POST /api/display' || key === 'POST /api/display-image') {
      const chunks = [];
      req.on('data', (c) => chunks.push(c));
      res.on('finish', () => {
        if (res.statusCode !== 200) return;
        own.picture = shown(frame, req, Buffer.concat(chunks)) ?? null;
      });
    }
    answer(req, res);
  });
  return own;
}

function shown(frame, req, body) {
  const type = req.headers['content-type'] ?? '';
  if (req.url.startsWith('/api/display-image')) {
    if (!type.startsWith('multipart/')) return null;
    const parts = parseMultipart(body, boundaryOf(type));
    return parts.find((p) => p.name === 'thumbnail')?.data;
  }
  const [album, name] = JSON.parse(body).filepath.split('/');
  return frame.state.albums[album]?.images.find((i) => i.filename === name)
    ?.thumbnail?.data;
}

// Starts the frame and returns its address, and what of it can be set. Its
// schedule fetches from `url`, the server's own.
export async function startFrame(spec, i, url) {
  const frame = createMockFrame({ profile: spec.profile });
  const s = frame.state;
  const id = `d0cf13${(0xa1b200 + i).toString(16)}`;
  Object.assign(s.system, {
    device_id: id,
    device_name: spec.name,
    version: `v${VERSION}`,
  });
  s.ota.current_version = VERSION;
  Object.assign(s.config, {
    device_id: id,
    device_name: spec.name,
    display_orientation: spec.orientation ?? 'landscape',
    display_rotation_deg: 0,
    status_url: `${url}/api/frame-status`,
    rotate_schedules: [
      {
        ...s.config.rotate_schedules[0],
        id: scheduleId(i),
        cron: ['0 8 *', '0 18 *'],
        source: 'url',
        url: `${url}/image`,
        manage_config: true,
      },
    ],
  });
  s.albums = stored(spec.stored);
  const own = withPicture(frame);
  own.setToken = (t) => (s.config.rotate_schedules[0].access_token = t);
  return { address: (await frame.listen()).replace('http://', ''), own };
}

export const scheduleId = (i) => `0000000${i + 1}`;
