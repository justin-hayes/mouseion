import { expect, Page, signIn, test } from '../support/test';

// The fixture Book's word list marks the words the seeded reading gave: Haus
// was met twice and lesen five times, while gehen was not met at all.
const detail = '/books/fixture-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail marks the words the learner met while reading the Book', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const table = page.getByRole('table', { name: 'Words by Study state' });
  await expect(table).toBeVisible();
  await expect(table.locator('[data-met]')).toHaveText(['met 2×', 'met 5×']);
  await expect(table.getByRole('row').filter({ hasText: 'haus' }).locator('[data-met]')).toHaveText('met 2×');
  await expect(table.getByRole('row').filter({ hasText: 'lesen' }).locator('[data-met]')).toHaveText('met 5×');
  await expect(table.getByRole('row').filter({ hasText: 'gehen' }).locator('[data-met]')).toHaveCount(0);
  await expectNoPageOverflow(page, 'the met marks fit the viewport');
});
