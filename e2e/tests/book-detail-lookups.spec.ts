import { expect, Page, test } from '../support/test';

// The fixture server links one Document to the lemma-flag Book and gives it 22
// Lookups from a Device named Fixture Boox, newest first, 20 to a page.
const detail = '/books/fixture-lemma-flag-book';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail lists the Book Lookups newest first with the text emphasised in its context', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-lookups');
  await expect(section.getByRole('heading', { name: 'Lookups', exact: true })).toBeVisible();
  const items = section.locator('li[data-lookup]');
  await expect(items).toHaveCount(20);

  // The newest has no selection, so its word is emphasised and not repeated.
  const newest = items.first();
  await expect(newest.locator('strong')).toHaveText('Gelehrte');
  await expect(newest.locator('[data-lookup-word]')).toHaveCount(0);
  await expect(newest).toContainText('Fixture Boox');
  await expect(newest.locator('time')).toBeVisible();
  await expect(newest).toContainText('und bin so klug als wie zuvor.');

  // The others emphasise the selection and show the word it differs from.
  const second = items.nth(1);
  await expect(second.locator('strong')).toHaveText('Wörter01');
  await expect(second.locator('[data-lookup-word]')).toHaveText('Word: Wort01');

  await expectNoPageOverflow(page, 'Lookups fit the viewport');
});

test('Book detail pages the Lookups', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#book-detail-lookups');
  await expect(section.getByRole('link', { name: 'Previous' })).toHaveCount(0);
  await section.getByRole('link', { name: 'Next' }).click();

  await expect(page).toHaveURL(/\?lookups=2#book-detail-lookups$/);
  const items = page.locator('#book-detail-lookups li[data-lookup]');
  await expect(items).toHaveCount(2);
  await expect(items.last().locator('strong')).toHaveText('Wörter21');
  await expect(page.locator('#book-detail-lookups').getByRole('link', { name: 'Next' })).toHaveCount(0);

  await page.locator('#book-detail-lookups').getByRole('link', { name: 'Previous' }).click();
  await expect(page.locator('#book-detail-lookups li[data-lookup]')).toHaveCount(20);
  await expectNoPageOverflow(page, 'the pager fits the viewport');
});

test('a Book without Lookups shows no Lookups section', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-lookups')).toHaveCount(0);
});
