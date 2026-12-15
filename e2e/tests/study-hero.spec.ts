import { expect, isCompactProject, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = isCompactProject;

test.describe('Study overview focus card', () => {
  test('shows the next language with its new words left at compact width only', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await page.goto('/study');

    const hero = page.locator('#study-hero');
    if (!isCompact()) {
      await expect(hero).toBeHidden();
      return;
    }

    await expect(hero).toBeVisible();
    await expect(hero).toHaveAttribute('data-language', 'de');
    await expect(hero.locator('.study-hero__language')).toHaveText('German');
    await expect(hero).toContainText('new words left in today\'s plan');
    const rowWords = await page.locator('#study-overview .study-overview__row[data-language="de"] .study-overview__new-words').innerText();
    const words = rowWords.match(/^\d+/)?.[0];
    expect(words).toBeTruthy();
    await expect(hero.locator('.study-hero__count')).toHaveText(words!);

    const action = hero.getByRole('link', { name: 'Continue' });
    await expect(action).toHaveAttribute('href', '/de/study');
    for (const text of [hero.locator('.study-hero__language'), hero.locator('.study-hero__figure'), action]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    await action.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('run'));
  });
});
