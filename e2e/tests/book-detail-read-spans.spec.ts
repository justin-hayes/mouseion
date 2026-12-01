import { expect, Page, signIn, test } from '../support/test';

// The fixture server links a Document to the lemma-flag Book and gives it twelve
// Read spans its current analysis cannot place: eight from another file and four
// placed only to their unit. A thirteenth span is still waiting for placement and
// is not counted.
const detail = '/books/fixture-lemma-flag-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail explains the Read spans it could not place', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-read-spans');
  await expect(section.getByRole('heading', { name: 'Read spans', exact: true })).toBeVisible();
  await expect(section.locator('[data-read-spans-unplaced]')).toHaveText(
    "12 reading stretches couldn't be placed: another file (8), position too coarse (4)",
  );
  await expectNoPageOverflow(page, 'Read spans fit the viewport');
});

test('a Book with no unplaced Read spans shows no Read spans line', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-read-spans')).toHaveCount(0);
});
