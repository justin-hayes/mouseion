import { expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);

// Reading's Study today panel (#3196) in the artboards' "Today" aside, and as
// the compact strip. Every status is checked at the project's width and color
// scheme: light, dark and compact.
const panelChecks = async (panel: Locator, withAction: boolean) => {
  const texts = [panel.locator('.study-today__heading'), panel.locator('.study-today__status')];
  const figure = panel.locator('.study-today__figure');
  if (await figure.count()) texts.push(figure);
  if (withAction) texts.push(panel.getByRole('link', { name: 'Start studying' }));
  for (const text of texts) {
    expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
  }
  if (withAction) {
    const box = await panel.getByRole('link', { name: 'Start studying' }).boundingBox();
    expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
  }
};

// setEveryStatus switches each served language off its current status, one at a
// time, since a switch reloads the page and can move the language's row.
const setEveryStatus = async (page: Page, status: 'maintaining' | 'paused') => {
  await page.goto('/study');
  const pending = page.locator(`#study-overview form.study-overview__status button[name="status"][value="${status}"]:not([disabled])`);
  for (let left = await pending.count(); left > 0; left = await pending.count()) {
    await pending.first().click();
    await expect(pending).toHaveCount(left - 1, { timeout: 15_000 });
  }
};

test.describe.configure({ mode: 'serial' });

test.describe('Reading Study today panel', () => {
  test('offers the New-word batches left, then says nothing is left', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    const aside = page.getByRole('complementary', { name: 'Today' });
    const panel = aside.locator('#study-today');
    await expect(panel).toBeVisible();
    await expect(panel).toHaveAttribute('data-state', 'new-words');
    await expect(panel.getByRole('heading', { name: 'Study today' })).toBeVisible();
    await expect(panel).toContainText('Reviews are done for today. New words are waiting.');
    await expect(panel).toContainText('batches left');
    const start = panel.getByRole('link', { name: 'Start studying' });
    await expect(start).toHaveAttribute('href', /^\/[a-z]{2}\/study\?run=1$/);
    await panelChecks(panel, true);

    // The panel's figure is the Study overview's own for the same language.
    const language = (await start.getAttribute('href'))!.split('/')[1];
    const count = (await panel.locator('.study-today__count').innerText()).trim();
    await page.goto('/study');
    const batches = await page.locator(`#study-overview .study-overview__row[data-language="${language}"] .study-overview__batches`).innerText();
    expect(batches.match(/^\d+/)?.[0]).toBe(count);

    // Maintaining offers no New words, so with no review due nothing is left.
    await setEveryStatus(page, 'maintaining');
    await page.goto('/reading');
    await expect(panel).toHaveAttribute('data-state', 'done');
    await expect(panel).toContainText('Nothing is left to study today.');
    await expect(panel).toContainText('The next Study day starts at 5:00.');
    await expect(panel.getByRole('link', { name: 'Start studying' })).toHaveCount(0);
    await panelChecks(panel, false);

    // Pausing every language hides the panel and its aside.
    await setEveryStatus(page, 'paused');
    await page.goto('/reading');
    await expect(page.getByRole('heading', { name: 'Reading', level: 1 })).toBeVisible();
    await expect(page.locator('#study-today')).toHaveCount(0);
    await expect(page.getByRole('complementary', { name: 'Today' })).toHaveCount(0);
  });
});
