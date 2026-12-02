import { spawn, type ChildProcess } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { delimiter, join } from 'node:path';
import { BACKEND_DIR, DIST_DIR, SERVER_BIN } from './paths';

export const ADMIN = { username: 'admin', password: 'correct-horse-1' };

// PATH for the backend: E2E_CONVERTER_DIR first, so a local
// epaper-image-convert install can be used without installing it globally.
export function serverPath() {
  const extra = process.env.E2E_CONVERTER_DIR;
  return extra
    ? `${extra}${delimiter}${process.env.PATH ?? ''}`
    : (process.env.PATH ?? '');
}

export function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const srv = createServer();
    srv.once('error', reject);
    srv.listen(0, '127.0.0.1', () => {
      const { port } = srv.address() as { port: number };
      srv.close(() => resolve(port));
    });
  });
}

export interface Backend {
  url: string;
  // The admin's session token (empty for a backend started unregistered).
  token: string;
  logs: string[];
  // Calls the backend's API as the admin and returns the parsed JSON.
  api<T = any>(method: string, path: string, body?: unknown): Promise<T>;
  stop(): Promise<void>;
}

// Every request the backend makes to a non-local host goes to a proxy that
// is not there, so nothing in a test can reach a real third-party service
// (Unsplash, Pexels, Google, Telegram, OpenAI, Gemini, Open-Meteo). Go's
// proxy settings never apply to localhost, where the fakes listen.
const DEAD_PROXY = 'http://127.0.0.1:9';

export async function startBackend(
  opts: { register?: boolean } = {}
): Promise<Backend> {
  const dir = mkdtempSync(join(process.env.E2E_TMPDIR || tmpdir(), 'pf-e2e-'));
  const port = await freePort();
  const url = `http://127.0.0.1:${port}`;
  const logs: string[] = [];
  const proc: ChildProcess = spawn(SERVER_BIN, [], {
    // Migrations are read from db/migrations relative to the working dir.
    cwd: BACKEND_DIR,
    env: {
      ...process.env,
      PATH: serverPath(),
      PORT: String(port),
      DATA_DIR: join(dir, 'data'),
      DB_PATH: join(dir, 'photoframe.db'),
      STATIC_DIR: DIST_DIR,
      HTTP_PROXY: DEAD_PROXY,
      HTTPS_PROXY: DEAD_PROXY,
      http_proxy: DEAD_PROXY,
      https_proxy: DEAD_PROXY,
      NO_PROXY: '127.0.0.1,localhost',
      no_proxy: '127.0.0.1,localhost',
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  proc.stdout!.on('data', (d) => logs.push(String(d)));
  proc.stderr!.on('data', (d) => logs.push(String(d)));
  const exited = new Promise<void>((r) => proc.once('exit', () => r()));

  const deadline = Date.now() + 20_000;
  for (;;) {
    if (proc.exitCode !== null) {
      throw new Error(`backend exited early:\n${logs.join('')}`);
    }
    try {
      const res = await fetch(`${url}/api/status`);
      if (res.ok) break;
    } catch {
      // not listening yet
    }
    if (Date.now() > deadline) {
      proc.kill('SIGKILL');
      throw new Error(`backend did not start:\n${logs.join('')}`);
    }
    await new Promise((r) => setTimeout(r, 50));
  }

  const call = async (
    token: string,
    method: string,
    path: string,
    body?: unknown
  ) => {
    const res = await fetch(`${url}/api/${path.replace(/^\//, '')}`, {
      method,
      headers: {
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    const text = await res.text();
    if (!res.ok) {
      throw new Error(`${method} ${path}: ${res.status} ${text}`);
    }
    return text ? JSON.parse(text) : undefined;
  };

  let token = '';
  if (opts.register !== false) {
    token = (await call('', 'POST', 'auth/register', ADMIN)).token;
  }

  return {
    url,
    token,
    logs,
    api: (method, path, body) => call(token, method, path, body),
    async stop() {
      proc.kill('SIGTERM');
      await Promise.race([exited, new Promise((r) => setTimeout(r, 3000))]);
      if (proc.exitCode === null) proc.kill('SIGKILL');
      rmSync(dir, { recursive: true, force: true });
    },
  };
}
