import { expect, signIn, test } from '../support/test';

// The fixture server for this file seeds twelve German and five Italian reviews
// that are due. Reading the chip makes today's plans on demand and counts their
// incomplete entries, so the chip is their sum.
// The specs avoid Today: it reconciles the seeded words, which have no
// occurrence in the fixture Book, and withdraws them.

test.describe('Study tab due chip', () => {
  test('shows the due count on every page with the destination and count as its name', async ({ page }) => {
    await signIn(page);
    for (const path of ['/reading', '/de/corpus', '/activity', '/catalogs']) {
      await page.goto(path);
      const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
      const study = navigation.getByRole('link', { name: 'Study, 17 reviews due', exact: true });
      await expect(study, path).toBeVisible();
      await expect(study.locator('.site-nav__count')).toHaveText('17');
      await expect(study).toContainText('Study');
    }
  });

  test('fits the header without wrapping the destinations', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    const links = page.locator('.site-header__navigation a');
    await expect(links).toHaveCount(4);
    const boxes = await links.evaluateAll(items => items.map(item => {
      const box = item.getBoundingClientRect();
      return { top: box.top, bottom: box.bottom, right: box.right };
    }));
    for (const box of boxes) expect(Math.abs(box.top - boxes[0].top)).toBeLessThan(2);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow).toBeLessThanOrEqual(0);
    const chip = await page.locator('.site-nav__count').evaluate(item => {
      const box = item.getBoundingClientRect();
      return { height: box.height, width: box.width };
    });
    expect(chip.height).toBeLessThan(32);
    expect(chip.width).toBeGreaterThan(0);
  });

  test('sits on the Study tab of the compact tab bar and keeps its name', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto('/de/corpus');
    const study = page.getByRole('navigation', { name: 'Primary navigation' }).getByRole('link', { name: 'Study, 17 reviews due', exact: true });
    await expect(study).toBeVisible();
    const tab = (await study.boundingBox())!;
    const chip = (await study.locator('.site-nav__count').boundingBox())!;
    expect(chip.x).toBeGreaterThanOrEqual(tab.x);
    expect(chip.x + chip.width).toBeLessThanOrEqual(tab.x + tab.width);
    expect(chip.y).toBeGreaterThanOrEqual(tab.y);
    expect(chip.y + chip.height).toBeLessThanOrEqual(tab.y + tab.height);
  });

  test('leaves a Paused language out of the chip while its overview row keeps its plan count', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    const italian = page.locator('#study-overview .study-overview__row[data-language="it"]');
    await expect(italian.locator('.study-overview__due')).toContainText('5 reviews due');
    await italian.getByRole('button', { name: 'Paused' }).click();

    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await expect(navigation.getByRole('link', { name: 'Study, 12 reviews due', exact: true })).toBeVisible();
    await expect(page.locator('#study-overview .study-overview__row[data-language="it"] .study-overview__due')).toContainText('5 reviews due');
  });
});
