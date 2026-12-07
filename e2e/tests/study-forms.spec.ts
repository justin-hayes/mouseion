import { expect, signIn, test } from '../support/test';

// The fixture server's dictionary index holds Haus with its article and plural,
// so its card shows "Noun · das Haus, die Häuser" once the answer is revealed,
// never on the question side, and the page credits Wiktionary.
test('Study card shows the word forms on the answer side only', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  let found = false;
  for (let i = 0; i < 4; i++) {
    await expect(page.locator('[data-study-forms]')).not.toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    if ((await page.locator('#study-headword').innerText()) === 'Haus') {
      const forms = page.locator('[data-study-forms]');
      await expect(forms).toBeVisible();
      await expect(forms).toHaveText('das Haus, die Häuser');
      await expect(forms).toHaveAttribute('lang', 'de');
      await expect(page.locator('.study-card__pos')).toHaveText('Noun · das Haus, die Häuser');
      await expect(page.getByText(/Dictionary data is derived from Wiktionary/)).toHaveCount(1);
      found = true;
      break;
    }
    await page.getByRole('button', { name: 'Got it' }).click();
  }
  expect(found, 'the fixture batch includes Haus').toBe(true);
});
