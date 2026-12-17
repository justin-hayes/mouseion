import { expect, Page, signIn, test } from '../support/test';

// The fixture server links one Document to the lemma-flag Book and gives it 22
// Highlights from a Device named Fixture Boox, none found in the Book's text, so by time, 20 to a page.
const detail = '/books/fixture-lemma-flag-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail lists the Book Highlights as quotations, the unresolved ones by time', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-highlights');
  await expect(section.getByRole('heading', { name: 'Highlights', exact: true })).toBeVisible();
  const items = section.locator('li[data-highlight]');
  await expect(items).toHaveCount(20);

  // The first passage has a note, a chapter, the Device and the date.
  const first = items.first();
  await expect(first.locator('blockquote')).toHaveText('Habe nun, ach! Philosophie 00');
  await expect(first).toContainText('Note: Der berühmte Anfang');
  await expect(first.locator('[data-highlight-chapter]')).toHaveText('Nacht');
  await expect(first).toContainText('Fixture Boox');
  await expect(first.locator('time')).toBeVisible();

  // One passage has no chapter, and one is a long unbroken run that must wrap.
  await expect(items.nth(1).locator('[data-highlight-chapter]')).toHaveCount(0);
  await expect(items.nth(2).locator('blockquote')).toContainText('Donaudampfschifffahrt'.repeat(20));
  await expectNoPageOverflow(page, 'Highlights fit the viewport');
});

test('Book detail pages the Highlights in place', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  await page.locator('#book-detail-highlights').getByRole('link', { name: 'Next' }).click();

  await expect(page).toHaveURL(/\?highlights=2$/);
  await expect(page.locator('#book-detail-highlights-heading')).toBeFocused();
  await expect(page.locator('#book-detail-lookups').getByRole('link', { name: 'Next' })).toHaveAttribute('href', /\?lookups=2&highlights=2#book-detail-lookups$/);
  const items = page.locator('#book-detail-highlights li[data-highlight]');
  await expect(items).toHaveCount(2);
  await expect(items.first().locator('blockquote')).toHaveText('Habe nun, ach! Philosophie 20');
  await expect(page.locator('#book-detail-highlights').getByRole('link', { name: 'Previous' })).toBeVisible();
  await expectNoPageOverflow(page, 'the second page fits the viewport');
});

test('an unresolved Highlight says why it was not found in the Book text', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const items = page.locator('#book-detail-highlights li[data-highlight]');
  await expect(items.nth(3).locator('[data-highlight-unresolved]')).toHaveText("Not found in the Book's text");
  await expect(items.nth(4).locator('[data-highlight-unresolved]')).toHaveText('Text edited on the device');
  await expect(items.nth(5).locator('[data-highlight-unresolved]')).toHaveText("Matches more than once in the Book's text");
  // Not tried yet; the first one is found, so it has no reason.
  await expect(items.first().locator('[data-highlight-unresolved]')).toHaveCount(0);
  await expect(items.nth(1).locator('[data-highlight-unresolved]')).toHaveText("Waiting to be matched to the Book's text");
  await expectNoPageOverflow(page, 'the reasons fit the viewport');
});

test('a Highlight of a Previously read Book without text says the Book needs its text', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-read-history');

  const items = page.locator('#book-detail-highlights li[data-highlight]');
  await expect(items).toHaveCount(1);
  await expect(items.first().locator('blockquote')).toHaveText('ein langer Sommer');
  await expect(items.first().locator('[data-highlight-unresolved]')).toHaveText("Needs the Book's text: add it to To Read");
  await expectNoPageOverflow(page, 'the unresolved Highlight fits the viewport');
});
