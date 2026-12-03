import { expect, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Corpus (doc/design/redesign/designs/Corpus.dc.html and
// CorpusMobile.dc.html): the lemma card with its forms, and the Concordance as
// key words in context on wide screens or as sentence snippets on compact ones.
// "krieg" is the fixture lemma found in three forms with two matches hidden in
// a table of contents.
const isCompact = () => test.info().project.name.startsWith('compact');

async function open(page: Page, path = '/de/corpus/concordance?term=krieg&as=lemma&upos=NOUN') {
  await signIn(page);
  await page.goto(path);
  await expect(page.locator('#concordance-summary')).toBeVisible();
}

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

test('the lemma card names the lemma and offers its forms as a filter', async ({ page }) => {
  await open(page);
  await expect(page.getByRole('heading', { level: 1, name: 'Corpus' })).toBeVisible();
  await expect(page.locator('#concordance-summary')).toHaveText('Forms of krieg · noun');
  const forms = page.getByRole('group', { name: 'Filter by form' });
  await expect(forms.getByRole('link')).toHaveText(['All forms', 'Krieg', 'Krieges', 'Kriege']);
  await expect(forms.getByRole('link', { name: 'All forms' })).toHaveAttribute('aria-current', 'true');
  await expect(page.locator('.concordance-row')).toHaveCount(6);
  await expect(page.locator('[data-concordance-toc-hidden]')).toHaveText('2 matches in the table of contents are hidden');

  await forms.getByRole('link', { name: 'Krieges' }).click();
  await expect(page).toHaveURL(/form=Krieges/);
  await expect(page.locator('.concordance-row')).toHaveCount(2);
  await expect(page.locator('#concordance-summary')).toBeFocused();
  const narrowed = page.getByRole('group', { name: 'Filter by form' });
  await expect(narrowed.getByRole('link', { name: 'Krieges' })).toHaveAttribute('aria-current', 'true');
  await expect(narrowed.getByRole('link', { name: 'All forms' })).not.toHaveAttribute('aria-current', 'true');
  await expect(page.locator('mark.concordance-surface')).toHaveText(['Krieges', 'Krieges']);

  await narrowed.getByRole('link', { name: 'All forms' }).click();
  await expect(page.locator('.concordance-row')).toHaveCount(6);
  await expectNoPageOverflow(page);
});

test('a form filter works without JavaScript through plain links', async ({ browser }) => {
  const context = await browser.newContext({ javaScriptEnabled: false, viewport: { width: 1280, height: 800 } });
  const page = await context.newPage();
  await open(page, '/de/corpus/concordance?term=krieg&as=lemma&form=Kriege');
  await expect(page.locator('.concordance-row')).toHaveCount(1);
  await expect(page.getByRole('link', { name: 'Kriege', exact: true })).toHaveAttribute('aria-current', 'true');
  await context.close();
});

test('only the form chips scroll sideways, never the page', async ({ page }) => {
  await open(page);
  const list = page.locator('.corpus-forms__list');
  const overflow = await list.evaluate(element => getComputedStyle(element).overflowX);
  expect(overflow).toBe(isCompact() ? 'auto' : 'visible');
  await expectNoPageOverflow(page);
  // Nothing else on the page is a horizontal scroller.
  const scrollers = await page.evaluate(() => [...document.querySelectorAll('#main-content *')]
    .filter(element => !element.closest('.corpus-forms__list'))
    .filter(element => ['auto', 'scroll'].includes(getComputedStyle(element).overflowX) && element.scrollWidth > element.clientWidth + 1)
    .map(element => element.className || element.tagName));
  expect(scrollers).toEqual([]);
});

test('wide screens give the key word its own column between its contexts', async ({ page }) => {
  test.skip(isCompact(), 'the compact layout shows sentence snippets');
  await open(page);
  const summary = page.locator('.concordance-row > summary').first();
  const geometry = await summary.evaluate(element => {
    const before = element.querySelector('.concordance-before')!.getBoundingClientRect();
    const target = element.querySelector('mark.concordance-surface')!.getBoundingClientRect();
    const after = element.querySelector('.concordance-after')!.getBoundingClientRect();
    const row = element.getBoundingClientRect();
    return {
      beforeRight: before.right, targetLeft: target.left, targetRight: target.right, afterLeft: after.left,
      height: row.height, align: getComputedStyle(element.querySelector('.concordance-before')!).textAlign,
      font: getComputedStyle(element).fontFamily,
    };
  });
  expect(geometry.beforeRight).toBeLessThanOrEqual(geometry.targetLeft);
  expect(geometry.afterLeft).toBeGreaterThanOrEqual(geometry.targetRight);
  expect(geometry.align).toBe('right');
  expect(geometry.height).toBeLessThan(70);
  expect(geometry.font).toContain('Literata');
  // A sentence long past the column is cut to a snippet; the whole sentence is one click away.
  await expect(page.locator('.concordance-after').first()).toContainText('…');
  await summary.click();
  await expect(page.locator('.concordance-context').first()).toContainText('ein Jahrhundert dauern würde');
  await expect(page.getByRole('link', { name: 'Study this sentence' }).first()).toBeVisible();
});

test('compact screens show each hit as a sentence snippet with the key word marked', async ({ page }) => {
  test.skip(!isCompact(), 'the wide layout gives the key word a column');
  await open(page);
  const first = page.locator('.concordance-result').first();
  const summary = first.locator('.concordance-row > summary');
  const layout = await summary.evaluate(element => {
    const mark = element.querySelector('mark.concordance-surface')!;
    const before = element.querySelector('.concordance-before')!;
    const after = element.querySelector('.concordance-after')!;
    const markBox = mark.getBoundingClientRect();
    return {
      summaryDisplay: getComputedStyle(element).display,
      beforeDisplay: getComputedStyle(before).display,
      afterDisplay: getComputedStyle(after).display,
      markInline: markBox.width < element.getBoundingClientRect().width / 2,
      sameFlow: markBox.top >= element.getBoundingClientRect().top,
      tag: mark.tagName,
    };
  });
  expect(layout).toMatchObject({ summaryDisplay: 'block', beforeDisplay: 'inline', afterDisplay: 'inline', tag: 'MARK', markInline: true, sameFlow: true });
  // The Study link keeps its own 44px column, so it is reachable without opening the row.
  const study = first.getByRole('link', { name: 'Study this sentence' });
  await expect(study).toBeVisible();
  const box = (await study.boundingBox())!;
  expect(box.width).toBeGreaterThanOrEqual(44);
  expect(box.height).toBeGreaterThanOrEqual(44);
  await summary.click();
  await expect(first.locator('.concordance-context')).toBeVisible();
  await expectNoPageOverflow(page);
});

test('the page does not overflow at 200% text and keeps the form chips within it', async ({ page }) => {
  await open(page);
  await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
  await expectNoPageOverflow(page);
  await page.locator('.concordance-row > summary').first().click();
  await expectNoPageOverflow(page);
  const chips = page.locator('.corpus-forms__list');
  const within = await chips.evaluate(element => element.getBoundingClientRect().right <= window.innerWidth + 1);
  expect(within).toBe(true);
});

test('text on the lemma card and the hits keeps its contrast in the active theme', async ({ page }) => {
  await open(page, '/de/corpus/concordance?term=Haus');
  const selectors = [
    '.corpus-lemma__pos', '.corpus-form--all[aria-current="true"]', 'a.corpus-form:not([aria-current])',
    'mark.concordance-surface', '.concordance-read', '.concordance-source-title', '.concordance-source-count',
    '.concordance-results-summary', '.concordance-before', '.concordance-encounter',
  ];
  for (const selector of selectors) {
    const target = page.locator(selector).first();
    if (!(await target.count())) continue;
    const ratio = await target.evaluate(renderedTextContrast);
    expect(ratio, `${selector} contrast`).toBeGreaterThanOrEqual(4.5);
  }
  await page.goto('/de/corpus/concordance?term=krieg&as=lemma&upos=NOUN');
  for (const selector of ['.corpus-lemma__pos', '.corpus-form--all[aria-current="true"]', 'a.corpus-form:not([aria-current])', '.corpus-toc-note', 'mark.concordance-surface']) {
    const ratio = await page.locator(selector).first().evaluate(renderedTextContrast);
    expect(ratio, `${selector} contrast`).toBeGreaterThanOrEqual(4.5);
  }
});
