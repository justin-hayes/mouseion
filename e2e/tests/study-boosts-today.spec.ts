import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// The fixture server may be shared with other specs of this worker, so the test
// makes sure the Book has one Boost and then removes every Boost it sees.
test('Today lists a Boost with its progress and Remove ends it', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');
  const boost = page.locator('#book-detail-boost');
  if ((await boost.locator('[data-book-boost]').count()) === 0) {
    await boost.getByRole('button', { name: 'Boost this Book' }).click();
    await expect(boost.locator('[data-book-boost]')).toHaveCount(1);
  }

  await page.goto('/de/study');
  const boosts = page.locator('#study-boosts');
  await expect(boosts.getByRole('heading', { name: 'Boosts', exact: true })).toBeVisible();
  const row = boosts.locator('[data-study-boost]').first();
  await expect(row.locator('[data-study-boost-progress]')).toHaveText(/^\d+ of \d+ in study$/);
  await row.getByRole('link').click();
  await expect(page).toHaveURL(/\/books\/fixture-book$/);

  await page.goto('/de/study');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no horizontal overflow').toBe(true);
  while ((await page.locator('[data-study-boost]').count()) > 0) {
    await page.locator('[data-study-boost-remove]').first().click();
    await expect(page).toHaveURL(/\/de\/study\?boost=removed/);
  }
  await expect(page.getByText('Boost removed.')).toBeVisible();
  await expect(page.locator('#study-boosts')).toHaveCount(0);

  // The Book's Boost is gone from its detail page too.
  await page.goto('/books/fixture-book');
  await expect(page.locator('#book-detail-boost [data-book-boost]')).toHaveCount(0);
});
