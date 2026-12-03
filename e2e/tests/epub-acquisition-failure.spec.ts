import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('EPUB acquisition failure evidence', () => {
  test('Reading shows the recorded reason and Retry on a failed acquisition', async ({ page }) => {
    await signIn(page);

    // The failed Book needs action, so it is listed under Needs your attention.
    await page.goto('/de/reading?disposition=to_read');
    const row = page.locator('#reading-attention #book-row-fixture-acquisition-failed');
    await expect(row).toHaveCount(1);
    await expect(row.locator('.attention-row__state')).toHaveText('· download failed');
    await expect(row.locator('.attention-row__message')).toHaveText('The EPUB could not be downloaded.');

    const retry = row.getByRole('button', { name: 'Retry', exact: true });
    await expect(retry).toBeVisible();
    await expect(retry.locator('xpath=..')).toHaveAttribute('action', '/reading/books/fixture-acquisition-failed/reanalyze');

    // Retry is reading intent's Retry route, not a separate acquisition action.
    await expect(row.locator('form[action="/reading/books/fixture-acquisition-failed/reanalyze"] input[name="csrf_token"]')).toHaveCount(1);
  });
});
