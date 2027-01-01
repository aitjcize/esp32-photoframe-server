import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  addFrame,
  dialog,
  expect,
  openTab,
  snackbar,
  test,
} from './support/fixtures';
import { FIXTURES_DIR } from './support/paths';

// The service itself is out of reach of the tests: see the README
const PICTURE = readFileSync(join(FIXTURES_DIR, 'photo.jpg'));

test('without an API key the Create tab leads to where one is entered', async ({
  app,
}) => {
  await openTab(app, 'Create');
  await app.getByRole('button', { name: 'Add an API key' }).click();
  await expect(app.getByLabel('OpenAI API key')).toBeInViewport();
  await app.getByLabel('OpenAI API key').fill('sk-test');
  await app.getByRole('button', { name: 'Save API keys' }).click();
  await openTab(app, 'Create');
  await expect(app.getByLabel('Prompt')).toBeVisible();
  // A reload stays there
  await app.reload();
  await expect(app.getByLabel('Prompt')).toBeVisible();
  // The service can't be reached, and that is what it says
  await app.getByLabel('Prompt').fill('A fox');
  await app.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(app.getByText(/Not created:/)).toBeVisible();
});

test('a picture is made, kept in the AI album and shown on a frame', async ({
  app,
  server,
  frame,
}) => {
  const fake = await frame();
  await server.api('POST', 'settings', { settings: { openai_api_key: 'sk' } });
  await app.reload();
  await addFrame(app, fake.host);
  await expect(dialog(app).getByLabel('Name')).toBeVisible();
  await dialog(app).getByRole('button', { name: 'Cancel' }).click();
  await app.route('**/api/ai/generate', (route) =>
    route.fulfill({ contentType: 'image/jpeg', body: PICTURE })
  );
  await openTab(app, 'Create');
  await app.getByText('Woodblock print').click();
  await expect(app.getByLabel('Prompt')).toHaveValue(/fishing boat/);
  await app.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(app.getByAltText('The picture created')).toBeVisible();
  // On a phone all tabs are in sight
  await app.setViewportSize({ width: 320, height: 640 });
  for (const tab of await app.locator('.main-tabs .v-tab').all()) {
    await expect(tab).toBeInViewport({ ratio: 1 });
  }
  await app.getByRole('button', { name: 'Show on a frame' }).click();
  await expect(dialog(app).getByAltText(/would show it/)).toBeVisible();
  await app.setViewportSize({ width: 1280, height: 900 });
  await dialog(app).getByRole('button', { name: 'Show now' }).click();
  await expect(snackbar(app)).toContainText('The frame shows the picture');
  const albums = await server.api('GET', 'albums?source=gallery');
  expect(albums.map((a: any) => [a.name, a.asset_count])).toEqual([['AI', 1]]);
  expect(fake.displayed()).toHaveLength(1);
});
