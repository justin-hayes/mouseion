import { expect, signIn, test } from '../support/test';

test.describe('A status change re-plans the rest of today', () => {
  test('removes unshown new words and shows the status on Study details and the overview', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/details');
    const group = page.getByRole('group', { name: /^German Study status:/ });
    await group.getByRole('button', { name: 'Maintaining', exact: true }).click();
    await expect(page).toHaveURL(/\/de\/study\/details\?saved=status$/);
    await expect(page.locator('#study-details-notice')).toHaveText('German is now Maintaining.');
    await expect(page.getByRole('group', { name: 'German Study status: Maintaining' })).toBeVisible();
    await expect(page.locator('#study-language-de-maintaining')).toContainText('Today offers its reviews and finishes; no new words.');

    await page.goto('/study');
    const row = page.locator('#study-overview .study-overview__row[data-language="de"]');
    await expect(row.locator('.study-overview__status-label')).toHaveText('Study status: Maintaining');
    await expect(row.locator('.study-overview__new-words')).toHaveCount(0);

    // With no reviews due and no new words planned, Today returns to the
    // overview instead of rendering a finished page.
    await row.locator('.study-overview__link').click();
    await expect(page).toHaveURL(/\/study$/);
    await expect(page.locator('#study-finished')).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Learn these words' })).toHaveCount(0);
  });
});
