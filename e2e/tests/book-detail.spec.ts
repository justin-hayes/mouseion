import { expect, openBookSide, Page, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const detail = '/books/fixture-book';

type Scenario = '' | 'no-analysis' | 'no-vocabulary' | 'counts-updating' | 'counts-unavailable' | 'accounted';

async function setScenario(page: Page, baseURL: string | undefined, scenario: Scenario) {
  const response = await page.request.post(new URL('/fixture/vocabulary-browse-scenario', baseURL).href, { form: { scenario } });
  expect(response.status(), `set Browse scenario ${scenario || 'default'}`).toBe(204);
}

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

test.afterEach(async ({ page, baseURL }) => {
  await setScenario(page, baseURL, '');
});

test('Book detail hosts its actions and summarises its words, and a preview word returns to Vocabulary', async ({ page }) => {
  const dark = test.info().project.name.endsWith('dark');
  await signIn(page);
  await page.goto('/reading');
  await page.locator('.library-book').filter({ hasText: 'Der lange Weg nach Hause' }).getByRole('link', { name: 'Der lange Weg nach Hause' }).click();
  await expect(page).toHaveURL(/\/books\/fixture-book$/);
  expect(await page.evaluate(() => matchMedia('(prefers-color-scheme: dark)').matches)).toBe(dark);

  const summary = page.locator('#book-detail-summary');
  await expect(summary.getByRole('heading', { level: 1, name: 'Der lange Weg nach Hause' })).toBeVisible();
  await expect(summary.locator('[data-book-language]')).toHaveAttribute('data-book-language', 'de');
  // On compact screens the header's back link replaces the breadcrumb.
  const back = page.viewportSize()!.width < 768
    ? page.getByRole('banner').getByRole('link', { name: 'Back to Reading' })
    : page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Reading' });
  await expect(back).toBeVisible();
  await openBookSide(page);
  await expect(page.locator('#book-detail-analysis').getByRole('heading', { name: 'Analysis', exact: true })).toBeVisible();

  const words = page.locator('#vocabulary-workflow');
  await expect(words.getByRole('heading', { name: 'Words in this book', exact: true })).toBeVisible();
  await expect(words.locator('[data-lemma-count]')).toHaveText('3 lemmas');
  await expect(words.locator('form'), 'the summary has no forms').toHaveCount(0);
  await expect(words.locator('[data-book-word-select]')).toHaveCount(0);
  await expect(words.locator('[data-study-state]')).toHaveCount(0);
  await expect(words.locator('[data-looked-up]')).toHaveCount(0);
  await expect(words.locator('[data-met]')).toHaveCount(0);

  await expect(words.getByRole('heading', { name: 'Most frequent, not yet introduced', exact: true })).toBeVisible();
  const preview = words.locator('[data-book-word-preview]');
  await expect(preview).toHaveCount(1);
  await expect(preview).toContainText('gehen');
  await expect(preview.locator('.book-word__pos-chip')).toHaveText('VERB');
  await expect(preview).toContainText('3× in this book');

  await preview.getByRole('link', { name: 'gehen', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/concordance\?/);
  const backToVocabulary = page.getByRole('link', { name: 'Back to Vocabulary' });
  await expect(backToVocabulary).toBeVisible();
  await backToVocabulary.click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?.*book=fixture-book.*state=not-introduced/);
  await expect(page.locator('#vocabulary-results-heading')).toHaveText('1 word · Page 1 of 1 · Not yet introduced');
  await expect(page.getByRole('row').filter({ hasText: 'gehen' })).toBeFocused();
});

test('Book detail shows word counts by Study state and opens a count in Vocabulary', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto(detail);
  const words = page.locator('#vocabulary-workflow');
  await expect(words.locator('[data-lemma-count]')).toHaveText('3 lemmas');
  const counts = words.getByRole('list', { name: 'Words by Study state' });
  await expect(counts.getByRole('link', { name: 'Not yet introduced, 1 word', exact: true })).toHaveAttribute(
    'href',
    '/de/corpus/vocabulary?book=fixture-book&state=not-introduced',
  );
  await expect(counts.getByRole('link', { name: 'In study, 1 word', exact: true })).toHaveAttribute(
    'href',
    '/de/corpus/vocabulary?book=fixture-book&state=in-study',
  );
  const mature = counts.getByRole('link', { name: 'Mature, 1 word', exact: true });
  await expect(mature).toHaveAttribute('href', '/de/corpus/vocabulary?book=fixture-book&state=mature');
  await expect(counts.getByText('Marked known, 0 words', { exact: true })).toBeVisible();
  await expect(counts.getByText('Discarded, 0 words', { exact: true })).toBeVisible();
  await expect(counts.getByRole('link', { name: /^Marked known,/ })).toHaveCount(0);
  await expect(counts.getByRole('link', { name: /^Discarded,/ })).toHaveCount(0);
  await expect(words.getByRole('link', { name: 'Browse all words', exact: true })).toHaveAttribute('href', '/de/corpus/vocabulary?book=fixture-book');
  await expect(words.getByRole('link', { name: 'Coming up', exact: true })).toHaveAttribute('href', '/de/corpus/vocabulary?book=fixture-book&upcoming=1');
  await expect(words.locator('[data-book-word-preview]')).toHaveCount(1);
  await expectNoPageOverflow(page, 'Book detail word summary at 320px');

  await mature.click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&state=mature$/);
  await expect(page.locator('#vocabulary-results-heading')).toContainText('1 word · Page 1 of 1 · Mature');
  await expect(page.getByRole('row').filter({ hasText: 'Haus' })).toBeVisible();
});

test('Old Book word-list links open Vocabulary and retired Reading links still lead to the Book', async ({ page }) => {
  await signIn(page);
  await page.goto(`${detail}?state=mature&page=2&rev=old&row=NOUN%3Ahaus`);
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&state=mature$/);
  await expect(page.locator('#vocabulary-results-heading')).toContainText('1 word · Page 1 of 1 · Mature');
  await expect(page.getByRole('row').filter({ hasText: 'Haus' })).toBeVisible();

  await page.goto(`${detail}?q=ha&upcoming=1&page=2`);
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&q=ha&upcoming=1$/);

  await page.goto('/reading?reading=fixture-book&q=gehen&all=1&snapshot=stale-snapshot&page=1');
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&q=gehen$/);

  for (const address of ['/reading?page=1', '/reading?q=ha&all=1&row=NOUN%3Ahaus', '/reading']) {
    await page.goto(address);
    await expect(page, address).toHaveURL(/\/reading(\?.*)?$/);
    await expect(page.locator('#vocabulary-workflow'), address).toHaveCount(0);
  }
  const missing = await page.goto('/books/no-such-book');
  expect(missing?.status()).toBe(404);
  const missingFiltered = await page.goto('/books/no-such-book?state=mature');
  expect(missingFiltered?.status()).toBe(404);
});

test('Book detail summary works without JavaScript', async ({ browser, baseURL }) => {
  const noScriptContext = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const noScriptPage = await noScriptContext.newPage();
  try {
    await signIn(noScriptPage);
    await noScriptPage.goto(detail);
    const words = noScriptPage.locator('#vocabulary-workflow');
    await expect(words.locator('[data-lemma-count]')).toHaveText('3 lemmas');
    await expect(words.getByRole('heading', { name: 'Most frequent, not yet introduced', exact: true })).toBeVisible();
    await expect(words.locator('[data-book-word-preview]')).toContainText('gehen');
    await expect(words.locator('form')).toHaveCount(0);

    await words.getByRole('link', { name: 'Not yet introduced, 1 word', exact: true }).click();
    await expect(noScriptPage).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&state=not-introduced$/);
    await expect(noScriptPage.locator('#vocabulary-results-heading')).toHaveText('1 word · Page 1 of 1 · Not yet introduced');
    await expect(noScriptPage.getByRole('row').filter({ hasText: 'gehen' })).toBeVisible();

    await noScriptPage.goto(detail);
    await noScriptPage.locator('[data-book-word-preview]').getByRole('link', { name: 'gehen', exact: true }).click();
    await expect(noScriptPage).toHaveURL(/\/de\/corpus\/concordance\?/);
    await noScriptPage.getByRole('link', { name: 'Back to Vocabulary' }).click();
    await expect(noScriptPage).toHaveURL(/\/de\/corpus\/vocabulary\?.*book=fixture-book.*state=not-introduced/);
    await expect(noScriptPage.getByRole('row').filter({ hasText: 'gehen' })).toBeFocused();

    // An old filtered Book-detail address redirects to Vocabulary without JavaScript.
    await noScriptPage.goto(`${detail}?state=mature&page=2&rev=old&row=NOUN%3Ahaus`);
    await expect(noScriptPage).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&state=mature$/);
    await expect(noScriptPage.locator('#vocabulary-results-heading')).toContainText('1 word · Page 1 of 1 · Mature');
    await expect(noScriptPage.getByRole('row').filter({ hasText: 'Haus' })).toBeVisible();

    // Browse all words opens the Book's Vocabulary list without JavaScript.
    await noScriptPage.goto(detail);
    await noScriptPage.getByRole('link', { name: 'Browse all words', exact: true }).click();
    await expect(noScriptPage).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book$/);
    await expect(noScriptPage.locator('#vocabulary-results-heading')).toHaveText('3 words · Page 1 of 1');
    await expect(noScriptPage.getByRole('row').filter({ hasText: 'gehen' })).toBeVisible();

    // Coming up opens the offered Coming up list without JavaScript.
    await noScriptPage.goto(detail);
    await noScriptPage.getByRole('link', { name: 'Coming up', exact: true }).click();
    await expect(noScriptPage).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-book&upcoming=1$/);
    await expect(noScriptPage.locator('#vocabulary-results-heading')).toHaveText('2 words · Page 1 of 1 · coming up');
    await expect(noScriptPage.locator('tr[data-book-word]')).toHaveCount(2);

    await expectNoPageOverflow(noScriptPage, 'no-script Book detail summary');
  } finally {
    await noScriptContext.close();
  }
});

test('Book detail keeps its analysis details and word summary within the viewport in every state', async ({ page, baseURL }) => {
  test.setTimeout(90_000);
  await signIn(page);
  for (const scenario of ['', 'no-analysis', 'counts-updating', 'counts-unavailable'] as Scenario[]) {
    await setScenario(page, baseURL, scenario);
    for (const width of [390, 320]) {
      await page.setViewportSize({ width, height: 700 });
      await page.goto(detail);
      const label = `${scenario || 'default'} at ${width}px`;
      await expect(page.locator('#vocabulary-workflow'), label).toBeVisible();
      await expectNoPageOverflow(page, label);
      const title = page.locator('.book-hero__title');
      await expect(title, label).toHaveText('Der lange Weg nach Hause');
      expect(await title.evaluate(element => element.scrollWidth <= element.clientWidth), label).toBe(true);
    }
  }
});

test('Book detail shows counts updating and unavailable with Refresh status and Browse all words only', async ({ page, baseURL }) => {
  await setScenario(page, baseURL, 'counts-updating');
  await signIn(page);
  await page.goto(detail);
  const words = page.locator('#vocabulary-workflow');
  const status = words.locator('#vocabulary-counts-status');
  await expect(status).toHaveAttribute('role', 'status');
  await expect(status).toContainText('Updating vocabulary counts.');
  await expect(words.locator('[data-lemma-count]')).toHaveCount(0);
  await expect(words.getByRole('list', { name: 'Words by Study state' })).toHaveCount(0);
  await expect(words.locator('[data-book-word-preview]')).toHaveCount(0);
  await expect(words.getByRole('link', { name: 'Coming up', exact: true })).toHaveCount(0);
  await expect(words.getByRole('link', { name: 'Browse all words', exact: true })).toHaveAttribute('href', '/de/corpus/vocabulary?book=fixture-book');
  expect(await status.evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
  await words.getByRole('link', { name: 'Refresh status', exact: true }).click();
  await expect(page).toHaveURL(/\/books\/fixture-book$/);
  await openBookSide(page);
  await expect(page.locator('#book-detail-analysis')).toBeVisible();

  await setScenario(page, baseURL, 'counts-unavailable');
  await page.goto(detail);
  await expect(words.locator('#vocabulary-counts-status')).toHaveAttribute('role', 'alert');
  await expect(words.locator('#vocabulary-counts-status')).toContainText('Vocabulary counts unavailable.');
  await expect(words.locator('[data-lemma-count]')).toHaveCount(0);
  await expect(words.locator('[data-book-word-preview]')).toHaveCount(0);
  await expect(words.getByRole('link', { name: 'Coming up', exact: true })).toHaveCount(0);
  await expect(words.getByRole('link', { name: 'Browse all words', exact: true })).toBeVisible();

  await setScenario(page, baseURL, 'no-analysis');
  await page.goto(detail);
  await expect(words).toContainText('no current completed analysis');
  await expect(words.locator('[data-lemma-count]')).toHaveCount(0);
  await expect(words.locator('[data-book-word-preview]')).toHaveCount(0);
  await expect(words.getByRole('link', { name: 'Browse all words', exact: true })).toHaveCount(0);
});
