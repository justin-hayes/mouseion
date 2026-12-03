import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

const card = (page: Page, text: string) => page.locator('article.device-card').filter({ hasText: text });

test.describe('Devices', () => {
  test('adds a Device and shows its credential once', async ({ page }) => {
    await signIn(page);
    await page.locator('.site-header__account > summary').click();
    await page.getByRole('link', { name: 'Devices & sync' }).click();
    await expect(page).toHaveURL(/\/devices$/);
    await expect(page.getByText('Nothing connected yet')).toBeVisible();

    await page.locator('#connect-ereader').getByLabel('Device name').fill('Palma');
    await page.getByRole('button', { name: 'Add device' }).click();

    const dialog = page.getByRole('dialog', { name: 'Palma is ready' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('This password will not be shown again.')).toBeVisible();
    const username = (await page.locator('#device-username').textContent()) ?? '';
    const password = (await page.locator('#device-password').textContent()) ?? '';
    expect(username).toMatch(/^palma-[a-z0-9]{4}$/);
    expect(password).toMatch(/^([a-z0-9]{4}-){3}[a-z0-9]{4}$/);
    await expect(page.locator('#device-mouseion-address')).toHaveText(/^http:\/\/[^/]+$/);
    await expect(page.locator('#device-address')).toHaveText(/^http:\/\/.+\/kosync$/);

    await dialog.getByRole('link', { name: 'Done' }).click();
    await expect(page).toHaveURL(/\/devices$/);
    await expect(card(page, username).locator('.device-card__last')).toHaveText('Never');
    await expect(page.getByText(password)).toHaveCount(0);
    await expect(page.getByText('This password will not be shown again')).toHaveCount(0);

    await page.goto('/devices');
    await expect(page.getByText(username)).toBeVisible();
    await expect(page.getByText(password)).toHaveCount(0);
  });

  test('revokes a Device after a confirmation and keeps it listed as revoked', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');
    await page.locator('#connect-ereader').getByLabel('Device name').fill('Kobo');
    await page.getByRole('button', { name: 'Add device' }).click();
    const username = (await page.locator('#device-username').textContent()) ?? '';

    await page.goto('/devices');
    const record = card(page, username);
    // Revoke asks first: the button that revokes is inside the confirmation.
    await expect(record.getByRole('button', { name: /^Revoke/ })).toBeHidden();
    await record.getByText('Revoke access to Kobo').click();
    await expect(record.getByText('This cannot be undone.')).toBeVisible();
    await record.getByRole('button', { name: /^Revoke/ }).click();

    await expect(page).toHaveURL(/\/devices\?notice=revoked$/);
    await expect(page.getByText(/Device revoked\./)).toBeVisible();
    const revoked = card(page, username);
    await expect(revoked.getByText('Revoked', { exact: true })).toBeVisible();
    await expect(revoked.getByText(/^Revoke access/)).toHaveCount(0);
  });

  test('adds a Calibre library and shows its credential once', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');

    await page.locator('#connect-calibre').getByLabel('Calibre library name').fill('Home library');
    await page.getByRole('button', { name: 'Add Calibre library' }).click();

    const credential = page.locator('#calibre-credential');
    await expect(credential.getByText('This password will not be shown again.')).toBeVisible();
    const username = (await page.locator('#calibre-username').textContent()) ?? '';
    const password = (await page.locator('#calibre-password').textContent()) ?? '';
    expect(username).toMatch(/^home-library-[a-z0-9]{4}$/);
    expect(password).toMatch(/^([a-z0-9]{4}-){3}[a-z0-9]{4}$/);
    await expect(page.locator('#calibre-address')).toHaveText(/^http:\/\/.+/);
    await expect(page.locator('#device-credential')).toHaveCount(0);

    await page.goto('/devices');
    const record = card(page, username);
    await expect(record.locator('.device-card__last')).toHaveText('Never');
    await expect(record.locator('.device-card__facts').getByText('Last push', { exact: true })).toBeVisible();
    await expect(page.getByText(password)).toHaveCount(0);
  });
});
