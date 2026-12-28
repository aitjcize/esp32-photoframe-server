// Checks a running demo: check.mjs URL, with its password in DEMO_PASSWORD.
// It leaves some pictures changed until the next start.
import assert from 'node:assert/strict';

const url = process.argv[2];
let token;
async function call(method, path, body) {
  const res = await fetch(`${url}/api/${path}`, {
    method,
    headers: {
      ...(token && { Authorization: `Bearer ${token}` }),
      ...(body && { 'Content-Type': 'application/json' }),
    },
    body: body && JSON.stringify(body),
  });
  const data = Buffer.from(await res.arrayBuffer());
  const json = res.headers.get('content-type')?.includes('json');
  return { status: res.status, body: json ? JSON.parse(data) : data };
}
async function ok(method, path, body) {
  const r = await call(method, path, body);
  assert.ok(r.status < 300, `${method} ${path}: ${r.status} ${r.body.error}`);
  return r.body;
}

({ token } = await ok('POST', 'auth/login', {
  username: 'demo',
  password: process.env.DEMO_PASSWORD,
}));

const devices = await ok('GET', 'devices');
const up = devices.filter((d) => d.online);
assert.equal(devices.length, 5);
assert.equal(up.length, 3);
for (const d of devices) {
  assert.ok(d.picture_at, `${d.name} shows a picture`);
  const [schedule] = JSON.parse(d.device_config).rotate_schedules;
  assert.equal(schedule.url, `${url}/image`);
  assert.equal(d.schedule_bindings[0].schedule_id, schedule.id);
}
const { photos } = await ok('GET', 'gallery/photos?source=gallery');
assert.ok(photos.length > 20);

// What is sent to a frame is on it, for the server and for the app
const shown = async ({ id }) => {
  const path = `devices/${id}`;
  const onFrame = await ok('GET', `${path}/frame/api/current_image`);
  return onFrame.equals(await ok('GET', `${path}/picture`)) && onFrame;
};
const [frame] = up;
const before = await shown(frame);
assert.ok(before);
const sent = photos.find((p) => p.width > p.height).id;
await ok('POST', `devices/${frame.id}/push`, { image_id: sent });
const pushed = await shown(frame);
assert.ok(pushed);
// At random, so it may be the same one once
let next = pushed;
for (let i = 0; i < 3 && next && next.equals(pushed); i++) {
  await ok('POST', `devices/${frame.id}/frame/api/rotate`);
  next = await shown(frame);
}
assert.ok(next && !next.equals(pushed), 'Next picture shows another one');
// Read from the frame again, it is still this server's
await ok('POST', `devices/${frame.id}/refresh`);
const again = (await ok('GET', 'devices')).find((d) => d.id === frame.id);
assert.equal(again.online, true);
assert.equal(again.source, 'gallery');
assert.deepEqual(again.schedule_bindings, frame.schedule_bindings);
// Generated art, on the last frame, which is set back
const artist = up.at(-1);
const [{ schedule_id: sid, ...binding }] = artist.schedule_bindings;
const schedule = `devices/${artist.id}/schedules/${sid}`;
const old = await ok('GET', `devices/${artist.id}/frame/api/current_image`);
await ok('PUT', schedule, { ...binding, source: 'fractal' });
await ok('POST', `devices/${artist.id}/frame/api/rotate`);
await ok('PUT', schedule, binding);
const art = await ok('GET', `devices/${artist.id}/frame/api/current_image`);
assert.ok(art.length && !art.equals(old), 'generated art is shown');
await ok('POST', `devices/${frame.id}/frame/api/display`, {
  filepath: 'Trips/photo-49.png',
});

const asleep = devices.find((d) => !d.online);
assert.equal(
  (await call('POST', `devices/${asleep.id}/push`, { image_id: sent })).status,
  503
);

for (const [method, path] of [
  ['POST', 'auth/account'],
  ['POST', 'auth/register'],
  ['POST', 'auth/rotate-secret'],
  ['POST', 'settings'],
  ['POST', 'connections'],
  ['POST', 'ai/generate'],
  ['POST', `devices/${frame.id}/frame/api/factory-reset`],
]) {
  assert.equal((await call(method, path, {})).status, 403, `${method} ${path}`);
}

const locked = await call('PATCH', `devices/${frame.id}/frame/api/config`, {
  http_password: 'locked-out',
});
assert.equal(locked.status, 403);

// This server itself stands for any address a visitor may name
const added = await ok('POST', 'devices', { host: new URL(url).host });
assert.equal(
  (await call('GET', `devices/${added.id}/frame/api/status`)).status,
  502
);
await ok('DELETE', `devices/${added.id}`);
console.log('The demo is as it should be');
