import { expect, isCompactProject, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = isCompactProject;

// The fixture server for this file seeds a German session Today can serve: one
// due review, three new words and one first Production attempt.
test.describe('Study overview focus card with reviews due', () => {
  test('shows the real due count and opens German Today from its action', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');

    const hero = page.locator('#study-hero');
    if (!isCompact()) {
      await expect(hero).toBeHidden();
      return;
    }

    await page.goto('/fr/study/details');
    await page.getByRole('group', { name: /^French Study status:/ }).getByRole('button', { name: 'Paused', exact: true }).click();
    await expect(page).toHaveURL(/\/fr\/study\/details\?saved=status$/);
    await page.goto('/study');
    await expect(hero).toBeVisible();
    await expect(hero).toHaveAttribute('data-language', 'de');
    await expect(hero.locator('.study-hero__language')).toHaveText('German');
    await expect(hero.locator('.study-hero__count')).toHaveText('5');
    await expect(hero).toContainText('cards left');
    await expect(hero).not.toContainText('Cards done');

    const action = hero.getByRole('link', { name: 'Continue' });
    await expect(action).toHaveAttribute('href', '/de/study');
    for (const text of [hero.locator('.study-hero__language'), hero.locator('.study-hero__figure'), action]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    await action.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('run'));
  });
});
