import { execFileSync, spawnSync } from 'node:child_process';
import { existsSync, mkdirSync } from 'node:fs';
import { join } from 'node:path';
import { BACKEND_DIR, CACHE_DIR, DIST_DIR, SERVER_BIN } from './support/paths';
import { serverPath } from './support/server';

// Builds the Go backend once for the whole run and checks what the tests
// need: the built webapp (npm run test:e2e builds it first) and the
// epaper-image-convert CLI the backend shells out to.
export default function globalSetup() {
  if (!existsSync(join(DIST_DIR, 'index.html'))) {
    throw new Error(
      'webapp/dist is missing: run `npm run build` (or `npm run test:e2e`, which builds first).'
    );
  }

  const convert = spawnSync('epaper-image-convert', ['--version'], {
    env: { ...process.env, PATH: serverPath() },
    encoding: 'utf8',
  });
  if (convert.status !== 0) {
    throw new Error(
      'epaper-image-convert is not on PATH: `npm install -g @aitjcize/epaper-image-convert`, or set E2E_CONVERTER_DIR to the directory holding it.'
    );
  }

  if (!process.env.E2E_SERVER_BIN) {
    mkdirSync(CACHE_DIR, { recursive: true });
    execFileSync('go', ['build', '-o', SERVER_BIN, '.'], {
      cwd: BACKEND_DIR,
      env: { ...process.env, CGO_ENABLED: '1' },
      stdio: 'inherit',
    });
  }
}
