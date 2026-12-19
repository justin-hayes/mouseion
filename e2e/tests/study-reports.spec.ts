import { expect, Page, test } from '../support/test';
import { openMore } from '../support/study';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// The fixture server for this spec seeds extra new words for its tests and is
// shared by the tests of this file. Every test sets up its own state with
// openRevealedCard, which reveals the answer of the card that is due. A report
// takes its word's plan entry out of Today and does not put it back, so each
// test reports at most one word and the fixture has enough planned words for
// every test.
async function openRevealedCard(page: Page) {
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Show answer' }).click();
}

// openReport opens the card's More menu and then its nested Report disclosure.
async function openReport(page: Page) {
  await openMore(page);
  await page.locator('#study-report > summary').click();
}

test.describe('Study reports', () => {
  test('reports a wrong word after Show answer, goes on to the next card and lists the report', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    // Report waits for Show answer, inside the More menu.
    await expect(page.locator('#study-more')).not.toBeVisible();
    await expect(page.locator('#study-report')).not.toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-more')).toBeVisible();
    const reported = await page.locator('#study-headword').innerText();

    // Both kinds are shown, and Wrong word is the default.
    await openReport(page);
    await expect(page.locator('#study-report > summary')).toContainText(/^Report .+ \(noun\)$/);
    await expect(page.getByRole('radio', { name: /Wrong word/ })).toBeChecked();
    await expect(page.getByRole('radio', { name: /Unsuitable context/ })).toBeEnabled();
    await page.getByLabel('Note (optional)').fill('The highlighted word is another word here.');
    await page.getByRole('button', { name: 'Send report' }).click();

    // The next card appears, and the reported word is held on the details page.
    await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
    await expect(page.locator('#study-held')).toHaveCount(0);
    await page.getByRole('button', { name: 'Show answer' }).click();
    expect(await page.locator('#study-headword').innerText()).not.toBe(reported);

    // Reported words lives on the language's Study details page, beside the
    // held count.
    await page.goto('/de/study/details');
    await expect(page.locator('#study-details-held')).toContainText('1 word is held');
    await page.getByRole('link', { name: 'Reported words in German' }).click();
    await expect(page).toHaveURL(/\/de\/study\/reports$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Reported words' })).toBeVisible();
    const entry = page.locator('#study-reports li');
    await expect(entry).toHaveCount(1);
    await expect(entry.getByRole('heading', { level: 2 })).toHaveText(reported);
    await expect(entry.locator('.study-card__target')).toBeVisible();
    await expect(entry).toContainText('The highlighted word is another word here.');
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);

    // The entry opens the remediation screen on the reported occurrence, not a
    // Book page.
    await entry.getByRole('link', { name: 'Repair this word' }).click();
    await expect(page).toHaveURL(/\/study\/reports\/[^/]+\/remediation$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Repair a reported word' })).toBeVisible();
    await expect(page.locator('.study-remediation')).toContainText('The highlighted word is another word here.');
    await expect(page.locator('.study-remediation > .reading-text')).toHaveCount(1);
    // The Current reading's Book is repaired like any other; the preview and
    // confirmation are covered over HTTP against Postgres.
    await expect(page.getByRole('button', { name: 'Preview correction' })).toBeVisible();
    await page.goto('/de/study/reports');

    // Dismissing the last report ends it and returns to the overview with the
    // completion message; the reported words list is empty afterwards.
    await entry.getByRole('button', { name: 'Dismiss' }).click();
    await expect(page).toHaveURL(/\/study\?finished=reports&language=de$/);
    await expect(page.locator('#study-completion-notice')).toHaveText('German: no reported words left.');
    await page.goto('/de/study/reports');
    await expect(page.locator('#study-reports')).toHaveCount(0);
    await expect(page.locator('#study-reports-empty')).toBeVisible();
    await page.goto('/de/study/details');
    await expect(page.locator('#study-details-held')).toHaveCount(0);
  });

  test('reports an unsuitable context, sees the reported card once more and goes on with Next', async ({ page }) => {
    await signIn(page);
    await openRevealedCard(page);
    const reported = await page.locator('#study-headword').innerText();
    const sentence = await page.locator('.study-card__sentence').innerText();

    await openReport(page);
    await page.getByRole('radio', { name: /Unsuitable context/ }).check();
    await page.getByRole('button', { name: 'Send report' }).click();

    // The reported card stays on screen, with its answer side and a Next control.
    await expect(page.locator('#study-reported')).toContainText('Reported as an unsuitable context');
    await expect(page.locator('.study-card__sentence')).toHaveText(sentence);
    await expect(page.locator('#study-headword')).toHaveText(reported);

    // Next goes on to another word; the reported one is not held.
    const reportedUrl = page.url();
    await page.locator('#study-reported-next').click();
    await expect(page.locator('#study-reported')).toHaveCount(0);
    await page.getByRole('button', { name: 'Show answer' }).click();
    expect(await page.locator('#study-headword').innerText()).not.toBe(reported);

    // Moving on ended the offer: back on the reported card, Undo is gone.
    await page.goto(reportedUrl);
    await expect(page.locator('#study-reported-undo')).toHaveCount(0);
  });

  test('undoes an unsuitable-context report while its card is shown', async ({ page }) => {
    await signIn(page);
    await openRevealedCard(page);
    const reported = await page.locator('#study-headword').innerText();

    await openReport(page);
    await page.getByRole('radio', { name: /Unsuitable context/ }).check();
    await page.getByRole('button', { name: 'Send report' }).click();
    await expect(page.locator('#study-reported')).toBeVisible();

    await page.locator('#study-reported-undo').click();

    // The report has ended and its plan entry stays removed, so the next
    // planned card is served instead of the reported one.
    await expect(page.locator('#study-reported')).toHaveCount(0);
    await expect(page.locator('#study-headword')).not.toHaveText(reported);
  });

  test('a card with Report open fits a phone viewport and keeps its controls reachable', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 667 });
    await signIn(page);
    await openRevealedCard(page);
    await openReport(page);

    // While the More menu and its nested Report are both open the grades step
    // back into the page; closing More with Report still open returns them to
    // their fixed bar.
    const gradesPosition = () => page.locator('.study-grades').evaluate(el => getComputedStyle(el).position);
    expect(await gradesPosition()).toBe('static');
    await page.locator('#study-more > summary').click();
    await expect(page.locator('#study-more')).not.toHaveAttribute('open', '');
    await expect(page.locator('#study-report')).toHaveAttribute('open', '');
    expect(await gradesPosition()).toBe('fixed');
    await page.locator('#study-more > summary').click();
    await expect(page.locator('#study-more')).toHaveAttribute('open', '');

    const overflow = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(await overflow()).toBeLessThanOrEqual(0);

    // Every control of the open Report form is inside the viewport's width and
    // can be scrolled to and used.
    for (const control of [
      page.getByRole('radio', { name: /Wrong word/ }),
      page.getByRole('radio', { name: /Unsuitable context/ }),
      page.getByLabel('Note (optional)'),
      page.getByRole('button', { name: 'Send report' }),
    ]) {
      await control.scrollIntoViewIfNeeded();
      const box = await control.boundingBox();
      expect(box).not.toBeNull();
      expect(box!.x).toBeGreaterThanOrEqual(0);
      expect(box!.x + box!.width).toBeLessThanOrEqual(375);
    }

    // The reported card's Undo and Next stay reachable too.
    await page.getByRole('radio', { name: /Unsuitable context/ }).check();
    await page.getByRole('button', { name: 'Send report' }).click();
    await expect(page.locator('#study-reported')).toBeVisible();
    expect(await overflow()).toBeLessThanOrEqual(0);
    for (const control of [page.locator('#study-reported-undo'), page.locator('#study-reported-next')]) {
      await control.scrollIntoViewIfNeeded();
      const box = await control.boundingBox();
      expect(box).not.toBeNull();
      expect(box!.x).toBeGreaterThanOrEqual(0);
      expect(box!.x + box!.width).toBeLessThanOrEqual(375);
    }
    await page.locator('#study-reported-undo').click();
    await expect(page.locator('#study-reported')).toHaveCount(0);
  });
});
