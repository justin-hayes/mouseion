import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Study Already known', () => {
  test('answers a planned introduction Already known', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    await expect(page.getByRole('button', { name: 'Already known' })).not.toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    const alreadyKnown = page.getByRole('button', { name: 'Already known' });
    await expect(alreadyKnown).toBeVisible();
    await expect(page.getByRole('button', { name: 'Got it' })).toBeVisible();
    await alreadyKnown.click();

    // The completed entry leaves and the next planned new word is served.
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await expect(page.locator('#study-summary')).toHaveCount(0);
  });
});
