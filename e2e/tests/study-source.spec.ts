import { expect, signIn, test } from '../support/test';

// The fixture server for this spec shows Fluency contexts whose sentences come
// from no Book, so the card has no "From" line to add.
test('the Study card shows no source line when its sentence has no Book', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Not today' }).click();

  await expect(page.getByRole('heading', { level: 2, name: 'Fluency' })).toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await expect(page.locator('#fluency-gloss')).toBeVisible();
  await expect(page.locator('[data-study-context-source]')).toHaveCount(0);
});
