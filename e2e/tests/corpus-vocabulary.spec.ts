import type { Locator } from '@playwright/test';
import { expect, Page, signIn, test } from '../support/test';

function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

async function expectNoPageOverflow(page: Page, label = 'page') {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

async function expectVocabularyColumns(table: Locator, names: string[]) {
  const headers = table.getByRole('columnheader');
  await expect(headers).toHaveCount(names.length);
  for (const [index, name] of names.entries()) {
    await expect(headers.nth(index)).toHaveAccessibleName(name);
  }
}

// Asserts the heading's visible text separately from its accessible name, so a
// visually hidden applied-filters suffix cannot become visibly exposed.
async function expectVocabularyHeading(page: Page, visibleText: string, accessibleName = visibleText) {
  const heading = page.locator('#vocabulary-results-heading');
  await expect(heading).toBeVisible();
  const visible = await heading.evaluate((node) => {
    const elementVisible = (element: Element) => {
      const style = getComputedStyle(element);
      if (style.display === 'none' || style.visibility === 'hidden') return false;
      if (style.clipPath && style.clipPath !== 'none') return false;
      const box = element.getBoundingClientRect();
      return box.width > 1 || box.height > 1;
    };
    return Array.from(node.childNodes)
      .map((child) => {
        if (child.nodeType === Node.TEXT_NODE) return child.textContent ?? '';
        if (child.nodeType === Node.ELEMENT_NODE && elementVisible(child as Element)) return child.textContent ?? '';
        return '';
      })
      .join('')
      .trim();
  });
  expect(visible).toBe(visibleText);
  await expect(heading).toHaveAccessibleName(accessibleName);
}

async function openVocabulary(page: Page) {
  await signIn(page);
  await page.goto('/de/corpus/vocabulary');
  await expect(page.locator('#vocabulary-results-heading')).toBeVisible();
}

test('the Corpus view switch moves between Vocabulary and Concordance', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/vocabulary');
  await expect(page.getByRole('heading', { level: 1, name: 'Corpus' })).toBeVisible();
  await expect(page.locator('header.site-header').getByLabel('Study language')).toHaveCount(0);
  const language = page.locator('main').getByLabel('Study language');
  await expect(language).toHaveCount(1);
  await expect(language).toBeVisible();
  await expect(page.locator('.vocabulary-page-header').getByText('Study language', { exact: true })).toBeVisible();
  const views = page.getByRole('navigation', { name: 'Corpus views' });
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).not.toHaveAttribute('aria-current', 'page');
  await expect(page.getByRole('link', { name: 'Discarded and Marked known', exact: true })).toHaveAttribute('href', '/de/corpus/held#study-discards-heading');
  // The language selector follows the title and precedes the view links.
  await language.focus();
  await page.keyboard.press('Tab');
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).toBeFocused();

  const table = page.locator('#vocabulary-workflow').getByRole('table', { name: 'Words across Books' });
  await expect(table).toBeVisible();
  await expectVocabularyColumns(table, ['Lemma', 'Part of speech', 'Occurrences', 'Books', 'Study state', 'Action']);
  await expect(page.locator('#vocabulary-workflow').getByRole('checkbox', { name: 'Select all on this page' })).toHaveAccessibleName('Select all on this page');
  await expectVocabularyHeading(page, '26 words · Page 1 of 2');
  await expect(page.locator('tr[data-book-word]')).toHaveCount(25);
  await expect(table.locator('[data-study-state]').first()).toHaveText('Not yet introduced');
  await expect(page.locator('#vocabulary-workflow')).not.toContainText(/\b(Known|Reserved|Unknown)\b/);

  await views.getByRole('link', { name: 'Concordance', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/concordance$/);
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('#concordance-term')).toHaveValue('');
  await expect(page.locator('#concordance-term')).toBeVisible();

  await views.getByRole('link', { name: 'Vocabulary', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeVisible();
});

test('every Corpus page header and language selector fits 320px without sideways scrolling', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 320, height: 720 });
  for (const destination of [
    { path: '/de/corpus/vocabulary', header: '.vocabulary-page-header', name: 'Vocabulary' },
    { path: '/de/corpus/concordance?term=Haus', header: '.vocabulary-page-header', name: 'Concordance' },
    { path: '/de/corpus/concordance/sentence?book=fixture-book&run=fixture-run&corpus=fixture-corpus&unit=fixture-concordance-unit&sentence=0&target=1&target_surface=Haus', header: '.page-header', name: 'Sentence study' },
    { path: '/de/corpus/held', header: '.page-header', name: 'Discarded and Marked known' },
  ]) {
    await page.goto(destination.path);
    const header = page.locator(destination.header);
    const language = header.getByLabel('Study language');
    await expect(language, destination.name).toBeVisible();
    await expect(header.getByText('Study language', { exact: true }), destination.name).toBeVisible();
    const box = (await language.boundingBox())!;
    expect(box.x, destination.name).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width, destination.name).toBeLessThanOrEqual(321);
    expect(box.height, destination.name).toBeGreaterThanOrEqual(44);
    await expectNoPageOverflow(page, `320px ${destination.name}`);
  }
});

test('changing language from each Corpus page opens that page in the chosen language', async ({ page }) => {
  await signIn(page);
  const chooseItalian = async (expected: RegExp, name: string) => {
    await expect(page.locator('header.site-header').getByLabel('Study language'), name).toHaveCount(0);
    const language = page.locator('main').getByLabel('Study language');
    await expect(language, name).toHaveCount(1);
    await language.selectOption('it');
    await expect(page).toHaveURL(expected);
    await expect(page.getByLabel('Study language'), name).toHaveValue('it');
  };

  await page.goto('/de/corpus/vocabulary');
  await chooseItalian(/\/it\/corpus\/vocabulary$/, 'Vocabulary');

  await page.goto('/de/corpus/concordance?term=Haus');
  await chooseItalian(/\/it\/corpus\/concordance$/, 'Concordance');

  await page.goto('/de/corpus/concordance/sentence?book=fixture-book&run=fixture-run&corpus=fixture-corpus&unit=fixture-concordance-unit&sentence=0&target=1&target_surface=Haus');
  await expect(page.getByRole('heading', { name: 'Study this sentence' })).toBeVisible();
  await chooseItalian(/\/it\/corpus\/concordance$/, 'Sentence study');

  await page.goto('/de/corpus/held');
  await chooseItalian(/\/it\/corpus\/vocabulary$/, 'Discarded and Marked known');
});

test('Vocabulary row marks a word known and Undoes it', async ({ page }) => {
  await openVocabulary(page);
  let haus = page.getByRole('row').filter({ hasText: 'Haus' });
  await expect(haus.locator('[data-study-state]')).toHaveText('Mature');
  const rowMark = haus.locator('form.book-word-mark-known');
  if (isCompact(test.info().project.name)) {
    await expect(rowMark).toBeHidden();
    await haus.locator('details[data-book-word-toggle] > summary').click();
  }
  await expect(rowMark).toBeVisible();
  const rowMarkButton = rowMark.locator('button');
  await expect(rowMarkButton).toHaveText('Mark known');
  await expect(rowMarkButton).toHaveAccessibleName('Mark known for recognition Haus (noun)');
  await rowMarkButton.click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked Haus (noun) known everywhere in German.');
  haus = page.getByRole('row').filter({ hasText: 'Haus' });
  await expect(haus.locator('[data-study-state]')).toHaveText('Marked known');
  await expect(haus).toBeFocused();
  const undo = page.locator('#vocabulary-known-mark-undo-button');
  await expect(undo).toBeVisible();
  await undo.click();
  await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
  await expect(page.locator('.feedback--success')).toContainText('Undone.');
  await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');
});

test('Vocabulary bulk marks the checked page and Undoes it', async ({ page }) => {
  await openVocabulary(page);
  const words = page.locator('#vocabulary-workflow');
  const table = words.getByRole('table', { name: 'Words across Books' });
  const bar = words.locator('#vocabulary-known-mark-bulk');
  const count = words.locator('[data-book-bulk-count]');
  const selectPage = words.getByRole('checkbox', { name: 'Select all on this page' });
  const rowBoxes = table.locator('input[data-book-word-select]');
  await expect(rowBoxes).toHaveCount(25);
  await expect(selectPage).toBeVisible();
  await expect(bar).toBeHidden();
  await expect(count).toHaveAttribute('role', 'status');
  await expect(count).toHaveText('');
  expect(await count.evaluate((node) => {
    const style = getComputedStyle(node);
    return {
      hiddenAncestor: node.closest('[hidden]') !== null,
      display: style.display,
      visibility: style.visibility,
    };
  })).toEqual({ hiddenAncestor: false, display: 'block', visibility: 'visible' });
  await expect(count).toBeHidden();

  await rowBoxes.first().check();
  await expect(bar).toBeVisible();
  await expect(count).toBeVisible();
  await expect(count).toHaveText('1 selected');
  await expect(selectPage).not.toBeChecked();
  await expect(selectPage).toHaveJSProperty('indeterminate', true);

  await rowBoxes.first().uncheck();
  await expect(bar).toBeHidden();
  await expect(count).toBeHidden();
  await expect(selectPage).not.toBeChecked();
  await expect(selectPage).toHaveJSProperty('indeterminate', false);

  await selectPage.check();
  for (const box of await rowBoxes.all()) await expect(box).toBeChecked();
  await expect(selectPage).toBeChecked();
  await expect(selectPage).toHaveJSProperty('indeterminate', false);
  await expect(count).toHaveText('25 selected');

  await rowBoxes.first().uncheck();
  await expect(selectPage).not.toBeChecked();
  await expect(selectPage).toHaveJSProperty('indeterminate', true);
  await expect(count).toHaveText('24 selected');

  await selectPage.check();
  await expect(count).toHaveText('25 selected');
  await selectPage.uncheck();
  for (const box of await rowBoxes.all()) await expect(box).not.toBeChecked();
  await expect(selectPage).not.toBeChecked();
  await expect(selectPage).toHaveJSProperty('indeterminate', false);
  await expect(bar).toBeHidden();

  await rowBoxes.first().check();
  await expect(bar).toBeVisible();
  const bulkMark = bar.getByRole('button', { name: 'Mark known for recognition', exact: true });
  await expect(bulkMark).toHaveText('Mark known');
  await bulkMark.focus();
  await expect(bulkMark).toBeFocused();
  await rowBoxes.first().evaluate((box: HTMLInputElement) => {
    box.checked = false;
    box.dispatchEvent(new Event('change', { bubbles: true }));
  });
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expect(bar).toBeHidden();

  await selectPage.check();
  for (const box of await rowBoxes.all()) await expect(box).toBeChecked();
  await expect(count).toHaveText('25 selected');
  await bulkMark.click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked 25 words known');
  await expect(page.locator('#vocabulary-workflow tr[data-book-word] [data-study-state]')).toHaveText(
    Array.from({ length: 25 }, () => 'Marked known'),
  );

  const undo = page.locator('#vocabulary-known-mark-undo-button');
  await expect(undo).toBeVisible();
  await undo.click();
  await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
  await expect(page.locator('.feedback--success')).toContainText('Undone.');
  await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');
  await expect(page.locator('#vocabulary-workflow tr[data-book-word] [data-study-state]')).toHaveCount(25);
});

test('Vocabulary pages in place with focus and opens a word in Concordance', async ({ page }) => {
  await openVocabulary(page);
  const pager = page.getByRole('navigation', { name: 'Word pages' });
  await expect(page.getByText('Showing 1–25 of 26 words · Page 1 of 2')).toBeVisible();
  await pager.getByRole('link', { name: 'Next' }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?page=2&rev=/);
  await expect(page.getByText('Showing 26 of 26 words · Page 2 of 2')).toBeVisible();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expect(pager.getByRole('link', { name: 'Next' })).toHaveCount(0);

  await pager.getByRole('link', { name: 'Previous' }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?rev=/);
  await expect(page.getByText('Showing 1–25 of 26 words · Page 1 of 2')).toBeVisible();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(25);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();

  const haus = page.getByRole('link', { name: 'Haus', exact: true });
  await expect(haus).toHaveAttribute(
    'href',
    '/de/corpus/concordance?as=lemma&from_rev=fixture-current-reading-vocabulary-v1&from_row=NOUN%3Ahaus&from_vocabulary=1&page=1&term=haus&upos=NOUN',
  );
  await haus.click();
  await expect(page).toHaveURL(
    /\/de\/corpus\/concordance\?as=lemma&from_rev=.*&from_row=NOUN%3Ahaus&from_vocabulary=1&page=1&term=haus&upos=NOUN$/,
  );
  await expect(page.locator('#concordance-summary')).toContainText('Forms of haus');

  // Back to Vocabulary restores the list and focuses the row the learner came from.
  const back = page.getByRole('link', { name: 'Back to Vocabulary' });
  await expect(back).toBeVisible();
  await back.click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?/);
  await expect(page.getByRole('row').filter({ hasText: 'Haus' })).toBeFocused();
  await expectVocabularyHeading(page, '26 words · Page 1 of 2');
});

test('Vocabulary limits the list to selected Books by keyboard', async ({ page }) => {
  await openVocabulary(page);
  const selector = page.locator('details.vocabulary-books');
  const summary = selector.locator(':scope > summary');
  await expect(summary).toHaveText('All analyzed Books (8)');
  await expect(summary).toHaveAccessibleName('Books: All analyzed Books (8)');

  await summary.focus();
  await page.keyboard.press('Enter');
  await expect(selector).toHaveAttribute('open', '');
  const unanalyzedToggle = selector.locator('.vocabulary-books__unanalyzed > summary');
  await expect(unanalyzedToggle).toHaveText('Not analyzed yet (14)');
  await unanalyzedToggle.focus();
  await page.keyboard.press('Enter');
  await expect(selector.locator('.vocabulary-books__unanalyzed')).toHaveAttribute('open', '');
  const unanalyzed = selector.getByRole('checkbox', { name: /Noch nicht analysiert/ });
  await expect(unanalyzed).toBeDisabled();
  await expect(selector.getByText('Not analyzed yet').first()).toBeVisible();

  // Escape closes the panel and returns focus to its summary; Space reopens it.
  await unanalyzed.focus();
  await page.keyboard.press('Escape');
  await expect(selector).not.toHaveAttribute('open', '');
  await expect(summary).toBeFocused();
  await page.keyboard.press('Space');
  await expect(selector).toHaveAttribute('open', '');
  // A click elsewhere closes it too.
  await page.locator('#vocabulary-results-heading').click();
  await expect(selector).not.toHaveAttribute('open', '');

  await summary.focus();
  await page.keyboard.press('Enter');
  const routeMatch = selector.getByRole('checkbox', { name: 'Route match: familiar German' });
  await routeMatch.focus();
  await page.keyboard.press('Space');
  await expect(routeMatch).toBeChecked();
  const filter = page.locator('[data-vocabulary-filter]');
  const search = filter.getByRole('button', { name: 'Search', exact: true });
  await search.focus();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?/);
  expect(new URL(page.url()).searchParams.getAll('book')).toEqual(['fixture-route-match']);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const replaced = page.locator('details.vocabulary-books');
  await expect(replaced.locator(':scope > summary')).toHaveText('Route match: familiar German');
  await expect(replaced.locator(':scope > summary')).toHaveAccessibleName('Books: Route match: familiar German');
  const selectedTable = page.locator('#vocabulary-workflow').getByRole('table', { name: 'Words across Books' });
  await expectVocabularyColumns(selectedTable, ['Lemma', 'Part of speech', 'In selected Books', 'All Books', 'Books', 'Study state', 'Action']);
  await expectVocabularyHeading(page, '3 words · Page 1 of 1');
  const firstRow = selectedTable.locator('tr[data-book-word]').first();
  await expect(firstRow.locator('[data-occurrences]')).toContainText('In selected Books: 5');
  await expect(firstRow.locator('[data-occurrences-all]')).toContainText('All Books: 8');
  await expect(firstRow.locator('[data-books]')).toContainText('Books: 1');

  await replaced.locator(':scope > summary').focus();
  await page.keyboard.press('Enter');
  const fixtureBook = replaced.getByRole('checkbox', { name: 'Der lange Weg nach Hause' });
  await fixtureBook.focus();
  await page.keyboard.press('Space');
  const applyBooks = replaced.getByRole('button', { name: 'Apply books' });
  await applyBooks.focus();
  await page.keyboard.press('Enter');
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const twoBooks = page.locator('details.vocabulary-books');
  await expect(twoBooks.locator(':scope > summary')).toHaveText('2 Books');
  await expect(twoBooks.locator(':scope > summary')).toHaveAccessibleName('Books: 2 Books');
  await expect.poll(() => new URL(page.url()).searchParams.getAll('book')).toEqual(['fixture-book', 'fixture-route-match']);

  await twoBooks.locator(':scope > summary').focus();
  await page.keyboard.press('Enter');
  await twoBooks.getByRole('link', { name: 'All Books' }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const allBooks = page.locator('details.vocabulary-books');
  await expect(allBooks.locator(':scope > summary')).toHaveText('All analyzed Books (8)');
  await expect(allBooks.locator(':scope > summary')).toHaveAccessibleName('Books: All analyzed Books (8)');
  await expectVocabularyColumns(page.locator('#vocabulary-workflow').getByRole('table', { name: 'Words across Books' }), ['Lemma', 'Part of speech', 'Occurrences', 'Books', 'Study state', 'Action']);
});

test('Vocabulary choosing a second Book with Coming up on turns Coming up off in place', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/vocabulary?book=fixture-route-match&upcoming=1');
  await expectVocabularyHeading(page, '2 words · Page 1 of 1', '2 words · Page 1 of 1 · coming up');
  await page.evaluate(() => { (window as unknown as { __noReload?: boolean }).__noReload = true; });
  const selector = page.locator('details.vocabulary-books');
  await selector.locator(':scope > summary').click();
  await selector.getByRole('checkbox', { name: 'Der lange Weg nach Hause' }).check();
  await page.locator('[data-vocabulary-filter]').getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page.locator('details.vocabulary-books > summary')).toHaveText('2 Books');
  await expectVocabularyHeading(page, '3 words · Page 1 of 1');
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  expect(await page.evaluate(() => (window as unknown as { __noReload?: boolean }).__noReload), 'enhanced Search swaps in place').toBe(true);
  await expectVocabularyColumns(page.locator('#vocabulary-workflow').getByRole('table', { name: 'Words across Books' }), ['Lemma', 'Part of speech', 'In selected Books', 'All Books', 'Books', 'Study state', 'Action']);
  await expect.poll(() => new URL(page.url()).searchParams.getAll('book').sort()).toEqual(['fixture-book', 'fixture-route-match']);
  await expect.poll(() => new URL(page.url()).searchParams.has('upcoming')).toBe(false);
});

test('Vocabulary unchecking the only Book with Coming up on swaps the unfiltered list and focuses the heading', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/vocabulary?book=fixture-route-match&upcoming=1');
  await expectVocabularyHeading(page, '2 words · Page 1 of 1', '2 words · Page 1 of 1 · coming up');
  await page.evaluate(() => { (window as unknown as { __noReload?: boolean }).__noReload = true; });
  const selector = page.locator('details.vocabulary-books');
  await selector.locator(':scope > summary').click();
  await selector.getByRole('checkbox', { name: 'Route match: familiar German' }).uncheck();
  await page.locator('[data-vocabulary-filter]').getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary(?:\?.*)?$/);
  await expect.poll(() => {
    const url = new URL(page.url());
    return {
      path: url.pathname,
      upcoming: url.searchParams.has('upcoming'),
      page: url.searchParams.has('page'),
      rev: url.searchParams.has('rev'),
      book: url.searchParams.getAll('book'),
      q: url.searchParams.get('q') ?? '',
      state: url.searchParams.get('state') ?? '',
    };
  }).toEqual({
    path: '/de/corpus/vocabulary', upcoming: false, page: false, rev: false, book: [], q: '', state: '',
  });
  await expectVocabularyHeading(page, '26 words · Page 1 of 2');
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  expect(await page.evaluate(() => (window as unknown as { __noReload?: boolean }).__noReload), 'enhanced Search swaps in place').toBe(true);
  await expect(page.locator('tr[data-book-word]')).toHaveCount(25);
});

test('Vocabulary filter bar lays out in five, two and one columns and the Books panel floats then flows', async ({ page }) => {
  await signIn(page);
  const fieldBottoms = async (width: number) => {
    await page.setViewportSize({ width, height: 800 });
    await page.goto('/de/corpus/vocabulary');
    await expect(page.locator('[data-vocabulary-filter]')).toBeVisible();
    return page.locator('[data-vocabulary-filter] > *').evaluateAll((nodes) => nodes
      .filter((node) => node.getClientRects().length > 0)
      .map((node) => Math.round(node.getBoundingClientRect().bottom)));
  };
  const rows = (bottoms: number[]) => {
    const sorted = [...bottoms].sort((a, b) => a - b);
    let count = 0;
    let last = -Infinity;
    for (const bottom of sorted) {
      if (bottom - last > 2) count += 1;
      last = bottom;
    }
    return count;
  };
  expect(rows(await fieldBottoms(1280))).toBe(1);
  expect(rows(await fieldBottoms(900))).toBe(3);
  expect(rows(await fieldBottoms(375))).toBe(5);

  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/de/corpus/vocabulary');
  const wideSelector = page.locator('details.vocabulary-books');
  await wideSelector.locator(':scope > summary').click();
  const widePanel = wideSelector.locator('.vocabulary-books__panel');
  await expect(widePanel).toBeVisible();
  expect(await widePanel.evaluate((node) => getComputedStyle(node).position)).toBe('absolute');

  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto('/de/corpus/vocabulary');
  const compactSelector = page.locator('details.vocabulary-books');
  const compactSummaryBox = (await compactSelector.locator(':scope > summary').boundingBox())!;
  await compactSelector.locator(':scope > summary').click();
  const compactPanel = compactSelector.locator('.vocabulary-books__panel');
  await expect(compactPanel).toBeVisible();
  expect(await compactPanel.evaluate((node) => getComputedStyle(node).position)).toBe('static');
  const compactPanelBox = (await compactPanel.boundingBox())!;
  expect(Math.abs(compactPanelBox.width - compactSummaryBox.width)).toBeLessThanOrEqual(1);
});

test('Vocabulary filters combine, update the address and focus the results heading', async ({ page }) => {
  await openVocabulary(page);
  const filter = page.locator('[data-vocabulary-filter]');
  await filter.getByLabel('Lemma starts with').fill('ha');
  await filter.getByLabel('Study state').selectOption('mature');
  await filter.getByRole('checkbox', { name: 'Noun', exact: true }).check();
  await filter.getByRole('button', { name: 'Search', exact: true }).click();

  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?/);
  let url = new URL(page.url());
  expect(url.searchParams.get('q')).toBe('ha');
  expect(url.searchParams.get('state')).toBe('mature');
  expect(url.searchParams.getAll('pos')).toEqual(['NOUN']);
  const heading = page.locator('#vocabulary-results-heading');
  await expect(heading).toBeFocused();
  await expectVocabularyHeading(page, '1 word · Page 1 of 1', '1 word · Page 1 of 1 · noun · Mature · starting with “ha”');
  await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
  await expect(page.locator('tr[data-book-word] a')).toHaveText('Haus');

  const applied = page.locator('[data-vocabulary-filter]');
  await expect(applied.getByLabel('Lemma starts with')).toHaveValue('ha');
  await expect(applied.getByLabel('Study state')).toHaveValue('mature');
  await expect(applied.getByRole('checkbox', { name: 'Noun', exact: true })).toBeChecked();

  await applied.getByLabel('Lemma starts with').fill('zz');
  await applied.getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page).toHaveURL(/q=zz/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expectVocabularyHeading(page, '0 words', '0 words · noun · Mature · starting with “zz”');
  await expect(page.getByText('No words match these filters.')).toBeVisible();
  const clear = page.getByRole('link', { name: 'Clear filters', exact: true });
  await expect(clear).toHaveAttribute('href', '/de/corpus/vocabulary#vocabulary-results-heading');
  await clear.click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(25);
});

test('Vocabulary works without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const page = await context.newPage();
  try {
    await page.goto('/login');
    await page.getByLabel('Username').fill('fixture-learner');
    await page.getByLabel('Password').fill('fixture-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL(/\/reading/);
    await openVocabulary(page);
    await expect(page.locator('tr[data-book-word]')).toHaveCount(25);

    const pager = page.getByRole('navigation', { name: 'Word pages' });
    await pager.getByRole('link', { name: 'Next' }).click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?page=2&rev=/);
    await expect(page.getByText('Showing 26 of 26 words · Page 2 of 2')).toBeVisible();
    await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
    await pager.getByRole('link', { name: 'Previous' }).click();
    await expect(page.getByText('Showing 1–25 of 26 words · Page 1 of 2')).toBeVisible();
    await expect(page.locator('tr[data-book-word]')).toHaveCount(25);

    const selector = page.locator('details.vocabulary-books');
    await selector.locator(':scope > summary').click();
    const routeMatch = selector.getByRole('checkbox', { name: 'Route match: familiar German' });
    await routeMatch.check();
    await selector.getByRole('button', { name: 'Apply books' }).click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?/);
    expect(new URL(page.url()).searchParams.getAll('book')).toEqual(['fixture-route-match']);
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expect(page.locator('details.vocabulary-books > summary')).toHaveText('Route match: familiar German');
    await expectVocabularyColumns(page.locator('#vocabulary-workflow').getByRole('table', { name: 'Words across Books' }), ['Lemma', 'Part of speech', 'In selected Books', 'All Books', 'Books', 'Study state', 'Action']);
    await expect(page.locator('tr[data-book-word]')).toHaveCount(3);
    const comingUp = page.getByRole('link', { name: 'Coming up', exact: true });
    await expect(comingUp).toHaveAttribute('href', '/de/corpus/vocabulary?book=fixture-route-match&upcoming=1');
    await comingUp.click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-route-match&upcoming=1$/);
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expectVocabularyHeading(page, '2 words · Page 1 of 1', '2 words · Page 1 of 1 · coming up');
    await expect(page.locator('tr[data-book-word]')).toHaveCount(2);
    const activeComingUp = page.getByRole('link', { name: 'Coming up', exact: true });
    await expect(activeComingUp).toHaveAttribute('aria-current', 'true');
    await expect(page.getByRole('group', { name: 'Sort words' })).toHaveCount(0);
    await expect(page.locator('tr[data-book-word]').first().locator('[data-upcoming]')).toHaveText('coming up 3×');
    await activeComingUp.click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-route-match$/);
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expectVocabularyHeading(page, '3 words · Page 1 of 1');
    await expect(page.locator('tr[data-book-word]')).toHaveCount(3);
    await expect(page.locator('[data-upcoming]')).toHaveCount(0);
    await page.locator('details.vocabulary-books > summary').click();
    await page.locator('details.vocabulary-books').getByRole('link', { name: 'All Books' }).click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary(?:#vocabulary-results-heading)?$/);
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expect(page.locator('details.vocabulary-books > summary')).toHaveText('All analyzed Books (8)');

    const filter = page.locator('[data-vocabulary-filter]');
    await filter.getByLabel('Lemma starts with').fill('ha');
    await filter.getByLabel('Study state').selectOption('mature');
    await filter.getByRole('checkbox', { name: 'Noun', exact: true }).check();
    await filter.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?/);
    const filteredURL = new URL(page.url());
    expect(filteredURL.searchParams.get('q')).toBe('ha');
    expect(filteredURL.searchParams.get('state')).toBe('mature');
    expect(filteredURL.searchParams.getAll('pos')).toEqual(['NOUN']);
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expectVocabularyHeading(page, '1 word · Page 1 of 1', '1 word · Page 1 of 1 · noun · Mature · starting with “ha”');
    await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
    await expect(page.locator('tr[data-book-word] a')).toHaveText('Haus');

    await filter.getByLabel('Lemma starts with').fill('zz');
    await filter.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expectVocabularyHeading(page, '0 words', '0 words · noun · Mature · starting with “zz”');
    await expect(page.getByText('No words match these filters.')).toBeVisible();
    const clear = page.getByRole('link', { name: 'Clear filters', exact: true });
    await expect(clear).toHaveAttribute('href', '/de/corpus/vocabulary#vocabulary-results-heading');
    await clear.click();
    await expect(page).toHaveURL(/\/de\/corpus\/vocabulary(?:#vocabulary-results-heading)?$/);
    await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
    await expect(page.locator('tr[data-book-word]')).toHaveCount(25);

    const views = page.getByRole('navigation', { name: 'Corpus views' });
    await views.getByRole('link', { name: 'Concordance', exact: true }).click();
    await expect(page).toHaveURL(/\/de\/corpus\/concordance$/);
    await expect(page.locator('#concordance-term')).toBeVisible();
    await views.getByRole('link', { name: 'Vocabulary', exact: true }).click();
    await expect(page.locator('#vocabulary-results-heading')).toBeVisible();

    const hausRow = page.getByRole('row').filter({ hasText: 'Haus' });
    await expect(hausRow.locator('[data-study-state]')).toHaveText('Mature');
    if (isCompact(test.info().project.name)) await hausRow.locator('details[data-book-word-toggle] > summary').click();
    const rowMark = hausRow.locator('form.book-word-mark-known button');
    await expect(rowMark).toHaveText('Mark known');
    await expect(rowMark).toHaveAccessibleName('Mark known for recognition Haus (noun)');
    await rowMark.click();
    await expect(page).toHaveURL(/known_batch=/);
    await expect(page.locator('.feedback--success')).toContainText('Marked Haus (noun) known everywhere in German.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Marked known');
    await page.locator('#vocabulary-known-mark-undo-button').click();
    await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
    await expect(page.locator('.feedback--success')).toContainText('Undone.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');

    const bulk = page.locator('#vocabulary-workflow');
    const table = bulk.getByRole('table', { name: 'Words across Books' });
    const bulkForm = page.locator('#vocabulary-known-mark-bulk');
    await expect(bulkForm).toBeVisible();
    await expect(page.locator('[data-book-bulk-count]')).toHaveText('');
    await expect(bulk.locator('[data-book-select-page]')).toHaveCount(2);
    await expect(bulk.locator('[data-book-select-page]:visible')).toHaveCount(0);
    await expect(table.locator('input[data-book-word-select]')).toHaveCount(25);
    await table.getByRole('checkbox', { name: 'Select Haus (noun)' }).check();
    await table.getByRole('checkbox', { name: 'Select lesen (verb)' }).check();
    const bulkMark = bulkForm.getByRole('button', { name: 'Mark known for recognition', exact: true });
    await expect(bulkMark).toHaveText('Mark known');
    await bulkMark.click();
    await expect(page).toHaveURL(/known_batch=/);
    await expect(page.locator('.feedback--success')).toContainText('Marked 2 words known');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Marked known');
    await expect(page.getByRole('row').filter({ hasText: 'lesen' }).locator('[data-study-state]')).toHaveText('Marked known');
    await page.locator('#vocabulary-known-mark-undo-button').click();
    await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
    await expect(page.locator('.feedback--success')).toContainText('Undone.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');

    // A row's Unmark and Undo also work without JavaScript.
    const rowToMark = page.getByRole('row').filter({ hasText: 'Haus' });
    if (isCompact(test.info().project.name)) await rowToMark.locator('details[data-book-word-toggle] > summary').click();
    await rowToMark.locator('form.book-word-mark-known button').click();
    await expect(page).toHaveURL(/known_batch=/);
    const markedHaus = page.getByRole('row').filter({ hasText: 'Haus' });
    if (isCompact(test.info().project.name)) await markedHaus.locator('details[data-book-word-toggle] > summary').click();
    await markedHaus.locator('form.book-word-unmark button').click();
    await expect(page).toHaveURL(/known_batch=/);
    await expect(page.locator('.feedback--success')).toContainText('Unmarked Haus (noun); Study can offer it again.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');
    await page.locator('#vocabulary-known-mark-undo-button').click();
    await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
    await expect(page.locator('.feedback--success')).toContainText('Undone.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Marked known');
    const hausToRestore = page.getByRole('row').filter({ hasText: 'Haus' });
    if (isCompact(test.info().project.name)) await hausToRestore.locator('details[data-book-word-toggle] > summary').click();
    await hausToRestore.locator('form.book-word-unmark button').click();
    await expect(page).toHaveURL(/known_batch=/);
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');
    await expectNoPageOverflow(page, 'no-script vocabulary');

    // The held page lists the empty Marked known words list with no select-page
    // control without JavaScript.
    await page.goto('/de/corpus/held');
    await expect(page.locator('#study-known-marks')).toBeVisible();
    await expect(page.locator('#study-known-marks-empty')).toContainText('No Marked known words.');
    await expect(page.locator('#study-known-marks [data-book-select-page]')).toBeHidden();

    // Without JavaScript the visible Study language selector still switches
    // through the no-script Switch language button.
    await page.goto('/de/corpus/vocabulary');
    await expect(page.locator('main').getByLabel('Study language')).toBeVisible();
    await page.locator('main').getByLabel('Study language').selectOption('it');
    await page.getByRole('button', { name: 'Switch language' }).click();
    await expect(page).toHaveURL(/\/it\/corpus\/vocabulary$/);
    await expect(page.locator('main').getByLabel('Study language')).toHaveValue('it');
  } finally {
    await context.close();
  }
});

test('choosing a sort reorders the rows and updates the address', async ({ page }) => {
  await openVocabulary(page);
  const lemmas = page.locator('tr[data-book-word] a.vocabulary-lemma-link');
  const expectFirstThree = async (first: string, second: string, third: string) => {
    await expect(lemmas.nth(0)).toHaveText(first);
    await expect(lemmas.nth(1)).toHaveText(second);
    await expect(lemmas.nth(2)).toHaveText(third);
  };
  await expectFirstThree('gehen', 'lesen', 'Haus');

  const sorts = page.getByRole('group', { name: 'Sort words' });
  await expect(sorts.getByRole('link', { name: 'Most frequent', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(sorts.getByRole('link', { name: 'In most Books', exact: true })).not.toHaveAttribute('aria-current', 'true');
  await expect(sorts.getByRole('link', { name: 'A–Z', exact: true })).not.toHaveAttribute('aria-current', 'true');

  await sorts.getByRole('link', { name: 'In most Books', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?sort=books$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const byBooks = page.getByRole('group', { name: 'Sort words' });
  await expect(byBooks.getByRole('link', { name: 'In most Books', exact: true })).toHaveAttribute('aria-current', 'true');
  await expect(byBooks.getByRole('link', { name: 'Most frequent', exact: true })).not.toHaveAttribute('aria-current', 'true');
  await expectFirstThree('lesen', 'gehen', 'Haus');

  await byBooks.getByRole('link', { name: 'A–Z', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?sort=lemma$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const byLemma = page.getByRole('group', { name: 'Sort words' });
  await expect(byLemma.getByRole('link', { name: 'A–Z', exact: true })).toHaveAttribute('aria-current', 'true');
  await expectFirstThree('gehen', 'Haus', 'lesen');

  await byLemma.getByRole('link', { name: 'Most frequent', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const byDefault = page.getByRole('group', { name: 'Sort words' });
  await expect(byDefault.getByRole('link', { name: 'Most frequent', exact: true })).toHaveAttribute('aria-current', 'true');
  await expectFirstThree('gehen', 'lesen', 'Haus');

  await page.goto('/de/corpus/vocabulary?book=fixture-route-match');
  await expect(lemmas).toHaveCount(3);
  await expectFirstThree('gehen', 'lesen', 'Haus');
  const selectedSorts = page.getByRole('group', { name: 'Sort words' });
  await selectedSorts.getByRole('link', { name: 'In most Books', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-route-match&sort=books$/);
  await expectFirstThree('gehen', 'Haus', 'lesen');
  await page.getByRole('group', { name: 'Sort words' }).getByRole('link', { name: 'A–Z', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-route-match&sort=lemma$/);
  await expectFirstThree('gehen', 'Haus', 'lesen');
});

test('Vocabulary Coming up turns on and off for one Started Book', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/vocabulary?book=fixture-route-match');
  await expectVocabularyHeading(page, '3 words · Page 1 of 1');
  const comingUp = page.getByRole('link', { name: 'Coming up', exact: true });
  await expect(comingUp).toHaveAttribute('href', '/de/corpus/vocabulary?book=fixture-route-match&upcoming=1');
  await expect(comingUp).not.toHaveAttribute('aria-current', 'true');
  await expect(page.getByRole('group', { name: 'Sort words' })).toBeVisible();

  await comingUp.click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-route-match&upcoming=1$/);
  await expectVocabularyHeading(page, '2 words · Page 1 of 1', '2 words · Page 1 of 1 · coming up');
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const active = page.getByRole('link', { name: 'Coming up', exact: true });
  await expect(active).toHaveAttribute('aria-current', 'true');
  await expect(page.getByRole('group', { name: 'Sort words' })).toHaveCount(0);
  await expect(page.locator('tr[data-book-word]')).toHaveCount(2);
  const first = page.locator('tr[data-book-word]').first();
  await expect(first.locator('a.vocabulary-lemma-link')).toHaveText('lesen');
  await expect(first.locator('[data-upcoming]')).toHaveText('coming up 3×');
  await expect(page.locator('tr[data-book-word]').filter({ hasText: 'Haus' }).locator('[data-upcoming]')).toHaveText('coming up 2×');

  await active.click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?book=fixture-route-match$/);
  await expectVocabularyHeading(page, '3 words · Page 1 of 1');
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(3);
  await expect(page.locator('[data-upcoming]')).toHaveCount(0);
  await expect(page.getByRole('group', { name: 'Sort words' })).toBeVisible();
});

test('Vocabulary Coming up breaks a tie by earliest occurrence in the fixture paging rows', async ({ page }) => {
  await signIn(page);
  await page.goto('/it/corpus/vocabulary?book=fixture-italian-goal&q=paging&upcoming=1');
  await expectVocabularyHeading(page, '4 words · Page 1 of 1', '4 words · Page 1 of 1 · coming up · starting with “paging”');
  const rows = page.locator('tr[data-book-word]');
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(0)).toContainText(/paging02/i);
  await expect(rows.nth(1)).toContainText(/paging01/i);
  await expect(rows.nth(2)).toContainText(/paging00/i);
  await expect(rows.nth(3)).toContainText(/paging03/i);
  await expect(rows.locator('[data-upcoming]')).toHaveText(['coming up 3×', 'coming up 2×', 'coming up 2×', 'coming up 1×']);
});

test('Vocabulary fits 320px with collapsed rows and a reachable pager', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 320, height: 720 });
  await page.goto('/de/corpus/vocabulary');
  await expect(page.locator('#vocabulary-results-heading')).toBeVisible();
  await expectNoPageOverflow(page, '320px vocabulary');
  const filter = page.locator('[data-vocabulary-filter]');
  await expect(filter).toBeVisible();
  const filterControls = filter.locator('input[type="search"]:visible, select:visible, button:visible, summary:visible, input[type="checkbox"]:visible');
  for (const control of await filterControls.all()) {
    const box = (await control.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }

  const pageHeader = page.locator('.vocabulary-page-header');
  for (const control of [
    pageHeader.getByRole('heading', { name: 'Corpus', exact: true }),
    pageHeader.getByLabel('Study language'),
    pageHeader.getByText('Every word in your German books.', { exact: true }),
    pageHeader.getByRole('link', { name: 'Discarded and Marked known', exact: true }),
  ]) {
    await expect(control).toBeVisible();
    const box = (await control.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }
  expect((await pageHeader.getByLabel('Study language').boundingBox())!.height).toBeGreaterThanOrEqual(44);
  const subtitleBox = (await pageHeader.getByText('Every word in your German books.', { exact: true }).boundingBox())!;
  const heldBox = (await pageHeader.getByRole('link', { name: 'Discarded and Marked known', exact: true }).boundingBox())!;
  expect(heldBox.y).toBeGreaterThanOrEqual(subtitleBox.y + subtitleBox.height - 1);

  const selector = page.locator('details.vocabulary-books');
  const selectorSummaryBox = (await selector.locator(':scope > summary').boundingBox())!;
  await selector.locator(':scope > summary').click();
  await expect(selector).toHaveAttribute('open', '');
  await expectNoPageOverflow(page, '320px Books selector');
  const selectorPanel = selector.locator('.vocabulary-books__panel');
  const selectorPanelBox = (await selectorPanel.boundingBox())!;
  expect(selectorPanelBox.x).toBeGreaterThanOrEqual(0);
  expect(selectorPanelBox.x + selectorPanelBox.width).toBeLessThanOrEqual(321);
  expect(Math.abs(selectorPanelBox.width - selectorSummaryBox.width)).toBeLessThanOrEqual(1);
  for (const control of [
    selector.getByRole('checkbox', { name: 'Der lange Weg nach Hause' }),
    selector.getByRole('button', { name: 'Apply books' }),
    selector.getByRole('link', { name: 'All Books' }),
  ]) {
    const box = (await control.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }
  await selector.locator(':scope > summary').click();

  const views = page.getByRole('navigation', { name: 'Corpus views' });
  for (const link of await views.getByRole('link').all()) {
    const box = (await link.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }

  const row = page.locator('tr[data-book-word]').first();
  expect((await row.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await expect(row.locator('.book-word__pos')).toBeHidden();
  await expect(row.locator('.book-word__all')).toBeHidden();
  await expect(row.locator('.book-word__count')).toContainText('×');
  await row.locator('summary').click();
  await expect(row.locator('.book-word__pos')).toBeVisible();
  await expect(row.locator('.book-word__pos-chip')).toHaveText('Verb');
  await expect(row.locator('.book-word__all')).toContainText('Books: 2');
  await expectNoPageOverflow(page, '320px expanded row');

  const bulkBar = page.locator('#vocabulary-known-mark-bulk');
  await page.locator('input[data-book-word-select]').first().check();
  await expect(bulkBar).toBeVisible();
  await expect(page.locator('[data-book-bulk-count]')).toHaveText('1 selected');
  await expectNoPageOverflow(page, '320px bulk bar');
  for (const control of await bulkBar.locator('button').all()) {
    const box = (await control.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }
  const compactSelectAll = page.locator('[data-book-select-page-compact]');
  await expect(compactSelectAll).toBeVisible();
  const compactSelectAllBox = (await compactSelectAll.boundingBox())!;
  expect(compactSelectAllBox.x).toBeGreaterThanOrEqual(0);
  expect(compactSelectAllBox.x + compactSelectAllBox.width).toBeLessThanOrEqual(321);
  expect(compactSelectAllBox.height).toBeGreaterThanOrEqual(44);
  await page.locator('input[data-book-word-select]').first().uncheck();
  await expect(bulkBar).toBeHidden();

  const pager = page.getByRole('navigation', { name: 'Word pages' });
  await pager.scrollIntoViewIfNeeded();
  for (const link of await pager.getByRole('link').all()) {
    const box = (await link.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }
  await pager.getByRole('link', { name: 'Next' }).click();
  await expect(page.getByText('Showing 26 of 26 words · Page 2 of 2')).toBeVisible();
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expectNoPageOverflow(page, '320px page 2');

  await filter.getByLabel('Lemma starts with').fill('ha');
  await filter.getByLabel('Study state').selectOption('mature');
  await filter.getByRole('checkbox', { name: 'Noun', exact: true }).check();
  await filter.getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expectVocabularyHeading(page, '1 word · Page 1 of 1', '1 word · Page 1 of 1 · noun · Mature · starting with “ha”');
  await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
  await expectNoPageOverflow(page, '320px filtered vocabulary');

  const longPrefix = 'donaudampfschifffahrtsgesellschaftskapitänsmützen'.repeat(3);
  await page.goto('/de/corpus/vocabulary?q=' + encodeURIComponent(longPrefix));
  await expect(page.locator('#vocabulary-results-heading')).toContainText(longPrefix);
  await expectNoPageOverflow(page, '320px long prefix');

  await page.goto('/it/corpus/vocabulary?book=fixture-edge-content');
  const longSummary = page.locator('details.vocabulary-books > summary');
  await expect(longSummary).toContainText('Donaudampfschifffahrtsgesellschaftskapitänsmütze');
  await expect(longSummary).toHaveAccessibleName(/^Books: Donaudampfschifffahrtsgesellschaftskapitänsmütze/);
  await expectNoPageOverflow(page, '320px long Book title');
  await longSummary.click();
  await expectNoPageOverflow(page, '320px long Book title open Books panel');
});

test('Vocabulary rows mark the words looked up and met while reading', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/vocabulary?book=fixture-book');
  const haus = page.getByRole('row').filter({ hasText: 'Haus' });
  await expect(haus.locator('[data-met]')).toHaveText('met 2×');
  const lesen = page.getByRole('row').filter({ hasText: 'lesen' });
  await expect(lesen.locator('[data-met]')).toHaveText('met 5×');
  await expect(lesen.locator('[data-looked-up]')).toHaveText('looked up 3×');
  await expect(page.getByRole('row').filter({ hasText: 'gehen' }).locator('[data-met]')).toHaveCount(0);
  await expectNoPageOverflow(page, 'Vocabulary reading marks');
});

test('Vocabulary filters Marked known, unmarks a row, and the held page unmarks and undoes', async ({ page }) => {
  test.setTimeout(60_000);
  await signIn(page);
  await page.goto('/de/corpus/vocabulary?book=fixture-book');
  const words = page.locator('#vocabulary-workflow');
  const selectPage = words.getByRole('checkbox', { name: 'Select all on this page' });
  await expect(selectPage).toBeVisible();
  await selectPage.check();
  await words.getByRole('button', { name: 'Mark known for recognition', exact: true }).click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked 3 words known');
  const markedURL = page.url();
  await expect(words.locator('[data-study-state]')).toHaveText(['Marked known', 'Marked known', 'Marked known']);

  await page.goto('/de/corpus/vocabulary?book=fixture-book&state=marked-known');
  await expect(page.locator('#vocabulary-workflow [data-study-state]')).toHaveText(['Marked known', 'Marked known', 'Marked known']);
  const haus = page.getByRole('row').filter({ hasText: 'Haus' });
  if (isCompact(test.info().project.name)) await haus.locator('details[data-book-word-toggle] > summary').click();
  const unmark = haus.locator('form.book-word-unmark button');
  await expect(unmark).toHaveText('Unmark');
  await expect(unmark).toHaveAccessibleName('Unmark Haus (noun)');
  await unmark.click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Unmarked Haus (noun); Study can offer it again.');
  await expect(page.locator('#vocabulary-workflow [data-study-state]')).toHaveText(['Marked known', 'Marked known']);

  // A stale receipt address shows neither its old notice nor its Undo.
  await page.goto(markedURL);
  await expect(page.locator('.feedback--success')).toHaveCount(0);
  await expect(page.locator('#vocabulary-known-mark-undo-button')).toHaveCount(0);

  await page.goto('/de/corpus/held');
  const knownMarks = page.locator('#study-known-marks');
  await expect(knownMarks.getByRole('heading', { name: 'Marked known words' })).toBeVisible();
  await expect(knownMarks.locator('.study-known-mark-entry')).toHaveCount(2);
  await knownMarks.locator('.study-known-mark-entry form.study-known-mark__unmark button').first().click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Unmarked ');
  const corpusUndo = page.locator('#study-known-mark-undo-button');
  await expect(corpusUndo).toBeVisible();
  await expect(knownMarks.locator('.study-known-mark-entry')).toHaveCount(1);
  await corpusUndo.click();
  await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
  await expect(page.locator('.feedback--success')).toContainText('Undone.');
  await expect(knownMarks.locator('.study-known-mark-entry')).toHaveCount(2);

  await expect(knownMarks.locator('#study-known-mark-bulk')).toBeVisible();
  await expect(knownMarks.locator('#study-known-mark-bulk [data-book-bulk-count]')).toHaveCount(0);
  const corpusSelectPage = knownMarks.getByRole('checkbox', { name: 'Select all on this page' });
  await expect(corpusSelectPage).toBeVisible();
  await corpusSelectPage.check();
  for (const box of await knownMarks.locator('input[data-book-word-select]').all()) await expect(box).toBeChecked();
  await knownMarks.getByRole('button', { name: 'Unmark', exact: true }).click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Unmarked 2 words');
  await expect(knownMarks.locator('.study-known-mark-entry')).toHaveCount(0);
  await expect(page.locator('#study-known-marks-empty')).toContainText('No Marked known words.');
});

test('Vocabulary Coming up marks stay visible on a compact row without page overflow', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await signIn(page);
  await page.goto('/de/corpus/vocabulary?book=fixture-route-match&upcoming=1');
  const marks = page.locator('tr[data-book-word] [data-upcoming]');
  await expect(marks).toHaveText(['coming up 3×', 'coming up 2×']);
  await expect(marks.first()).toBeVisible();
  await expect(marks.last()).toBeVisible();
  await expectNoPageOverflow(page, '320px Coming up marks');
});
