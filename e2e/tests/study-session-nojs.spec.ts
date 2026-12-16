import { expect, signIn, test } from '../support/test';

// Without JavaScript every Study control is still an ordinary form: the card is
// revealed and graded, and no shortcut hint or script-only control is shown.
test.use({ javaScriptEnabled: false });

test('the Study session reveals and grades a blended review, new word and Production card without JavaScript', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await expect(page.getByRole('progressbar', { name: 'Batch progress' })).toHaveCount(0);
  await expect(page.locator('#study-forecast')).toHaveText(/^About \d+ reviews? tomorrow$/);
  await page.getByRole('button', { name: 'No new words today' }).click();
  await expect(page.getByRole('button', { name: 'Undo No new words today' })).toBeVisible();
  await page.getByRole('button', { name: 'Undo No new words today' }).click();
  await expect(page.getByRole('button', { name: 'No new words today' })).toBeVisible();

  // The blended session starts with the recognition review.
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
  await expect(page.locator('#study-more')).toBeHidden();
  const show = page.getByRole('button', { name: 'Show answer' });
  await expect(show.locator('.study-key')).toBeHidden();
  await expect(show).not.toHaveAttribute('aria-keyshortcuts', /.*/);
  await show.click();

  await expect(page.locator('#study-gloss')).toBeVisible();
  const gotIt = page.getByRole('button', { name: /^Got it/ });
  await expect(gotIt.locator('.study-key')).toBeHidden();
  const more = page.locator('#study-more');
  await expect(more).toBeVisible();
  await expect(page.locator('#study-more > summary')).not.toHaveAttribute('aria-keyshortcuts', /.*/);
  await expect(page.locator('#study-more .study-key')).toBeHidden();
  await page.locator('#study-more > summary').click();
  await expect(more).toHaveAttribute('open', '');
  const moreActions = more.locator('.study-more__actions > *');
  await expect(moreActions.nth(0).locator('#study-practise-producing')).toBeVisible();
  await expect(moreActions.nth(1).locator('#study-discard')).toBeVisible();
  await expect(moreActions.nth(2).locator('summary')).toBeVisible();
  await page.locator('#study-report > summary').click();
  await expect(page.getByRole('button', { name: 'Send report' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Cancel' })).toHaveCount(0);

  await gotIt.click();
  await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
  await expect(page.locator('#study-gloss')).toBeHidden();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#study-gloss')).toBeVisible();
  await page.getByRole('button', { name: /^Got it/ }).click();

  // The Production card follows in the same session, and its Show answer
  // renders its answer in place. Answering it lands on the overview with the
  // completion message.
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.locator('#study-production-sentence')).toContainText('Wald');
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#study-production-answer')).toBeVisible();
  await expect(page.locator('#study-production-gloss')).toHaveText('forest');
  await page.getByRole('button', { name: /^Got it/ }).click();
  for (let i = 0; i < 5; i++) {
    if ((await page.getByRole('button', { name: 'Show answer' }).count()) === 0) break;
    await page.getByRole('button', { name: 'Show answer' }).first().click();
    await page.getByRole('button', { name: /^Got it/ }).click();
  }
  await expect(page).toHaveURL(url => url.pathname === '/study' && url.searchParams.get('finished') === 'today' && url.searchParams.get('language') === 'de');
  await expect(page.locator('#study-completion-notice')).toHaveText("German: today's study is complete.");
});
