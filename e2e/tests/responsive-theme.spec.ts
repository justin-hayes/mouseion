import { expect, openBookSide, Locator, Page, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/reading/);
}

const representativePages: Array<[string, RegExp]> = [
  ['/reading', /Reading/],
  ['/books/fixture-book', /Der lange Weg nach Hause/],
  ['/books/fixture-route-tie-a/analyses/fixture-route-tie-a-run', /Route tie A/],
  ['/activity', /^Activity$/],
  ['/catalogs', /Catalog/],
  ['/reading', /Reading/],
  ['/de/corpus', /Corpus/],
];

async function expectNoPageOverflow(page: Page) {
  const sizes = await page.evaluate(() => ({
    document: document.documentElement.scrollWidth,
    body: document.body.scrollWidth,
    viewport: window.innerWidth,
    offenders: Array.from(document.querySelectorAll('body *')).map((node) => {
      const box = node.getBoundingClientRect();
      return { tag: node.tagName, className: (node as HTMLElement).className, right: Math.round(box.right), text: node.textContent?.trim().slice(0, 40) };
    }).filter((node) => node.right > window.innerWidth + 1).slice(0, 8),
  }));
  expect(sizes.document, JSON.stringify(sizes)).toBeLessThanOrEqual(sizes.viewport + 1);
  expect(sizes.body, JSON.stringify(sizes)).toBeLessThanOrEqual(sizes.viewport + 1);
  const regions = await page.locator('.table-region').evaluateAll((nodes) => nodes.map((node) => ({
    overflow: getComputedStyle(node).overflowX,
    right: node.getBoundingClientRect().right,
  })));
  for (const region of regions) {
    expect(region.overflow).toBe('auto');
    expect(region.right).toBeLessThanOrEqual(sizes.viewport + 1);
  }
}

async function expect44pxTouchTargets(controls: Locator) {
  const sizes = await controls.evaluateAll((nodes) => nodes.map((node) => {
    const box = node.getBoundingClientRect();
    return { width: box.width, height: box.height, label: node.textContent?.trim() };
  }));
  for (const size of sizes) {
    expect(size.width, size.label).toBeGreaterThanOrEqual(44);
    expect(size.height, size.label).toBeGreaterThanOrEqual(44);
  }
}

async function textContrast(element: Locator) {
  return element.evaluate(renderedTextContrast);
}

async function boundaryContrast(element: Locator) {
  return element.evaluate(renderedTextContrast, true);
}

test.describe('responsive and theme regression coverage', () => {
  test('compact shell retains an accessible language name and usable navigation at 200% text', async ({ page }) => {
    await page.route(/\.woff2(?:\?|$)/, (route) => route.abort());
    await signIn(page);
    await page.setViewportSize({ width: 375, height: 667 });
    await page.goto('/de/study/reports');

    const header = page.locator('.site-header');
    const language = page.getByLabel('Study language');
    await expect(language).toBeVisible();
    await expect(language.locator('option').filter({ hasText: 'German' })).toHaveCount(1);
    await expect(language.locator('option').filter({ hasText: 'Italian' })).toHaveCount(1);
    const languageOptions = await language.locator('option').allTextContents();
    expect(languageOptions.join(' ')).not.toMatch(/German \(de\)|Italian \(it\)|Greek \(el\)/);
    const labelStyle = await page.locator('.site-header__language-label').evaluate((node) => {
      const style = getComputedStyle(node);
      const box = node.getBoundingClientRect();
      return { position: style.position, clipPath: style.clipPath, width: box.width, height: box.height };
    });
    expect(labelStyle.position).toBe('absolute');
    expect(labelStyle.clipPath).toBe('inset(50%)');
    expect(labelStyle.width).toBe(1);
    expect(labelStyle.height).toBe(1);
    const compactHeight = (await header.boundingBox())!.height;
    expect(compactHeight).toBeLessThan(130);

    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
    const shellControls = page.locator('.site-header__brand, .site-nav__link, #active-study-language, .site-header__account > summary');
    await expect44pxTouchTargets(shellControls);
    await expect(page.locator('.site-header__navigation .site-nav__link')).toHaveCount(4);
    await expect(page.locator('.site-header__account > summary')).toBeVisible();
  });

  test('Corpus page header carries its language selector and label at 200% text in both themes', async ({ page }) => {
    await signIn(page);
    const pages = [
      { path: '/de/corpus/vocabulary', header: '.vocabulary-page-header', name: 'Vocabulary' },
      { path: '/de/corpus/concordance?term=Haus', header: '.vocabulary-page-header', name: 'Concordance' },
      { path: '/de/corpus/concordance/sentence?book=fixture-book&run=fixture-run&corpus=fixture-corpus&unit=fixture-concordance-unit&sentence=0&target=1&target_surface=Haus', header: '.page-header', name: 'Sentence study' },
      { path: '/de/corpus/held', header: '.page-header', name: 'Discarded and Marked known' },
    ];
    for (const destination of pages) {
      await page.goto(destination.path);
      await expect(page.locator('header.site-header').getByLabel('Study language'), destination.name).toHaveCount(0);
      const header = page.locator(destination.header);
      const language = header.getByLabel('Study language');
      await expect(language, destination.name).toHaveCount(1);
      await expect(language, destination.name).toBeVisible();
      const label = header.locator('.site-header__language-label');
      await expect(label, destination.name).toBeVisible();
      await expect(label, destination.name).toHaveText('Study language');
      const labelBox = (await label.boundingBox())!;
      expect(labelBox.width, destination.name).toBeGreaterThan(20);
      expect(labelBox.height, destination.name).toBeGreaterThan(8);
      const selectBox = (await language.boundingBox())!;
      expect(selectBox.height, destination.name).toBeGreaterThanOrEqual(44);
      expect(await textContrast(label), `${destination.name} label`).toBeGreaterThanOrEqual(4.5);
      expect(await textContrast(language), `${destination.name} select`).toBeGreaterThanOrEqual(4.5);
      expect(await boundaryContrast(language), `${destination.name} select boundary`).toBeGreaterThanOrEqual(3);

      await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
      await expectNoPageOverflow(page);
      const zoomed = (await language.boundingBox())!;
      expect(zoomed.x, `${destination.name} at 200%`).toBeGreaterThanOrEqual(-1);
      expect(zoomed.x + zoomed.width, `${destination.name} at 200%`).toBeLessThanOrEqual(page.viewportSize()!.width + 1);
      await page.evaluate(() => { document.documentElement.style.removeProperty('font-size'); });
    }
  });

  test('measures rendered RGB and modern colors over the actual translucent backdrop', async ({ page }) => {
    await page.goto('/login');
    await page.evaluate(() => {
      const canvas = document.createElement('div');
      canvas.style.backgroundColor = 'white';
      const transparentAncestor = document.createElement('div');
      transparentAncestor.style.backgroundColor = 'transparent';
      canvas.append(transparentAncestor);
      const rgb = document.createElement('span');
      rgb.id = 'contrast-rgb';
      rgb.style.color = 'rgb(0 0 0)';
      rgb.textContent = 'rgb';
      const modern = document.createElement('span');
      modern.id = 'contrast-modern';
      modern.style.color = 'oklch(0% 0 0)';
      modern.textContent = 'modern';
      const translucent = document.createElement('span');
      translucent.id = 'contrast-translucent-foreground';
      translucent.style.color = 'rgb(0 0 0 / 50%)';
      translucent.textContent = 'translucent';
      const knownSurface = document.createElement('div');
      knownSurface.style.backgroundColor = 'rgb(128 128 128)';
      const translucentBackground = document.createElement('span');
      translucentBackground.id = 'contrast-translucent-background';
      translucentBackground.style.color = 'black';
      translucentBackground.style.backgroundColor = 'rgb(255 255 255 / 50%)';
      translucentBackground.textContent = 'translucent background';
      knownSurface.append(translucentBackground);
      transparentAncestor.append(rgb, modern, translucent, knownSurface);
      document.body.append(canvas);
    });
    const rgbRatio = await page.locator('#contrast-rgb').evaluate(renderedTextContrast);
    const modernRatio = await page.locator('#contrast-modern').evaluate(renderedTextContrast);
    const translucentRatio = await page.locator('#contrast-translucent-foreground').evaluate(renderedTextContrast);
    const translucentBackgroundRatio = await page.locator('#contrast-translucent-background').evaluate(renderedTextContrast);
    expect(rgbRatio).toBeCloseTo(21, 1);
    expect(modernRatio).toBeCloseTo(rgbRatio, 2);
    // Half-transparent black over white renders as mid-gray text (~3.98:1),
    // not the 21:1 ratio produced by incorrectly treating it as opaque.
    expect(translucentRatio).toBeGreaterThan(3.9);
    expect(translucentRatio).toBeLessThan(4.1);
    // Half-transparent white over known #808080 renders as #c0c0c0 (11.48:1).
    expect(translucentBackgroundRatio).toBeGreaterThan(11.3);
    expect(translucentBackgroundRatio).toBeLessThan(11.7);

    const unsupported = page.locator('#contrast-modern');
    await unsupported.evaluate((node) => { (node as HTMLElement).style.backgroundImage = 'none, none'; });
    expect(await unsupported.evaluate(renderedTextContrast)).toBeCloseTo(21, 1);
    await unsupported.evaluate((node) => { (node as HTMLElement).style.backgroundImage = 'linear-gradient(white, black)'; });
    await expect(unsupported.evaluate(renderedTextContrast)).rejects.toThrow(/background image/i);
    await unsupported.evaluate((node) => { (node as HTMLElement).style.backgroundImage = 'none'; });
    await page.evaluate(() => {
      const targetColor = getComputedStyle(document.querySelector('#contrast-modern')!).color;
      const supports = CSS.supports.bind(CSS);
      (window as Window & { originalContrastCSSSupports?: typeof CSS.supports }).originalContrastCSSSupports = CSS.supports;
      Object.defineProperty(CSS, 'supports', {
        configurable: true,
        value: (property: string, value: string) => property === 'color' && value === targetColor ? false : supports(property, value),
      });
    });
    await expect(unsupported.evaluate(renderedTextContrast)).rejects.toThrow(/Unsupported foreground color/i);
    await page.evaluate(() => {
      const testWindow = window as Window & { originalContrastCSSSupports?: typeof CSS.supports };
      if (testWindow.originalContrastCSSSupports) {
        Object.defineProperty(CSS, 'supports', { configurable: true, value: testWindow.originalContrastCSSSupports });
        delete testWindow.originalContrastCSSSupports;
      }
    });
    await page.evaluate(() => document.body.lastElementChild?.remove());
  });

  test('Activity uses owned styling for history and recovery', async ({ page }) => {
    await signIn(page);

    // Runs at the project's viewport; desktop and compact are separate projects.
    await page.goto('/activity');
    await expect(page.locator('body')).toHaveClass('activity-shell');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    // Focus before any click, so the focus ring shows as it does from the
    // keyboard.
    const retry = page.locator('#activity-book-fixture-failed').getByRole('button', { name: 'Retry analysis' });
    await expect(retry).toBeVisible();
    await retry.focus();
    await expect(retry).toBeFocused();
    expect(await retry.evaluate((node) => getComputedStyle(node).outlineStyle)).toBe('solid');

    const book = page.locator('#activity-book-fixture-book');
    await book.getByText('Technical details', { exact: true }).click();
    const preparations = book.getByRole('region', { name: 'Jobs for Der lange Weg nach Hause' });
    await expect(preparations.getByRole('table')).toBeVisible();
    await expect(preparations).toContainText('Completed');
    await expectNoPageOverflow(page);
    await expect(preparations).toHaveCSS('overflow-x', 'auto');
    const retryBox = await retry.boundingBox();
    expect(retryBox?.width).toBeGreaterThanOrEqual(44);
    expect(retryBox?.height).toBeGreaterThanOrEqual(44);
    expect(await textContrast(retry)).toBeGreaterThanOrEqual(4.5);
    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'dark'));
    expect(await textContrast(retry)).toBeGreaterThanOrEqual(4.5);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    const motion = await page.evaluate(() => ({
      requested: matchMedia('(prefers-reduced-motion: reduce)').matches,
      animations: Array.from(document.querySelectorAll('main h1, main h2, button, a[role="button"]')).map((node) => getComputedStyle(node).animationName),
    }));
    expect(motion.requested).toBe(true);
    expect(motion.animations.every((name) => name === 'none')).toBe(true);
    await expectNoPageOverflow(page);
  });

  test('Catalog owns its styling and preserves legible controls', async ({ page, browser, baseURL }) => {
    await signIn(page);

    // Runs at the project's viewport; desktop and compact are separate projects.
    await page.goto('/catalogs');
    await expect(page.getByLabel('Study language')).toHaveCount(0);
    await expect(page.locator('body')).toHaveClass('catalogs-shell');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Catalog', exact: true })).toBeVisible();
    await expect(page.locator('#catalog-sources-heading, [id^="source-status-"]')).toHaveCount(0);
    await expect(page.locator('#catalog-source-classical')).toBeVisible();
    await expectNoPageOverflow(page);
    // The empty Catalog's Calibre pointer fits the viewport too.
    await page.goto('/catalogs?language=&q=zzzz-nothing');
    await expect(page.getByRole('link', { name: 'Calibre library settings', exact: true })).toHaveAttribute('href', '/devices#calibre-plugin');
    await expectNoPageOverflow(page);

    const noScriptContext = await browser.newContext({
      baseURL,
      javaScriptEnabled: false,
    });
    const noScriptPage = await noScriptContext.newPage();
    try {
      await noScriptPage.goto('/login');
      await noScriptPage.getByLabel('Username').fill('fixture-learner');
      await noScriptPage.getByLabel('Password').fill('fixture-password');
      await noScriptPage.getByRole('button', { name: 'Sign in' }).click();
      await expect(noScriptPage).toHaveURL(/\/reading/);
      await noScriptPage.goto('/de/corpus');
      await expect(noScriptPage.locator('header.site-header').getByLabel('Study language')).toHaveCount(0);
      await expect(noScriptPage.locator('main').getByLabel('Study language')).toBeVisible();
      await expect(noScriptPage.locator('.vocabulary-page-header').getByText('Study language', { exact: true })).toBeVisible();
      await expect(noScriptPage.getByRole('button', { name: 'Switch language' })).toBeVisible();
      await noScriptPage.getByLabel('Study language').selectOption('it');
      await noScriptPage.getByRole('button', { name: 'Switch language' }).click();
      await expect(noScriptPage).toHaveURL(/\/it\/corpus\/vocabulary$/);
      await expect(noScriptPage.getByLabel('Study language')).toHaveValue('it');
      await noScriptPage.locator('.site-header__account summary').click();
      await expect(noScriptPage.getByRole('button', { name: 'Log out' })).toBeVisible();
    } finally {
      await noScriptContext.close();
    }
  });

  test('Reading uses Mouseion-owned styling for the pinned Current reading and the To Read list', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    await expect(page.locator('#primary-goal-section')).toBeVisible();
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    const currentBook = page.locator('#primary-goal-section article.current-hero');
    await expect(currentBook).toBeVisible();
    expect(await currentBook.evaluate((node) => getComputedStyle(node).display)).toBe('grid');
    await expect(currentBook.getByRole('heading', { name: 'Reserved vocabulary' })).toHaveCount(0);
    await expect(currentBook.getByRole('heading', { name: 'Book deck' })).toHaveCount(0);
    await expect(currentBook.getByRole('link', { name: 'Open focused deck task' })).toHaveCount(0);

    const controls = page.locator('#primary-goal-section summary:visible, #primary-goal-section button:visible, #primary-goal-section a[role="button"]:visible');
    const controlBoxes = await controls.evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      return { width: box.width, height: box.height, text: node.textContent?.trim() };
    }));
    for (const box of controlBoxes) {
      expect(box.width, box.text).toBeGreaterThanOrEqual(44);
      expect(box.height, box.text).toBeGreaterThanOrEqual(44);
    }

    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
    await page.goto('/reading?disposition=to_read');
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    await expect(page.locator('ul.library-books').first()).toBeVisible();
    await expect(page.locator('ol.library-books')).toHaveCount(0);
    await expect(page.locator('#primary-goal-section [data-comprehension-mature]').first()).toHaveText('97.4%');
    await expectNoPageOverflow(page);
    const chooserSummaries = await page.locator('.library-book details > summary:visible').evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      return { width: box.width, height: box.height };
    }));
    for (const summary of chooserSummaries) {
      expect(summary.width).toBeGreaterThanOrEqual(44);
      expect(summary.height).toBeGreaterThanOrEqual(44);
    }

    // The language filter narrows Your books; the hero stays the one Current
    // reading.
    await page.goto('/reading?disposition=to_read&language=it');
    // The Book needs action, so its title links from the attention block.
    await expect(page.locator('main').getByRole('link', { name: /Donaudampfschifffahrtsgesellschaftskapitänsmütze/ }).first()).toBeVisible();
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
  });

  test('Vocabulary owns responsive styling without retired workflow controls', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 375, height: 812 });
    await page.goto('/de/corpus/vocabulary');
    await expect(page.locator('body')).toHaveClass('corpus-shell');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    await expect(page.getByRole('searchbox', { name: 'Lemma starts with' })).toBeVisible();
    await expect(page.getByRole('table', { name: 'Words across Books' })).toBeVisible();
    await expectNoPageOverflow(page);
    const firstResult = page.locator('tr[data-book-word]').first();
    const firstResultSize = await firstResult.boundingBox();
    expect(firstResultSize).not.toBeNull();
    expect(firstResultSize!.height).toBeGreaterThanOrEqual(44);
    expect(await textContrast(page.locator('[data-vocabulary-filter]').getByRole('button', { name: 'Search', exact: true }))).toBeGreaterThanOrEqual(4.5);
    expect(await textContrast(page.locator('#vocabulary-prefix'))).toBeGreaterThanOrEqual(4.5);

    const addFirstResult = firstResult.getByRole('button', { name: 'Select', exact: true });
    if (await addFirstResult.count()) await addFirstResult.click();

    const browseControls = page.locator('[data-vocabulary-filter] input[type="search"], [data-vocabulary-filter] select, [data-vocabulary-filter] button, [data-vocabulary-filter] summary:visible, #vocabulary-workflow td button, #vocabulary-workflow tbody th a, #vocabulary-workflow tbody summary');
    // A compact row hides its action cell until its disclosure opens, so only
    // rendered controls are measured here; the row's own controls are measured
    // open below.
    const browseBoxes = await browseControls.evaluateAll((nodes) => nodes
      .filter((node) => node.getClientRects().length > 0)
      .map((node) => {
        const box = node.getBoundingClientRect();
        return { width: box.width, height: box.height, text: node.textContent?.trim() };
      }));
    expect(browseBoxes.length).toBeGreaterThan(0);
    for (const box of browseBoxes) {
      expect(box.width, box.text).toBeGreaterThanOrEqual(44);
      expect(box.height, box.text).toBeGreaterThanOrEqual(44);
    }

    await expect(page.locator('[data-book-select-page]:visible')).toHaveCount(1);
    const selectPageBox = await page.locator('[data-book-select-page]:visible').boundingBox();
    expect(selectPageBox).not.toBeNull();
    expect(selectPageBox!.height).toBeGreaterThanOrEqual(44);
    const rowSelectBox = await page.locator('label.book-word__select').first().boundingBox();
    expect(rowSelectBox).not.toBeNull();
    expect(rowSelectBox!.width).toBeGreaterThanOrEqual(44);
    expect(rowSelectBox!.height).toBeGreaterThanOrEqual(44);
    const markableRow = page.locator('tr[data-book-word]').filter({ has: page.locator('form.book-word-mark-known') }).first();
    await expect(markableRow).toHaveCount(1);
    await expect(markableRow.locator('form.book-word-mark-known')).toBeHidden();
    await markableRow.locator('summary').first().click();
    const markKnown = markableRow.locator('form.book-word-mark-known button');
    await expect(markKnown).toBeVisible();
    await expect(markKnown).toHaveText('Mark known');
    await expect(markKnown).toHaveAccessibleName(/^Mark known for recognition /);
    const markKnownBox = await markKnown.boundingBox();
    expect(markKnownBox).not.toBeNull();
    expect(markKnownBox!.width).toBeGreaterThanOrEqual(44);
    expect(markKnownBox!.height).toBeGreaterThanOrEqual(44);
    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'light'));
    expect(await textContrast(markKnown)).toBeGreaterThanOrEqual(4.5);
    await markKnown.hover();
    expect(await markKnown.evaluate((node) => getComputedStyle(node).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
    expect(await textContrast(markKnown)).toBeGreaterThanOrEqual(4.5);
    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'dark'));
    await expect.poll(() => textContrast(markKnown)).toBeGreaterThanOrEqual(4.5);
    await page.locator('html').evaluate((node) => node.removeAttribute('data-theme'));

    await page.goto('/de/corpus/vocabulary');
    const browsePageLinks = page.getByRole('navigation', { name: 'Word pages' }).getByRole('link');
    const pageLinkBoxes = await browsePageLinks.evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      return { width: box.width, height: box.height, text: node.textContent?.trim() };
    }));
    expect(pageLinkBoxes.length).toBeGreaterThan(0);
    for (const box of pageLinkBoxes) {
      expect(box.width, box.text).toBeGreaterThanOrEqual(44);
      expect(box.height, box.text).toBeGreaterThanOrEqual(44);
    }

    // At this width the table is a list of one-line rows, so nothing scrolls sideways.
    const tableRegion = page.locator('.book-words__table-region');
    await expect(tableRegion).toBeVisible();
    expect(await tableRegion.evaluate((node) => getComputedStyle(node).overflowX)).toBe('visible');
    await page.setViewportSize({ width: 1280, height: 812 });
    expect(await tableRegion.evaluate((node) => getComputedStyle(node).overflowX)).toBe('auto');
    const headingSelectAll = page.locator('.book-words__select-page--heading');
    await expect(headingSelectAll).toBeVisible();
    const headingSelectAllBox = (await headingSelectAll.boundingBox())!;
    expect(headingSelectAllBox.width).toBeGreaterThanOrEqual(44);
    expect(headingSelectAllBox.height).toBeGreaterThanOrEqual(44);
    await page.setViewportSize({ width: 375, height: 812 });
    await page.locator('#vocabulary-prefix').focus();
    expect(await page.locator('#vocabulary-prefix').evaluate((node) => getComputedStyle(node).outlineStyle)).toBe('solid');

    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'dark'));
    await expect.poll(() => textContrast(page.locator('[data-vocabulary-filter]').getByRole('button', { name: 'Search', exact: true }))).toBeGreaterThanOrEqual(4.5);
    await expect.poll(() => textContrast(page.locator('#vocabulary-prefix'))).toBeGreaterThanOrEqual(4.5);
    expect(await page.locator('#vocabulary-prefix').evaluate(renderedTextContrast, true)).toBeGreaterThanOrEqual(3);
    const darkMarkableRow = page.locator('tr[data-book-word]').filter({ has: page.locator('form.book-word-mark-known') }).first();
    await darkMarkableRow.locator('summary').first().click();
    const darkMarkKnown = darkMarkableRow.locator('form.book-word-mark-known button');
    await expect(darkMarkKnown).toBeVisible();
    await expect.poll(() => textContrast(darkMarkKnown)).toBeGreaterThanOrEqual(4.5);
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
    const zoomedMarkKnownBox = await darkMarkKnown.boundingBox();
    expect(zoomedMarkKnownBox).not.toBeNull();
    expect(zoomedMarkKnownBox!.width).toBeGreaterThanOrEqual(44);
    expect(zoomedMarkKnownBox!.height).toBeGreaterThanOrEqual(44);

    // The bulk bar, its polite count and the compact select-all fit at 200% text
    // and keep contrast in both themes.
    await page.locator('tr[data-book-word] input[data-book-word-select]').first().check();
    const bulkBar = page.locator('#vocabulary-known-mark-bulk');
    await expect(bulkBar).toBeVisible();
    const bulkCount = page.locator('[data-book-bulk-count]');
    await expect(bulkCount).toBeVisible();
    await expect(bulkCount).toHaveText('1 selected');
    const zoomedSelectAll = page.locator('[data-book-select-page-compact]');
    await expect(zoomedSelectAll).toBeVisible();
    const zoomedSelectAllBox = (await zoomedSelectAll.boundingBox())!;
    expect(zoomedSelectAllBox.height).toBeGreaterThanOrEqual(44);
    expect(zoomedSelectAllBox.x).toBeGreaterThanOrEqual(-1);
    expect(zoomedSelectAllBox.x + zoomedSelectAllBox.width).toBeLessThanOrEqual(page.viewportSize()!.width + 1);
    for (const theme of ['light', 'dark'] as const) {
      await page.locator('html').evaluate((node, value) => node.setAttribute('data-theme', value), theme);
      await expectNoPageOverflow(page);
      expect(await textContrast(bulkCount), `bulk count ${theme}`).toBeGreaterThanOrEqual(4.5);
      const bulkButtons = await bulkBar.getByRole('button').evaluateAll((nodes) => nodes.map((node) => {
        const box = node.getBoundingClientRect();
        return { left: box.left, right: box.right, width: box.width, height: box.height };
      }));
      for (const box of bulkButtons) {
        expect(box.left).toBeGreaterThanOrEqual(-1);
        expect(box.right).toBeLessThanOrEqual(page.viewportSize()!.width + 1);
        expect(box.width).toBeGreaterThanOrEqual(44);
        expect(box.height).toBeGreaterThanOrEqual(44);
      }
      expect(await textContrast(bulkBar.getByRole('button', { name: 'Mark known for recognition', exact: true })), `bulk action ${theme}`).toBeGreaterThanOrEqual(4.5);
    }

    await expect(page.locator('body')).not.toContainText('Browse selection');
    await expect(page.locator('body')).not.toContainText('Custom deck');
    await expect(page.getByRole('button', { name: 'Select', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Remove', exact: true })).toHaveCount(0);

    await page.goto('/de/corpus/concordance');
    await expect(page.locator('body')).toHaveClass('corpus-shell');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
  });

  test('Vocabulary results line wraps a long prefix at 200% text in both themes', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 320, height: 812 });
    const longPrefix = 'donaudampfschifffahrtsgesellschaftskapitänsmützen'.repeat(3);
    await page.goto('/de/corpus/vocabulary?q=' + encodeURIComponent(longPrefix));
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    const viewportWidth = await page.evaluate(() => window.innerWidth);
    for (const theme of ['light', 'dark'] as const) {
      await page.locator('html').evaluate((node, value) => node.setAttribute('data-theme', value), theme);
      const heading = page.locator('#vocabulary-results-heading');
      await expect(heading).toBeVisible();
      await expect(heading).toContainText(longPrefix);
      await expect(page.getByRole('group', { name: 'Sort words' })).toBeVisible();
      await expectNoPageOverflow(page);
      const boxes = await page.locator('.book-words__results-line').locator('h2, a.corpus-form').evaluateAll((nodes) => nodes.map((node) => {
        const box = node.getBoundingClientRect();
        return { left: box.left, right: box.right, text: node.textContent?.trim() };
      }));
      expect(boxes.length).toBeGreaterThan(0);
      for (const box of boxes) {
        expect(box.left, box.text).toBeGreaterThanOrEqual(-1);
        expect(box.right, box.text).toBeLessThanOrEqual(viewportWidth + 1);
      }
      expect(await textContrast(heading)).toBeGreaterThanOrEqual(4.5);
      expect(await textContrast(page.locator('.vocabulary-sorts .corpus-forms__label'))).toBeGreaterThanOrEqual(4.5);
      expect(await textContrast(page.locator('.vocabulary-sorts a.corpus-form').first())).toBeGreaterThanOrEqual(4.5);
    }
  });

  test('Vocabulary filter bar and open Books panel fit 200% text in both themes', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 320, height: 812 });
    await page.goto('/de/corpus/vocabulary');
    const filter = page.locator('[data-vocabulary-filter]');
    const selector = filter.locator('details.vocabulary-books');
    await selector.locator(':scope > summary').click();
    await expect(selector).toHaveAttribute('open', '');
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    const viewportWidth = await page.evaluate(() => window.innerWidth);
    for (const theme of ['light', 'dark'] as const) {
      await page.locator('html').evaluate((node, value) => node.setAttribute('data-theme', value), theme);
      await expectNoPageOverflow(page);
      const controls = filter.locator('input[type="search"]:visible, select:visible, button:visible, summary:visible, input[type="checkbox"]:visible');
      for (const control of await controls.all()) {
        const box = (await control.boundingBox())!;
        expect(box.x, `${theme} ${await control.textContent()}`).toBeGreaterThanOrEqual(-1);
        expect(box.x + box.width, `${theme} ${await control.textContent()}`).toBeLessThanOrEqual(viewportWidth + 1);
      }
      expect(await textContrast(filter.getByRole('button', { name: 'Search', exact: true }))).toBeGreaterThanOrEqual(4.5);
      expect(await textContrast(selector.locator(':scope > summary'))).toBeGreaterThanOrEqual(4.5);
    }

    // Just above the 64rem five-column breakpoint, the floating Books panel
    // stays inside the viewport at 200% text in both themes.
    await page.setViewportSize({ width: 1050, height: 812 });
    await page.goto('/de/corpus/vocabulary');
    const wideFilter = page.locator('[data-vocabulary-filter]');
    const wideSelector = wideFilter.locator('details.vocabulary-books');
    await wideSelector.locator(':scope > summary').click();
    await expect(wideSelector).toHaveAttribute('open', '');
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    const widePanelWidth = await page.evaluate(() => window.innerWidth);
    const widePanel = wideSelector.locator('.vocabulary-books__panel');
    await expect(widePanel).toBeVisible();
    expect(await widePanel.evaluate((node) => getComputedStyle(node).position)).toBe('absolute');
    for (const theme of ['light', 'dark'] as const) {
      await page.locator('html').evaluate((node, value) => node.setAttribute('data-theme', value), theme);
      await expectNoPageOverflow(page);
      const box = (await widePanel.boundingBox())!;
      expect(box.x, `${theme} Books panel left`).toBeGreaterThanOrEqual(-1);
      expect(box.x + box.width, `${theme} Books panel right`).toBeLessThanOrEqual(widePanelWidth + 1);
    }
  });

  test('Concordance and occurrence review use owned styles at compact, desktop, dark, and 200% text size', async ({ page }) => {
    await signIn(page);
    // Runs at the project's viewport and scheme; the 200% text pass below is the
    // enlargement contract for this page.
    await page.goto('/de/corpus/concordance?term=Haus');
    await expect(page.locator('body')).toHaveClass('corpus-shell');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    const row = page.locator('#concordance-native-results .concordance-result').first();
    await row.locator('summary').focus();
    await expect(row.locator('summary')).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(row.locator('details')).toHaveAttribute('open', '');
    const source = row.locator('.concordance-context p');
    await source.evaluate((node) => {
      node.textContent = 'Das Haus, das seit vielen Jahren am ruhigen Rand des kleinen Dorfes steht, sieht trotz des langen Winters überraschend gut aus. '.repeat(2);
    });
    await expect(source).toBeVisible();
    await expectNoPageOverflow(page);
    expect(await textContrast(page.locator('.concordance-query input[name="term"]'))).toBeGreaterThanOrEqual(4.5);
    expect(await boundaryContrast(page.locator('.concordance-query input[name="term"]'))).toBeGreaterThanOrEqual(3);
    expect(await boundaryContrast(page.getByRole('button', { name: 'Find', exact: true }))).toBeGreaterThanOrEqual(3);
    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'dark'));
    expect(await textContrast(page.locator('.concordance-query input[name="term"]'))).toBeGreaterThanOrEqual(4.5);
    expect(await boundaryContrast(page.locator('.concordance-query input[name="term"]'))).toBeGreaterThanOrEqual(3);
    expect(await boundaryContrast(page.getByRole('button', { name: 'Find', exact: true }))).toBeGreaterThanOrEqual(3);
    await page.locator('html').evaluate((node) => node.removeAttribute('data-theme'));
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
  });

  test('shared shell keeps native navigation, language context, focus, and touch targets', async ({ page }) => {
    await page.goto('/login');
    await expect(page.locator('body > a.skip-link[href="#main-content"]')).toHaveCount(1);
    // The sign-in page has no site header or navigation; the skip link leads to its form.
    await expect(page.getByRole('main')).toHaveAttribute('id', 'main-content');

    await page.keyboard.press('Tab');
    await expect(page.locator('.skip-link')).toBeFocused();
    const skipTop = await page.locator('.skip-link').evaluate((node) => node.getBoundingClientRect().top);
    expect(skipTop).toBeGreaterThanOrEqual(0);

    await signIn(page);
    await page.goto('/reading');
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await page.keyboard.press('Tab');
    await expect(page.locator('.skip-link')).toBeFocused();
    await page.keyboard.press('Tab');
    await expect(navigation.getByRole('link', { name: 'Mouseion' })).toBeFocused();
    const navigationFocus = await navigation.getByRole('link', { name: 'Mouseion' }).evaluate((node) => {
      const style = getComputedStyle(node);
      return { outlineStyle: style.outlineStyle, outlineWidth: style.outlineWidth };
    });
    expect(navigationFocus.outlineStyle).toBe('solid');
    expect(parseFloat(navigationFocus.outlineWidth)).toBeGreaterThanOrEqual(3);

    await expect(navigation.getByRole('link', { name: 'Reading' })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByLabel('Study language')).toHaveCount(0);
    const controls = navigation.locator('a:visible, select, button:visible');
    const boxes = await controls.evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      return { text: node.textContent?.trim(), width: box.width, height: box.height, left: box.left, right: box.right };
    }));
    for (const box of boxes) {
      expect(box.width).toBeGreaterThanOrEqual(44);
      expect(box.height).toBeGreaterThanOrEqual(44);
      expect(box.left, box.text).toBeGreaterThanOrEqual(-1);
      expect(box.right, box.text).toBeLessThanOrEqual(await page.evaluate(() => window.innerWidth) + 1);
    }

    const colors = await page.locator('.site-header').evaluate((node) => {
      const style = getComputedStyle(node);
      const probe = document.createElement('span');
      probe.style.backgroundColor = 'var(--surface)';
      document.body.append(probe);
      const tokenBackground = getComputedStyle(probe).backgroundColor;
      probe.remove();
      return { background: style.backgroundColor, tokenBackground };
    });
    expect(colors.background).not.toBe('rgba(0, 0, 0, 0)');
    expect(colors.background).toBe(colors.tokenBackground);

    await page.goto('/catalogs?language=grc');
    const secondaryAction = page.locator('.button--outline:visible').first();
    await expect(secondaryAction).toBeVisible();
    await secondaryAction.hover();
    expect(await textContrast(secondaryAction)).toBeGreaterThanOrEqual(4.5);

    await page.goto('/reading');
    const activeNavigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
    await expect(activeNavigation.getByRole('link', { name: 'Corpus' })).toBeVisible();
    await expect(page.getByLabel('Study language')).toHaveCount(0);
  });

  test('shared top bar stays compact and consistent across learner destinations', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 1280, height: 800 });
    const wideOrder = await page.locator('.site-header__nav').evaluate(nav => {
      const brand = nav.querySelector('.site-header__brand')!.getBoundingClientRect();
      const destinations = nav.querySelector('.site-header__navigation')!.getBoundingClientRect();
      const tools = nav.querySelector('.site-header__tools')!.getBoundingClientRect();
      return { brand, destinations, tools };
    });
    expect(wideOrder.brand.right).toBeLessThanOrEqual(wideOrder.destinations.left + 1);
    expect(wideOrder.destinations.right).toBeLessThanOrEqual(wideOrder.tools.left + 1);
    expect(Math.abs(wideOrder.brand.top - wideOrder.destinations.top)).toBeLessThan(2);
    expect(Math.abs(wideOrder.destinations.top - wideOrder.tools.top)).toBeLessThan(2);

    await page.setViewportSize({ width: 375, height: 812 });

    for (const [path, current] of [
      ['/reading', 'Reading'],
      ['/de/study/reports', 'Study'],
      ['/catalogs', 'Catalog'],
    ] as const) {
      await page.goto(path);
      const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
      const destinations = navigation.locator('.site-header__navigation a');
      await expect(destinations).toHaveCount(4);
      await expect(destinations).toHaveText(['Reading', /^Study(?: \d+)?$/, 'Corpus', 'Catalog']);
      const currentLink = current === 'Study'
        ? navigation.getByRole('link', { name: /^Study/ })
        : navigation.getByRole('link', { name: current, exact: true });
      await expect(currentLink).toHaveAttribute('aria-current', 'page');
      // Only per-language pages carry the picker in the top bar; the Catalog
      // and job status have no page language (ADR 0131, ADR 0213 §2).
      if (!path.startsWith('/de/')) await expect(navigation.getByLabel('Study language')).toHaveCount(0);
      else await expect(navigation.getByLabel('Study language')).toBeVisible();

      const geometry = await page.locator('.site-header').evaluate(header => {
        const brand = header.querySelector('.site-header__brand')!.getBoundingClientRect();
        const tools = header.querySelector('.site-header__tools')!.getBoundingClientRect();
        const languageElement = header.querySelector('.site-header__language');
        const language = languageElement ? languageElement.getBoundingClientRect() : null;
        const account = header.querySelector('.site-header__account summary')!.getBoundingClientRect();
        const links = header.querySelector('.site-header__navigation')!.getBoundingClientRect();
        return { height: header.getBoundingClientRect().height, brandTop: brand.top, brandBottom: brand.bottom, toolsTop: tools.top, toolsBottom: tools.bottom, languageTop: language?.top ?? null, languageBottom: language?.bottom ?? null, accountTop: account.top, accountBottom: account.bottom, linksTop: links.top, width: header.getBoundingClientRect().width };
      });
      expect(geometry.height).toBeLessThan(302);
      expect(Math.abs(geometry.brandTop - geometry.toolsTop)).toBeLessThan(2);
      expect(geometry.linksTop).toBeGreaterThanOrEqual(Math.max(geometry.brandBottom, geometry.toolsBottom));
      if (geometry.languageTop !== null && geometry.languageBottom !== null) {
        expect(geometry.accountTop).toBeLessThan(geometry.languageBottom);
        expect(geometry.accountBottom).toBeGreaterThan(geometry.languageTop);
      }
      expect(geometry.width).toBe(375);
      for (const link of await destinations.all()) {
        const box = await link.boundingBox();
        expect(box?.width).toBeGreaterThanOrEqual(44);
        expect(box?.height).toBeGreaterThanOrEqual(44);
      }
    }

    await page.goto('/de/study/reports');
    const account = page.locator('.site-header__account');
    await page.evaluate(() => {
      const language = document.querySelector<HTMLSelectElement>('#active-study-language')!;
      language.add(new Option('Modern Greek (el)', 'el-fixture'));
      language.value = 'el-fixture';
      document.querySelector('.account-menu__name')!.textContent = 'fixture-learner-with-a-long-account-name';
    });
    await page.setViewportSize({ width: 320, height: 812 });
    await expect(account.locator('.site-header__avatar')).toBeVisible();
    await expect(account.locator('.account-menu__name')).toBeHidden();
    await expect(account).not.toHaveAttribute('open', '');
    await expect(account.getByRole('button', { name: 'Log out' })).toBeHidden();
    const summary = account.locator('summary');
    expect((await summary.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await summary.focus();
    await page.keyboard.press('Enter');
    await expect(account).toHaveAttribute('open', '');
    await expect(account).toContainText('fixture-learner-with-a-long-account-name');
    await expect(account.getByRole('button', { name: 'Log out' })).toBeVisible();
    await expectNoPageOverflow(page);

    await page.setViewportSize({ width: 768, height: 800 });
    await page.goto('/de/study/reports');
    await expect(account.locator('.site-header__avatar')).toBeVisible();
    const standardLanguage = await page.getByLabel('Study language').evaluate((select: HTMLSelectElement) => {
      const option = new Option('Modern Greek (el)', 'el-fixture');
      select.add(option);
      select.value = option.value;
      const canvas = document.createElement('canvas');
      const context = canvas.getContext('2d')!;
      context.font = getComputedStyle(select).font;
      return { label: option.text, textWidth: context.measureText(option.text).width, controlWidth: select.getBoundingClientRect().width };
    });
    expect(standardLanguage.label).toBe('Modern Greek (el)');
    expect(standardLanguage.controlWidth).toBeGreaterThan(standardLanguage.textWidth + 24);
    await expectNoPageOverflow(page);

    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/de/study/reports');
    await expect(page.locator('.site-header__avatar')).toBeVisible();
    const languageSelect = page.getByLabel('Study language');
    const labelGeometry = await languageSelect.evaluate((select: HTMLSelectElement) => {
      const option = new Option('Modern Greek (el)', 'el-fixture');
      select.add(option);
      select.value = option.value;
      const optionText = select.selectedOptions[0].textContent?.trim() ?? '';
      const box = select.getBoundingClientRect();
      const canvas = document.createElement('canvas');
      const context = canvas.getContext('2d')!;
      context.font = getComputedStyle(select).font;
      return { optionText, textWidth: context.measureText(optionText).width, width: box.width, left: box.left, right: box.right };
    });
    expect(labelGeometry.optionText).toBe('Modern Greek (el)');
    expect(labelGeometry.width).toBeGreaterThan(labelGeometry.textWidth + 24);
    expect(labelGeometry.left).toBeGreaterThanOrEqual(0);
    expect(labelGeometry.right).toBeLessThanOrEqual(1280);
    await expectNoPageOverflow(page);
    const headerBox = await page.locator('.site-header').boundingBox();
    expect(headerBox?.x).toBe(0);
    expect(headerBox?.width).toBe(1280);
  });

  test('sign-in controls are styled, focused, and reachable at 200 percent text size', async ({ page }) => {
    await page.goto('/login');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('header.site-header')).toHaveCount(0);

    const username = page.getByLabel('Username');
    const initial = await username.evaluate((node) => {
      const style = getComputedStyle(node);
      const box = node.getBoundingClientRect();
      return { background: style.backgroundColor, border: style.borderTopWidth, height: box.height };
    });
    expect(initial.background).not.toBe('rgba(0, 0, 0, 0)');
    expect(parseFloat(initial.border)).toBeGreaterThan(0);
    expect(initial.height).toBeGreaterThanOrEqual(48);

    expect(await textContrast(username)).toBeGreaterThanOrEqual(4.5);
    expect(await textContrast(page.locator('.login-screen button'))).toBeGreaterThanOrEqual(4.5);

    await username.focus();
    const focus = await username.evaluate((node) => getComputedStyle(node).outlineStyle);
    expect(focus).toBe('solid');

    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
    for (const control of [username, page.getByLabel('Password'), page.getByRole('button', { name: 'Sign in' })]) {
      const box = await control.boundingBox();
      expect(box).not.toBeNull();
      expect(box!.height).toBeGreaterThanOrEqual(44);
      expect(box!.x).toBeGreaterThanOrEqual(-1);
      expect(box!.x + box!.width).toBeLessThanOrEqual(await page.evaluate(() => window.innerWidth) + 1);
    }
  });

  test('anonymous sign-in follows system and explicit theme with usable native controls', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    await page.goto('/login');
    const username = page.getByLabel('Username');

    const appearance = async () => username.evaluate((input) => {
      const style = getComputedStyle(input);
      const root = getComputedStyle(document.documentElement);
      return {
        colorScheme: root.colorScheme,
        surface: root.getPropertyValue('--ground').trim(),
        border: style.borderTopColor,
        background: style.backgroundColor,
      };
    });
    const ratio = (first: string, second: string) => {
      const luminance = (color: string) => {
        const channels = color.match(/[\d.]+/g)?.slice(0, 3).map(Number);
        if (!channels || channels.length !== 3) throw new Error(`Unexpected computed color: ${color}`);
        return channels.map(channel => {
          const value = channel / 255;
          return value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4;
        }).reduce((sum, channel, index) => sum + channel * [0.2126, 0.7152, 0.0722][index], 0);
      };
      const values = [luminance(first), luminance(second)];
      return (Math.max(...values) + 0.05) / (Math.min(...values) + 0.05);
    };

    let rendered = await appearance();
    expect(rendered.colorScheme).toBe('light');
    expect(ratio(rendered.border, rendered.background)).toBeGreaterThanOrEqual(3);

    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'dark'));
    rendered = await appearance();
    expect(rendered.colorScheme).toBe('dark');
    expect(rendered.surface).not.toBe('#F5F6F3');
    expect(ratio(rendered.border, rendered.background)).toBeGreaterThanOrEqual(3);
    await page.locator('html').evaluate((node) => node.removeAttribute('data-theme'));

    await page.emulateMedia({ colorScheme: 'dark' });
    rendered = await appearance();
    expect(rendered.colorScheme).toBe('dark');
    expect(rendered.surface).not.toBe('#F5F6F3');
    expect(ratio(rendered.border, rendered.background)).toBeGreaterThanOrEqual(3);

    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'light'));
    rendered = await appearance();
    expect(rendered.colorScheme).toBe('light');
    expect(rendered.surface).toBe('#F5F6F3');

    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'dark'));
    rendered = await appearance();
    expect(rendered.colorScheme).toBe('dark');
    expect(ratio(rendered.border, rendered.background)).toBeGreaterThanOrEqual(3);

    await username.fill('fixture-learner');
    await page.getByLabel('Password').fill('fixture-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL(/\/reading/);
    expect(await page.locator('html').evaluate((node) => getComputedStyle(node).colorScheme)).toBe('dark');
    await page.locator('html').evaluate((node) => node.setAttribute('data-theme', 'light'));
    expect(await page.locator('html').evaluate((node) => getComputedStyle(node).colorScheme)).toBe('light');
  });

  test('Reading respects the reduced-motion preference', async ({ page }) => {
    await signIn(page);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    await page.goto('/books/fixture-book');
    const motion = await page.evaluate(() => ({
      requested: matchMedia('(prefers-reduced-motion: reduce)').matches,
      animations: Array.from(document.querySelectorAll('main h1, main h2, button, a[role="button"]')).map((node) => getComputedStyle(node).animationName),
    }));
    expect(motion.requested).toBe(true);
    expect(motion.animations.every((name) => name === 'none')).toBe(true);
  });

  test('authenticated shell and primary workflows remain readable without compact page overflow', async ({ page }) => {
    await signIn(page);
    for (const [url, heading] of representativePages) {
      await page.goto(url);
      await expect(page.getByRole('heading', { name: heading }).first()).toBeVisible();
      if (test.info().project.name.startsWith('compact')) await expectNoPageOverflow(page);
    }
    await page.goto('/reading');
    await expect(page.locator('.library-books .library-book').filter({ hasText: 'Der lange Weg nach Hause' })).toBeVisible();
    await expect(page.locator('#reading-attention a[href="/books/fixture-failed"]')).toHaveCount(2);
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
    const libraryControls = page.locator('.library-books button:visible, .library-books a.library-book__journey-action:visible, .library-books > .library-book > details > summary:visible');
    const libraryControlBoxes = await libraryControls.evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      return { width: box.width, height: box.height, left: box.left, right: box.right, text: node.textContent?.trim() };
    }));
    for (const control of libraryControlBoxes) {
      expect(control.width, control.text).toBeGreaterThanOrEqual(44);
      expect(control.height, control.text).toBeGreaterThanOrEqual(44);
      expect(control.left, control.text).toBeGreaterThanOrEqual(-1);
      expect(control.right, control.text).toBeLessThanOrEqual(await page.evaluate(() => window.innerWidth) + 1);
    }
    if (test.info().project.name.startsWith('compact')) {
      // The Italian filter retains the long-title content for narrow-layout
      // coverage without relying on the retired unassessed Book page.
      await page.goto('/reading?disposition=to_read&language=it');
      await expect(page.locator('main').getByRole('link', { name: /Donaudampfschifffahrtsgesellschaftskapitänsmütze/ }).first()).toBeVisible();
      await expectNoPageOverflow(page);
    }
  });

  test('dense analysis, deck provenance, and error surfaces expose realistic content', async ({ page }) => {
    await signIn(page);
    await page.goto('/books/fixture-book');
    await expect(page.locator('#book-detail-summary')).toBeVisible();
    await expect(page.getByText('Vocabulary investment', { exact: true })).toHaveCount(0);
    await expect(page.getByText('Highest-impact unknown vocabulary', { exact: true })).toHaveCount(0);
    await page.goto('/activity');
    const history = page.locator('#activity-book-fixture-book');
    await history.getByText('Technical details', { exact: true }).click();
    await expect(history.getByRole('region', { name: 'Jobs for Der lange Weg nach Hause' }).locator('tbody tr')).toHaveCount(17);
    await page.goto('/books/fixture-book');
    await expect(page.getByRole('heading', { name: "This Book's vocabulary study" })).toHaveCount(0);
    await page.goto('/activity');
    await expect(page.locator('#activity-book-fixture-failed .activity-card__message')).toHaveText('Analysis failed.');
    await expect(page.locator('#activity-book-fixture-failed').getByRole('button', { name: 'Retry analysis' })).toBeVisible();

    await page.goto('/de/corpus');
    await expect(page.getByRole('heading', { name: 'Corpus', exact: true })).toBeVisible();
    await expect(page.locator('body')).toHaveClass('corpus-shell');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico-"]')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Known vocabulary', exact: true })).toHaveCount(0);
    await expectNoPageOverflow(page);
  });

  test('action order and compact touch targets preserve reachability', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    const current = page.locator('#primary-goal-section');
    if (await current.locator('.current-hero').count()) {
      await expect(current.getByRole('link', { name: 'Switch current reading' })).toHaveCount(0);
      await expect(current.getByText('Mark reading finished')).toHaveCount(0);
      const primaryActions = await current.locator('.current-hero__actions > a.button, .current-hero__actions button').evaluateAll((nodes) => nodes.map((node) => {
        const box = node.getBoundingClientRect();
        return { width: box.width, height: box.height, left: box.left, right: box.right, text: node.textContent?.trim() };
      }));
      expect(primaryActions.length).toBeGreaterThan(0);
      for (const action of primaryActions) {
        expect(action.width, action.text).toBeGreaterThanOrEqual(44);
        expect(action.height, action.text).toBeGreaterThanOrEqual(44);
        expect(action.left, action.text).toBeGreaterThanOrEqual(-1);
        expect(action.right, action.text).toBeLessThanOrEqual(await page.evaluate(() => window.innerWidth) + 1);
      }
    }
    const order = await page.locator('.action-group').evaluateAll((groups) => groups.map((group) => {
      const controls = Array.from(group.querySelectorAll('button, a.button'));
      return controls.map((control) => control.classList.contains('secondary'));
    }));
    for (const controls of order) if (controls.length) expect(controls[0]).toBe(false);
    const controls = await page.locator('button:visible, a.button:visible').evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      return { width: box.width, height: box.height, left: box.left, right: box.right, text: node.textContent?.trim() };
    }));
    for (const control of controls) {
      expect(control.width, control.text).toBeGreaterThanOrEqual(44);
      expect(control.height, control.text).toBeGreaterThanOrEqual(44);
      expect(control.left, control.text).toBeGreaterThanOrEqual(-1);
      expect(control.right, control.text).toBeLessThanOrEqual(await page.evaluate(() => window.innerWidth) + 1);
    }
    await page.goto('/books/fixture-book');
    await expect(page.locator('#book-detail-summary a[href$="/deck/preparations/new"]')).toHaveCount(0);
  });

  test('the Current reading hero leads with a cover beside the Book on wide screens', async ({ page }) => {
    test.skip(!test.info().project.name.startsWith('desktop'), 'This contract applies to the standard desktop layout.');
    await signIn(page);
    await page.goto('/reading');
    const hero = page.locator('#primary-goal-section .current-hero');
    await expect(hero).toBeVisible();
    const boxes = await hero.evaluate((node) => {
      const rect = (selector: string) => node.querySelector<HTMLElement>(selector)!.getBoundingClientRect();
      const title = node.querySelector<HTMLElement>('.current-hero__title')!;
      return {
        cover: rect('.book-cover-media'), body: rect('.current-hero__body'), card: node.getBoundingClientRect(),
        open: rect('.current-hero__open'), title: title.getBoundingClientRect(),
        titleColor: getComputedStyle(title).color, bodyColor: getComputedStyle(document.body).color,
      };
    });
    expect(boxes.cover.width).toBeGreaterThanOrEqual(11 * 16 - 1);
    expect(boxes.cover.width).toBeLessThanOrEqual(15 * 16 + 1);
    expect(boxes.body.left).toBeGreaterThanOrEqual(boxes.cover.right);
    expect(boxes.open.top).toBeGreaterThan(boxes.title.bottom);
    expect(boxes.titleColor).toBe(boxes.bodyColor);
  });

  test('current Book and its evidence reflow without overflow at 200 percent text on a narrow viewport', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 320, height: 812 });
    await page.goto('/books/fixture-book');
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expect(page.locator('#book-detail-summary')).toBeVisible();
    await openBookSide(page);
    await expect(page.locator('#book-detail-analysis')).toBeVisible();
    await expect(page.locator('#vocabulary-workflow')).toBeVisible();
    await expectNoPageOverflow(page);
  });

  test('Journey thumbnails stay aligned, quiet, and outside the keyboard order', async ({ page }) => {
    await signIn(page);
    await page.goto('/books/fixture-book');

    const cards = page.locator('.book-hero');
    const thumbnails = cards.locator('.book-hero__cover');
    await expect(thumbnails).toHaveCount(await cards.count());
    await expect(page.locator('#book-detail-summary .book-hero__cover img')).toHaveAttribute('alt', '');
    await expect(page.locator('#book-detail-summary .book-hero__cover img')).toHaveAttribute('src', '/books/fixture-book/cover');
    await expect(page.locator('#book-detail-summary .book-hero__cover img')).toBeVisible();
    await expect(page.locator('.book-hero__cover a, .book-hero__cover button, .book-hero__cover summary')).toHaveCount(0);

    const layout = await thumbnails.evaluateAll((nodes) => nodes.map((node) => {
      const box = node.getBoundingClientRect();
      const card = node.closest('.book-hero')?.getBoundingClientRect();
      return { width: box.width, height: box.height, right: box.right, cardRight: card?.right ?? 0 };
    }));
    for (const item of layout) {
      expect(item.width).toBeGreaterThan(0);
      expect(item.height).toBeGreaterThan(0);
      expect(item.right).toBeLessThanOrEqual(item.cardRight + 1);
    }
    await expectNoPageOverflow(page);
  });

  test('Journey titles and actions remain reachable at 200 percent text size', async ({ page }) => {
    await signIn(page);
    await page.goto('/books/fixture-book');
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expect(page.getByRole('heading', { level: 1, name: 'Der lange Weg nach Hause' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Other To Read books', exact: true })).toHaveCount(0);
    await openBookSide(page);
    await expect(page.locator('#book-detail-analysis')).toBeVisible();
    await expectNoPageOverflow(page);
  });

  test('semantic status text, readable measures, and live theme tokens meet contrast targets', async ({ page }) => {
    await signIn(page);
    // Reading shows each Book's state as a Status pill; its word meets text
    // contrast on its tinted fill.
    await page.goto('/reading');
    const pills = page.locator('.status-pill');
    expect(await pills.count()).toBeGreaterThan(0);
    for (const pill of await pills.all()) {
      expect(await pill.evaluate(renderedTextContrast), await pill.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    // The Book page names the Reading status with the same Status pill.
    await page.goto('/books/fixture-book');
    const bookPills = page.locator('#book-detail-summary .status-pill');
    await expect(bookPills).toHaveCount(1);
    expect(await bookPills.evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
    const measure = await page.evaluate(() => {
      const root = getComputedStyle(document.documentElement);
      const reading = document.querySelector<HTMLElement>('.reading-text, .reading-width');
      return { token: root.getPropertyValue('--mouseion-width-reading').trim(), rootFontSize: parseFloat(root.fontSize), width: reading?.getBoundingClientRect().width ?? null };
    });
    expect(measure.token).toBe('42rem');
    if (measure.width !== null) expect(measure.width).toBeLessThanOrEqual(42 * measure.rootFontSize + 1);

    const contrastTokens = ['--ink', '--muted', '--ink-blue', '--mature', '--in-study-text', '--danger', '--control-line'];
    await page.evaluate((tokens) => {
      for (const token of tokens) {
        const probe = document.createElement('span');
        probe.dataset.contrastToken = token;
        probe.style.color = `var(${token})`;
        probe.style.backgroundColor = 'var(--ground)';
        probe.textContent = token;
        document.body.append(probe);
      }
    }, contrastTokens);
    for (const token of contrastTokens) {
      const value = await page.locator(`[data-contrast-token="${token}"]`).evaluate(renderedTextContrast);
      expect(value, token).toBeGreaterThanOrEqual(token === '--control-line' ? 3 : 4.5);
    }
    await page.locator('[data-contrast-token]').evaluateAll(nodes => nodes.forEach(node => node.remove()));
  });
});

test.describe('sign-in server-rendered recovery without JavaScript', () => {
  test.use({ javaScriptEnabled: false });

  test('invalid credentials return an accessible styled error and remain retryable', async ({ page }) => {
    await page.goto('/login');
    const username = page.getByLabel('Username');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL('/login');
    expect(await username.evaluate((node) => (node as HTMLInputElement).validity.valueMissing)).toBe(true);

    await username.fill('fixture-learner');
    await page.getByLabel('Password').fill('incorrect-password');
    await page.getByRole('button', { name: 'Sign in' }).click();

    await expect(page).toHaveURL(/\/login\?error=/);
    await expect(page.getByRole('alert')).toHaveText('Invalid credentials');
    await expect(page.locator('link[href="/static/app.css"]')).toHaveCount(1);
    await expect(page.getByLabel('Username')).toBeVisible();
    await expect(page.getByLabel('Password')).toBeVisible();
  });
});
