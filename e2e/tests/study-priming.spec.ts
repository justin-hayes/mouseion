import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// Priming is its own Study surface beside Today (ADR 0190 §1-§3, §9; ticket
// #4028): Today offers no Primer batch and a Done Today links to Priming, a
// session serves every ready word in rank order with "N of M" progress, and the
// learner may leave at any card.
test.describe('Study Priming', () => {
  test('the Study page links to Priming, a span is chosen, a card is answered and the session left', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    // Today offers no Primer batch. Its New-word batch, if one is on offer,
    // takes the focus layout; declining it reaches the Done Today.
    await expect(page.locator('#study-primer-batch-heading')).toHaveCount(0);
    const decline = page.getByRole('button', { name: 'Not today' });
    if ((await decline.count()) > 0) {
      await decline.first().click();
    }
    await expect(page.locator('#study-finished')).toBeVisible();
    await expect(page.locator('#study-done-priming').getByRole('link', { name: 'Prime for upcoming reading' })).toBeVisible();

    const link = page.locator('#study-priming-link');
    await expect(link).toBeVisible();
    await expect(link.getByRole('link', { name: 'Prime for upcoming reading' })).toBeVisible();
    await expect(page.locator('#study-priming-source')).toContainText('Der lange Weg nach Hause');
    await expect(page.locator('#study-priming-words')).toHaveText('12 words to prime');
    await link.getByRole('link', { name: 'Prime for upcoming reading' }).click();

    // The span choice: three spans by approximate pages, the 25-page one chosen.
    await expect(page).toHaveURL(/\/de\/study\/priming$/);
    await expect(page.locator('#study-priming-heading')).toHaveText('Prime for upcoming reading');
    await expect(page.locator('#study-priming-source')).toContainText('Der lange Weg nach Hause');
    await expect(page.locator('#study-priming-words')).toHaveText('12 Primer words in the default span.');
    const spans = page.locator('.study-priming__span');
    await expect(spans).toHaveCount(3);
    await expect(spans.nth(0)).toContainText('About 10 pages');
    await expect(spans.nth(1)).toContainText('About 25 pages');
    await expect(spans.nth(2)).toContainText('About 60 pages');
    await expect(spans.nth(1).locator('input[type=radio]')).toBeChecked();
    await expect(spans.nth(0).locator('input[type=radio]')).not.toBeChecked();

    // Choose the short span and start the session.
    await spans.nth(0).locator('input[type=radio]').check();
    await page.getByRole('button', { name: 'Start priming' }).click();
    await expect(page).toHaveURL(/\/de\/study\/priming\/session\?session=/);
    await expect(page.locator('#study-primer-headword')).toHaveText('der Tisch');
    await expect(page.locator('#study-priming-progress-label')).toHaveText('Word 1 of 12');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);

    // Answer one card, then leave at the next: the way out is at any card.
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-primer-gloss')).toHaveText('the meaning of tisch');
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page.locator('#study-priming-progress-label')).toHaveText('Word 2 of 12');
    await page.getByRole('link', { name: 'Leave session' }).click();

    // Leaving returns to the span choice; a session is never resumed.
    await expect(page).toHaveURL(/\/de\/study\/priming$/);
    await expect(page.locator('#study-priming-heading')).toHaveText('Prime for upcoming reading');
  });
});
