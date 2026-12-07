import { expect, signIn, test } from '../support/test';

// The usual fixture learner has Reading time only from long before the last six
// Reading days, so Reading shows no Reading time panel: no heading, no zero
// bars, no empty-state copy.
test.describe('Reading without Reading time', () => {
  test('renders no Reading time panel', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    await expect(page.getByRole('heading', { name: 'Reading', level: 1 })).toBeVisible();
    await expect(page.locator('#reading-time')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Reading time' })).toHaveCount(0);
    await expect(page.locator('.reading-time__bar')).toHaveCount(0);
  });
});
