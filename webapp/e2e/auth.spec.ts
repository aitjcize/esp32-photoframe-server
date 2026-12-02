import { test as base } from '@playwright/test';
import { expect, test } from './support/fixtures';
import { ADMIN, startBackend, type Backend } from './support/server';

// First run: a backend with no admin yet.
const fresh = base.extend<{ fresh: Backend }>({
  fresh: async ({}, use) => {
    const server = await startBackend({ register: false });
    await use(server);
    await server.stop();
  },
});

fresh(
  'first run creates the admin account and signs in',
  async ({ page, fresh }) => {
    await page.goto(fresh.url + '/');
    await expect(
      page.getByText('Create an admin account to get started')
    ).toBeVisible();
    await expect(page.getByText(/ESP32 PhotoFrame Server dev/)).toBeVisible();

    await page.getByLabel('Username').fill('owner');
    await page.getByLabel('Password').fill('first-password');
    await page.getByRole('button', { name: 'Get Started' }).click();

    await expect(
      page.getByRole('button', { name: 'Add Device' })
    ).toBeVisible();
    await expect(page.getByText('No devices added.')).toBeVisible();

    // The server now has an admin: a reload stays signed in, and a second
    // sign-up is refused.
    await page.reload();
    await expect(
      page.getByRole('button', { name: 'Add Device' })
    ).toBeVisible();
    const again = await fetch(`${fresh.url}/api/auth/register`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: 'intruder', password: 'whatever1' }),
    });
    expect(again.ok).toBe(false);
  }
);

test.describe('login', () => {
  test('a wrong password is refused, the right one signs in, logout signs out', async ({
    page,
    server,
  }) => {
    await page.goto(server.url + '/');
    await expect(page.getByRole('button', { name: 'Login' })).toBeVisible();

    // The refusal is a 401, which the API client's session handler answers
    // by moving to /login; there the same refusal is shown in place.
    await page.getByLabel('Username').fill(ADMIN.username);
    await page.getByLabel('Password').fill('not-it');
    await page.getByRole('button', { name: 'Login' }).click();
    await expect(page).toHaveURL(/\/login$/);
    await page.getByLabel('Username').fill(ADMIN.username);
    await page.getByLabel('Password').fill('not-it');
    await page.getByRole('button', { name: 'Login' }).click();
    await expect(page.locator('.v-alert')).toContainText(/invalid/i);

    await page.getByLabel('Password').fill(ADMIN.password);
    await page.getByRole('button', { name: 'Login' }).click();
    await expect(
      page.getByRole('button', { name: 'Add Device' })
    ).toBeVisible();
    expect(
      await page.evaluate(() => localStorage.getItem('token'))
    ).toBeTruthy();

    await page.getByRole('button', { name: 'Logout' }).click();
    await expect(page.getByLabel('Username')).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('token'))).toBeNull();
  });

  test('a stale session token sends the browser back to the login page', async ({
    page,
    server,
  }) => {
    await page.addInitScript(() => {
      if (!sessionStorage.getItem('seeded')) {
        sessionStorage.setItem('seeded', '1');
        localStorage.setItem('token', 'not-a-valid-jwt');
      }
    });
    await page.goto(server.url + '/');
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByLabel('Username')).toBeVisible();
    expect(await page.evaluate(() => localStorage.getItem('token'))).toBeNull();
  });
});
