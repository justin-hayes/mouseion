import { expect, Page, test } from '../support/test';

const detail = '/books/fixture-book';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test('boosts a Book from Book detail, lists its progress and refuses when nothing is left', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const boost = page.locator('#book-detail-boost');
  await expect(boost.getByRole('button', { name: 'Boost this Book' })).toHaveAccessibleDescription("Study this Book's most frequent words that are not in study yet first.");
  await expect(boost.locator('[data-book-boost]')).toHaveCount(0);

  // Boosting takes no confirmation: the page returns with how many words.
  await boost.getByRole('button', { name: 'Boost this Book' }).click();
  await expect(page).toHaveURL(/\/books\/fixture-book\?message=/);
  await expect(page.getByText(/Boosted \d+ words?\./)).toBeVisible();
  await expect(boost.locator('[data-book-boost]')).toHaveCount(1);
  await expect(boost.locator('[data-book-boost]')).toHaveText(/^0 of \d+$/);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no horizontal overflow').toBe(true);

  // The Book's words are all on that Boost, so boosting again is refused.
  await boost.getByRole('button', { name: 'Boost this Book' }).click();
  await expect(page).toHaveURL(/\/books\/fixture-book\?error=/);
  await expect(page.getByText('Every word of this Book is already in study.')).toBeVisible();
  await expect(boost.locator('[data-book-boost]')).toHaveCount(1);
});
