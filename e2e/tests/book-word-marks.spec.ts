import { expect, signIn, test } from '../support/test';

const detail = '/books/fixture-book';

function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

test('bulk Mark as known, Undo, the Marked known filter and Unmark one row', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const words = page.locator('#vocabulary-workflow');
  const table = words.getByRole('table', { name: 'Words by Study state' });
  const selectPage = words.getByRole('checkbox', { name: 'Select all on this page' });
  await expect(selectPage).toBeVisible();
  await selectPage.check();
  const rowBoxes = table.locator('input[data-book-word-select]');
  await expect(rowBoxes).toHaveCount(3);
  for (const box of await rowBoxes.all()) await expect(box).toBeChecked();

  // Mark all three words on the page in one batch, then Undo the batch.
  await words.getByRole('button', { name: 'Mark as known', exact: true }).click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked 3 words known');
  const undo = page.locator('#book-known-mark-undo-button');
  await expect(undo).toBeVisible();
  await undo.click();
  await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
  await expect(page.locator('.feedback--success')).toContainText('Undone.');
  await expect(table.locator('[data-study-state]')).toHaveText(['Not yet introduced', 'Mature', 'In study']);

  // Mark the page again, filter to Marked known, and Unmark one row.
  await page.goto(detail);
  const freshWords = page.locator('#vocabulary-workflow');
  const freshTable = freshWords.getByRole('table', { name: 'Words by Study state' });
  await freshWords.getByRole('checkbox', { name: 'Select all on this page' }).check();
  await freshWords.getByRole('button', { name: 'Mark as known', exact: true }).click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked 3 words known');
  await page.goto(`${detail}?state=marked-known`);
  await expect(page.locator('#vocabulary-workflow [data-study-state]')).toHaveText(['Marked known', 'Marked known', 'Marked known']);

  const haus = page.getByRole('row').filter({ hasText: 'Haus' });
  if (isCompact(test.info().project.name)) await haus.locator('details[data-book-word-toggle] > summary').click();
  await haus.locator('form.book-word-unmark button').click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Unmarked Haus (noun); Study can offer it again.');
  await expect(page.locator('#vocabulary-workflow [data-study-state]')).toHaveText(['Marked known', 'Marked known']);

  // Unmark the remaining two marked words so the fixture starts the next test clean.
  const marked = page.locator('#vocabulary-workflow');
  await marked.getByRole('checkbox', { name: 'Select all on this page' }).check();
  await marked.getByRole('button', { name: 'Unmark', exact: true }).click();
  await expect(marked.locator('[data-study-state]')).toHaveCount(0);
  await expect(marked).toContainText('No words in this Book are Marked known.');
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });

  test('checking two rows and marking them known posts the plain bulk form', async ({ page }) => {
    await signIn(page);
    await page.goto(detail);
    const words = page.locator('#vocabulary-workflow');
    const table = words.getByRole('table', { name: 'Words by Study state' });
    await expect(words.locator('[data-book-select-page]')).toBeHidden();
    await expect(table.locator('input[data-book-word-select]')).toHaveCount(3);
    await table.getByRole('checkbox', { name: 'Select Haus (noun)' }).check();
    await table.getByRole('checkbox', { name: 'Select lesen (verb)' }).check();
    await words.getByRole('button', { name: 'Mark as known', exact: true }).click();
    await expect(page).toHaveURL(/known_batch=/);
    await expect(page.locator('.feedback--success')).toContainText('Marked 2 words known');
    await expect(page.locator('#vocabulary-workflow [data-study-state]')).toHaveText([
      'Not yet introduced',
      'Marked known',
      'Marked known',
    ]);

    // Undo restores the rows and leaves the fixture clean for the other test.
    await page.locator('#book-known-mark-undo-button').click();
    await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
    await expect(page.locator('.feedback--success')).toContainText('Undone.');
    await expect(page.locator('#vocabulary-workflow [data-study-state]')).toHaveText([
      'Not yet introduced',
      'Mature',
      'In study',
    ]);
  });
});
