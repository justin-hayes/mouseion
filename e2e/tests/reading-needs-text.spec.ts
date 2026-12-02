import { expect, signIn, test } from '../support/test';

// The fixture server links a Device position to a Previously read Book that has
// no text. The retired hint no longer tells the learner to move the Book to To
// Read; Book detail reports the Book through its ordinary status instead.
test('a Previously read Book with a Device position and no text shows no needs-text hint', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-read-history');

  await expect(page.locator('#reading-position [data-reading-position]')).toContainText('64%');
  await expect(page.locator('#reading-position [data-needs-book-text]')).toHaveCount(0);
  // The ordinary Book status is what remains: the Analysis section reports its evidence.
  await expect(page.locator('#book-detail-analysis .library-book__evidence')).toContainText('Finished');
  // The retired hint added no link and fits every layout, compact included.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('a Book that needs action shows its ordinary analysis status', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-acquisition-failed');
  await expect(page.locator('#book-detail-summary [data-needs-action]')).toContainText('Acquisition failed.');
  await expect(page.locator('[data-needs-book-text]')).toHaveCount(0);
});
