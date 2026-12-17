import { expect, expectSteady, Page, pagerTop, signIn, test } from '../support/test';

// The fixture server links one Document to the lemma-flag Book and gives it 23
// Lookups from a Device named Fixture Boox, newest first, 20 to a page; one
// names no word and is left out, so 22 are listed. The oldest is a word below
// the Study frequency floor.
const detail = '/books/fixture-lemma-flag-book';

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

  // The newest has no selection, so its word is marked in the passage and heads the card.
  const newest = items.first();
  await expect(newest.locator('mark')).toHaveText('Gelehrte');
  await expect(newest.locator('[data-lookup-word]')).toHaveText('Gelehrte');
  await expect(newest).toContainText('Fixture Boox');
  await expect(newest.locator('time')).toBeVisible();
  await expect(newest).toContainText('und bin so klug als wie zuvor.');

  // The others mark the selection and are headed by the word looked up.
  const second = items.nth(1);
  await expect(second.locator('mark')).toHaveText('Wörter01');
  await expect(second.locator('[data-lookup-word]')).toHaveText('Wort01');

  // An unbroken run of context wraps inside the list instead of scrolling the page.
  await expect(second).toContainText('Donaudampfschifffahrt'.repeat(20));
  await expectNoPageOverflow(page, 'Lookups fit the viewport');
});

test('Book detail shows a resolved Lookup as its word and sentence, and an unresolved one with its reason', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const items = page.locator('#book-detail-lookups li[data-lookup]');

  // Resolved to a word: the sentence with the surface emphasised, and the word linked as the word list links it.
  const resolved = items.nth(2);
  await expect(resolved.locator('[data-lookup-sentence] mark')).toHaveText('Theologie');
  await expect(resolved).toContainText('durchaus studiert, mit heißem Bemühn und bin so klug als wie zuvor.');
  const word = resolved.locator('[data-lookup-resolved-word] a');
  await expect(word).toHaveText('Theologie');
  await expect(word).toHaveAttribute('href', /\/de\/corpus\/concordance\?.*term=theologie/);

  // Resolved to an occurrence that names no word: it is not listed at all.
  await expect(items.filter({ hasText: 'Wittenberg' })).toHaveCount(0);

  // Unresolved: the raw strings stay, with the reason.
  const notFound = items.nth(3);
  await expect(notFound.locator('mark')).toHaveText('Wörter04');
  await expect(notFound.locator('[data-lookup-unresolved]')).toHaveText("Not found in the Book's text");
  // Tried before the Book had text: it has text now, so it waits for the analysis.
  await expect(items.nth(4).locator('[data-lookup-unresolved]')).toHaveText("Waiting for the Book's analysis");

  // A Lookup not tried yet shows only its raw strings.
  await expect(items.nth(5).locator('[data-lookup-unresolved]')).toHaveCount(0);
  await expectNoPageOverflow(page, 'resolved Lookups fit the viewport');
});

test('a Lookup of a Previously read Book without text says the Book needs its text', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-read-history');

  const items = page.locator('#book-detail-lookups li[data-lookup]');
  await expect(items).toHaveCount(1);
  await expect(items.first().locator('mark')).toHaveText('Sommer');
  await expect(items.first().locator('[data-lookup-unresolved]')).toHaveText("Needs the Book's text: add it to To Read");
  await expectNoPageOverflow(page, 'the unresolved Lookup fits the viewport');
});

test('Book detail pages the Lookups in place without moving the pager', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const highlights = page.locator('#book-detail-highlights');
  await highlights.evaluate((element) => element.setAttribute('data-stable', 'yes'));
  const highlightsNext = highlights.getByRole('link', { name: 'Next' });

  const section = page.locator('#book-detail-lookups');
  await expect(section.getByRole('link', { name: 'Previous' })).toHaveCount(0);
  const next = section.getByRole('link', { name: 'Next' });
  await next.scrollIntoViewIfNeeded();
  const before = await pagerTop(page, 'Lookup pages');
  await next.click();

  await expect(page).toHaveURL(/\?lookups=2$/);
  const items = page.locator('#book-detail-lookups li[data-lookup]');
  await expect(items).toHaveCount(2);
  await expect(items.last().locator('mark')).toHaveText('Ablaßhändler');
  await expect(page.locator('#book-detail-lookups').getByRole('link', { name: 'Next' })).toHaveCount(0);
  await expect(page.locator('#book-detail-lookups-heading')).toBeFocused();
  await expectSteady(page, 'Lookup pages', before);
  // Only the Lookups were swapped, and the Highlights pager now keeps their page.
  await expect(highlights).toHaveAttribute('data-stable', 'yes');
  await expect(highlightsNext).toHaveAttribute('href', `${detail}?highlights=2&lookups=2#book-detail-highlights`);
  await expect(highlightsNext).toHaveAttribute('hx-get', `${detail}?highlights=2&lookups=2`);

  await page.locator('#book-detail-lookups').getByRole('link', { name: 'Previous' }).click();
  await expect(page.locator('#book-detail-lookups li[data-lookup]')).toHaveCount(20);
  await expect(page).toHaveURL(new RegExp(`${detail}$`));
  await expect(highlightsNext).toHaveAttribute('href', `${detail}?highlights=2#book-detail-highlights`);
  await expectNoPageOverflow(page, 'the pager fits the viewport');
});

test('Book detail pages the Lookups without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const page = await context.newPage();
  try {
    await signIn(page);
    await page.goto(detail);
    await page.locator('#book-detail-lookups').getByRole('link', { name: 'Next' }).click();
    await expect(page).toHaveURL(/\?lookups=2#book-detail-lookups$/);
    await expect(page.locator('#book-detail-lookups li[data-lookup]')).toHaveCount(2);
  } finally {
    await context.close();
  }
});

test('a Lookup of a word too rare to study says so, and a common word does not', async ({ page }) => {
  await signIn(page);
  await page.goto(detail + '?lookups=2');
  const rare = page.locator('#book-detail-lookups li[data-lookup]').last();
  const badge = rare.locator('[data-lookup-too-rare]');
  await expect(badge).toHaveText('Too rare to study');
  await expect(badge).toHaveAttribute('title', 'Used less than about once per million words of German');
  await page.emulateMedia({ forcedColors: 'active' });
  await expect(badge).toBeVisible();
  await expect(badge.locator('.status-badge__shape')).toBeVisible();

  // The common resolved word on the first page shows no badge.
  await page.goto(detail);
  const common = page.locator('#book-detail-lookups li[data-lookup]').nth(2);
  await expect(common.locator('mark')).toHaveText('Theologie');
  await expect(common.locator('[data-lookup-too-rare]')).toHaveCount(0);
  await expectNoPageOverflow(page, 'the badges fit the viewport');
});

test('a Book without Lookups shows no Lookups section', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-lookups')).toHaveCount(0);
});
