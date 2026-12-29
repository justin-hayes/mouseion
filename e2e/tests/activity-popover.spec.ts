import { activityPill, expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The header pill's Background activity popover (ActivityInline.dc.html): from
// 768px the pill is the summary of a native disclosure; below it the pill is a
// plain link to Activity. The fixture has Books that need action, a Book being
// prepared and Books that just became ready.

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.includes('compact');
const isDark = () => test.info().project.name.includes('dark');

async function openCorpus(page: Page) {
  await signIn(page);
  await page.goto('/de/corpus');
}

const popover = (page: Page) => page.locator('#site-header-activity-popover');
const panel = (page: Page) => popover(page).locator('.activity-popover__panel');

async function openPopover(page: Page) {
  await activityPill(page).click();
  await expect(popover(page)).toHaveAttribute('open', '');
  await expect(panel(page)).toBeVisible();
}

test.describe('Background activity popover', () => {
  test('compact screens keep the pill a plain link to Activity', async ({ page }) => {
    test.skip(!isCompact(), 'the compact layout');
    await openCorpus(page);
    const pill = activityPill(page);
    await expect(pill).toHaveAttribute('href', '/activity');
    await expect(pill).toBeVisible();
    // The popover is not reachable, and the page never overflows sideways.
    await expect(popover(page)).toBeHidden();
    await expect(panel(page)).toBeHidden();
    const sizes = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: window.innerWidth }));
    expect(sizes.document).toBeLessThanOrEqual(sizes.viewport);
    await pill.click();
    await expect(page).toHaveURL(/\/activity$/);
  });

  test('wide screens open the popover from the pill by click and keyboard', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await openCorpus(page);
    const pill = activityPill(page);
    await expect(panel(page)).toBeHidden();
    // The plain link is not shown beside the summary.
    await expect(page.locator('#site-header-activity a.activity-pill')).toBeHidden();

    await pill.click();
    await expect(popover(page)).toHaveAttribute('open', '');
    await expect(panel(page).getByRole('heading', { name: 'Background activity' })).toBeVisible();
    await expect(panel(page).getByRole('link', { name: 'See all' })).toHaveAttribute('href', '/activity');
    await pill.click();
    await expect(popover(page)).not.toHaveAttribute('open', '');

    // Enter and Space on the focused summary toggle it, and Escape closes it
    // and puts focus back on the pill.
    await pill.focus();
    await page.keyboard.press('Enter');
    await expect(popover(page)).toHaveAttribute('open', '');
    await page.keyboard.press('Escape');
    await expect(popover(page)).not.toHaveAttribute('open', '');
    await expect(pill).toBeFocused();
    await page.keyboard.press('Space');
    await expect(popover(page)).toHaveAttribute('open', '');
    await page.keyboard.press('Tab');
    await expect(panel(page).getByRole('link', { name: 'See all' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(popover(page)).not.toHaveAttribute('open', '');
    await expect(pill).toBeFocused();

    // A click elsewhere closes it too.
    await openPopover(page);
    await page.locator('main').click({ position: { x: 5, y: 5 } });
    await expect(popover(page)).not.toHaveAttribute('open', '');
    // Opening the account menu closes the popover.
    await openPopover(page);
    await page.locator('.site-header__account > summary').click();
    await expect(popover(page)).not.toHaveAttribute('open', '');
    await expect(page.locator('.site-header__account')).toHaveAttribute('open', '');
  });

  test('the header keeps its tab order: language, pill, account', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await signIn(page);
    await page.goto('/de/study/reports');
    await page.getByLabel('Study language').focus();
    await page.keyboard.press('Tab');
    await expect(activityPill(page)).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.locator('.site-header__account > summary')).toBeFocused();
  });

  test('the pill is at least 44px and the popover never overflows the page', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await openCorpus(page);
    const box = (await activityPill(page).boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(44);
    await openPopover(page);
    const panelBox = (await panel(page).boundingBox())!;
    expect(panelBox.width).toBeGreaterThan(400);
    expect(panelBox.width).toBeLessThanOrEqual(421);
    expect(panelBox.x).toBeGreaterThanOrEqual(0);
    expect(panelBox.y).toBeGreaterThanOrEqual(box.y + box.height);
    const sizes = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: window.innerWidth }));
    expect(sizes.document).toBeLessThanOrEqual(sizes.viewport);
    for (const width of [768, 900, 1100]) {
      await page.setViewportSize({ width, height: 800 });
      const wide = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: window.innerWidth }));
      expect(wide.document, `${width}px`).toBeLessThanOrEqual(wide.viewport);
      const edge = (await panel(page).boundingBox())!;
      expect(edge.x, `${width}px`).toBeGreaterThanOrEqual(0);
      expect(edge.x + edge.width, `${width}px`).toBeLessThanOrEqual(width);
    }
  });

  test('each state shows the same Book, step and action as Activity', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await openCorpus(page);
    await openPopover(page);

    // A Book being prepared: its step line, and a percent and bar only where
    // the job reports one.
    const preparing = panel(page).locator('.activity-popover__row--preparing', { hasText: 'Analyse läuft' });
    await expect(preparing).toBeVisible();
    await expect(preparing.locator('.activity-popover__meta')).toHaveText(/^Analysing text · step 2 of 3$/);
    const percents = await preparing.locator('.activity-popover__percent').count();
    await expect(preparing.locator('.activity-popover__bar')).toHaveCount(percents);
    if (percents > 0) {
      const percent = (await preparing.locator('.activity-popover__percent').innerText()).replace('%', '');
      const width = await preparing.locator('.activity-popover__fill').evaluate(node => (node as HTMLElement).style.width);
      expect(width).toBe(`${percent}%`);
    }
    // A Book that has not started has no percent and no bar.
    const waiting = panel(page).locator('.activity-popover__row--preparing', { hasText: 'Noch nicht analysiert' });
    await expect(waiting.locator('.activity-popover__meta')).toHaveText('Waiting to start');
    await expect(waiting.locator('.activity-popover__percent')).toHaveCount(0);
    await expect(waiting.locator('.activity-popover__bar')).toHaveCount(0);

    // A Book that needs action: its message, its one action and Details.
    const dead = panel(page).locator('.activity-popover__row--attention[data-book-key="fixture-unusable-file"]');
    await expect(dead.locator('.activity-popover__lead')).toHaveText("Unbrauchbare Datei couldn't be prepared");
    await expect(dead.locator('.activity-popover__meta')).toContainText("The pushed file isn't a usable EPUB");
    await expect(dead.getByRole('link', { name: 'How to push again' })).toHaveAttribute('href', '/devices#calibre-plugin');
    await expect(dead.getByRole('link', { name: 'Details for Unbrauchbare Datei' })).toHaveAttribute('href', '/activity#activity-book-fixture-unusable-file');
    const retry = panel(page).locator('.activity-popover__row--attention[data-book-key="fixture-failed"]');
    await expect(retry.getByRole('button', { name: 'Retry analysis' })).toBeVisible();
    await expect(retry.getByRole('link', { name: 'Details for Fehlgeschlagene Analyse' })).toBeVisible();
    // Remove stays on Activity.
    await expect(panel(page).getByRole('button', { name: /Remove/ })).toHaveCount(0);
    await expect(panel(page).getByText('Remove', { exact: true })).toHaveCount(0);
    for (const target of [dead.getByRole('link', { name: 'How to push again' }), retry.getByRole('button', { name: 'Retry analysis' }), dead.getByRole('link', { name: /^Details for/ })]) {
      expect((await target.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }

    // Books that just became ready: newest first, at most three, with local times.
    const ready = panel(page).locator('.activity-popover__row--ready');
    const readyCount = await ready.count();
    expect(readyCount).toBeGreaterThan(0);
    expect(readyCount).toBeLessThanOrEqual(3);
    await expect(ready.first().locator('.activity-popover__lead')).toContainText('is ready');
    for (const when of await ready.locator('.activity-popover__when').allInnerTexts()) {
      expect(when).toMatch(/^(Today|Yesterday), \d{2}:\d{2}$/);
    }

    // The same Books Activity lists need action.
    const attentionRows = await panel(page).locator('.activity-popover__row--attention').count();
    await page.goto('/activity');
    await expect(page.getByRole('region', { name: `Needs your attention · ${attentionRows}` })).toBeVisible();
  });

  test('Details lands on the Book card on Activity and See all opens Activity', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await openCorpus(page);
    await openPopover(page);
    await panel(page).getByRole('link', { name: 'Details for Unbrauchbare Datei' }).click();
    await expect(page).toHaveURL(/\/activity#activity-book-fixture-unusable-file$/);
    await expect(page.locator('#activity-book-fixture-unusable-file')).toBeVisible();
    await openPopover(page);
    await panel(page).getByRole('link', { name: 'See all' }).click();
    await expect(page).toHaveURL(/\/activity$/);
  });

  test('text and controls keep their contrast in both themes', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await openCorpus(page);
    await openPopover(page);
    const dead = panel(page).locator('.activity-popover__row--attention[data-book-key="fixture-unusable-file"]');
    const retry = panel(page).locator('.activity-popover__row--attention[data-book-key="fixture-failed"]');
    const samples = [
      activityPill(page).locator('.activity-pill__text'),
      panel(page).locator('.activity-popover__heading'),
      panel(page).getByRole('link', { name: 'See all' }),
      panel(page).locator('.activity-popover__row--preparing .activity-popover__title').first(),
      panel(page).locator('.activity-popover__row--preparing .activity-popover__meta').first(),
      dead.locator('.activity-popover__title'),
      dead.locator('.activity-popover__meta'),
      dead.getByRole('link', { name: 'How to push again' }),
      dead.getByRole('link', { name: /^Details for/ }),
      retry.getByRole('button', { name: 'Retry analysis' }),
      panel(page).locator('.activity-popover__row--ready .activity-popover__title').first(),
      panel(page).locator('.activity-popover__row--ready .activity-popover__when').first(),
    ];
    for (const sample of samples) {
      expect(await contrast(sample), await sample.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    // Dark: the panel is on the dark surface, not the light one.
    const surface = await panel(page).evaluate(node => getComputedStyle(node).backgroundColor);
    expect(surface).toBe(isDark() ? 'rgb(26, 34, 42)' : 'rgb(255, 255, 255)');
  });

  test('the pill and the compact link carry the same name', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    await openCorpus(page);
    const link = page.locator('#site-header-activity a.activity-pill');
    const label = (await link.getAttribute('aria-label'))!;
    await expect(activityPill(page)).toHaveAccessibleName(label);
    await expect(popover(page).locator('.activity-pill__text')).toBeVisible();
  });

  // Last: it finishes the running fixture Book, which the earlier tests read.
  test('a poll refreshes the open popover without closing it or moving focus', async ({ page }) => {
    test.skip(isCompact(), 'the wide layout');
    // The pill polls every five seconds, so the test waits for one poll.
    test.setTimeout(40_000);
    await openCorpus(page);
    const pill = activityPill(page);
    await pill.focus();
    await page.keyboard.press('Enter');
    await expect(popover(page)).toHaveAttribute('open', '');
    const running = panel(page).locator('.activity-popover__row--preparing', { hasText: 'Analyse läuft' });
    await expect(running).toBeVisible();
    await expect(panel(page).locator('.activity-popover__row--ready', { hasText: 'Analyse läuft' })).toHaveCount(0);
    // Mark the element so a replaced <details> would show.
    await popover(page).evaluate(node => node.setAttribute('data-kept', 'yes'));

    const finished = await page.request.post('/fixture/finish-preparation', { form: { book_id: 'fixture-running' } });
    expect(finished.status()).toBe(204);

    const ready = panel(page).locator('.activity-popover__row--ready', { hasText: 'Analyse läuft' });
    await expect(ready).toHaveCount(1, { timeout: 12_000 });
    await expect(ready.locator('.activity-popover__when')).toHaveText(/^(Today|Yesterday), \d{2}:\d{2}$/);
    await expect(running).toHaveCount(0);
    // The same disclosure stayed open and focused through the poll.
    await expect(popover(page)).toHaveAttribute('data-kept', 'yes');
    await expect(popover(page)).toHaveAttribute('open', '');
    await expect(pill).toBeFocused();
    // The pill's label followed the poll: nothing is preparing any more.
    await expect(pill).toHaveAccessibleName(/needs? attention$/);
    // Newest ready Book first.
    await expect(panel(page).locator('.activity-popover__row--ready').first()).toContainText('Analyse läuft');
    // Escape still closes the refreshed popover.
    await page.keyboard.press('Escape');
    await expect(popover(page)).not.toHaveAttribute('open', '');
    await expect(pill).toBeFocused();
  });
});
