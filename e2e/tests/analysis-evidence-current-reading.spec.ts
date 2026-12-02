import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// A To Read Book with a published analysis whose newer run then fails keeps the
// published analysis in effect. The projection no longer freezes a Current
// reading's analysis, so its row explains the re-analysis failure and offers
// the ordinary retry.
test.describe('Re-analysis failure on a To Read Book', () => {
  test('Reading shows the re-analysis failure with Retry analysis', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');

    const row = page.locator('#book-row-fixture-reanalysis-failed');
    await expect(row).toBeVisible();
    await expect(row.locator('.library-book__membership')).toContainText('To Read');
    await expect(row.locator('.library-book__evidence')).toContainText('Re-analysis failed.');
    await expect(row.getByRole('button', { name: 'Retry analysis' })).toBeVisible();
  });
});
