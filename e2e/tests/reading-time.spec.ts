import { expect, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);

// The fixture server for this file records 12, 10 and 5 minutes of KOReader
// Reading time on today and two and four Reading days ago, in the Current
// reading's language (German). Every project runs it: light, dark and compact.
test.describe('Reading time panel', () => {
  test('shows the recorded total and days with a bar per day and a text equivalent', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    const panel = page.getByRole('complementary', { name: 'Today' }).locator('#reading-time');
    await expect(panel).toBeVisible();
    await expect(panel.getByRole('heading', { name: 'Reading time', level: 2 })).toBeVisible();
    await expect(panel).toContainText('KOReader');
    await expect(panel.locator('[data-reading-time-total]')).toHaveText('27 min');
    await expect(panel).toContainText('on 3 days');

    // Six columns, oldest first, ending with today's Reading day.
    const days = panel.locator('[data-reading-time-day]');
    await expect(days).toHaveCount(6);
    const dates = await days.locator('time').evaluateAll(nodes => nodes.map(node => node.getAttribute('datetime')!));
    expect(dates).toEqual([...dates].sort());

    // Each day's date and Reading time is text; the bars are hidden from
    // assistive technology.
    const spoken = (await days.allInnerTexts()).map(text => text.replace(/\s+/g, ' ').trim());
    expect(spoken[5]).toMatch(/^\d\d\.\d\d\. 12 min, today$/);
    expect(spoken[3]).toMatch(/ 10 min$/);
    expect(spoken[1]).toMatch(/ 5 min$/);
    expect(spoken.filter(text => /no reading$/.test(text))).toHaveLength(3);
    await expect(panel.locator('[role="img"]')).toHaveCount(0);
    for (const track of await panel.locator('.reading-time__track').all()) {
      await expect(track).toHaveAttribute('aria-hidden', 'true');
    }

    // Bars are proportional to the day's minutes, and days without Reading time
    // have a stub in a colour of its own.
    const height = async (index: number) => (await days.nth(index).locator('.reading-time__bar').boundingBox())!.height;
    const today = await height(5);
    expect(today).toBeGreaterThan(40);
    expect(await height(3)).toBeCloseTo((today * 10) / 12, 0);
    expect(await height(1)).toBeCloseTo((today * 5) / 12, 0);
    expect(await height(4)).toBeLessThanOrEqual(4.5);
    const color = (index: number) => days.nth(index).locator('.reading-time__bar').evaluate(bar => getComputedStyle(bar).backgroundColor);
    const [todayColor, dayColor, stubColor] = [await color(5), await color(3), await color(4)];
    expect(new Set([todayColor, dayColor, stubColor]).size).toBe(3);

    for (const text of [panel.getByRole('heading', { name: 'Reading time' }), panel.locator('.reading-time__total'), panel.locator('.reading-time__days-read'), ...(await panel.locator('.reading-time__date').all())]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }

    // The panel stays inside the page at every width.
    const box = (await panel.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(page.viewportSize()!.width);
  });
});
