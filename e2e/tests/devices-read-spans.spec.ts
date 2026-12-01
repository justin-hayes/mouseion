import { expect, signIn, test } from '../support/test';

// The fixture server for this file seeds two Devices: one that sent Page
// visits without Read spans and one that sent both.
const notice = 'Update the Mouseion plugin on this Device to record what you read.';

test.describe('Devices Read span notice', () => {
  test('asks to update the plugin on the Device that sends no Read spans', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');

    const outdated = page.locator('article.catalog-record').filter({ hasText: 'fixture-kobo-old-plugin' });
    await expect(outdated.getByText(notice)).toBeVisible();

    const current = page.locator('article.catalog-record').filter({ hasText: 'fixture-palma-current-plugin' });
    await expect(current).toBeVisible();
    await expect(current.getByText(notice)).toHaveCount(0);
  });
});
