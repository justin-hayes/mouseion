import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Study Primer batch', () => {
  test('a Primer card is drilled Again then Got it, and the second batch is declined', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await expect(page.locator('#study-primer-batch-heading')).toBeVisible();
    await expect(page.locator('#study-primer-offer')).toContainText('10 words');
    await page.getByRole('button', { name: 'Learn these words' }).click();

    // The front is the citation headword with its article and the reason, never
    // a sentence from the unread text.
    await expect(page.locator('#study-primer-headword')).toHaveText('der Tisch');
    await expect(page.locator('#study-reason')).toContainText('Coming up');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);

    // Again requeues the card later in its batch.
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-primer-gloss')).toHaveText('the meaning of tisch');
    await page.getByRole('button', { name: 'Again' }).click();
    for (let i = 0; i < 9; i++) {
      await page.getByRole('button', { name: 'Show answer' }).click();
      await page.getByRole('button', { name: 'Got it' }).click();
    }
    // The Again card comes back; this time it is completed.
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Got it' }).click();

    // The second batch holds the two words left; declining it reaches the
    // day's cap, so no further Primer batch is offered.
    await expect(page.locator('#study-primer-batch-heading')).toBeVisible();
    await expect(page.locator('#study-primer-offer')).toContainText('2 words');
    await page.getByRole('button', { name: 'Not today' }).click();
    await expect(page.locator('#study-primer-batch-heading')).toHaveCount(0);
  });
});
