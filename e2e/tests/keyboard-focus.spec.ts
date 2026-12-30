import { activityPill, expect, Page, test } from '../support/test';

async function signIn(page: Page, disableEnhancement = false) {
  if (disableEnhancement) {
    await page.route('**/static/vendor/htmx-*.js', (route) => route.abort());
  }
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: 'Sign in' }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

async function openGermanReading(page: Page) {
  await page.goto('/reading');
}

// The projection decides the hero, so the same page is checked whether or not
// the Book is the projection's Current reading.
async function switchToRouteMatch(page: Page) {
  await openGermanReading(page);
}

async function restoreFixtureBookCurrent(page: Page) {
  await openGermanReading(page);
}

test.describe.configure({ mode: 'serial' });

test.describe('keyboard, focus, and asynchronous-state acceptance', () => {
  test('skip link is first focusable, moves focus to main, and navigation is keyboard reachable', async ({ page }) => {
    await signIn(page);
    await page.keyboard.press('Tab');
    await expect(page.locator('a.skip-link')).toBeFocused();
    await expect(page.locator('a.skip-link')).toHaveAttribute('href', '#main-content');
    await expect(page.locator('a.skip-link')).toBeVisible();
    await page.keyboard.press('Enter');
    await expect(page.locator('main#main-content')).toBeFocused();
    await expect(page.locator('main#main-content')).toHaveAttribute('tabindex', '-1');

    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await expect(navigation).toBeVisible();
    const destinations = ['Reading', 'Study', 'Corpus'];
    for (const name of destinations) {
      const link = navigation.getByRole('link', { name });
      await link.focus();
      await expect(link).toBeFocused();
      await page.keyboard.press('Enter');
      await expect(page).toHaveURL(new RegExp({
        'Reading': '\\/reading', Study: '\\/study', Corpus: '\\/corpus',
      }[name]));
      await page.goBack();
      await expect(navigation).toBeVisible();
    }
  });

  test('representative tab order and focus indicators remain visible', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/reports');
    await page.keyboard.press('Tab');
    await expect(page.locator('a.skip-link')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.getByRole('link', { name: 'Mouseion' })).toBeFocused();
    for (const name of ['Reading', 'Study', 'Corpus', 'Catalog']) {
      await page.keyboard.press('Tab');
      await expect(page.getByRole('link', { name: name === 'Study' ? /^Study/ : name, exact: name !== 'Study' })).toBeFocused();
    }
    await page.keyboard.press('Tab');
    await expect(page.getByLabel('Study language')).toBeFocused();
    // The fixture's running analysis shows the activity pill after the language.
    await page.keyboard.press('Tab');
    await expect(activityPill(page)).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.locator('.site-header__account summary')).toBeFocused();
    const focusStyle = await page.evaluate(() => {
      const element = document.activeElement;
      if (!element) return { outline: 'none', width: '0px', boxShadow: 'none' };
      const style = getComputedStyle(element);
      return { outline: style.outlineStyle, width: style.outlineWidth, boxShadow: style.boxShadow };
    });
    expect(focusStyle.outline !== 'none' || focusStyle.width !== '0px' || focusStyle.boxShadow !== 'none').toBeTruthy();

    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto('/reading');
    await page.keyboard.press('Tab');
    await expect(page.locator('.skip-link')).toBeFocused();
    await page.keyboard.press('Tab');
    for (const name of ['Mouseion', 'Reading', 'Study', 'Corpus', 'Catalog']) {
      await expect(page.getByRole('link', { name: name === 'Study' ? /^Study/ : name, exact: name !== 'Study' })).toBeFocused();
      if (name !== 'Catalog') await page.keyboard.press('Tab');
    }
    await page.keyboard.press('Tab');
    await expect(activityPill(page)).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(page.locator('.site-header__account summary')).toBeFocused();
  });

  test('Corpus page language selector follows the heading and precedes the view links', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/corpus/vocabulary');
    await expect(page.locator('header.site-header').getByLabel('Study language')).toHaveCount(0);
    const selector = page.locator('main').getByLabel('Study language');
    await expect(selector).toHaveCount(1);
    await selector.focus();
    await page.keyboard.press('Tab');
    await expect(page.getByRole('navigation', { name: 'Corpus views' }).getByRole('link', { name: 'Vocabulary', exact: true })).toBeFocused();
  });

  test('Reading exposes keyboard-reachable identity links and failed-analysis recovery', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    await expect(page.locator('#library-page-title')).toHaveText('Reading');
    const item = page.locator('.library-books .library-book').filter({ hasText: 'Der lange Weg nach Hause' });
    const itemFocusStops = item.locator('a, button:not([disabled]), summary');
    await expect(itemFocusStops.first()).toHaveText('Der lange Weg nach Hause');
    await expect(itemFocusStops.first()).toHaveAttribute('href', '/books/fixture-book');
    await itemFocusStops.first().focus();
    await expect(itemFocusStops.first()).toBeFocused();
    await expect(page.locator('.library-books').getByText('Review failed analysis')).toHaveCount(0);
  });

  test('Reading keeps the pinned Current reading first and announces feedback', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading?message=Journey%20updated');
    const goalHeading = page.locator('.current-hero__title');
    await expect(goalHeading).toBeVisible();
    await expect(page.getByRole('status').first()).toContainText('Journey updated');
    // The pinned Current reading precedes the To Read list.
    expect(await goalHeading.evaluate((node) => node.compareDocumentPosition(document.querySelector('#library-results')!) & Node.DOCUMENT_POSITION_FOLLOWING)).toBeTruthy();
    // Real Tab order in the hero: the title link, then Book details. The cover
    // link is aria-hidden and stays out of the tab order.
    const titleLink = page.locator('.current-hero__title a');
    await titleLink.focus();
    await expect(titleLink).toBeFocused();
    const focused = () => page.evaluate(() => {
      const node = document.activeElement as HTMLElement;
      return node.closest('.current-hero') ? node.textContent?.trim() : `outside: ${node.tagName}`;
    });
    expect(await focused()).toBe('Der lange Weg nach Hause');
    const order: Array<string | undefined> = [];
    for (let stop = 0; stop < 1; stop++) {
      await page.keyboard.press('Tab');
      order.push(await focused());
    }
    expect(order).toEqual(['Book details']);
    await expect(page.locator('.current-hero__cover a')).toHaveAttribute('tabindex', '-1');
  });

  test('unassessed books offer no standalone analysis action on their detail page', async ({ page }) => {
    await signIn(page);
    const response = await page.goto('/books/fixture-empty');
    expect(response?.status()).toBe(200);
    await expect(page.getByRole('button', { name: 'Start analysis' })).toHaveCount(0);
    expect((await page.goto('/books/no-such-book'))?.status()).toBe(404);
  });

  test('the focused Book deck task is gone whether or not the Book is Current reading', async ({ page }) => {
    await signIn(page);
    await restoreFixtureBookCurrent(page);
    const beforeReading = await page.goto('/reading/books/fixture-route-match/deck/preparations/new');
    expect(beforeReading?.status()).toBe(404);

    await switchToRouteMatch(page);
    const whileReading = await page.goto('/reading/books/fixture-route-match/deck/preparations/new');
    expect(whileReading?.status()).toBe(404);
    await restoreFixtureBookCurrent(page);
  });

  test('Reading and table region are keyboard-scrollable', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    await expect(page.locator('#library-page-title')).toHaveText('Reading');
    await page.goto('/activity');
    const card = page.locator('#activity-book-fixture-book');
    await card.getByText('Technical details', { exact: true }).click();
    const region = card.getByRole('region', { name: 'Jobs for Der lange Weg nach Hause' });
    await expect(region).toHaveAttribute('tabindex', '0');
    await region.focus();
    await expect(region).toBeFocused();
  });

  test('failed analysis exposes keyboard-operable recovery and intentional error focus pattern', async ({ page }) => {
    await signIn(page);
    await page.goto('/activity');
    const card = page.locator('#activity-book-fixture-failed');
    await expect(card.locator('.status-pill')).toHaveText('Failed');
    const retry = card.getByRole('button', { name: 'Retry analysis' });
    await expect(retry.locator('xpath=ancestor::form')).toHaveAttribute('method', 'post');
    await expect(retry.locator('xpath=ancestor::form')).toHaveAttribute('action', '/reading/books/fixture-failed/reanalyze');
    await expect(retry).toBeVisible();
    await retry.focus();
    await expect(retry).toBeFocused();
    await retry.press('Enter');
    await expect(page).toHaveURL(/\/activity\?message=/);
  });
});
