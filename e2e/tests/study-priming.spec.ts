import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// Priming is still reached from the Study page until #4091 retires its link;
// its picker starts the Coming-up Checklist flow, which checks its words on a
// Checklist page before serving Primer cards (ADR 0191 §2-§6).
test.describe('Study Priming', () => {
  test('the Study page links to Priming, a span is chosen, the Checklist page is confirmed and a card is answered', async ({ page }) => {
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
    await expect(page.locator('#study-done-priming').getByRole('link', { name: 'Priming' })).toBeVisible();

    const link = page.locator('#study-priming-link');
    await expect(link).toBeVisible();
    await expect(link.getByRole('link', { name: 'Prime for upcoming reading' })).toBeVisible();
    await expect(page.locator('#study-priming-source')).toContainText('Der lange Weg nach Hause');
    await expect(page.locator('#study-priming-words')).toHaveText('12 words to prime');
    await link.getByRole('link', { name: 'Prime for upcoming reading' }).click();

    // The old span choice still works; starting lands on the Checklist session.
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
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=/);

    // The Checklist page asks before any card: every word starts Already known.
    const words = page.locator('#study-checklist-words > li');
    await expect(words).toHaveCount(12);
    await expect(words.first()).toContainText('der Tisch');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);
    for (const toggle of await words.getByRole('checkbox', { name: /Not yet/ }).all()) {
      await toggle.check();
    }
    await page.locator('#study-checklist-confirm').click();

    // The card step serves the Not-yet cards with "N of M" progress.
    await expect(page.locator('#study-primer-headword')).toHaveText('der Tisch');
    await expect(page.locator('#study-checklist-coming-up-progress-label')).toHaveText('Word 1 of 12');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);

    // Answer one card, then leave at the next: the way out is at any card.
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-primer-gloss')).toHaveText('the meaning of tisch');
    await page.getByRole('button', { name: /^Got it/ }).click();
    await expect(page.locator('#study-checklist-coming-up-progress-label')).toHaveText('Word 2 of 12');
    await page.getByRole('link', { name: 'Leave session' }).click();

    // Leaving returns to the Coming-up picker; a session is never resumed.
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up$/);
    await expect(page.locator('#study-checklist-coming-up-heading')).toHaveText('Coming up');
  });

  test('a Primer card has no Already known and its repeat starts on the front', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/priming');
    await page.getByRole('button', { name: 'Start priming' }).click();
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=/);

    // The first test retired one word; the rest still need their Checklist page.
    const words = page.locator('#study-checklist-words > li');
    await expect(words.first()).toBeVisible();
    const firstRow = await words.first().textContent();
    await words.first().getByRole('checkbox', { name: /Not yet/ }).check();
    await page.locator('#study-checklist-confirm').click();

    const headword = page.locator('#study-primer-headword');
    await expect(headword).toBeVisible();
    const first = await headword.textContent();
    expect(firstRow ?? '').toContain(first ?? '');
    await expect(page.locator('#study-primer-already-known')).toHaveCount(0);
    await expect(page.locator('#study-pre-screened')).toHaveCount(0);
    await expect(page.getByText('Already known')).toHaveCount(0);
    await expect(page.getByRole('button', { name: placeName(first) })).toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-primer-already-known')).toHaveCount(0);
    await expect(page.getByText('Already known')).toHaveCount(0);
    await expect(page.locator('#study-primer-gloss')).toHaveText(`the meaning of ${nameOf(first).toLowerCase()}`);

    // Again repeats the card on the front, without Already known.
    await page.getByRole('button', { name: /^Again/ }).click();
    await expect(headword).toHaveText(first ?? '');
    await expect(page.locator('#study-primer-already-known')).toHaveCount(0);
    await expect(page.getByText('Already known')).toHaveCount(0);
    await expect(page.locator('.study-card__back')).toBeHidden();
  });
});

function nameOf(headword: string | null): string {
  return (headword ?? '').replace(/^(der|die|das)\s+/, '');
}

function placeName(headword: string | null): string {
  return `Never study ${nameOf(headword)}`;
}
