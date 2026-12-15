import { expect, signIn, test } from '../support/test';

test.describe('A Maintaining language plans no new words', () => {
  test('shows the status line and keeps today\'s plan new words', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    const row = page.locator('#study-overview .study-overview__row[data-language="de"]');
    await row.getByRole('button', { name: 'Maintaining' }).click();
    await expect(row.locator('.study-overview__new-words')).toHaveText(/\d+ words?/);

    await row.locator('.study-overview__link').click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.locator('#study-status-line')).toContainText('Maintaining');
    await expect(page.locator('#study-status-line a')).toHaveAttribute('href', '/study');
    await expect(page.getByRole('button', { name: 'Learn these words' })).toHaveCount(0);
  });
});
