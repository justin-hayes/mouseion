import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Devices', () => {
  test('adds a Device and shows its credential once', async ({ page }) => {
    await signIn(page);
    await page.locator('.site-header__account > summary').click();
    await page.getByRole('link', { name: 'Devices & sync' }).click();
    await expect(page).toHaveURL(/\/devices$/);
    await expect(page.getByText('No devices yet')).toBeVisible();

    await page.getByLabel('Device name').fill('Palma');
    await page.getByRole('button', { name: 'Add device' }).click();

    await expect(page.getByText('This password will not be shown again')).toBeVisible();
    const username = (await page.locator('#device-username').textContent()) ?? '';
    const password = (await page.locator('#device-password').textContent()) ?? '';
    expect(username).toMatch(/^palma-[a-z0-9]{4}$/);
    expect(password).toMatch(/^([a-z0-9]{4}-){3}[a-z0-9]{4}$/);
    await expect(page.locator('#device-address')).toHaveText(/^http:\/\/.+\/kosync$/);
    await expect(page.getByText('Last seen: Never')).toBeVisible();

    await page.goto('/devices');
    await expect(page.getByText(username)).toBeVisible();
    await expect(page.getByText(password)).toHaveCount(0);
    await expect(page.getByText('This password will not be shown again')).toHaveCount(0);
  });

  test('revokes a Device and keeps it listed as revoked', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');
    await page.getByLabel('Device name').fill('Kobo');
    await page.getByRole('button', { name: 'Add device' }).click();
    const username = (await page.locator('#device-username').textContent()) ?? '';

    await page.goto('/devices');
    const record = page.locator('article.catalog-record').filter({ hasText: username });
    await record.getByRole('button', { name: /^Revoke/ }).click();

    await expect(page).toHaveURL(/\/devices\?notice=revoked$/);
    await expect(page.getByText(/Device revoked\./)).toBeVisible();
    const revoked = page.locator('article.catalog-record').filter({ hasText: username });
    await expect(revoked.getByText('Revoked', { exact: true })).toBeVisible();
    await expect(revoked.getByRole('button', { name: /Revoke/ })).toHaveCount(0);
  });

  test('adds a Calibre library and shows its credential once', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');
    await expect(page.getByText('No Calibre libraries yet')).toBeVisible();

    await page.getByLabel('Calibre library name').fill('Home library');
    await page.getByRole('button', { name: 'Add Calibre library' }).click();

    const credential = page.locator('#calibre-credential');
    await expect(credential.getByText('This password will not be shown again')).toBeVisible();
    const username = (await page.locator('#calibre-username').textContent()) ?? '';
    const password = (await page.locator('#calibre-password').textContent()) ?? '';
    expect(username).toMatch(/^home-library-[a-z0-9]{4}$/);
    expect(password).toMatch(/^([a-z0-9]{4}-){3}[a-z0-9]{4}$/);
    await expect(page.locator('#calibre-address')).toHaveText(/^http:\/\/.+/);
    await expect(page.locator('#device-credential')).toHaveCount(0);

    await page.goto('/devices');
    const record = page.locator('article.catalog-record').filter({ hasText: username });
    await expect(record.getByText('Last push: Never')).toBeVisible();
    await expect(page.getByText(password)).toHaveCount(0);
  });
});
