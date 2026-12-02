import { expect, Page, signIn, test } from '../support/test';

// The fixture server gives the lemma-flag Book three selected units and a total:
// Kapitel Eins was read whole, Kapitel Zwei in part and Kapitel Drei not at all.
// The second Book seeded with no reading shows no section.
const detail = '/books/fixture-lemma-flag-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail shows what the learner read', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-reading-share');
  await expect(section.getByRole('heading', { name: "What you've read", exact: true })).toBeVisible();
  await expect(section.locator('[data-reading-share-total]')).toHaveText('58%');

  const units = section.locator('[data-reading-share-unit]');
  await expect(units).toHaveCount(3);
  await expect(units.nth(0).locator('[data-reading-share-unit-title]')).toHaveText('Kapitel Eins');
  await expect(units.nth(0).locator('[data-reading-share-unit-share]')).toHaveText('100%');
  await expect(units.nth(1).locator('[data-reading-share-unit-title]')).toHaveText('Kapitel Zwei');
  await expect(units.nth(1).locator('[data-reading-share-unit-share]')).toHaveText('75%');
  await expect(units.nth(2).locator('[data-reading-share-unit-title]')).toHaveText('Kapitel Drei');
  await expect(units.nth(2).locator('[data-reading-share-unit-share]')).toHaveText('0%');
  await expect(units.nth(2)).toContainText('not read');
  await expectNoPageOverflow(page, "What you've read fits the viewport");
});

test('a Book with nothing read shows no What you have read section', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-reading-share')).toHaveCount(0);
});
