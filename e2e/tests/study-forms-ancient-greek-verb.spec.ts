import { expect, signIn, test } from '../support/test';

// The fixture server's dictionary index holds the Ancient Greek verb λύω with
// its five principal parts after the present, so its card shows
// "Verb · λύω · λύσω · ἔλυσα · λέλυκα · λέλυμαι · ἐλύθην" once the answer is
// revealed, and never on the question side.
test('Ancient Greek verb card shows its principal parts on the answer side', async ({ page }) => {
  await signIn(page);
  await page.goto('/grc/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  await expect(page.locator('[data-study-forms]')).not.toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  const forms = page.locator('[data-study-forms]');
  await expect(forms).toBeVisible();
  await expect(forms).toHaveText('λύω · λύσω · ἔλυσα · λέλυκα · λέλυμαι · ἐλύθην');
  await expect(forms).toHaveAttribute('lang', 'grc');
  await expect(page.locator('.study-card__pos')).toHaveText('Verb · λύω · λύσω · ἔλυσα · λέλυκα · λέλυμαι · ἐλύθην');
});
