import { expect, signIn, test } from '../support/test';

// The fixture server's dictionary index holds the Ancient Greek noun λόγος with
// its head-template genitive and gender, so its card shows
// "Noun · λόγος, λόγου, ὁ" once the answer is revealed, and never on the
// question side. The line is Wiktionary-derived, so the page credits Wiktionary.
test('Ancient Greek noun card shows its genitive and article on the answer side', async ({ page }) => {
  await signIn(page);
  await page.goto('/grc/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  await expect(page.locator('[data-study-forms]')).not.toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  const forms = page.locator('[data-study-forms]');
  await expect(forms).toBeVisible();
  await expect(forms).toHaveText('λόγος, λόγου, ὁ');
  await expect(forms).toHaveAttribute('lang', 'grc');
  await expect(page.locator('.study-card__pos')).toHaveText('Noun · λόγος, λόγου, ὁ');
});
