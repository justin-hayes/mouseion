import { readNext } from '../support/reading';
import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// A learner who starts reading a To Read Book with a published analysis, and
// whose newer run then fails, keeps that analysis as the Current reading. The
// hero shows the ordinary re-analysis status; recovery stays on the Book's
// Reading row and detail page.
test.describe('Current reading over a failed re-analysis', () => {
  test('Reading shows the ordinary re-analysis status', async ({ page }) => {
    await signIn(page);

    await readNext(page, 'Neue Analyse fehlgeschlagen');

    await page.goto('/de/reading');
    await expect(page.locator('#primary-goal-section').getByRole('heading', { name: 'Neue Analyse fehlgeschlagen' })).toBeVisible();
    const status = page.locator('#primary-goal-section .current-hero__status');
    await expect(status).toContainText('Re-analysis failed.');
    await expect(status).toContainText('The current analysis stays in effect.');
    await expect(status).not.toContainText('End this reading to retry it from To Read.');
  });
});
