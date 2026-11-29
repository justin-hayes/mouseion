import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Study tab opens the Study overview', () => {
  test('lists both languages and follows a row to its Today', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await navigation.getByRole('link', { name: 'Study', exact: true }).click();
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(navigation.getByRole('link', { name: 'Study', exact: true })).toHaveAttribute('aria-current', 'page');

    await expect(page.locator('#study-overview .study-overview__row[data-language="de"]')).toHaveCount(1);
    await expect(page.locator('#study-overview .study-overview__row[data-language="it"]')).toHaveCount(1);

    await page.locator('.study-overview__row[data-language="it"] a').click();
    await expect(page).toHaveURL(/\/it\/study$/);
    await expect(navigation.getByRole('link', { name: 'Study', exact: true })).toHaveAttribute('href', '/study');
    await expect(navigation.getByRole('link', { name: 'Study', exact: true })).toHaveAttribute('aria-current', 'page');
  });
});
