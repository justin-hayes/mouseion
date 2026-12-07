import { expect, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);

// The fixture server for this file cannot read the due counts.
test.describe('Reading Study today panel with Study counts unavailable', () => {
  test('says so, never claims the reviews are done, and links to the Study overview', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    const panel = page.getByRole('complementary', { name: 'Today' }).locator('#study-today');
    await expect(panel).toHaveAttribute('data-state', 'unavailable');
    await expect(panel).toContainText('Study counts are unavailable right now.');
    await expect(panel).not.toContainText('done for today');
    await expect(panel).not.toContainText('Nothing is left');
    const start = panel.getByRole('link', { name: 'Start studying' });
    await expect(start).toHaveAttribute('href', '/study');
    for (const text of [panel.locator('.study-today__heading'), panel.locator('.study-today__status'), start]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    expect((await start.boundingBox())?.height ?? 0).toBeGreaterThanOrEqual(44);
    await start.click();
    await expect(page).toHaveURL(/\/study$/);
  });
});
