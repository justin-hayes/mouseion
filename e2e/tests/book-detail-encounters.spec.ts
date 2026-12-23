import { expect, Page, signIn, test } from '../support/test';

const detail = '/books/fixture-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail summary shows no looked up or met marks in the preview', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const words = page.locator('#vocabulary-workflow');
  await expect(words).toBeVisible();
  await expect(words.locator('[data-book-word-preview]')).toHaveCount(1);
  await expect(words.locator('[data-looked-up]')).toHaveCount(0);
  await expect(words.locator('[data-met]')).toHaveCount(0);
  await expectNoPageOverflow(page, 'the summary preview fits the viewport');
});
