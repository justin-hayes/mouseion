import { expect, signIn, test } from '../support/test';

// The fixture server links a Device position to a Previously read Book that has
// no text, so Book detail says how to get chapter positions.
test('a Previously read Book with a Device position and no text says it needs its text', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-read-history');

  await expect(page.locator('#reading-position [data-reading-position]')).toContainText('64%');
  const hint = page.locator('#reading-position [data-needs-book-text]');
  await expect(hint).toHaveText("Needs the Book's text: add it to To Read.");
  // The hint adds no link and fits every layout, compact included.
  await expect(hint.locator('a')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('a Book with a chapter shows no hint', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-route-match');
  await expect(page.locator('#reading-position [data-reading-chapter]')).toBeVisible();
  await expect(page.locator('[data-needs-book-text]')).toHaveCount(0);
});
