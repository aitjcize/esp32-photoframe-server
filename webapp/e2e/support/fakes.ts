import {
  createServer,
  type IncomingMessage,
  type ServerResponse,
} from 'node:http';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { FIXTURES_DIR } from './paths';

export const PHOTO_JPEG = readFileSync(join(FIXTURES_DIR, 'photo.jpg'));

// One request a fake saw.
export interface Seen {
  method: string;
  path: string;
  query: URLSearchParams;
  headers: IncomingMessage['headers'];
  body: Buffer;
}

export interface FakeServer {
  url: string;
  // host:port, as a frame's "host" is entered in the dashboard.
  host: string;
  seen: Seen[];
  // The requests to one path (any method, or the given one).
  requests(path: string, method?: string): Seen[];
  close(): Promise<void>;
}

type Handler = (
  req: Seen,
  res: ServerResponse
) => void | Promise<void> | unknown;

async function startHttp(handler: Handler): Promise<FakeServer> {
  const seen: Seen[] = [];
  const server = createServer(async (req, res) => {
    const chunks: Buffer[] = [];
    for await (const c of req) chunks.push(c as Buffer);
    const u = new URL(req.url || '/', 'http://fake');
    const s: Seen = {
      method: req.method || 'GET',
      path: u.pathname,
      query: u.searchParams,
      headers: req.headers,
      body: Buffer.concat(chunks),
    };
    seen.push(s);
    try {
      await handler(s, res);
    } catch (e) {
      json(res, 500, { error: String(e) });
    }
    if (!res.writableEnded) json(res, 404, { error: `no route ${s.path}` });
  });
  await new Promise<void>((r) => server.listen(0, '127.0.0.1', () => r()));
  const { port } = server.address() as { port: number };
  return {
    url: `http://127.0.0.1:${port}`,
    host: `127.0.0.1:${port}`,
    seen,
    requests: (path, method) =>
      seen.filter((r) => r.path === path && (!method || r.method === method)),
    close: () =>
      new Promise<void>((r) => {
        server.closeAllConnections();
        server.close(() => r());
      }),
  };
}

export function json(res: ServerResponse, status: number, body: unknown) {
  res.writeHead(status, { 'Content-Type': 'application/json' });
  res.end(JSON.stringify(body));
}

// The photo an album's asset stands for; PHOTO_JPEG for all by default
type PhotoOf = (id: string) => Buffer;

function jpeg(res: ServerResponse, photo: Buffer = PHOTO_JPEG) {
  res.writeHead(200, { 'Content-Type': 'image/jpeg' });
  res.end(photo);
}

const parseJSON = (b: Buffer) => (b.length ? JSON.parse(b.toString()) : {});

// ---------------------------------------------------------------------------
// A photo frame: the parts of the firmware's HTTP API the server uses
// (backend/pkg/photoframe/client.go).

export interface FrameOptions {
  channel?: 'stable' | 'dev';
  name?: string;
  width?: number;
  height?: number;
  board?: string;
  version?: string;
  // "spectra6" / "bwry" (6 / 4 colors), "gc16" / "gc4" / "bw" (grayscale)
  displayType?: string;
  // When set, every request needs HTTP Basic auth with this password, as a
  // frame with its own password does (esp32-photoframe #130).
  password?: string;
  config?: Record<string, unknown>;
  /** system-info's bt_wake: how to wake the frame, if it can be woken */
  btWake?: { mode?: string; mac?: string; name?: string };
  processing?: Record<string, unknown>;
  palette?: Record<string, unknown>;
}

export interface FakeFrame extends FakeServer {
  state: {
    channel?: 'stable' | 'dev';
    name: string;
    password: string;
    config: Record<string, any>;
    processing: Record<string, any>;
    palette: Record<string, any>;
  };
  // The multipart bodies pushed to /api/display-image.
  displayed(): Seen[];
}

export async function startFakeFrame(
  opts: FrameOptions = {}
): Promise<FakeFrame> {
  const state = {
    name: opts.name ?? 'Fake Frame',
    channel: opts.channel,
    password: opts.password ?? '',
    config: {
      device_name: opts.name ?? 'Fake Frame',
      display_orientation: 'landscape',
      display_rotation_deg: 180,
      auto_rotate: false,
      rotate_cron: ['0 */12 *'],
      rotation_mode: 'storage',
      image_url: '',
      save_downloaded_images: true,
      timezone: 'UTC0',
      deep_sleep_enabled: true,
      low_battery_indicator: true,
      low_battery_threshold: 10,
      ...(opts.config || {}),
    } as Record<string, any>,
    processing: {
      exposure: 1,
      saturation: 1.3,
      toneMode: 'contrast',
      contrast: 1,
      strength: 0.5,
      shadowBoost: 0,
      highlightCompress: 1.5,
      midpoint: 0.5,
      colorMethod: 'rgb',
      ditherAlgorithm: 'floyd-steinberg',
      compressDynamicRange: true,
      ...(opts.processing || {}),
    } as Record<string, any>,
    palette: (opts.palette ?? {
      black: { r: 2, g: 2, b: 2 },
      white: { r: 190, g: 200, b: 200 },
      yellow: { r: 205, g: 202, b: 0 },
      red: { r: 135, g: 19, b: 0 },
      blue: { r: 5, g: 64, b: 158 },
      green: { r: 39, g: 102, b: 60 },
    }) as Record<string, any>,
  };

  const authorized = (req: Seen) => {
    if (!state.password) return true;
    const h = req.headers.authorization || '';
    const [scheme, b64] = h.split(' ');
    if (scheme !== 'Basic' || !b64) return false;
    const pass = Buffer.from(b64, 'base64').toString().split(':')[1];
    return pass === state.password;
  };

  const server = await startHttp((req, res) => {
    if (!authorized(req)) {
      return json(res, 401, { error: 'password required' });
    }
    const key = `${req.method} ${req.path}`;
    switch (key) {
      case 'GET /api/system-info':
        return json(res, 200, {
          device_name: state.name,
          width: opts.width ?? 800,
          height: opts.height ?? 480,
          board_name: opts.board ?? 'Fake Board',
          version: opts.version ?? 'v2.21.0',
          display_type: opts.displayType ?? 'spectra6',
          ...(opts.btWake && { bt_wake: opts.btWake }),
        });
      case 'GET /api/ota/status':
        return json(res, 200, {
          channel: state.channel,
          device_id: 'test-frame',
        });
      case 'PUT /api/ota/channel':
        if (!state.channel) return json(res, 404, {});
        state.channel = parseJSON(req.body).channel;
        return json(res, 200, { status: 'success' });
      case 'GET /api/config':
        // Firmware with frame passwords reports whether one is in use.
        return json(res, 200, {
          ...state.config,
          http_auth_enabled: !!state.password,
        });
      case 'POST /api/config':
      case 'PATCH /api/config': {
        const body = parseJSON(req.body);
        if ('http_password' in body) {
          state.password = body.http_password;
          delete body.http_password;
        }
        Object.assign(state.config, body);
        if (typeof body.device_name === 'string') state.name = body.device_name;
        return json(res, 200, { status: 'ok' });
      }
      case 'GET /api/settings/processing':
        return json(res, 200, state.processing);
      case 'POST /api/settings/processing':
        state.processing = parseJSON(req.body);
        return json(res, 200, { status: 'ok' });
      case 'GET /api/settings/palette':
        return json(res, 200, state.palette);
      case 'POST /api/settings/palette':
        state.palette = parseJSON(req.body);
        return json(res, 200, { status: 'ok' });
      case 'POST /api/display-image':
        return json(res, 200, { status: 'ok' });
    }
  });

  return Object.assign(server, {
    state,
    displayed: () => server.requests('/api/display-image', 'POST'),
  });
}

// ---------------------------------------------------------------------------
// An Immich server (backend/pkg/immich): API-key auth, albums and assets.

export interface ImmichAlbum {
  id: string;
  albumName: string;
  assets: string[];
}

export async function startFakeImmich(
  opts: { apiKey?: string; albums?: ImmichAlbum[]; photo?: PhotoOf } = {}
) {
  const apiKey = opts.apiKey ?? 'immich-key';
  const albums = opts.albums ?? [
    { id: 'alb-1', albumName: 'Holidays', assets: ['as-1', 'as-2'] },
    { id: 'alb-2', albumName: 'Pets', assets: ['as-3'] },
  ];
  const asset = (id: string) => ({
    id,
    type: 'IMAGE',
    originalFileName: `${id}.jpg`,
    localDateTime: '2026-05-01T10:00:00.000Z',
    exifInfo: { exifImageWidth: 320, exifImageHeight: 320 },
  });
  return startHttp((req, res) => {
    if (req.headers['x-api-key'] !== apiKey) {
      return json(res, 401, { message: 'Invalid API key' });
    }
    if (req.path === '/api/users/me') {
      return json(res, 200, { id: 'u1', email: 'me@immich' });
    }
    if (req.path === '/api/albums') {
      return json(
        res,
        200,
        albums.map((a) => ({
          id: a.id,
          albumName: a.albumName,
          assetCount: a.assets.length,
        }))
      );
    }
    const album = /^\/api\/albums\/([^/]+)$/.exec(req.path);
    if (album) {
      const a = albums.find((x) => x.id === album[1]);
      if (!a) return json(res, 404, {});
      return json(res, 200, {
        id: a.id,
        albumName: a.albumName,
        assetCount: a.assets.length,
        assets: a.assets.map(asset),
      });
    }
    const file = /^\/api\/assets\/([^/]+)\/(thumbnail|original)$/.exec(
      req.path
    );
    if (file) return jpeg(res, opts.photo?.(file[1]));
  });
}

// ---------------------------------------------------------------------------
// A Nextcloud with the Memories app (backend/pkg/nextcloud): Login Flow v2,
// granted once the browser opens the login page, then one album of two
// photos.

export async function startFakeNextcloud(opts: { photo?: PhotoOf } = {}) {
  let granted = false;
  const valid = new Set<string>();
  const revoked: string[] = [];
  let issued = 0;
  const api = '/index.php/apps/memories/api';
  const fake = await startHttp((req, res) => {
    if (req.path === '/index.php/login/v2') {
      return json(res, 200, {
        poll: { token: 'tok', endpoint: 'http://unreachable/poll' },
        login: `${fake.url}/login/v2/flow/abc`,
      });
    }
    if (req.path === '/login/v2/flow/abc') {
      granted = true;
      res.writeHead(200, { 'Content-Type': 'text/html' });
      return res.end('<p>Access granted</p>');
    }
    if (req.path === '/index.php/login/v2/poll') {
      if (!granted) return json(res, 404, []);
      granted = false;
      const pw = `app-pw-${++issued}`;
      valid.add(pw);
      return json(res, 200, { loginName: 'alice', appPassword: pw });
    }
    const auth = Buffer.from(
      String(req.headers.authorization || '').replace(/^Basic /, ''),
      'base64'
    ).toString();
    const [user, pw] = auth.split(':');
    if (user !== 'alice' || !valid.has(pw)) return json(res, 401, {});
    if (req.path === '/ocs/v2.php/core/apppassword') {
      valid.delete(pw);
      revoked.push(pw);
      return json(res, 200, {});
    }
    if (req.path === '/ocs/v2.php/cloud/user') {
      return json(res, 200, { ocs: { data: { id: 'alice' } } });
    }
    if (req.path === `${api}/clusters/albums`) {
      return json(res, 200, [
        {
          album_id: 1,
          cluster_id: 'alice/Trip',
          name: 'Trip',
          user: 'alice',
          count: 2,
        },
      ]);
    }
    if (req.path === `${api}/days`) {
      return json(res, 200, [{ dayid: 20000, count: 2 }]);
    }
    if (req.path.startsWith(`${api}/days/`)) {
      return json(
        res,
        200,
        [11, 12].map((fileid) => ({
          fileid,
          basename: `${fileid}.jpg`,
          mimetype: 'image/jpeg',
          dayid: 20000,
          w: 320,
          h: 320,
        }))
      );
    }
    const file =
      /^\/index\.php\/apps\/memories\/api\/image\/(?:preview|decodable)\/(\d+)$/.exec(
        req.path
      );
    if (file) return jpeg(res, opts.photo?.(file[1]));
  });
  return { ...fake, revoked };
}

// ---------------------------------------------------------------------------
// A Synology DSM with Synology Photos (backend/pkg/synology): login (with
// an optional one-time code), owned and shared-with-me albums, and folders
// /Family (one photo) holding /Family/2025 (one photo).

export async function startFakeSynology(
  opts: {
    account?: string;
    password?: string;
    otp?: string;
    photo?: PhotoOf;
  } = {}
) {
  const account = opts.account ?? 'me';
  const password = opts.password ?? 'nas-pass';
  return startHttp((req, res) => {
    if (req.path === '/webapi/auth.cgi') {
      const form = new URLSearchParams(req.body.toString());
      const method = form.get('method') || req.query.get('method');
      if (method !== 'login') return json(res, 200, { success: true });
      if (form.get('account') !== account || form.get('passwd') !== password) {
        return json(res, 200, { success: false, error: { code: 400 } });
      }
      if (opts.otp) {
        const code = form.get('otp_code');
        if (!code)
          return json(res, 200, { success: false, error: { code: 403 } });
        if (code !== opts.otp) {
          return json(res, 200, { success: false, error: { code: 404 } });
        }
      }
      res.setHeader('Set-Cookie', ['id=sid-1; Path=/', 'did=did-1; Path=/']);
      return json(res, 200, {
        success: true,
        data: { sid: 'sid-1', synotoken: 'tok-1' },
      });
    }
    if (req.path === '/webapi/entry.cgi') {
      const api = req.query.get('api');
      if (api === 'SYNO.Foto.Browse.Album') {
        return json(res, 200, {
          success: true,
          data: {
            list:
              Number(req.query.get('offset')) > 0
                ? []
                : [{ id: 11, name: 'Trips', type: 'album' }],
          },
        });
      }
      if (api === 'SYNO.Foto.Sharing.Misc') {
        return json(res, 200, {
          success: true,
          data: {
            list:
              Number(req.query.get('offset')) > 0
                ? []
                : [
                    {
                      id: 12,
                      name: "Grandma's garden",
                      type: 'album',
                      passphrase: 'pp-12',
                    },
                  ],
          },
        });
      }
      if (api === 'SYNO.Foto.Browse.Folder') {
        const children: Record<string, object[]> = {
          '': [{ id: 30, name: '/Family', parent: 1 }],
          '30': [{ id: 31, name: '/Family/2025', parent: 30 }],
        };
        const list =
          Number(req.query.get('offset')) > 0
            ? []
            : children[req.query.get('id') ?? ''] || [];
        return json(res, 200, { success: true, data: { list } });
      }
      if (api === 'SYNO.Foto.Browse.Item') {
        const folder = Number(req.query.get('folder_id'));
        const list =
          Number(req.query.get('offset')) > 0 || !folder
            ? []
            : [
                {
                  id: 300 + folder,
                  filename: `${folder}.jpg`,
                  type: 'photo',
                  time: 1746093600,
                  additional: {
                    thumbnail: { cache_key: `${300 + folder}_1` },
                    resolution: { width: 320, height: 320 },
                  },
                },
              ];
        return json(res, 200, { success: true, data: { list } });
      }
      if (api === '"SYNO.Foto.Thumbnail"') {
        return jpeg(res, opts.photo?.(req.query.get('id') ?? ''));
      }
    }
  });
}

// ---------------------------------------------------------------------------
// A plain web server with one image, for the URL proxy source.

export async function startImageHost() {
  return startHttp((req, res) => {
    if (req.path.endsWith('.jpg')) return jpeg(res);
  });
}

// Home Assistant with a few entities, asked for with this token.
export const HOME_TOKEN = 'e2e-home-token';
export async function startFakeHome() {
  const state = (entity_id: string, value: string, attributes: object) => ({
    entity_id,
    state: value,
    attributes,
    last_updated: new Date().toISOString(),
  });
  const states = [
    state('sensor.living_room', '21.4', {
      friendly_name: 'Living room',
      unit_of_measurement: '°C',
    }),
    state('binary_sensor.door', 'off', {
      friendly_name: 'Front door',
      device_class: 'door',
    }),
    state('todo.shopping', '2', { friendly_name: 'Shopping' }),
  ];
  return startHttp((req, res) => {
    if (req.headers.authorization !== `Bearer ${HOME_TOKEN}`) {
      return json(res, 401, {});
    }
    if (req.path === '/api/states') return json(res, 200, states);
    // Without the integration for frames
    if (req.path === '/api/services') return json(res, 200, []);
    if (req.path === '/api/config') return json(res, 200, { time_zone: 'UTC' });
    if (req.path.startsWith('/api/history/period/')) {
      const from = Date.parse(
        decodeURIComponent(req.path.split('/').pop() || '')
      );
      const points = Array.from({ length: 24 }, (_, i) => ({
        state: String(20 + 2 * Math.sin(i / 3)),
        last_changed: new Date(from + i * 3600_000).toISOString(),
        attributes: states[0].attributes,
      }));
      return json(res, 200, [points]);
    }
    if (req.path === '/api/services/todo/get_items') {
      const items = ['Milk', 'Bread'].map((summary) => ({
        summary,
        status: 'needs_action',
      }));
      return json(res, 200, {
        service_response: { 'todo.shopping': { items } },
      });
    }
    const one = states.find((s) => req.path === `/api/states/${s.entity_id}`);
    if (one) return json(res, 200, one);
  });
}
