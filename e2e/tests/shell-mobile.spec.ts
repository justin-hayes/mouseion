import { activityPill, expect, Page, signIn, test } from '../support/test';

// The compact shell (doc/design/redesign/designs/*Mobile.dc.html): below 768px
// the four sections are a bottom tab bar, and Book, Activity and Devices & sync
// lead with a back link to Reading. The fixture store is file-scoped and the
// last test takes the one New-word batch, so the file runs in order.
test.describe.configure({ mode: 'serial' });

const isCompact = () => test.info().project.name.includes('compact');

const mainPages = [
  '/reading',
  '/books/fixture-book',
  // /study and /de/study are the Study focus layout (the New-word offer), which
  // has no tab bar.
  '/de/study/reports',
  '/de/corpus',
  '/de/corpus/concordance?term=Haus',
  '/catalogs',
  '/catalogs/classical/works/fixture-odyssey',
  '/activity',
  '/devices',
];

const subPages = [
  { path: '/books/fixture-book', parent: /^\/reading/ },
  { path: '/activity', parent: /^\/reading$/ },
  { path: '/devices', parent: /^\/reading$/ },
];

async function expectNoPageOverflow(page: Page, label: string) {
  const sizes = await page.evaluate(() => ({
    document: document.documentElement.scrollWidth,
    body: document.body.scrollWidth,
    viewport: document.documentElement.clientWidth,
  }));
  expect(sizes.document, `${label} ${JSON.stringify(sizes)}`).toBeLessThanOrEqual(sizes.viewport);
  expect(sizes.body, `${label} ${JSON.stringify(sizes)}`).toBeLessThanOrEqual(sizes.viewport);
}

function tabBar(page: Page) {
  return page.getByRole('navigation', { name: 'Primary navigation' }).locator('.site-header__navigation');
}

async function isTabBar(page: Page) {
  return (await tabBar(page).evaluate(node => getComputedStyle(node).position)) === 'fixed';
}

test('the sections are a bottom tab bar below 768px and in the header from 768px', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus');
  // One primary navigation landmark at every width.
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(1);
  const icons = tabBar(page).locator('.site-nav__icon');

  await page.setViewportSize({ width: 768, height: 800 });
  for (const icon of await icons.all()) await expect(icon).toBeHidden();

  await page.setViewportSize({ width: 767, height: 800 });
  expect(await isTabBar(page)).toBe(true);
  for (const icon of await icons.all()) await expect(icon).toBeVisible();
  const bar = (await tabBar(page).boundingBox())!;
  expect(bar.x).toBe(0);
  expect(bar.width).toBe(767);
  expect(bar.y + bar.height).toBeCloseTo(800, 0);

  const links = tabBar(page).getByRole('link');
  await expect(links).toHaveText(['Reading', /^Study(?: \d+)?$/, 'Corpus', 'Catalog']);
  await expect(tabBar(page).locator('[aria-current="page"]')).toHaveCount(1);
  await expect(links.nth(2)).toHaveAttribute('aria-current', 'page');
  const boxes = await links.evaluateAll(items => items.map(item => item.getBoundingClientRect().toJSON()));
  for (const box of boxes) {
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(Math.abs(box.width - boxes[0].width)).toBeLessThan(1);
    expect(Math.abs(box.top - boxes[0].top)).toBeLessThan(1);
  }

  // Corpus carries the study language in its page header, not the top bar.
  await expect(page.locator('header.site-header').getByLabel('Study language')).toHaveCount(0);
  await expect(page.locator('.vocabulary-page-header').getByLabel('Study language')).toBeVisible();

  // The header keeps the wordmark, study language (on a Study page), pill (icon
  // and count) and account on one row.
  await page.goto('/de/study/reports');
  const header = page.getByRole('banner');
  await expect(header.getByRole('link', { name: 'Mouseion', exact: true })).toBeVisible();
  await expect(page.getByLabel('Study language')).toBeVisible();
  const pill = activityPill(page);
  await expect(pill.locator('.activity-pill__count')).toBeVisible();
  await expect(pill.locator('.activity-pill__text')).toBeHidden();
  await expect(header.locator('.site-header__account > summary')).toBeVisible();
});

test('the current tab follows the page, and sub-pages keep Reading or none current', async ({ page }) => {
  test.skip(!isCompact(), 'The tab bar is a compact layout.');
  await signIn(page);
  for (const [path, current] of [
    ['/reading', 'Reading'],
    ['/books/fixture-book', 'Reading'],
    ['/study', 'Study'],
    ['/de/study/reports', 'Study'],
    ['/de/corpus', 'Corpus'],
    ['/catalogs', 'Catalog'],
    ['/catalogs/classical/works/fixture-odyssey', 'Catalog'],
    ['/activity', null],
    ['/devices', null],
  ] as const) {
    await page.goto(path);
    await expect(tabBar(page), path).toBeVisible();
    expect(await isTabBar(page), path).toBe(true);
    const marked = tabBar(page).locator('[aria-current="page"]');
    if (current) {
      await expect(marked, path).toHaveCount(1);
      await expect(marked, path).toHaveText(current === 'Study' ? /^Study(?: \d+)?$/ : current);
    } else {
      await expect(marked, path).toHaveCount(0);
    }
  }
});

test('the keyboard reaches the header, then the tabs, then the tools, then the page', async ({ page }) => {
  test.skip(!isCompact(), 'The tab bar is a compact layout.');
  await signIn(page);
  await page.goto('/reading');
  await page.locator('body').focus();
  const order: string[] = [];
  for (let step = 0; step < 9; step += 1) {
    await page.keyboard.press('Tab');
    order.push(await page.evaluate(() => {
      const active = document.activeElement as HTMLElement;
      return active.getAttribute('aria-label') ?? active.textContent?.trim().replace(/\s+/g, ' ') ?? active.tagName;
    }));
  }
  expect(order[0]).toBe('Skip to main content');
  expect(order[1]).toMatch(/^Mouseion/);
  expect(order.slice(2, 6).map(text => text.replace(/^Study(?:, .*)?$/, 'Study'))).toEqual(['Reading', 'Study', 'Corpus', 'Catalog']);
  expect(order[6]).toMatch(/^Background activity:/);
  expect(order[7]).toBe('Account: fixture-learner');

  // A focused tab is visible above the page.
  await tabBar(page).getByRole('link', { name: 'Corpus' }).focus();
  const focused = (await tabBar(page).getByRole('link', { name: 'Corpus' }).boundingBox())!;
  expect(focused.y + focused.height).toBeLessThanOrEqual(page.viewportSize()!.height + 1);
});

test('a control scrolled into view by keyboard focus stays clear of the tab bar', async ({ page }) => {
  test.skip(!isCompact(), 'The tab bar is a compact layout.');
  await signIn(page);
  await page.goto('/reading');
  const bar = (await tabBar(page).boundingBox())!;
  // Tab forward until focus has moved below the first screen, then check each
  // focused control is fully above the tab bar.
  let checked = 0;
  for (let step = 0; step < 60 && checked < 8; step += 1) {
    await page.keyboard.press('Tab');
    // WebKit can scroll the focused control into view in the next rendering
    // update rather than during the key press, so measure after two frames.
    const focused = await page.evaluate(async () => {
      await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
      const active = document.activeElement as HTMLElement;
      if (!active.closest('#main-content')) return null;
      const box = active.getBoundingClientRect();
      return { bottom: box.bottom, scrolled: window.scrollY > 0, name: active.textContent?.trim().slice(0, 30) };
    });
    if (!focused || !focused.scrolled) continue;
    expect(focused.bottom, focused.name).toBeLessThanOrEqual(bar.y);
    checked += 1;
  }
  expect(checked).toBeGreaterThan(0);
});

test('the tab bar never covers the end of the page', async ({ page }) => {
  test.skip(!isCompact(), 'The tab bar is a compact layout.');
  await signIn(page);
  for (const path of mainPages) {
    await page.goto(path);
    await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight));
    const bar = (await tabBar(page).boundingBox())!;
    const lastContent = await page.locator('#main-content').evaluate(main => {
      // The lowest visible box in main.
      let bottom = 0;
      for (const node of main.querySelectorAll('*')) {
        const box = node.getBoundingClientRect();
        if (box.width > 0 && box.height > 0 && node.checkVisibility({ contentVisibilityAuto: true, visibilityProperty: true })) bottom = Math.max(bottom, box.bottom);
      }
      return bottom;
    });
    expect(lastContent, path).toBeLessThanOrEqual(bar.y);
  }
});

test('Book, Activity and Devices lead with a back link to Reading on compact screens', async ({ page }) => {
  await signIn(page);
  for (const { path, parent } of subPages) {
    await page.goto(path);
    const header = page.getByRole('banner');
    const back = header.locator('a.site-header__back');
    await expect(back, path).toHaveAttribute('aria-label', 'Back to Reading');
    await expect(back, path).toHaveAttribute('href', parent);
    if (isCompact()) {
      await expect(back, path).toBeVisible();
      await expect(back, path).toHaveText('Reading');
      await expect(header.getByRole('link', { name: 'Mouseion', exact: true }), path).toBeHidden();
      const box = (await back.boundingBox())!;
      expect(box.height, path).toBeGreaterThanOrEqual(44);
      // The account menu stays reachable on a sub-page.
      await expect(header.locator('.site-header__account > summary'), path).toBeVisible();
    } else {
      await expect(back, path).toBeHidden();
      await expect(header.getByRole('link', { name: 'Mouseion', exact: true }), path).toBeVisible();
    }
  }
  // A top-level section has no back link.
  for (const path of ['/reading', '/study', '/de/corpus', '/catalogs']) {
    await page.goto(path);
    await expect(page.getByRole('link', { name: /^Back to / }), path).toHaveCount(0);
  }

  test.skip(!isCompact(), 'The back link shows on compact screens only.');
  await page.goto('/activity');
  await page.getByRole('link', { name: 'Back to Reading' }).click();
  await expect(page).toHaveURL(/\/reading$/);
});

test('no main page scrolls sideways at 360 and 390 px, nor at 200% text', async ({ page }) => {
  test.skip(!isCompact(), 'The sweep covers compact widths.');
  test.setTimeout(60_000);
  await signIn(page);
  for (const width of [360, 390]) {
    await page.setViewportSize({ width, height: 844 });
    for (const path of mainPages) {
      await page.goto(path);
      await expectNoPageOverflow(page, `${path} at ${width}px`);
      await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
      await expectNoPageOverflow(page, `${path} at ${width}px and 200% text`);
    }
  }
});

test('safe-area insets shift the header, main and tab bar inward and pad the vertical edges', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto('/de/corpus');
  await expect(page.locator('meta[name="viewport"]')).toHaveAttribute('content', /viewport-fit=cover/);
  const edges = () =>
    page.evaluate(() => {
      const left = (selector: string) => document.querySelector(selector)!.getBoundingClientRect().left;
      const first = (selector: string) =>
        document.querySelector(selector)!.querySelector('a')!.getBoundingClientRect().left;
      const style = (selector: string) => getComputedStyle(document.querySelector(selector)!);
      return {
        main: parseFloat(style('#main-content').paddingLeft),
        mainBottom: parseFloat(style('#main-content').paddingBottom),
        header: parseFloat(style('.site-header').paddingLeft),
        headerTop: parseFloat(style('.site-header').paddingTop),
        tab: first('.site-header__navigation'),
        tabBar: left('.site-header__navigation'),
        tabBarBottom: parseFloat(style('.site-header__navigation').paddingBottom),
      };
    });
  const before = await edges();
  // Playwright cannot emulate env(safe-area-inset-*); the stylesheet reads it
  // through --safe-top/--safe-bottom/--safe-left/--safe-right, which a test can set.
  await page.addStyleTag({
    content: ':root { --safe-top: 47px; --safe-bottom: 34px; --safe-left: 47px; --safe-right: 47px; }',
  });
  const after = await edges();
  expect(after.main).toBe(Math.max(before.main, 47));
  expect(after.mainBottom).toBeGreaterThanOrEqual(Math.max(before.mainBottom, 34));
  expect(after.header).toBe(Math.max(before.header, 47));
  expect(after.headerTop).toBe(Math.max(before.headerTop, 47));
  expect(after.tab).toBeGreaterThanOrEqual(47);
  expect(after.tab).toBeGreaterThan(before.tab);
  expect(after.tabBarBottom).toBe(34);
  await expectNoPageOverflow(page, 'inset 47px');
});

test('the Classical work contents fit the card on compact screens', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs/classical/works/fixture-odyssey');
  const contents = page.getByRole('region', { name: 'Contents of Odyssey, Fixture reviewed edition' });
  await expect(contents.getByRole('columnheader')).toHaveText(['Book', 'Passage', 'Words']);
  const widths = isCompact() ? [360, 390] : [page.viewportSize()!.width];
  for (const width of widths) {
    await page.setViewportSize({ width, height: 844 });
    // Wide screens keep the shared table's minimum width, which enlarged
    // text may scroll inside its labelled region.
    for (const fontSize of isCompact() ? ['', '200%'] : ['']) {
      await page.evaluate(size => { document.documentElement.style.fontSize = size; }, fontSize);
      const label = `${width}px ${fontSize || '100%'}`;
      // The region would scroll sideways, hiding Words, if the table did not fit.
      expect(await contents.evaluate(region => region.scrollWidth <= region.clientWidth), label).toBe(true);
      const region = (await contents.boundingBox())!;
      const header = (await contents.getByRole('columnheader', { name: 'Words' }).boundingBox())!;
      expect(header.x + header.width, label).toBeLessThanOrEqual(region.x + region.width + 1);
    }
  }
});

// Last: the Study session keeps its focus layout without the tab bar.
test('the Study session keeps its focus layout without the tab bar', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  // The planned card is the focus layout: no main navigation or tab bar.
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
  await expect(page.locator('.study-card__target')).toBeVisible();
  await expect(page.locator('.site-header__navigation')).toHaveCount(0);
  await expectNoPageOverflow(page, 'Study session');
});
