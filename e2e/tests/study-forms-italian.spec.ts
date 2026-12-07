import { expect, signIn, test } from '../support/test';

// The fixture server's dictionary index holds the Italian verb andare with its
// principal parts, so its card shows "Verb · vado, andai, andato (essere)" once
// the answer is revealed, and never on the question side.
test('Italian verb card shows its principal parts and auxiliary on the answer side', async ({ page }) => {
  await signIn(page);
  await page.goto('/it/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  await expect(page.locator('[data-study-forms]')).not.toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#study-headword')).toHaveText('andare');
  const forms = page.locator('[data-study-forms]');
  await expect(forms).toBeVisible();
  await expect(forms).toHaveText('vado, andai, andato (essere)');
  await expect(forms).toHaveAttribute('lang', 'it');
  await expect(page.locator('.study-card__pos')).toHaveText('Verb · vado, andai, andato (essere)');
});
