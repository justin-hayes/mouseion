import { expect, signIn, test } from '../support/test';

test.describe('Study Primer decline', () => {
  test('declining a Primer batch offers the day’s next, and the day ends once its offers are used', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await expect(page.locator('#study-primer-batch-heading')).toBeVisible();
    await expect(page.locator('#study-primer-offer')).toContainText('10 words');

    // The declined batch uses one of the day’s places, so the next offer
    // follows (ADR 0178 §4, §7).
    await page.getByRole('button', { name: 'Not today' }).click();
    await expect(page.locator('#study-primer-batch-heading')).toBeVisible();
    await expect(page.locator('#study-primer-offer')).toContainText('10 words');

    // The second declined batch reaches the day’s cap: Today has no further
    // Primer offer and moves on to its New-word batch.
    await page.getByRole('button', { name: 'Not today' }).click();
    await expect(page.locator('#study-primer-batch-heading')).toHaveCount(0);
    await expect(page.locator('#study-batch-heading')).toBeVisible();
  });
});
