import { expect, signIn, test } from '../support/test';

// The fixture server links a Document to the lemma-flag Book with Page visits
// from a Device named Fixture Boox, so the Book's Reading position comes from
// those statistics: 1% of the Book, from the last visit of 2 March.
const detail = '/books/fixture-lemma-flag-book';

test('Book detail says a Reading position came from a Device statistics', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const position = page.locator('[data-reading-position]').first();
  await expect(position).toHaveAttribute('data-reading-position', '1');
  await expect(position).toContainText('from Fixture Boox statistics,');
  await expect(position).not.toContainText('entered');
});
