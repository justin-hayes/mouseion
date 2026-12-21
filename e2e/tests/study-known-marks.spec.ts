import { expect, signIn, test } from '../support/test';
import { openMore } from '../support/study';

// Marks a word known from its recognition card's More menu and uses the Undo
// offered on the next card. The Study session fixture seeds Buch as the due
// recognition review, so Today serves it first and the new-word card follows
// the mark.
async function markWordKnownAndUndo(page: import('@playwright/test').Page) {
  await signIn(page);
  await page.goto('/de/study');
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await openMore(page);

  const mark = page.locator('#study-mark-known');
  await expect(mark).toBeVisible();
  await expect(mark).toContainText('Mark Buch (noun) as known for recognition everywhere');
  await expect(mark.locator('kbd')).toHaveCount(0);
  await expect(page.locator('#study-mark-known .study-key')).toHaveCount(0);
  await expect(mark).not.toHaveAttribute('aria-keyshortcuts', /.*/);
  await mark.click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && !!url.searchParams.get('known_batch'));
  await expect(page.locator('#study-known-mark')).toBeVisible();
  await expect(page.locator('#study-known-mark')).toContainText('Marked Buch known.');
  await expect(page.locator('#study-known-mark input[name="back"]')).toHaveValue('/de/study');
  await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();

  await page.locator('#study-known-mark-undo').click();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('known_batch'));
  await expect(page.locator('#study-notice')).toHaveText('Undone.');
  await expect(page.locator('#study-known-mark')).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
}

test('Mark as known from a recognition card More menu offers Undo on the next card and undoes', async ({ page }) => {
  await markWordKnownAndUndo(page);
});

test.describe('without JavaScript', () => {
  test.use({ javaScriptEnabled: false });

  test('Mark as known from a recognition card More menu offers Undo on the next card and undoes', async ({ page }) => {
    await markWordKnownAndUndo(page);
  });
});
