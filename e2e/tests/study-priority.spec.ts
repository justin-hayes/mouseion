import { expect, signIn, test } from '../support/test';

test.describe('The learner orders their study languages', () => {
  test('moves a language up and sees the new order and message', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    const languages = page.locator('#study-overview .study-overview__row');
    await expect(languages).toHaveCount(2);
    const first = await languages.nth(0).getAttribute('data-language');
    const second = await languages.nth(1).getAttribute('data-language');

    await expect(languages.nth(0).getByRole('button', { name: /^Move .* up$/ })).toHaveCount(0);
    await languages.nth(1).getByRole('button', { name: /^Move .* up$/ }).click();

    await expect(page).toHaveURL(/#study-language-/);
    await expect(languages.nth(0)).toHaveAttribute('data-language', second!);
    await expect(languages.nth(1)).toHaveAttribute('data-language', first!);
    await expect(page.locator('#study-priority-notice')).toContainText('is now number 1 of 2 of your study languages.');
    await expect(languages.nth(0).getByRole('button', { name: /^Move .* down$/ })).toBeVisible();
  });
});
