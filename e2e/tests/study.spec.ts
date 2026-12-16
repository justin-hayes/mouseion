import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Study', () => {
  test('opens for a German learner, plans its new words and fits the screen', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    await expect(page.getByRole('heading', { level: 1, name: 'Study' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Learn these words' })).toHaveCount(0);
    await expect(page.locator('#study-offer')).toHaveCount(0);

    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);

    // The preparation counts live on the language's Study details page.
    await page.goto('/de/study/details');
    await expect(page.locator('#study-ready')).toHaveText(/\d+ new words? (is|are) ready\./);
  });

  test('marks the Study tab as the current destination', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await navigation.getByRole('link', { name: /^Study/ }).click();
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('aria-current', 'page');
    await expect(navigation.getByRole('link', { name: 'Reading', exact: true })).not.toHaveAttribute('aria-current', 'page');
  });

  test('serves the planned new word in the focus layout', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
  });

  test('reveals and grades each planned card with Again and Got it', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    const noOverflow = async () => {
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    };

    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('.study-card__target')).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-gloss')).toBeVisible();
    await expect(page.locator('#study-translation')).toBeVisible();
    await expect(page.locator('#study-headword')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Again' })).toBeVisible();
    await noOverflow();
    await page.getByRole('button', { name: 'Got it' }).click();

    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Again' }).click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.locator('#study-summary')).toHaveCount(0);
    await noOverflow();
  });

  test('serves Today at the language-prefixed address and the overview at /study', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(page.locator('#study-overview')).toBeVisible();
    await page.getByRole('link', { name: 'Continue German' }).click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Study' })).toBeVisible();
  });
});
