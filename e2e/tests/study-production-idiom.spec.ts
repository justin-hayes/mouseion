import { expect, signIn, test } from '../support/test';
import { openMore, revealInPlace } from '../support/study';

// The fixture server has no idiom switch, so an Idiom recognition card
// offers no Production choice and withholds Report; its More menu holds only
// Discard.
test.describe('Production choice on an Idiom card', () => {
  test('an Idiom recognition card never offers Practise producing', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click());
    await expect(page.locator('#study-headword')).toContainText('ins Gras beißen');
    await expect(page.locator('#study-kind')).toBeVisible();
    await expect(page.locator('#study-kind')).toHaveText('idiom');
    await expect(page.locator('#study-more')).toBeVisible();
    await openMore(page);
    const moreActions = page.locator('#study-more .study-more__actions > *');
    await expect(moreActions).toHaveCount(1);
    await expect(moreActions.nth(0).locator('#study-discard')).toBeVisible();
    await expect(page.locator('#study-report')).toHaveCount(0);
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
      await expect(page.locator('#study-more')).toBeVisible();
      await openMore(page);
      const moreActions = page.locator('#study-more .study-more__actions > *');
      await expect(moreActions).toHaveCount(1);
      await expect(moreActions.nth(0).locator('#study-discard')).toBeVisible();
      await expect(page.locator('#study-report')).toHaveCount(0);
      await expect(page.locator('#study-practise-producing')).toHaveCount(0);
      await expect(page.locator('#study-dont-practise-producing')).toHaveCount(0);
    });
  });
});
