import { expect, openBookSide, signIn, test } from '../support/test';

const detail = '/books/fixture-book';

test('Coming up narrows and reorders the fixture word list with results-only swap', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const form = page.locator('#vocabulary-workflow form[data-book-words-filter]');
  await form.evaluate(element => element.setAttribute('data-stable-search', 'yes'));
  const box = page.getByRole('checkbox', { name: 'Coming up' });
  await expect(box).toBeVisible();
  await expect(box).not.toBeChecked();
  await expect(page.getByRole('table', { name: 'Words by Study state' })).toBeVisible();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(3);
  await expect(page.locator('[data-upcoming]')).toHaveCount(0);

  await box.check();
  await page.locator('#vocabulary-workflow').getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page).toHaveURL(/\/books\/fixture-book\?.*upcoming=1/);
  await expect(page.locator('#vocabulary-workflow form[data-book-words-filter]')).toHaveAttribute('data-stable-search', 'yes');
  const heading = page.locator('#vocabulary-results-heading');
  await expect(heading).toBeFocused();
  await expect(heading).toHaveText('2 words in this Book · coming up');
  await expect(box).toBeChecked();
  await expect(page.locator('tr[data-book-word]')).toHaveCount(2);
  await expect(page.locator('tr[data-book-word] [data-upcoming]')).toHaveText(['coming up 3×', 'coming up 2×']);
  await expect(page.locator('tr[data-book-word]').first()).toContainText('lesen');
  await expect(page.locator('tr[data-book-word]').last()).toContainText('Haus');
  await expect(page.locator('tr[data-book-word]').filter({ hasText: 'gehen' })).toHaveCount(0);
  await openBookSide(page);

  await box.uncheck();
  await page.locator('#vocabulary-workflow').getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page).not.toHaveURL(/upcoming=1/);
  await expect(heading).toHaveText('3 words in this Book');
  await expect(page.locator('tr[data-book-word]')).toHaveCount(3);
  await expect(page.locator('[data-upcoming]')).toHaveCount(0);
});

test('Coming up works without JavaScript through the plain form', async ({ browser, baseURL }) => {
  const noScriptContext = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const noScriptPage = await noScriptContext.newPage();
  try {
    await signIn(noScriptPage);
    await noScriptPage.goto(detail);
    const box = noScriptPage.getByRole('checkbox', { name: 'Coming up' });
    await expect(box).toBeVisible();
    await box.check();
    await noScriptPage.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(noScriptPage).toHaveURL(/upcoming=1/);
    const heading = noScriptPage.locator('#vocabulary-results-heading');
    await expect(heading).toHaveText('2 words in this Book · coming up');
    await expect(heading).toBeFocused();
    await expect(noScriptPage.locator('tr[data-book-word]')).toHaveCount(2);
    await expect(noScriptPage.locator('tr[data-book-word] [data-upcoming]')).toHaveText(['coming up 3×', 'coming up 2×']);
    await expect(noScriptPage.getByRole('row').filter({ hasText: 'lesen' }).locator('[data-upcoming]')).toBeVisible();
  } finally {
    await noScriptContext.close();
  }
});

test('Coming up breaks a tie by earliest occurrence in the fixture paging rows', async ({ page }) => {
  await signIn(page);
  await page.goto(`${detail}?q=paging&upcoming=1`);
  const rows = page.locator('tr[data-book-word]');
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(0)).toContainText(/paging02/i);
  await expect(rows.nth(1)).toContainText(/paging01/i);
  await expect(rows.nth(2)).toContainText(/paging00/i);
  await expect(rows.nth(3)).toContainText(/paging03/i);
  await expect(rows.locator('[data-upcoming]')).toHaveText(['coming up 3×', 'coming up 2×', 'coming up 2×', 'coming up 1×']);
});

test('Coming up count stays visible on a compact one-line row without page overflow', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await signIn(page);
  await page.goto(`${detail}?upcoming=1`);
  const marks = page.locator('tr[data-book-word] [data-upcoming]');
  await expect(marks).toHaveText(['coming up 3×', 'coming up 2×']);
  await expect(marks.first()).toBeVisible();
  await expect(marks.last()).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'no page overflow').toBe(true);
});
