import { expect, signIn, test } from '../support/test';

const detail = '/books/fixture-book';

function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

test('row and bulk Mark as known, Undo, stale receipts, the Marked known filter and Unmark one row', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);
  const words = page.locator('#vocabulary-workflow');
  const table = words.getByRole('table', { name: 'Words by Study state' });
  const selectPage = words.getByRole('checkbox', { name: 'Select all on this page' });
  await expect(selectPage).toBeVisible();

  // A row's own Mark as known marks that word alone and offers Undo.
  let hausRow = page.getByRole('row').filter({ hasText: 'Haus' });
  if (isCompact(test.info().project.name)) await hausRow.locator('details[data-book-word-toggle] > summary').click();
  await hausRow.locator('form.book-word-mark-known button').click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked Haus (noun) known everywhere in German.');
  hausRow = page.getByRole('row').filter({ hasText: 'Haus' });
  await expect(hausRow.locator('[data-study-state]')).toHaveText('Marked known');
  await expect(page.getByRole('row').filter({ hasText: 'lesen' }).locator('[data-study-state]')).toHaveText('In study');
  await page.locator('#book-known-mark-undo-button').click();
  await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
  hausRow = page.getByRole('row').filter({ hasText: 'Haus' });
  await expect(hausRow.locator('[data-study-state]')).toHaveText('Mature');

  await selectPage.check();
  const rowBoxes = table.locator('input[data-book-word-select]');
  await expect(rowBoxes).toHaveCount(3);
  for (const box of await rowBoxes.all()) await expect(box).toBeChecked();

  // Mark all three words on the page in one batch, then Undo the batch.
  await words.getByRole('button', { name: 'Mark as known for recognition', exact: true }).click();
  await expect(page).toHaveURL(/known_batch=/);
  await expect(page.locator('.feedback--success')).toContainText('Marked 3 words known');
  const markedURL = page.url();
  const undo = page.locator('#book-known-mark-undo-button');
  await expect(undo).toBeVisible();
  await undo.click();
  await expect(page).toHaveURL(url => !url.searchParams.has('known_batch'));
  await expect(page.locator('.feedback--success')).toContainText('Undone.');
  await expect(table.locator('[data-study-state]')).toHaveText(['Not yet introduced', 'Mature', 'In study']);

  // A stale receipt address shows neither its old notice nor its Undo.
  await page.goto(markedURL);
  await expect(page.locator('.feedback--success')).toHaveCount(0);
  await expect(page.locator('#book-known-mark-undo-button')).toHaveCount(0);

  // Mark the page again, filter to Marked known, and Unmark one row.
  await page.goto(detail);
  const freshWords = page.locator('#vocabulary-workflow');
  const freshTable = freshWords.getByRole('table', { name: 'Words by Study state' });
  await freshWords.getByRole('checkbox', { name: 'Select all on this page' }).check();
  await freshWords.getByRole('button', { name: 'Mark as known for recognition', exact: true }).click();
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

  // The Corpus page lists the language's Marked known words and Unmarks them.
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

  // Unmark the remaining two marked words from the Corpus page so the fixture
  // starts the next test clean.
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
    await words.getByRole('button', { name: 'Mark as known for recognition', exact: true }).click();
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

    // The Corpus page lists the empty Marked known words list with no select-page
    // control without JavaScript.
    await page.goto('/de/corpus/held');
    await expect(page.locator('#study-known-marks')).toBeVisible();
    await expect(page.locator('#study-known-marks-empty')).toContainText('No Marked known words.');
    await expect(page.locator('#study-known-marks [data-book-select-page]')).toBeHidden();
  });
});
