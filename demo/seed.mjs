// Fills the demo server over its own API, as a visitor could.
import { ALBUMS, FRAMES, photo, scheduleId } from './frames.mjs';

// Signs in, once the server is up, and returns what calls its API.
async function signIn(url, password) {
  await started(url);
  let token;
  const call = async (method, path, body) => {
    const form = body instanceof FormData;
    const res = await fetch(`${url}/api/${path}`, {
      method,
      headers: {
        ...(token && { Authorization: `Bearer ${token}` }),
        ...(body && !form && { 'Content-Type': 'application/json' }),
      },
      body: form ? body : body && JSON.stringify(body),
    });
    if (!res.ok) {
      throw new Error(`${method} ${path}: ${res.status} ${await res.text()}`);
    }
    return res.json();
  };
  ({ token } = await call('POST', 'auth/login', {
    username: 'demo',
    password,
  }));
  return { call, token };
}

// Gives each frame that is up what it shows, by its host in `frames`, and a
// token to fetch its next picture with.
export async function connect(url, password, frames) {
  const { call, token } = await signIn(url, password);
  const get = async (path, headers) => {
    const res = await fetch(new URL(path, url), { headers });
    if (!res.ok) throw new Error(`${path}: ${res.status}`);
    return res;
  };
  const bytes = async (res) => Buffer.from(await res.arrayBuffer());
  for (const { id, host, name } of await call('GET', 'devices')) {
    const own = frames[host];
    if (!own) continue;
    own.picture = await bytes(
      await get(`/api/devices/${id}/picture`, {
        Authorization: `Bearer ${token}`,
      })
    );
    const frame = await call('POST', 'auth/tokens', { name, device_id: id });
    const auth = { Authorization: `Bearer ${frame.token}` };
    // On the frame too, or the server takes it for one that left it
    own.setToken(frame.token);
    await call('POST', `devices/${id}/refresh`);
    const i = FRAMES.findIndex((f) => f.host === host);
    own.fetch = async () => {
      const res = await get('/image', {
        ...auth,
        'X-Rotation-Schedule': scheduleId(i),
      });
      const picture = await bytes(res);
      // Generated art comes without one
      const thumbnail = res.headers.get('x-thumbnail-url');
      if (!thumbnail) return picture;
      return bytes(await get(new URL(thumbnail).pathname, auth));
    };
  }
}

export async function seed(url, password) {
  const { call } = await signIn(url, password);
  const albums = {};
  const photos = {};
  const upload = async (name, album) => {
    const form = new FormData();
    form.append(
      'file',
      new Blob([photo(name)], { type: 'image/jpeg' }),
      `${name}.jpg`
    );
    if (album) form.append('album_id', String(album));
    photos[name] = (await call('POST', 'gallery/upload', form)).id;
  };
  for (const [name, names] of Object.entries(ALBUMS)) {
    albums[name] = (await call('POST', 'gallery/albums', { name })).id;
    for (const p of names) await upload(p, albums[name]);
  }

  for (const [i, spec] of FRAMES.entries()) {
    const device = await call('POST', 'devices', { host: spec.host });
    await call('PUT', `devices/${device.id}`, {
      ...device,
      source: 'gallery',
      ...spec.settings,
    });
    const schedule = `devices/${device.id}/schedules/${scheduleId(i)}`;
    await call('PUT', schedule, {
      source: 'gallery',
      rotation_order: 'random',
    });
    await call('PUT', `${schedule}/albums`, {
      source: 'gallery',
      album_ids: spec.albums.map((a) => albums[a]),
    });
    if (!photos[spec.shows]) await upload(spec.shows);
    await call('POST', `devices/${device.id}/push`, {
      image_id: photos[spec.shows],
    });
    console.log(`${spec.name} is ready`);
  }
}

async function started(url) {
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(`${url}/api/status`)).ok) return;
    } catch {
      // Not yet
    }
    await new Promise((r) => setTimeout(r, 200));
  }
  throw new Error('the server does not start');
}
