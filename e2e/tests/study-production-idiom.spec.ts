import { expect, signIn, test } from '../support/test';
import { revealInPlace } from '../support/study';

test.describe('Production choice on an Idiom card', () => {
  test('an Idiom recognition card never offers Practise producing', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click());
    await expect(page.locator('#study-headword')).toContainText('ins Gras beißen');
    await expect(page.locator('#study-kind')).toBeVisible();
    await expect(page.locator('#study-kind')).toHaveText('idiom');
    await expect(page.locator('#study-practise-producing')).toHaveCount(0);
    await expect(page.locator('#study-dont-practise-producing')).toHaveCount(0);
  });

  test.describe('without JavaScript', () => {
    test.use({ javaScriptEnabled: false });

    test('the Idiom answer side never offers Practise producing', async ({ page }) => {
      await signIn(page);
      await page.goto('/de/study');

      await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Show answer' }).click();
      await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1');
      await expect(page.locator('.study-card__back')).toBeVisible();
      await expect(page.locator('#study-headword')).toContainText('ins Gras beißen');
      await expect(page.locator('#study-kind')).toBeVisible();
      await expect(page.locator('#study-kind')).toHaveText('idiom');
      await expect(page.locator('#study-practise-producing')).toHaveCount(0);
      await expect(page.locator('#study-dont-practise-producing')).toHaveCount(0);
    });
  });
});
