import { expect, Page, signIn, test } from '../support/test';

// The fixture server links a Document to the lemma-flag Book and gives it three
// Page visits of 50, 30 and 15 minutes: 1 h 35 min of Reading time.
const detail = '/books/fixture-lemma-flag-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail shows the Book Reading time as hours and minutes', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-reading-time');
  await expect(section.getByRole('heading', { name: 'Reading time', exact: true })).toBeVisible();
  await expect(section.locator('time[data-reading-time-total]')).toHaveText('1 h 35 min');
  await expect(section.locator('time[data-reading-time-total]')).toHaveAttribute('datetime', 'PT1H35M0S');
  await expectNoPageOverflow(page, 'Reading time fits the viewport');
});

test('a Book without Page visits shows no Reading time section', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-reading-time')).toHaveCount(0);
});
