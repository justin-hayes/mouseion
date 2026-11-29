import { stat } from 'node:fs/promises';
import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Devices: KOReader plugin', () => {
  test('downloads the plugin zip from the Devices page', async ({ page }) => {
    await signIn(page);
    await page.locator('.site-header__account > summary').click();
    await page.getByRole('link', { name: 'Devices' }).click();
    await expect(page).toHaveURL(/\/devices$/);

    const section = page.locator('#koreader-plugin');
    await expect(section).toBeVisible();
    await expect(section).toContainText(/version \d+\.\d+\.\d+/);
    await expect(section).toContainText('koreader/plugins/');

    const download = page.waitForEvent('download');
    await section.getByRole('link', { name: 'Download the Mouseion KOReader plugin' }).click();
    const file = await download;

    expect(file.suggestedFilename()).toBe('mouseion-koreader-plugin.zip');
    const path = await file.path();
    expect(path).toBeTruthy();
    const { size } = await stat(path);
    expect(size).toBeGreaterThan(0);
  });
});
