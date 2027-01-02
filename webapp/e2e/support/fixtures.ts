import {
  test as base,
  expect,
  type Page,
  type Locator,
} from '@playwright/test';
import { startBackend, type Backend } from './server';
import {
  startFakeFrame,
  type FakeFrame,
  type FakeServer,
  type FrameOptions,
} from './fakes';

type Fixtures = {
  // A fresh backend with the admin account registered.
  server: Backend;
  // A page signed in to `server`, on its Frames tab.
  app: Page;
  // Starts a fake frame, closed when the test ends.
  frame: (opts?: FrameOptions) => Promise<FakeFrame>;
  // Registers any other fake server to be closed when the test ends.
  track: <T extends FakeServer>(fake: Promise<T>) => Promise<T>;
  // Requests the browser tried to make to hosts other than the backend.
  // Each is aborted; tests that care assert on the list.
  outsideRequests: string[];
};

export const test = base.extend<Fixtures>({
  server: async ({}, use, testInfo) => {
    const server = await startBackend();
    await use(server);
    if (testInfo.status !== testInfo.expectedStatus) {
      await testInfo.attach('backend.log', {
        body: server.logs.join(''),
        contentType: 'text/plain',
      });
    }
    await server.stop();
  },

  outsideRequests: async ({ context }, use) => {
    const outside: string[] = [];
    await context.route(
      (url) => !/^(127\.0\.0\.1|localhost)$/.test(url.hostname),
      (route) => {
        outside.push(route.request().url());
        return route.abort();
      }
    );
    await use(outside);
  },

  app: async ({ page, server, outsideRequests }, use) => {
    void outsideRequests;
    await page.addInitScript((token) => {
      // Only the first load: a test that signs out must stay signed out.
      if (!sessionStorage.getItem('e2e-signed-in')) {
        sessionStorage.setItem('e2e-signed-in', '1');
        localStorage.setItem('token', token);
      }
    }, server.token);
    await page.goto(server.url + '/');
    await expect(page.getByRole('button', { name: 'Add frame' })).toBeVisible();
    await use(page);
  },

  frame: async ({}, use) => {
    const frames: FakeFrame[] = [];
    await use(async (opts) => {
      const f = await startFakeFrame(opts);
      frames.push(f);
      return f;
    });
    await Promise.all(frames.map((f) => f.close()));
  },

  track: async ({}, use) => {
    const fakes: FakeServer[] = [];
    await use(async (p) => {
      const f = await p;
      fakes.push(f);
      return f;
    });
    await Promise.all(fakes.map((f) => f.close()));
  },
});

export { expect };

// --- Vuetify helpers --------------------------------------------------------

// The topmost open dialog's card (not the cards nested inside it).
export const dialog = (page: Page) =>
  page
    .locator('.v-dialog.v-overlay--active > .v-overlay__content > .v-card')
    .last();

// Picks an option of a v-select / v-autocomplete. `field` is the select's
// input (e.g. getByLabel) or any element inside it; the click goes to its
// field box, which is what opens the menu.
export async function choose(
  page: Page,
  field: Locator,
  option: string | RegExp
) {
  await field
    .locator(
      'xpath=ancestor-or-self::div[contains(concat(" ", @class, " "), " v-field ")][1]'
    )
    .click();
  await page
    .locator('.v-overlay--active .v-list-item')
    .filter({ hasText: option, visible: true })
    .first()
    .click();
}

// The text of the global snackbar.
export const snackbar = (page: Page) => page.locator('.v-snackbar__content');

// Answers the shared confirm dialog.
export async function confirm(
  page: Page,
  answer: 'Confirm' | 'Cancel' | 'OK' = 'Confirm'
) {
  await dialog(page).getByRole('button', { name: answer, exact: true }).click();
}

// Opens one of the page's own tabs, or one of the settings' below it.
export async function openTab(
  page: Page,
  name: 'Frames' | 'Photos' | 'Pages' | 'Create' | 'Settings',
  settings?: 'General' | 'Calendar' | 'URL Proxy' | 'Security'
) {
  for (const tab of [name, settings]) {
    if (tab) await page.getByRole('tab', { name: tab, exact: true }).click();
  }
}

// The Photos tab with all sources, as boxes.
export async function allSources(page: Page) {
  await openTab(page, 'Photos');
  // One of them is still open from an earlier visit
  if (/#photos\/./.test(page.url())) {
    await page.getByRole('button', { name: 'All sources' }).click();
  }
  await expect(sourceBox(page, 'Gallery')).toBeVisible();
}
export const sourceBox = (page: Page, name: string | RegExp) =>
  page.locator('.box').filter({ hasText: name });

export async function openSource(page: Page, name: string | RegExp) {
  await allSources(page);
  await sourceBox(page, name).click();
}
// The mark of the open source among the others.
export const openedSource = (page: Page) =>
  page.locator('.v-chip[aria-current="true"]');

// Adds a frame from the Frames tab and waits for its edit dialog.
export async function addFrame(page: Page, host: string, password?: string) {
  await page.getByRole('button', { name: 'Add frame' }).click();
  const d = dialog(page);
  // Wait for the host field's autofocus, which would otherwise pull later
  // typing (the password) into it.
  await expect(d.getByLabel('Host / IP')).toBeFocused();
  await d.getByLabel('Host / IP').fill(host);
  if (password !== undefined) {
    await d.getByLabel('This frame requires a password').check();
    await d.getByLabel('Frame password').fill(password);
  }
  await d.getByRole('button', { name: 'Add', exact: true }).click();
}

// The tile of a frame.
export const frameTile = (page: Page, name: string) =>
  page.locator('.frame-tile').filter({ hasText: name });

// Opens a frame's settings from the list
export async function editFrame(page: Page, name: string) {
  await page.getByRole('button', { name: `More for ${name}` }).click();
  await page.getByRole('listitem').filter({ hasText: 'Settings' }).click();
}
