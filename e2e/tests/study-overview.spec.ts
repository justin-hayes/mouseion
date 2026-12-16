import { expect, signIn, test } from '../support/test';

test.describe('Study tab opens the Study overview', () => {
  test('lists both languages and follows a row to its Today', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await navigation.getByRole('link', { name: /^Study/ }).click();
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('aria-current', 'page');

    const german = page.locator('#study-overview .study-overview__row[data-language="de"]');
    await expect(german).toHaveCount(1);
    await expect(page.locator('#study-overview .study-overview__row[data-language="it"]')).toHaveCount(1);
    await expect(german.getByRole('link', { name: 'Continue German' })).toHaveAttribute('href', '/de/study');
    await expect(german.getByRole('link', { name: 'Details', exact: true })).toHaveAttribute('href', '/de/study/details');
    await expect(german.locator('form[action="/study/status"]')).toHaveCount(0);
    await expect(german.locator('.study-overview__new-words')).toHaveCount(0);

    await page.locator('.study-overview__row[data-language="it"] .study-overview__link').click();
    await expect(page).toHaveURL(/\/it\/study$/);
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('href', '/study');
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('aria-current', 'page');
  });
});
