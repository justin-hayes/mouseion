import { expect, Page, signIn, test } from '../support/test';

function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

async function expectNoPageOverflow(page: Page, label = 'page') {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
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
  const views = page.getByRole('navigation', { name: 'Corpus views' });
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).not.toHaveAttribute('aria-current', 'page');

  const table = page.locator('#vocabulary-workflow').getByRole('table', { name: 'Words across Books' });
  await expect(table).toBeVisible();
  await expect(table.getByRole('columnheader')).toHaveText(['Lemma', 'Part of speech', 'Occurrences', 'Books', 'Study state']);
  await expect(page.locator('#vocabulary-results-heading')).toHaveText('26 words in your German books');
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

test('Vocabulary row marks a word known and Undoes it', async ({ page }) => {
  await openVocabulary(page);
  let haus = page.getByRole('row').filter({ hasText: 'Haus' });
  await expect(haus.locator('[data-study-state]')).toHaveText('Mature');
  if (isCompact(test.info().project.name)) await haus.locator('details[data-book-word-toggle] > summary').click();
  await haus.locator('form.book-word-mark-known button').click();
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

test('Vocabulary pages in place with focus and opens a word in Concordance', async ({ page }) => {
  await openVocabulary(page);
  const pager = page.getByRole('navigation', { name: 'Word pages' });
  await expect(page.getByText('Page 1 of 2')).toBeVisible();
  await pager.getByRole('link', { name: 'Next' }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?page=2&rev=/);
  await expect(page.getByText('Page 2 of 2')).toBeVisible();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expect(pager.getByRole('link', { name: 'Next' })).toHaveCount(0);

  await pager.getByRole('link', { name: 'Previous' }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?rev=/);
  await expect(page.getByText('Page 1 of 2')).toBeVisible();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(25);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();

  const haus = page.getByRole('link', { name: 'Haus', exact: true });
  await expect(haus).toHaveAttribute('href', '/de/corpus/concordance?as=lemma&page=1&term=haus&upos=NOUN');
  await haus.click();
  await expect(page).toHaveURL(/\/de\/corpus\/concordance\?as=lemma&page=1&term=haus&upos=NOUN$/);
  await expect(page.locator('#concordance-summary')).toContainText('Forms of haus');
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
    await expect(page.getByText('Page 2 of 2')).toBeVisible();
    await expect(page.locator('tr[data-book-word]')).toHaveCount(1);
    await pager.getByRole('link', { name: 'Previous' }).click();
    await expect(page.getByText('Page 1 of 2')).toBeVisible();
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
    await hausRow.locator('form.book-word-mark-known button').click();
    await expect(page).toHaveURL(/known_batch=/);
    await expect(page.locator('.feedback--success')).toContainText('Marked Haus (noun) known everywhere in German.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Marked known');
    await page.locator('#vocabulary-known-mark-undo-button').click();
    await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
    await expect(page.locator('.feedback--success')).toContainText('Undone.');
    await expect(page.getByRole('row').filter({ hasText: 'Haus' }).locator('[data-study-state]')).toHaveText('Mature');
    await expectNoPageOverflow(page, 'no-script vocabulary');
  } finally {
    await context.close();
  }
});

test('choosing a sort marks it current and updates the address', async ({ page }) => {
  await openVocabulary(page);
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

  await byBooks.getByRole('link', { name: 'A–Z', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary\?sort=lemma$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const byLemma = page.getByRole('group', { name: 'Sort words' });
  await expect(byLemma.getByRole('link', { name: 'A–Z', exact: true })).toHaveAttribute('aria-current', 'true');

  await byLemma.getByRole('link', { name: 'Most frequent', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  const byDefault = page.getByRole('group', { name: 'Sort words' });
  await expect(byDefault.getByRole('link', { name: 'Most frequent', exact: true })).toHaveAttribute('aria-current', 'true');
});

test('Vocabulary fits 320px with collapsed rows and a reachable pager', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 320, height: 720 });
  await page.goto('/de/corpus/vocabulary');
  await expect(page.locator('#vocabulary-results-heading')).toBeVisible();
  await expectNoPageOverflow(page, '320px vocabulary');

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
  await expect(row.locator('.book-word__all')).toContainText('Books: 2');
  await expectNoPageOverflow(page, '320px expanded row');

  const pager = page.getByRole('navigation', { name: 'Word pages' });
  await pager.scrollIntoViewIfNeeded();
  for (const link of await pager.getByRole('link').all()) {
    const box = (await link.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(321);
  }
  await pager.getByRole('link', { name: 'Next' }).click();
  await expect(page.getByText('Page 2 of 2')).toBeVisible();
  await expect(page.locator('#vocabulary-results-heading')).toBeFocused();
  await expectNoPageOverflow(page, '320px page 2');
});
