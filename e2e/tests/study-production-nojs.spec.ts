import { expect, signIn, test } from '../support/test';

// Without JavaScript Show answer is an ordinary GET whose address names the
// revealed answer. The server renders the single-face Production card and the
// browser moves its focus navigation start point to the answer (ticket #3589).
test.use({ javaScriptEnabled: false });

test('Show answer renders the single-face Production card and focuses its answer', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.locator('#study-more')).toBeHidden();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1');

  const sentence = page.locator('#study-production-sentence');
  await expect(sentence.locator('.study-card__target')).toBeVisible();
  await expect(sentence.locator('.study-card__target')).toHaveText('Haus');
  await expect(sentence.locator('.study-card__blank')).toBeHidden();
  await expect(page.locator('.study-card__sentence')).toHaveCount(1);
  await expect(page.locator('#study-production-pos')).toBeHidden();
  await expect(page.locator('.study-card__face #study-production-answer')).toHaveCount(1);
  await expect(page.locator('#study-production-headword')).toBeVisible();
  await expect(page.locator('#study-production-gloss')).toBeVisible();
  await expect(page.locator('.study-card__back')).toHaveCount(0);
  await expect(page.locator('#study-production-answer')).toBeFocused();
  await expect(page.locator('#study-production-answer')).toHaveCSS('outline-style', 'none');

  // The answer side's More menu opens as a native disclosure without
  // JavaScript, ordering Don't practise producing, Discard then Report.
  const more = page.locator('#study-more');
  await expect(more).toBeVisible();
  await expect(page.locator('#study-more > summary')).not.toHaveAttribute('aria-keyshortcuts', /.*/);
  await expect(page.locator('#study-more .study-key')).toBeHidden();
  await page.locator('#study-more > summary').click();
  await expect(more).toHaveAttribute('open', '');
  const moreActions = more.locator('.study-more__actions > *');
  await expect(moreActions).toHaveCount(4);
  await expect(moreActions.nth(0).locator('#study-dont-practise-producing')).toBeVisible();
  await expect(moreActions.nth(1).locator('#study-discard')).toBeVisible();
  await expect(moreActions.nth(2).locator('#study-mark-known')).toBeVisible();
  await expect(moreActions.nth(3)).toHaveAttribute('id', 'study-report');
  await expect(moreActions.nth(3).locator('summary')).toBeVisible();
  const report = more.locator('#study-report');
  await expect(report.locator('summary')).toHaveText('Report Haus (noun)');
  await report.locator('summary').click();
  await expect(report).toHaveAttribute('open', '');
  await expect(report.locator('form')).toBeVisible();
  await expect(report.locator('input[name="kind"][value="wrong_word"]')).toBeChecked();
  await expect(report.locator('input[name="kind"][value="unsuitable_context"]')).toBeVisible();
  await report.locator('summary').click();
  await expect(report).not.toHaveAttribute('open', '');

  // Discard from the menu holds the word, removes its Production plan entry
  // and offers Undo; Undo restores the card.
  await page.locator('#study-discard').click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && !!url.searchParams.get('discarded'));
  await expect(page.locator('#study-discarded')).toBeVisible();
  await expect(page.locator('#study-discarded')).toContainText('Discarded Haus (noun) everywhere.');
  await expect(page.locator('#study-production-sentence')).toContainText('Wald');
  await page.locator('#study-discarded-undo').click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('discarded'));
  await expect(page.locator('#study-discarded')).toHaveCount(0);
  await expect(page.locator('#study-production-sentence')).toContainText('Haus');

  // Reveal the restored card again, then discard its production practice.
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#study-production-answer')).toBeVisible();
  await page.locator('#study-more > summary').click();

  // Don't practise producing on the answer side excludes the word; the Undo
  // notice keeps the next rendered Production card and its answer state.
  const dontPractise = page.locator('#study-dont-practise-producing');
  await expect(dontPractise).toBeVisible();
  await expect(dontPractise).toContainText("Don't practise producing Haus (noun)");
  await dontPractise.click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && !!url.searchParams.get('production-undo'));
  await expect(page.locator('#study-production-choice-undo')).toBeVisible();
  await expect(page.locator('#study-production-choice-undo')).toContainText('Stopped practising producing Haus (noun).');
  await expect(page.locator('#study-production-sentence')).toContainText('Wald');
  await expect(page.locator('#study-production-answer')).toBeHidden();

  await page.locator('#study-production-choice-undo-button').click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('production-undo'));
  await expect(page.locator('#study-production-choice-undo')).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.locator('#study-production-sentence')).toContainText('Haus');

  // Grade the Production card; the next planned Production card comes next.
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#study-production-answer')).toBeVisible();
  await page.getByRole('button', { name: 'Got it' }).click();
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.locator('#study-production-sentence')).toContainText('Wald');
  await expect(page.locator('#study-production-translation')).toHaveText('The forest is quiet.');
});
