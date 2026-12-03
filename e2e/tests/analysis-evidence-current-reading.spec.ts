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

    // A failed re-analysis is a Retry, listed under Needs your attention.
    const row = page.locator('#reading-attention #book-row-fixture-reanalysis-failed');
    await expect(row).toBeVisible();
    await expect(row.locator('.attention-row__state')).toHaveText('· update failed');
    await expect(row.locator('.attention-row__message')).toContainText('Re-analysis failed.');
    await expect(row.getByRole('button', { name: 'Retry analysis' })).toBeVisible();
  });
});
