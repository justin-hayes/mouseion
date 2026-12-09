import { expect, signIn, test } from '../support/test';

// The fixture server's dictionary index holds the Ancient Greek adjective
// ἀγαθός with its head-template feminine and neuter, so its card shows
// "Adjective · ἀγαθός, ἀγαθή, ἀγαθόν" once the answer is revealed, and never on
// the question side. The line is Wiktionary-derived, so the page credits Wiktionary.
test('Ancient Greek adjective card shows its feminine and neuter on the answer side', async ({ page }) => {
  await signIn(page);
  await page.goto('/grc/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  await expect(page.locator('[data-study-forms]')).not.toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  const forms = page.locator('[data-study-forms]');
  await expect(forms).toBeVisible();
  await expect(forms).toHaveText('ἀγαθός, ἀγαθή, ἀγαθόν');
  await expect(forms).toHaveAttribute('lang', 'grc');
  await expect(page.locator('.study-card__pos')).toHaveText('Adjective · ἀγαθός, ἀγαθή, ἀγαθόν');
});
