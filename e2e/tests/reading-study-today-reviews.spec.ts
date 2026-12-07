import { expect, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);

// The fixture server for this file seeds two German reviews due today.
test.describe('Reading Study today panel with reviews due', () => {
  test('shows the real due count and enters the language in a Study run', async ({ page }) => {
    await signIn(page);
    // French's New word leads until it is Paused; German's due reviews then do.
    await page.goto('/study');
    await page.locator('#study-overview .study-overview__row[data-language="fr"]').getByRole('button', { name: 'Paused' }).click();
    await page.goto('/reading');

    const panel = page.getByRole('complementary', { name: 'Today' }).locator('#study-today');
    await expect(panel).toBeVisible();
    await expect(panel).toHaveAttribute('data-state', 'reviews-due');
    await expect(panel.locator('.study-today__language')).toHaveText('German');
    await expect(panel.locator('.study-today__count')).toHaveText('2');
    await expect(panel).toContainText('reviews due');

    const start = panel.getByRole('link', { name: 'Start studying' });
    await expect(start).toHaveAttribute('href', '/de/study?run=1');
    for (const text of [panel.locator('.study-today__heading'), panel.locator('.study-today__figure'), panel.locator('.study-today__status'), start]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    expect((await start.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);

    await start.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('run') === '1');
  });
});
