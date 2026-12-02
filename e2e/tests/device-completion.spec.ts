import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// The fixture server records a Finished Book status from a Device named Palma
// for the lemma-flag Book: a Device completion, dated 15 January 2026.
test('a Device completion shows in Read history as finished on its Device', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/reading?history=read');

  const row = page.locator('#book-row-fixture-lemma-flag-book');
  await expect(row).toBeVisible();
  await expect(row.locator('.library-book__membership')).toContainText('Read');
  await expect(row.locator('.library-book__notes')).toContainText('Reading history: 1 completion');
  await expect(row.locator('.library-book__notes')).toContainText('15 Jan 2026 · Finished on Palma');
});

test('the Device completion leaves the Book out of To Read', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/reading');

  await expect(page.locator('#reading-to-read #book-row-fixture-lemma-flag-book')).toHaveCount(0);
  await expect(page.locator('#reading-read #book-row-fixture-lemma-flag-book')).toHaveCount(1);
});
