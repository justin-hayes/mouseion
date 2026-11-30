import { expect, signIn, test } from '../support/test';

// The fixture server resolves the lemma-flag Book's first Highlight to the
// sentence "Das Haus sieht gut aus." over "Haus sieht".
const detail = '/books/fixture-lemma-flag-book';

test('a resolved Highlight is studied from Book detail and returns to it', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const items = page.locator('#book-detail-highlights li[data-highlight]');
  await expect(items.locator('[data-highlight-study]')).toHaveCount(1);
  await items.first().getByRole('link', { name: 'Study this sentence' }).click();

  await expect(page).toHaveURL(/\/de\/corpus\/concordance\/sentence\?/);
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(page.locator('#sentence-study-text-alternative')).toContainText('Haus');
  await page.getByRole('link', { name: 'Return to Highlights' }).click();

  await expect(page).toHaveURL(/\/books\/fixture-lemma-flag-book#book-detail-highlights$/);
});
