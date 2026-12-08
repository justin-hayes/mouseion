import { expect, Page, signIn, test } from '../support/test';

// done declines the fixture's New-word batch, so German's Today is Done and
// offers Keep going.
async function done(page: Page) {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Not today' }).click();
  await expect(page.getByRole('link', { name: 'Keep going' })).toBeVisible();
}

test.describe('Keep going', () => {
  test('serves Early reviews after Done, keeps the learner there, and ends itself', async ({ page }) => {
    await done(page);
    await page.getByRole('link', { name: 'Keep going' }).click();

    // The focus layout: a Keep going header and End session, no main navigation.
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    await expect(page.locator('#study-keep-going-label')).toHaveText('Keep going');
    await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
    await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);

    // An Early review: the answer is hidden until Show answer.
    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
    await expect(page.locator('.study-card__target')).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-gloss')).toBeVisible();

    // End session leaves at any time.
    await page.getByRole('link', { name: 'End session' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/study');
    await page.goto('/de/study/keep-going');

    // Grading stays in Keep going and moves on to the next Early review.
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    await expect(page.locator('#study-keep-going-label')).toHaveText('Keep going');
    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();

    // The last Early review goes too.
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');

    // The Early reviews run out and Keep going introduces its ready new words
    // one at a time, on the same introduction card.
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    for (let i = 0; i < 10; i++) {
      if (await page.getByRole('heading', { name: 'Nothing worth studying now' }).isVisible()) break;
      await page.getByRole('button', { name: 'Show answer' }).click();
      await expect(page.getByRole('button', { name: 'Already known' })).toBeVisible();
      await page.getByRole('button', { name: 'Got it' }).click();
      await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    }

    // No candidate remains: Keep going ends itself with its own view.
    await expect(page.getByRole('heading', { name: 'Nothing worth studying now' })).toBeVisible();
    await page.getByRole('link', { name: 'Back to Study' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study');
  });
});
