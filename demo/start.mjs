// Starts the made-up frames, then the server as a demo. With --prepare it
// fills the server's empty database first, and stops: the image is built that
// way, so that every start is from the same content.
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { FRAMES, startFrame } from './frames.mjs';
import { connect, seed } from './seed.mjs';

const prepare = process.argv.includes('--prepare');
// demo.SeedURL, which the server puts its own address in place of
const SEED_URL = 'https://demo.invalid';
const port = process.env.PORT ?? '9607';
const env = {
  ...process.env,
  PORT: port,
  DEMO_URL: prepare
    ? SEED_URL
    : (process.env.DEMO_URL || `http://localhost:${port}`).replace(/\/+$/, ''),
  DEMO_PASSWORD: prepare ? 'preparing' : process.env.DEMO_PASSWORD,
};
if (!env.DEMO_PASSWORD) {
  console.error('DEMO_PASSWORD is not set');
  process.exit(1);
}

const up = [];
const frames = {};
for (const [i, spec] of FRAMES.entries()) {
  if (spec.sleeps && !prepare) continue;
  const { address, own } = await startFrame(spec, i, env.DEMO_URL);
  up.push(`${spec.host}=${address}`);
  frames[spec.host] = own;
}
env.DEMO_FRAMES = up.join(',');

const server = spawn(process.env.DEMO_SERVER ?? '/app/photoframe-server', {
  env,
  stdio: 'inherit',
});
const exited = once(server, 'exit').then(([code]) => code ?? 1);
for (const signal of ['SIGTERM', 'SIGINT']) {
  process.on(signal, () => server.kill(signal));
}

const here = `http://127.0.0.1:${port}`;
if (prepare) {
  let failed = false;
  try {
    await Promise.race([
      seed(here, env.DEMO_PASSWORD),
      exited.then((code) => {
        throw new Error(`the server stopped with ${code}`);
      }),
    ]);
  } catch (e) {
    console.error(e);
    failed = true;
  }
  server.kill('SIGTERM');
  const code = await exited;
  process.exit(failed ? 1 : code);
}
let failed = false;
const ready = connect(here, env.DEMO_PASSWORD, frames).then(
  () => console.log('The frames are connected'),
  (e) => {
    // Of no use without them: stop, to be started again
    console.error('connecting the frames to the server:', e);
    failed = true;
    server.kill('SIGTERM');
  }
);
for (const own of Object.values(frames)) own.ready = ready;
const code = await exited;
process.exit(failed ? 1 : code);
