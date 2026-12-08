import { expect, signIn, test } from '../support/test';

// The worker seeds one French Book whose dependency-parsing analysis failed
// while the fixture server reports only German and Italian ready, and clears
// every other Book that needs action, so the Unavailable Book is the only Book
// the page could ever have counted as attention.
test.describe('Unavailable Books on Reading', () => {
  test('names them in a calm notice and leaves them out of Needs action', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    const notice = page.getByRole('region', { name: 'Unavailable books' });
    await expect(notice).toBeVisible();
    await expect(notice).toContainText("1 book can't be prepared:");
    await expect(notice).toContainText("Le livre indisponible can't be analysed on this server.");
    await expect(notice.getByRole('link', { name: 'Review books' })).toHaveAttribute('href', /#book-row-fixture-unavailable$/);

    await expect(page.getByRole('region', { name: 'Needs your attention' })).toHaveCount(0);
    await expect(page.locator('.attention-row')).toHaveCount(0);
    await expect(page.getByRole('navigation', { name: 'Filter books' }).getByRole('link', { name: /^Needs action/ })).toHaveText('Needs action · 0');
    await expect(page.locator('#site-header-activity')).not.toContainText('need attention');

    const row = page.locator('#book-row-fixture-unavailable');
    await expect(row.locator('.library-book__state')).toHaveAttribute('data-book-state', 'unavailable');
    await expect(row.locator('.library-book__state .status-pill')).toHaveText('Started');
    await expect(row.locator('.library-book__evidence')).toContainText('Analysis failed because dependency parsing is unavailable.');
    await expect(row.getByRole('button', { name: /Retry/ })).toHaveCount(0);
  });

  test('lists a failed Unavailable Book under Done on Activity with its note', async ({ page }) => {
    await signIn(page);
    await page.goto('/activity');

    await expect(page.locator('#activity-attention')).toHaveCount(0);
    const card = page.locator('#activity-done #activity-book-fixture-unavailable');
    await expect(card).toBeVisible();
    await expect(card).toContainText("This server can't analyse this Book's language. You can still read it without word counts.");
    await expect(card).not.toContainText('Ready to read');
  });
});
