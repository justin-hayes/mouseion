import { expect, openBookSide, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Book page (doc/design/redesign/designs/Book.dc.html). The fixture
// Book has a current Library file, so the Reading feed lists it; the lemma-flag
// Book has none. The fixture Book's word summary counts gehen (Not yet
// introduced), Haus (Mature) and lesen (In study).
const detail = '/books/fixture-book';

function isCompact(projectName: string) {
  return projectName.includes('compact');
}

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('the title page offers the KOReader hint only for a Book the Reading feed lists', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const summary = page.locator('#book-detail-summary');
  await expect(summary.getByRole('heading', { level: 1, name: 'Der lange Weg nach Hause' })).toBeVisible();
  await expect(summary.locator('.status-pill')).toHaveText('Started');
  await expect(summary.locator('[data-book-language]')).toHaveText('German');
  const hint = summary.locator('[data-feed-hint="available"]');
  await expect(hint).toHaveText('Read it in KOReader; it arrives through the reading feed.');
  await expect(hint.getByRole('link', { name: 'reading feed' })).toHaveAttribute('href', '/devices#reading-feed');
  await expect(summary.getByRole('button', { name: 'Boost this Book' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: /open book/i })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /open book/i })).toHaveCount(0);

  await page.goto('/books/fixture-lemma-flag-book');
  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('[data-feed-hint]')).toHaveCount(0);
  await expect(page.locator('#book-detail-summary')).not.toContainText('KOReader');
  await expectNoPageOverflow(page, 'title page');
});

test('the breadcrumb returns to Reading, as the header back arrow on compact screens', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const breadcrumb = page.getByRole('navigation', { name: 'Breadcrumb' });
  let back = breadcrumb.getByRole('link', { name: 'Reading' });
  if (isCompact(test.info().project.name)) {
    // The shell's back link replaces the breadcrumb (see shell-mobile.spec.ts).
    await expect(breadcrumb).toBeHidden();
    back = page.getByRole('banner').getByRole('link', { name: 'Back to Reading' });
    expect((await back.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  } else {
    await expect(breadcrumb.locator('[aria-current="page"]')).toHaveText('Der lange Weg nach Hause');
  }
  await expect(back).toBeVisible();
  await expect(back).toHaveAttribute('href', /^\/reading/);
  await back.click();
  await expect(page).toHaveURL(/\/reading/);
});

test('the key figures show only real figures, with In study as the share not yet Mature', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const figures = page.getByRole('region', { name: 'Key figures' });
  await expect(figures.locator('[data-reading-position]')).toHaveText('No position yet');
  await expect(figures.locator('[data-comprehension-mature]')).toHaveText('97.4%');
  await expect(figures).toContainText('974 of 1,000 occurrences');
  await expect(figures.locator('[data-comprehension-in-study]')).toHaveText('0.0%');
  await expect(figures.locator('[data-comprehension-gap]')).toHaveText('16 more words to reach 99%');
  await expect(page.locator('body')).not.toContainText('with words in study');

  // A Book without analysis has no coverage figures rather than 0%.
  await page.goto('/books/fixture-lemma-flag-book');
  const bare = page.getByRole('region', { name: 'Key figures' });
  await expect(bare.locator('[data-comprehension-mature]')).toHaveCount(0);
  await expect(bare.locator('[data-reading-time-total]')).toHaveText('1 h 35 min');
  await expectNoPageOverflow(page, 'key figures');
});

test('Book detail offers no Remove control in More actions or the Analysis card', async ({ page }) => {
  await signIn(page);
  // The fixture Book has no recovery action, so Book detail renders no More
  // actions disclosure at all (doc/design/design-system.md).
  await page.goto(detail);
  const analysis = page.locator('#book-detail-analysis');
  await expect(analysis.getByRole('button', { name: 'Remove from Reading' })).toHaveCount(0);
  await expect(page.locator('#book-more-actions')).toHaveCount(0);

  // A Book with a recovery action keeps the disclosure, which still offers no
  // Remove control.
  await page.goto('/books/fixture-stale');
  const more = page.locator('#book-more-actions');
  await expect(more.getByRole('button', { name: 'Remove from Reading' })).toHaveCount(0);
  if (!isCompact(test.info().project.name)) {
    await expect(more).toBeHidden();
    return;
  }
  await expect(more.locator('summary')).toHaveText('More actions');
  await more.locator('summary').click();
  await expect(more.getByRole('button', { name: 'Remove from Reading' })).toHaveCount(0);
  await expectNoPageOverflow(page, 'More actions open');
});

// The side column's Linked documents and Analysis sit behind one native
// disclosure on compact screens (BookMobile.dc.html) and open on load for a Book
// that needs action. Wide screens show all three cards with no summary.
const sideDisclosure = '#book-side-more';

test('compact: Linked documents and Analysis sit in a closed disclosure and Reading time stays visible', async ({ page }) => {
  test.skip(!isCompact(test.info().project.name), 'the disclosure exists only on compact screens');
  await signIn(page);
  await page.goto(detail);
  const disclosure = page.locator(sideDisclosure);
  const summary = disclosure.locator('> summary');
  await expect(summary).toHaveText('Linked documents & analysis');
  expect((await summary.boundingBox())?.height).toBeGreaterThanOrEqual(44);
  await expect(disclosure).not.toHaveAttribute('open', '');
  await expect(page.locator('#book-detail-reading-time')).toBeVisible();
  await expect(disclosure.locator('#book-detail-reading-time')).toHaveCount(0);
  await expect(page.locator('#book-detail-documents')).toBeHidden();
  await expect(page.locator('#book-detail-analysis')).toBeHidden();

  // Keyboard: Enter opens it and Space closes it again.
  await summary.focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#book-detail-documents')).toBeVisible();
  await expect(page.locator('#book-detail-analysis')).toBeVisible();
  await expectNoPageOverflow(page, 'side disclosure open');
  await page.keyboard.press('Space');
  await expect(page.locator('#book-detail-analysis')).toBeHidden();
});

test('compact: the side disclosure works without JavaScript and is the last item on the page', async ({ browser, baseURL }) => {
  test.skip(!isCompact(test.info().project.name), 'the disclosure exists only on compact screens');
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, viewport: { width: 320, height: 667 } });
  const page = await context.newPage();
  try {
    await signIn(page);
    await page.goto(detail);
    await expect(page.locator('#book-detail-analysis')).toBeHidden();
    await page.locator(`${sideDisclosure} > summary`).focus();
    await page.keyboard.press('Enter');
    await expect(page.locator('#book-detail-analysis')).toBeVisible();
    await expectNoPageOverflow(page, '320px side disclosure');
    await page.keyboard.press('Space');
    await expect(page.locator('#book-detail-analysis')).toBeHidden();
    await page.keyboard.press('Enter');
    await expect(page.locator('#book-detail-analysis')).toBeVisible();
    const last = await page.locator('.book-page__side').evaluate(side => side.lastElementChild?.id);
    expect(last).toBe('book-side-more');
  } finally {
    await context.close();
  }
});

test('compact: a Book that needs action opens the disclosure with its recovery action visible', async ({ page }) => {
  test.skip(!isCompact(test.info().project.name), 'the disclosure exists only on compact screens');
  await signIn(page);
  await page.goto('/books/fixture-acquisition-failed');
  await expect(page.locator('#book-detail-summary [data-needs-action]')).toBeVisible();
  await expect(page.locator(sideDisclosure)).toHaveAttribute('open', '');
  await expect(page.locator('#book-detail-analysis .library-book__recovery')).toBeVisible();
  await expectNoPageOverflow(page, 'needs-action Book');
});

test('wide: all three side cards show with no disclosure summary', async ({ page }) => {
  test.skip(isCompact(test.info().project.name), 'wide screens only');
  await signIn(page);
  for (const path of [detail, '/books/fixture-acquisition-failed']) {
    await page.goto(path);
    await expect(page.locator(`${sideDisclosure} > summary`)).toBeHidden();
    await expect(page.locator('#book-detail-analysis')).toBeVisible();
    if (path === detail) {
      await expect(page.locator('#book-detail-reading-time')).toBeVisible();
      await expect(page.locator('#book-detail-documents')).toBeVisible();
    }
  }
});

test('the Book page keeps readable contrast in this colour scheme', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  await openBookSide(page);
  const samples = [
    page.locator('#book-detail-summary [data-feed-hint]'),
    page.locator('#book-detail-summary [data-book-language]'),
    page.locator('.book-figure__label').first(),
    page.locator('[data-comprehension-mature]'),
    page.locator('[data-comprehension-in-study]'),
    page.locator('.book-figure__sub').first(),
    page.locator('#book-detail-analysis .library-book__evidence'),
    page.locator('.book-words__lede').first(),
    page.locator('.book-words__lede').last(),
    page.locator('.book-day__date').first(),
    page.locator('.book-document__meta').first(),
  ];
  for (const sample of samples) {
    await sample.scrollIntoViewIfNeeded();
    await expect(sample).toBeVisible();
    expect(await sample.evaluate(renderedTextContrast), await sample.evaluate(element => element.outerHTML.slice(0, 80))).toBeGreaterThanOrEqual(4.5);
  }
  const pill = page.locator('#book-detail-summary .status-pill');
  expect(await pill.evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
  const preview = page.locator('.book-words__preview-row').first();
  await expect(preview).toBeVisible();
  expect(await preview.locator('.book-words__preview-count').evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
  expect(await preview.locator('.vocabulary-lemma-link').evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
  expect(await page.locator('.book-words__state-counts a').first().evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);

  await page.goto('/books/fixture-lemma-flag-book');
  for (const sample of [page.locator('.book-quote__meta').first(), page.locator('.book-quote__text mark').first(), page.locator('.book-progress__total')]) {
    await sample.scrollIntoViewIfNeeded();
    expect(await sample.evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
  }
});

test('Technical details keep codes and UTC behind a closed disclosure', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  await openBookSide(page);
  const analysis = page.locator('#book-detail-analysis');
  await expect(analysis.getByRole('heading', { name: 'Analysis', exact: true })).toBeVisible();
  const technical = analysis.locator('details.book-analysis__technical');
  await expect(technical).not.toHaveAttribute('open', '');
  await expect(technical.locator('dl')).toBeHidden();
  await technical.locator('summary').click();
  await expect(technical.locator('dl')).toBeVisible();
  await expect(technical.locator('dt').first()).toBeVisible();
});
