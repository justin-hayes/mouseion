import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Study discards', () => {
  test('discards a new word, lists it on the Corpus page and restores it', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/corpus');
    await expect(page.locator('#study-discards-empty')).toContainText('Nothing is discarded');

    await page.goto('/de/study');
    const take = page.getByRole('button', { name: 'Learn these words' });
    if (await take.count()) await take.click();
    await page.getByRole('button', { name: 'Show answer' }).click();
    const discard = page.locator('#study-discard');
    const label = (await discard.innerText()).replace(/^Never study /, '').replace(/\s*everywhere$/, '');
    await discard.click();

    await page.goto('/de/corpus');
    const entry = page.locator('#study-discards .study-discard-entry');
    await expect(entry).toHaveCount(1);
    const restore = entry.getByRole('button', { name: `Restore ${label}` });
    await expect(restore).toBeVisible();
    await restore.click();

    await expect(page).toHaveURL(/\/de\/corpus$/);
    await expect(page.locator('#study-discards-empty')).toContainText('Nothing is discarded');
  });
});
