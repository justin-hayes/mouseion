import { expect, signIn, test } from '../support/test';

// Without JavaScript every Study control is still an ordinary form: the card is
// revealed and graded, and no shortcut hint or script-only control is shown.
test.use({ javaScriptEnabled: false });

test('the Study session reveals and grades a card without JavaScript', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  const progress = page.getByRole('progressbar', { name: 'Batch progress' });
  await expect(progress).toHaveAttribute('aria-valuenow', '0');
  const show = page.getByRole('button', { name: 'Show answer' });
  await expect(show.locator('.study-key')).toBeHidden();
  await expect(show).not.toHaveAttribute('aria-keyshortcuts', /.*/);
  await show.click();

  await expect(page.locator('#study-gloss')).toBeVisible();
  const gotIt = page.getByRole('button', { name: /^Got it/ });
  await expect(gotIt.locator('.study-key')).toBeHidden();
  await page.locator('#study-report summary').click();
  await expect(page.getByRole('button', { name: 'Send report' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Cancel' })).toHaveCount(0);

  await gotIt.click();
  await expect(progress).toHaveAttribute('aria-valuenow', '1');
  await expect(page.locator('#study-gloss')).toHaveCount(0);
});
