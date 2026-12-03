import { expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The shared Empty state (doc/design/redesign/designs/EmptyStates.dc.html) on
// the pages that keep their Books: a filter with no results, a search that
// matches nothing, a word list or a documents tab with nothing to show. The
// fixture server has no Book needing action (MOUSEION_FIXTURE_NOTHING_NEEDS_ACTION).
const contrast = (element: Locator) => element.evaluate(renderedTextContrast);

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

async function expectEmptyState(page: Page, scope: Locator, sentence: string | RegExp) {
  const state = scope.locator('.empty-state').first();
  await expect(state).toBeVisible();
  await expect(state).toContainText(sentence);
  await expect(state).toHaveCSS('border-top-style', 'dashed');
  expect(await contrast(state.locator('p'))).toBeGreaterThanOrEqual(4.5);
  await expectNoPageOverflow(page);
  return state;
}

test('Reading with no Book needing action says so and shows all books', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/reading?filter=needs-action');
  const results = page.locator('#library-results');
  const state = await expectEmptyState(page, results, 'Everything in Reading is up to date. Show all books to see your whole shelf.');
  await expect(state.getByRole('heading', { level: 2, name: 'No books need action' })).toBeVisible();
  expect(await contrast(state.locator('h2'))).toBeGreaterThanOrEqual(4.5);
  const action = state.getByRole('link', { name: 'Show all books' });
  expect((await action.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  expect(await contrast(action)).toBeGreaterThanOrEqual(4.5);
  await action.click();
  await expect(page).toHaveURL(/\/de\/reading$/);
  await expect(page.locator('.library-section').first()).toBeVisible();
  await expect(page.locator('#library-results .empty-state')).toHaveCount(0);
});

test('a Catalog search with no match offers to clear it', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs?language=la&q=zzzzzz');
  const state = await expectEmptyState(page, page.locator('#catalog-results'), /No entry in the Catalog matches/);
  await expect(state.getByRole('heading', { level: 2, name: 'No matches' })).toBeVisible();
  const clear = state.getByRole('link', { name: 'Clear search' });
  expect((await clear.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await clear.click();
  await expect(page).not.toHaveURL(/q=zzzzzz/);
});

test('a Book word list with no match offers to widen the filter', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book?q=zzzz');
  const words = page.locator('#vocabulary-workflow');
  const state = await expectEmptyState(page, words, 'No words in this Book match this canonical-lemma prefix.');
  const clear = state.getByRole('link', { name: 'Clear prefix' });
  expect((await clear.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await clear.click();
  await expect(page).not.toHaveURL(/q=zzzz/);
});

test('an empty documents tab says so in the shared pattern', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices?documents=several');
  await expectEmptyState(page, page.locator('#documents'), 'No document matches several of your Books.');
});
