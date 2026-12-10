import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Study', () => {
  test('opens for a German learner, reports its new words and fits the screen', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    await expect(page.getByRole('heading', { level: 1, name: 'Study' })).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: 'New words' })).toBeVisible();
    // Opening the page asks for the next words to be prepared. The fixture
    // server prepares them at once.
    await expect(page.locator('#study-ready')).toHaveText('3 new words are ready.');
    await expect(page.locator('#study-offer')).toHaveText('3 new words are ready to learn.');

    // No page-level horizontal scroll, in the compact viewport or any other.
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
  });

  test('marks the Study tab as the current destination', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await navigation.getByRole('link', { name: 'Study', exact: true }).click();
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(navigation.getByRole('link', { name: 'Study', exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(navigation.getByRole('link', { name: 'Reading', exact: true })).not.toHaveAttribute('aria-current', 'page');
  });

  test('offers the New-word batch in the focus layout', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await expect(page.getByRole('button', { name: 'Learn these words' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Not today' })).toBeVisible();
    // No main navigation; a way out to Study.
    await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
  });

  test('takes the batch and grades each card with Show answer, Again and Got it', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await page.getByRole('button', { name: 'Learn these words' }).click();

    const noOverflow = async () => {
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    };

    // First word: the sentence shows the target word marked, the answer is
    // hidden until Show answer, and Got it moves on.
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('.study-card__target')).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await expect(page.getByRole('button', { name: 'Got it' })).toHaveCount(0);
    await noOverflow();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-gloss')).toBeVisible();
    await expect(page.locator('#study-translation')).toBeVisible();
    await expect(page.locator('#study-headword')).toBeVisible();
    await expect(page.locator('[data-study-context-source]')).toHaveText('From Der lange Weg nach Hause');
    await expect(page.getByRole('button', { name: 'Again' })).toBeVisible();
    await noOverflow();
    await page.getByRole('button', { name: 'Got it' }).click();

    // Second word: Again keeps it in learning to come back later today.
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Again' }).click();

    // Third word: Got it.
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Got it' }).click();

    // The third word completes the batch. Its summary says nothing about a
    // later repeat, and offers no next batch while the repeat is pending.
    await expect(page).toHaveURL(/\/de\/study\?batch=done$/);
    const summary = page.locator('#study-summary');
    await expect(summary.locator('#study-repeating')).toHaveCount(0);
    await expect(summary.getByRole('button', { name: 'Take another batch' })).toHaveCount(0);

    // Continue serves the pending repeat at once, and the batch ends when it is
    // Got it.
    await summary.getByRole('link', { name: 'Continue' }).click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('#study-gloss')).toBeHidden();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page.getByRole('button', { name: 'Show answer' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Learn these words' })).toHaveCount(0);
    await noOverflow();
  });

  test('serves Today at the language-prefixed address and the overview at /study', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(page.locator('#study-overview')).toBeVisible();
    await page.getByRole('link', { name: 'Continue German' }).click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Study' })).toBeVisible();
  });
});
