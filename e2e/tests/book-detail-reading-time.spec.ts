import { expect, Page, signIn, test } from '../support/test';

// The fixture server links a Document to the lemma-flag Book and gives it three
// Page visits of 50, 30 and 15 minutes: 1 h 35 min of Reading time. The first
// starts at 04:30 Berlin time on 1 March, so it counts for 28 February; the
// others are on 2 March.
const detail = '/books/fixture-lemma-flag-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail shows the Book Reading time as hours and minutes', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-reading-time');
  await expect(section.getByRole('heading', { name: 'Reading time', exact: true })).toBeVisible();
  // The total is a key figure.
  const figures = page.getByRole('region', { name: 'Key figures' });
  await expect(figures.locator('time[data-reading-time-total]')).toHaveText('1 h 35 min');
  await expect(figures.locator('time[data-reading-time-total]')).toHaveAttribute('datetime', 'PT1H35M0S');
  await expectNoPageOverflow(page, 'Reading time fits the viewport');
});

test('Book detail lists the Book Reading days, newest first', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-reading-time');
  await expect(page.getByRole('region', { name: 'Key figures' }).locator('[data-reading-days-count]')).toHaveText('2');
  await expect(section.locator('time[data-reading-days-last]')).toHaveAttribute('datetime', '2026-03-02');
  await expect(section.locator('time[data-reading-days-last]')).toHaveText('March 2, 2026');
  const days = section.locator('[data-reading-day]');
  await expect(days).toHaveCount(2);
  await expect(days.nth(0).locator('time').first()).toHaveAttribute('datetime', '2026-03-02');
  await expect(days.nth(0).locator('[data-reading-day-total]')).toHaveText('45 min');
  await expect(days.nth(1).locator('time').first()).toHaveAttribute('datetime', '2026-02-28');
  await expect(days.nth(1).locator('[data-reading-day-total]')).toHaveText('50 min');
  await expect(section.getByRole('navigation', { name: 'Reading day pages' })).toHaveCount(0);
  await expectNoPageOverflow(page, 'Reading days fit the viewport');
});

test('a Book without Page visits shows no Reading time section', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-failed');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-reading-time')).toHaveCount(0);
});
