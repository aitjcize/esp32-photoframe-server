import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));

export const WEBAPP_DIR = resolve(here, '../..');
export const BACKEND_DIR = resolve(WEBAPP_DIR, '../backend');
export const DIST_DIR = join(WEBAPP_DIR, 'dist');
export const CACHE_DIR = join(WEBAPP_DIR, 'e2e/.cache');
export const FIXTURES_DIR = join(WEBAPP_DIR, 'e2e/fixtures');
// The backend binary global-setup builds, unless E2E_SERVER_BIN names one.
export const SERVER_BIN =
  process.env.E2E_SERVER_BIN || join(CACHE_DIR, 'photoframe-server');
