import { expect, signIn, test } from '../support/test';

// Without JavaScript Show answer is an ordinary GET whose address names the
// revealed answer. The server renders the single-face Production card and the
// browser moves its focus navigation start point to the answer (ticket #3589).
test.use({ javaScriptEnabled: false });

test('Show answer renders the single-face Production card and focuses its answer', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Not today' }).click();
  await page.getByRole('link', { name: 'Keep going' }).click();
  await page.getByRole('button', { name: 'Show answer' }).click();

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

  // Don't practise producing on the answer side excludes the word; the Undo
  // notice keeps the next rendered card (Wald's recognition card) and its
  // no-JS revealed answer, and Undo returns there rather than re-selecting.
  const dontPractise = page.locator('#study-dont-practise-producing');
  await expect(dontPractise).toBeVisible();
  await expect(dontPractise).toContainText("Don't practise producing Haus (noun)");
  await dontPractise.click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && !!url.searchParams.get('production-undo'));
  await expect(page.locator('#study-production-choice-undo')).toBeVisible();
  await expect(page.locator('#study-production-choice-undo')).toContainText('Stopped practising producing Haus (noun).');
  await expect(page.locator('#study-production-heading')).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('.study-card__back')).toBeVisible();
  await expect(page.locator('#study-production-choice-undo')).toBeVisible();
  await page.locator('#study-production-choice-undo-button').click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going'
    && url.searchParams.get('answer') === '1'
    && !!url.searchParams.get('card')
    && !url.searchParams.get('production-undo'));
  await expect(page.locator('.study-card__back')).toBeVisible();
  // A fresh pull serves the restored Production card again.
  await page.goto('/de/study/keep-going');
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#study-production-answer')).toBeVisible();

  // Grade the Production card; the out-of-band recognition word comes next.
  await page.getByRole('button', { name: 'Got it' }).click();
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  const practise = page.locator('#study-practise-producing');
  await expect(practise).toBeVisible();
  await expect(practise).toContainText('Practise producing Wald (noun)');
  await practise.click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && url.searchParams.get('answer') === '1');
  await expect(page.locator('.study-card__back')).toBeVisible();
  await expect(page.locator('#study-practise-producing')).toHaveCount(0);
  const dontPractiseWald = page.locator('#study-dont-practise-producing');
  await expect(dontPractiseWald).toBeVisible();
  await expect(dontPractiseWald).toContainText("Don't practise producing Wald (noun)");

  // Excluding the included word from its revealed recognition card offers Undo
  // over the same revealed card, working without JavaScript.
  await dontPractiseWald.click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && url.searchParams.get('answer') === '1' && !!url.searchParams.get('production-undo'));
  await expect(page.locator('#study-production-choice-undo')).toBeVisible();
  await expect(page.locator('.study-card__back')).toBeVisible();
  await page.locator('#study-production-choice-undo-button').click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && url.searchParams.get('answer') === '1' && !url.searchParams.get('production-undo'));
  await expect(page.locator('.study-card__back')).toBeVisible();
  await expect(page.locator('#study-dont-practise-producing')).toBeVisible();
  await expect(page.locator('#study-practise-producing')).toHaveCount(0);

  // Grading the recognition card serves its Production card without JavaScript.
  await page.getByRole('button', { name: 'Got it' }).click();
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.locator('#study-production-sentence')).toContainText('Wald');
  await expect(page.locator('#study-production-translation')).toHaveText('The forest is quiet.');
});
