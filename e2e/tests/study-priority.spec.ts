import { expect, signIn, test } from '../support/test';

test.describe('The learner orders their study languages', () => {
  test('moves a language up and sees the new order and message', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    const order = () => page.locator('#study-overview .study-overview__row').evaluateAll(rows => rows.map(row => row.getAttribute('data-language')));
    const before = await order();
    expect(before.length).toBeGreaterThan(1);

    const moved = page.locator(`#study-overview .study-overview__row[data-language="${before[1]}"]`);
    await expect(page.locator(`#study-overview .study-overview__row[data-language="${before[0]}"]`).getByRole('button', { name: /^Move .* up$/ })).toHaveCount(0);
    await moved.getByRole('button', { name: /^Move .* up$/ }).click();

    await expect(page).toHaveURL(new RegExp(`#study-language-${before[1]}$`));
    expect(await order()).toEqual([before[1], before[0], ...before.slice(2)]);
    await expect(page.locator('#study-priority-notice')).toContainText('is now number 1 of');
    await expect(moved.getByRole('button', { name: /^Move .* down$/ })).toBeVisible();
  });
});
