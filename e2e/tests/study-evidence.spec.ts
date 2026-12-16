import { expect, signIn, test } from '../support/test';

// The fixture server seeds one word in each Study state with deterministic
// Encounters, Lookups and Study history, so the table's counts and rates are
// known here. The Mature word is met four times in the form Study showed, twice
// in a Distinct form it had not shown and once in another unshown form, so all
// three Mature rows are populated. One not-in-study word was primed before
// every Encounter and another was not primed, so both of those rows are
// populated too.
test('the Study evidence page shows the six states with proper headers', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study/details');
  await page.getByRole('link', { name: 'Study evidence for German' }).click();
  await expect(page).toHaveURL(/\/de\/study\/evidence$/);

  await expect(page.getByRole('heading', { level: 1, name: 'Study evidence' })).toBeVisible();
  const table = page.getByRole('table', { name: /Lookups per 100 Encounters/ });
  await expect(table).toBeVisible();
  for (const header of ['Study state', 'Encounters', 'Lookups', 'Lookups per 100 Encounters']) {
    await expect(table.getByRole('columnheader', { name: header, exact: true })).toBeVisible();
  }

  const rows = table.locator('tbody tr');
  await expect(rows).toHaveCount(6);
  const primed = table.locator('tr[data-study-state="Not in study, primed"]');
  await expect(primed.locator('td').nth(0)).toHaveText('2');
  await expect(primed.locator('td').nth(1)).toHaveText('0');
  await expect(primed.locator('td').nth(2)).toHaveText('0.0');
  const notPrimed = table.locator('tr[data-study-state="Not in study, not primed"]');
  await expect(notPrimed.locator('td').nth(0)).toHaveText('4');
  await expect(notPrimed.locator('td').nth(1)).toHaveText('2');
  await expect(notPrimed.locator('td').nth(2)).toHaveText('50.0');
  await expect(page.locator('[data-study-evidence-primed-note]'))
    .toContainText('The primed and not-primed groups are not matched, so the comparison is indicative.');
  const inStudy = table.locator('tr[data-study-state="In study, not Mature"]');
  await expect(inStudy.locator('td').nth(0)).toHaveText('3');
  await expect(inStudy.locator('td').nth(1)).toHaveText('1');
  await expect(inStudy.locator('td').nth(2)).toHaveText('33.3');
  const shown = table.locator('tr[data-study-state="Mature, in a form Study has shown"]');
  await expect(shown.locator('td').nth(0)).toHaveText('4');
  await expect(shown.locator('td').nth(1)).toHaveText('0');
  await expect(shown.locator('td').nth(2)).toHaveText('0.0');
  const distinct = table.locator('tr[data-study-state="Mature, in a Distinct form Study has not shown"]');
  await expect(distinct.locator('td').nth(0)).toHaveText('2');
  await expect(distinct.locator('td').nth(1)).toHaveText('1');
  await expect(distinct.locator('td').nth(2)).toHaveText('50.0');
  const other = table.locator('tr[data-study-state="Mature, in another form Study has not shown"]');
  await expect(other.locator('td').nth(0)).toHaveText('1');
  await expect(other.locator('td').nth(1)).toHaveText('0');
  await expect(other.locator('td').nth(2)).toHaveText('0.0');

  const againTable = page.getByRole('table', { name: /Again rate on Mature reviews/ });
  await expect(againTable).toBeVisible();
  for (const header of ['Context', 'Reviews', 'Again', 'Again rate']) {
    await expect(againTable.getByRole('columnheader', { name: header, exact: true })).toBeVisible();
  }
  const withContext = againTable.locator('tr[data-study-context="With a Review context"]');
  await expect(withContext.getByRole('rowheader', { name: 'With a Review context' })).toBeVisible();
  await expect(withContext.locator('td').nth(0)).toHaveText('4');
  await expect(withContext.locator('td').nth(1)).toHaveText('1');
  await expect(withContext.locator('td').nth(2)).toHaveText('25.0');
  const withIntroducing = againTable.locator('tr[data-study-context="With the introducing sentence"]');
  await expect(withIntroducing.getByRole('rowheader', { name: 'With the introducing sentence' })).toBeVisible();
  await expect(withIntroducing.locator('td').nth(0)).toHaveText('2');
  await expect(withIntroducing.locator('td').nth(1)).toHaveText('1');
  await expect(withIntroducing.locator('td').nth(2)).toHaveText('50.0');
  await expect(page.locator('[data-study-evidence-readiness]'))
    .toContainText('66.7% (4 of 6 Mature reviews used a Review context)');
  await expect(page.locator('[data-study-evidence-waiting]'))
    .toHaveText('2 new words are waiting for a sentence you\'ve read.');
});

test('the Study evidence table fits a phone viewport', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page);
  await page.goto('/de/study/evidence');
  await expect(page.getByRole('table', { name: /Lookups per 100 Encounters/ })).toBeVisible();
  await expect(page.getByRole('table', { name: /Again rate on Mature reviews/ })).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});
