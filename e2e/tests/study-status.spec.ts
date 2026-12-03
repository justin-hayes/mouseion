import { expect, signIn, test } from '../support/test';

test.describe('A Maintaining language offers no New-word batch', () => {
  test('shows the status line and no batch on Today', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    const row = page.locator('#study-overview .study-overview__row[data-language="de"]');
    await row.getByRole('button', { name: 'Maintaining' }).click();
    await expect(row.locator('.study-overview__batches')).toHaveText('No new words (Maintaining)');

    await row.locator('.study-overview__link').click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.locator('#study-status-line')).toContainText('Maintaining');
    await expect(page.locator('#study-status-line a')).toHaveAttribute('href', '/study');
    await expect(page.getByText('Learn these words')).toHaveCount(0);
  });
});
