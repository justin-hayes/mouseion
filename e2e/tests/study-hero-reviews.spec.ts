import { expect, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.startsWith('compact');

// The fixture server for this file seeds two German reviews due today.
test.describe('Study overview focus card with reviews due', () => {
  test('shows the real due count and enters the run from its action', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');

    const hero = page.locator('#study-hero');
    if (!isCompact()) {
      await expect(hero).toBeHidden();
      await expect(page.getByRole('button', { name: 'Start all' })).toBeVisible();
      return;
    }

    // French's New word leads until it is Paused; German's due reviews then do.
    await page.locator('#study-overview .study-overview__row[data-language="fr"]').getByRole('button', { name: 'Paused' }).click();

    await expect(hero).toBeVisible();
    await expect(hero).toHaveAttribute('data-language', 'de');
    await expect(hero.locator('.study-hero__language')).toHaveText('German');
    await expect(hero.locator('.study-hero__count')).toHaveText('2');
    await expect(hero).toContainText('reviews due');
    await expect(hero).not.toContainText('Reviews done');

    const review = hero.getByRole('link', { name: 'Review 2 words' });
    await expect(review).toHaveAttribute('href', '/de/study?run=1');
    await expect(page.locator('#study-run-start')).toBeHidden();

    for (const text of [hero.locator('.study-hero__language'), hero.locator('.study-hero__figure'), review]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }

    await review.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('run') === '1');
  });
});
