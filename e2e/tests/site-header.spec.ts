import { activityPill, expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

async function openGermanReading(page: Page) {
  await signIn(page);
  await page.goto('/reading');
  await expect(page.getByRole('link', { name: 'Reading', exact: true })).toHaveAttribute('aria-current', 'page');
}

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.startsWith('compact');

test.describe('site header', () => {
  test('shows the wordmark, four sections with the current one filled, and the study language', async ({ page }) => {
    await openGermanReading(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    const brand = navigation.getByRole('link', { name: 'Mouseion', exact: true });
    await expect(brand).toHaveAttribute('href', '/');
    await expect(navigation.locator('.site-header__wordmark')).toHaveText('Μουσεῖον');
    await expect(navigation.locator('.site-header__submark')).toHaveText('/muˈsi.on/');
    if (isCompact()) await expect(navigation.locator('.site-header__submark')).toBeHidden();
    else await expect(navigation.locator('.site-header__submark')).toBeVisible();

    const sections = navigation.locator('.site-header__navigation a');
    await expect(sections).toHaveText(['Reading', /^Study(?: \d+)?$/, 'Corpus', 'Catalog']);
    const current = navigation.getByRole('link', { name: 'Reading', exact: true });
    await expect(current).toHaveAttribute('aria-current', 'page');
    const fill = await page.evaluate(() => {
      const probe = document.createElement('span');
      probe.style.backgroundColor = 'var(--fill)';
      document.body.append(probe);
      const color = getComputedStyle(probe).backgroundColor;
      probe.remove();
      return color;
    });
    if (isCompact()) {
      // The compact tab bar marks the current section in blue, not a fill.
      const blue = await page.evaluate(() => {
        const probe = document.createElement('span');
        probe.style.color = 'var(--ink-blue)';
        document.body.append(probe);
        const color = getComputedStyle(probe).color;
        probe.remove();
        return color;
      });
      expect(await current.evaluate(node => getComputedStyle(node).color)).toBe(blue);
      expect(await current.evaluate(node => getComputedStyle(node).backgroundColor)).toBe('rgba(0, 0, 0, 0)');
    } else {
      expect(await current.evaluate(node => getComputedStyle(node).backgroundColor)).toBe(fill);
    }
    expect(await navigation.getByRole('link', { name: 'Corpus', exact: true }).evaluate(node => getComputedStyle(node).backgroundColor)).toBe('rgba(0, 0, 0, 0)');

    await page.goto('/de/corpus');
    await expect(navigation.getByRole('link', { name: 'Corpus', exact: true })).toHaveAttribute('aria-current', 'page');
    await expect(navigation.locator('[aria-current="page"]')).toHaveCount(1);
  });

  test('every authenticated page carries the same header', async ({ page }) => {
    await signIn(page);
    for (const path of ['/reading', '/study', '/de/study/reports', '/de/corpus', '/catalogs', '/activity', '/jobs/42', '/devices', '/books/fixture-book']) {
      await page.goto(path);
      const header = page.getByRole('banner');
      await expect(header.locator('.site-header__navigation a'), path).toHaveCount(4);
      await expect(header.locator('.site-header__account > summary'), path).toHaveAttribute('aria-label', 'Account: fixture-learner');
      await expect(header.locator('.site-header__account > summary'), path).toBeVisible();
    }
  });

  test('the account menu opens and closes from the keyboard and lists its items in order', async ({ page }) => {
    await openGermanReading(page);
    const account = page.locator('details.site-header__account');
    const summary = account.locator('summary');
    await expect(summary).toHaveAttribute('aria-label', 'Account: fixture-learner');
    await expect(account.locator('.site-header__avatar')).toHaveText('F');
    await expect(account.locator('.site-header__account-panel')).toBeHidden();
    expect((await summary.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    await expect(page.locator('[role="menu"], [role="menuitem"]')).toHaveCount(0);

    await summary.focus();
    await page.keyboard.press('Enter');
    await expect(account).toHaveAttribute('open', '');
    const panel = account.locator('.site-header__account-panel');
    await expect(panel.locator('.account-menu__name')).toHaveText('fixture-learner');
    await expect(panel.locator('.account-menu__context')).toHaveText('Studying German');
    await expect(panel.locator('.account-menu__item')).toHaveText(['Devices & sync', 'Activity', 'Reported words', 'Log out']);
    await expect(panel.getByRole('link', { name: 'Devices & sync' })).toHaveAttribute('href', '/devices');
    await expect(panel.getByRole('link', { name: 'Activity' })).toHaveAttribute('href', '/activity');
    await expect(panel.getByRole('link', { name: 'Reported words' })).toHaveAttribute('href', '/de/study/reports');
    const logout = panel.getByRole('button', { name: 'Log out' });
    await expect(logout).toHaveAttribute('type', 'submit');
    for (const item of await panel.locator('.account-menu__item').all()) {
      expect((await item.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }

    await page.keyboard.press('Tab');
    await expect(panel.getByRole('link', { name: 'Devices & sync' })).toBeFocused();
    await page.keyboard.press('Escape');
    await expect(account).not.toHaveAttribute('open', '');
    await expect(summary).toBeFocused();

    await page.keyboard.press('Space');
    await expect(account).toHaveAttribute('open', '');
    await page.keyboard.press('Space');
    await expect(account).not.toHaveAttribute('open', '');

    await summary.click();
    await expect(account).toHaveAttribute('open', '');
    await page.locator('main').click({ position: { x: 5, y: 5 } });
    await expect(account).not.toHaveAttribute('open', '');

    await summary.click();
    await panel.getByRole('link', { name: 'Reported words' }).click();
    await expect(page).toHaveURL(/\/de\/study\/reports$/);
  });

  test('the account menu and the pill work without JavaScript', async ({ browser, baseURL }) => {
    const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
    const page = await context.newPage();
    try {
      await openGermanReading(page);
      // The pill is the popover's summary on wide screens and a plain link
      // below 768px; the native disclosure opens without scripts.
      const pill = activityPill(page);
      await expect(pill).toBeVisible();
      await expect(pill).toHaveAccessibleName('Background activity: preparing 1 book');
      if (isCompact()) {
        await expect(pill).toHaveAttribute('href', '/activity');
      } else {
        await pill.click();
        await expect(page.getByRole('heading', { name: 'Background activity' })).toBeVisible();
        await expect(page.getByRole('link', { name: 'See all' })).toHaveAttribute('href', '/activity');
      }
      const account = page.locator('details.site-header__account');
      await account.locator('summary').click();
      await expect(account.getByRole('button', { name: 'Log out' })).toBeVisible();
      await account.getByRole('button', { name: 'Log out' }).click();
      await expect(page).toHaveURL(/\/login/);
    } finally {
      await context.close();
    }
  });

  test('the Appearance choice switches the theme and survives a reload', async ({ page }) => {
    await openGermanReading(page);
    const html = page.locator('html');
    const account = page.locator('details.site-header__account');
    const choose = async (name: string) => {
      await account.locator('summary').click();
      await account.getByRole('button', { name, exact: true }).click();
      await expect(page).toHaveURL(/\/reading/);
    };
    await expect(html).not.toHaveAttribute('data-theme', /.*/);
    await choose('Dark');
    await expect(html).toHaveAttribute('data-theme', 'dark');
    expect(await page.evaluate(() => getComputedStyle(document.body).backgroundColor)).toBe('rgb(18, 24, 30)');
    await page.reload();
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await account.locator('summary').click();
    await expect(account.getByRole('button', { name: 'Dark', exact: true })).toHaveAttribute('aria-pressed', 'true');
    await account.locator('summary').click();
    await choose('System');
    await expect(html).not.toHaveAttribute('data-theme', /.*/);
  });

  test('the Appearance choice returns to a URL HTMX pushed after the page loaded', async ({ page }) => {
    await openGermanReading(page);
    const pushed = await page.evaluate(() => {
      const url = window.location.pathname + '?appearance-return=pushed';
      window.history.pushState(null, '', url);
      return url;
    });
    const account = page.locator('details.site-header__account');
    await account.locator('summary').click();
    await account.getByRole('button', { name: 'Dark', exact: true }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    expect(new URL(page.url()).pathname + new URL(page.url()).search).toBe(pushed);
  });

  test('header controls meet contrast in the dark theme', async ({ page }) => {
    await openGermanReading(page);
    await page.locator('html').evaluate(node => node.setAttribute('data-theme', 'dark'));
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    expect(await navigation.locator('.site-header__wordmark').evaluate(node => getComputedStyle(node).color)).toBe('rgb(232, 236, 234)');
    for (const name of ['Reading', 'Study', 'Corpus', 'Catalog']) {
      expect(await contrast(navigation.getByRole('link', { name: name === 'Study' ? /^Study/ : name, exact: name !== 'Study' })), name).toBeGreaterThanOrEqual(4.5);
    }
    await page.goto('/de/study/reports');
    expect(await contrast(page.getByLabel('Study language'))).toBeGreaterThanOrEqual(4.5);
    const pill = activityPill(page);
    expect(await contrast(pill.locator(isCompact() ? '.activity-pill__count' : '.activity-pill__text'))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(page.locator('.site-header__avatar'))).toBeGreaterThanOrEqual(4.5);
    const account = page.locator('details.site-header__account');
    await account.locator('summary').click();
    for (const item of await account.locator('.account-menu__item').all()) {
      expect(await contrast(item), await item.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    expect(await contrast(account.locator('.account-menu__context'))).toBeGreaterThanOrEqual(4.5);
  });

  // This spec's fixture starts with no Book that needs action, so the header
  // shows its running pill (see e2e/support/test.ts).
  test('the activity pill shows while a Book is preparing and leaves once it stops', async ({ page }) => {
    // The pill polls every five seconds, so the test waits for one poll.
    test.setTimeout(30_000);
    await openGermanReading(page);
    const pill = activityPill(page);
    await expect(pill).toBeVisible();
    await expect(pill).toHaveAccessibleName('Background activity: preparing 1 book');
    // The pill is a plain link to Activity below 768px; from 768px it opens
    // the Background activity popover (activity-popover.spec.ts).
    if (isCompact()) await expect(pill).toHaveAttribute('href', '/activity');
    if (isCompact()) {
      await expect(pill.locator('.activity-pill__count')).toHaveText('1');
      await expect(pill.locator('.activity-pill__text')).toBeHidden();
    } else {
      await expect(pill.locator('.activity-pill__text')).toHaveText('Preparing 1 book');
      await expect(pill.locator('.activity-pill__count')).toBeHidden();
    }
    const box = (await pill.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.width).toBeGreaterThanOrEqual(44);

    // Stop the one running fixture job in another tab; the open page's pill
    // refreshes itself and goes away without a reload.
    const other = await page.context().newPage();
    await other.goto('/activity');
    await other.getByRole('button', { name: 'Cancel analysis of Analyse läuft' }).click();
    await expect(other).toHaveURL(/\/activity\?message=Analysis\+cancelled\./);
    await expect(other.getByRole('button', { name: /^Cancel analysis/ })).toHaveCount(0);
    await other.close();

    await expect(pill).toHaveCount(0, { timeout: 12_000 });
    await expect(page.locator('#site-header-activity')).toBeHidden();
    await page.goto('/de/corpus');
    await expect(page.getByRole('link', { name: /^Background activity:/ })).toHaveCount(0);
  });
});
