# Web UI tests

Two suites cover the dashboard:

- **Unit and component tests** (`src/**/*.test.ts`, vitest + @vue/test-utils
  in jsdom). Components run against a fake of the backend API
  (`src/test/helpers.ts` swaps the axios adapter, so the real interceptors
  and request building run).
- **End-to-end tests** (`e2e/*.spec.ts`, Playwright). The built webapp is
  served by the real Go backend; frames, Immich, Synology and Nextcloud are
  fake HTTP servers the tests start (`e2e/support/fakes.ts`).

## Running

```sh
cd webapp
npm ci

npm test                 # unit + component tests
npm run test:coverage    # the same, with a v8 coverage report in coverage/

npx playwright install chromium   # once
npm run test:e2e         # builds the webapp, then runs the E2E suite
npm run e2e -- --ui      # E2E without rebuilding, in Playwright's UI
```

The E2E suite needs, besides Node:

- **Go** with cgo (the SQLite driver): global setup runs `go build` in
  `backend/` into `e2e/.cache/`. Set `E2E_SERVER_BIN` to use a binary you
  built yourself.
- **epaper-image-convert** on `PATH`, which the backend runs to convert
  images for the frames: `npm install -g @aitjcize/epaper-image-convert`, or
  point `E2E_CONVERTER_DIR` at a directory holding it (e.g. some
  `node_modules/.bin`).

## How it works

Every test gets its own backend: a fresh data directory and SQLite database
(under `E2E_TMPDIR`, default the OS temp dir) and its own port, with the
admin account already registered (`ADMIN` in `support/server.ts`). The
`app` fixture opens the dashboard signed in as that admin; `frame()` starts
a fake frame whose host (`127.0.0.1:<port>`) is what you type into
**Add Device**. Fakes record every request they get, so tests assert on what
the server sent (the config pushed to a frame, the image it was given).

Nothing reaches a real third-party service:

- The backend runs with `HTTP(S)_PROXY` pointing at a closed local port, so
  its calls to Unsplash, Pexels, Google, Telegram, OpenAI, Gemini or
  Open-Meteo fail at once (the tests for those sources check that failure
  path). Local addresses, where the fakes listen, are never proxied.
- The browser's requests to any host other than the backend are aborted and
  listed in the `outsideRequests` fixture; the Google consent page is
  answered by a `page.route` stub.

Tests that need a frame without a password, a frame with one, or a
grayscale (`gc16` / `gc4` / `bw`) panel pass `FrameOptions` to `frame()`.
