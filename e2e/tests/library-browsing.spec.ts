import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Reading collection browsing', () => {
  // Runs once per Playwright project: the desktop/compact viewport and the
  // light/dark scheme come from playwright.config.ts, so the four projects
  // together cover the four combinations without a sweep inside each one.
  test('keeps failed-analysis recovery beside its neutral evidence note at desktop and compact widths', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const failedRow = page.locator('#book-row-fixture-failed');
    await expect(failedRow.locator('.library-book__evidence')).toHaveText('Analysis failed.');
    const retryAnalysis = failedRow.getByRole('button', { name: 'Retry analysis' });
    await expect(retryAnalysis).toBeVisible();
    await expect(retryAnalysis.locator('xpath=..')).toHaveAttribute('action', '/reading/books/fixture-failed/reanalyze');
    await expect(failedRow.locator('.library-book__evidence')).not.toContainText(/0%|coverage|ready/i);
    const analyzedRow = page.locator('#book-row-fixture-book');
    await expect(analyzedRow.locator('.library-book__coverage')).toHaveText('97.4% Mature · 0.0% in study');
    await expect(analyzedRow.locator('.library-book__gap')).toHaveText('16 more words to reach 99%');
    await expect(analyzedRow.locator('.library-book__evidence')).toHaveCount(0);
    await expect(analyzedRow.locator('.library-book__membership')).toContainText('Started');
    await expect(page.locator('#book-row-fixture-failed .library-book__evidence')).not.toContainText('Deck');
    await expect(page.locator('#book-row-fixture-running .library-book__evidence')).toHaveText(/^Analysis running for 1[2-9] min\.$/);
    const unavailableRow = page.locator('#book-row-fixture-route-unavailable');
    await expect(unavailableRow.locator('.library-book__evidence')).toHaveText('Content unavailable.');
    await expect(unavailableRow.getByRole('button', { name: 'Retry acquisition' })).toBeVisible();
    await expect(page.locator('#book-row-fixture-not-analyzed .library-book__evidence')).toHaveText('Not analysed yet.');
    await page.goto('/de/reading?history=read');
    await expect(page.locator('#book-row-fixture-read-history .library-book__evidence')).toHaveText('Finished 3 Jan 2026.');
  });

  test('wraps the recovery action without compact horizontal overflow at 200% text', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 375, height: 667 });
    await page.goto('/de/reading');
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    const recovery = page.locator('.library-book__recovery');
    await expect(recovery.first()).toBeVisible();
    const dimensions = await page.evaluate(() => {
      const buttons = Array.from(document.querySelectorAll<HTMLButtonElement>('.library-book__recovery'));
      return {
        viewport: document.documentElement.clientWidth,
        document: document.documentElement.scrollWidth,
        recoveries: buttons.map(button => ({
          right: button.getBoundingClientRect().right,
          scrollWidth: button.scrollWidth,
          clientWidth: button.clientWidth,
        })),
      };
    });
    expect(dimensions.document).toBeLessThanOrEqual(dimensions.viewport);
    for (const button of dimensions.recoveries) {
      expect(button.right).toBeLessThanOrEqual(dimensions.viewport);
      expect(button.scrollWidth).toBeLessThanOrEqual(button.clientWidth);
    }
  });

  test('uses one visible native disclosure cue and text-backed status shapes', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');

    const account = page.locator('details.site-header__account');
    const summary = account.locator('summary');
    await expect(summary).toHaveAttribute('aria-label', 'Account: fixture-learner');
    await expect(summary).toBeVisible();
    expect((await summary.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await page.emulateMedia({ reducedMotion: 'reduce' });
    // The account summary's one cue is its chevron, not the shared ::before.
    expect(await summary.evaluate(element => getComputedStyle(element, '::before').display)).toBe('none');
    const chevron = summary.locator('.site-header__chevron');
    const closedCue = await chevron.evaluate(element => getComputedStyle(element).transform);
    await summary.focus();
    await page.keyboard.press('Space');
    await expect(account).toHaveAttribute('open', '');
    const openCue = await chevron.evaluate(element => getComputedStyle(element).transform);
    expect(openCue).not.toBe(closedCue);

    await page.goto('/de/reading');
    const badge = page.locator('.library-book__membership .status-pill').first();
    await expect(badge).toBeVisible();
    await expect(badge).toContainText(/Started|On hold|To Read|Read/);
    const dot = badge.locator('.status-pill__dot');
    await expect(dot).toBeVisible();
    await expect(dot).toHaveAttribute('aria-hidden', 'true');
    expect(await dot.evaluate(element => getComputedStyle(element).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
    expect(await badge.evaluate(element => getComputedStyle(element).borderRadius)).toBe('999px');
    expect((await badge.innerText()).trim().length).toBeGreaterThan(0);
  });

  test('uses Mouseion-owned styles without loading Pico', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');

    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico"]')).toHaveCount(0);
    await expect(page.locator('body')).toHaveClass(/reading-list-shell/);
    const covers = page.locator('.library-books .book-cover-media img');
    await expect(covers.first()).toBeVisible();
    expect(await covers.evaluateAll(images => images.every(image => image.getAttribute('alt') === ''))).toBe(true);
    const placeholders = page.locator('.library-books .book-cover-media__placeholder');
    expect(await placeholders.count()).toBeGreaterThan(0);
    expect(await placeholders.evaluateAll(nodes => nodes.every(node => node.getAttribute('aria-hidden') === 'true'))).toBe(true);
    expect(await placeholders.locator('.title-plate__title').evaluateAll(nodes => nodes.every(node => getComputedStyle(node).display !== 'none'))).toBe(true);
    expect(await placeholders.locator('.book-cover-media__label').evaluateAll(nodes => nodes.every(node => getComputedStyle(node).display === 'none'))).toBe(true);
    const search = page.getByLabel('Search Reading');
    const button = page.getByRole('button', { name: 'Search' });
    await expect(search).toBeVisible();
    expect(await search.evaluate(node => getComputedStyle(node).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
    expect((await button.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    const searchLayout = await page.locator('.library-search__controls').evaluate(node => {
      const input = node.querySelector('input')!.getBoundingClientRect();
      const submit = node.querySelector('button')!.getBoundingClientRect();
      const controls = node.getBoundingClientRect();
      return { inputWidth: input.width, inputRight: input.right, inputBottom: input.bottom, inputTop: input.top, submitLeft: submit.left, submitTop: submit.top, controlsWidth: controls.width };
    });
    // The field has a bounded measure (28rem) with the outline Search action beside it.
    expect(searchLayout.inputWidth).toBeGreaterThan(Math.min(searchLayout.controlsWidth * 0.55, 400));
    if (Math.abs(searchLayout.submitTop - searchLayout.inputTop) < 1) {
      expect(searchLayout.submitLeft - searchLayout.inputRight).toBeGreaterThanOrEqual(0);
      expect(searchLayout.submitLeft - searchLayout.inputRight).toBeLessThanOrEqual(12);
    } else {
      expect(searchLayout.submitTop).toBeGreaterThanOrEqual(searchLayout.inputBottom);
    }
    await search.focus();
    expect(await search.evaluate(node => getComputedStyle(node).outlineStyle)).toBe('solid');
    const sectionHeading = page.locator('.library-section__heading').first();
    expect((await sectionHeading.boundingBox())?.height).toBeGreaterThanOrEqual(0);

    await page.goto('/books/fixture-book');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    await expect(page.locator('link[rel="stylesheet"][href*="pico"]')).toHaveCount(0);
    await expect(page.locator('body')).toHaveClass(/reading-shell/);
    await expect(page.getByRole('heading', { level: 2, name: 'Der lange Weg nach Hause', exact: true })).toBeVisible();
    await expect(page.locator('#vocabulary-prefix')).toHaveClass(/\binput\b/);
    await expect(page.locator('#book-detail-analysis')).toHaveCount(1);
    await page.goto('/de/corpus/concordance');
    const concordanceSelects = page.locator('#concordance-workflow select');
    await expect(concordanceSelects).toHaveCount(0);
  });

  test('shows the pinned Current reading identity in the initial desktop and compact viewport', async ({ page }) => {
    await signIn(page);
    // The project's own viewport (desktop or compact) is the one under test.
    await page.goto('/de/reading');
    const viewport = page.viewportSize()!;
    // The Current reading is pinned above the list, so its identity is the first
    // thing in view.
    const firstBook = page.locator('#primary-goal-section');
    await expect(firstBook).toBeVisible();
    const visibleIdentity = await firstBook.evaluate((item, height) => {
      const title = item.querySelector('.current-hero__title')!.getBoundingClientRect();
      const cover = item.querySelector('.book-cover-media')!.getBoundingClientRect();
      const intersects = (rect: DOMRect) => rect.top < height && rect.bottom > 0;
      return { title: intersects(title), cover: intersects(cover) };
    }, viewport.height);
    expect(visibleIdentity.title, `Book title should intersect ${viewport.width}x${viewport.height}`).toBe(true);
    expect(visibleIdentity.cover, `Book cover/placeholder should intersect ${viewport.width}x${viewport.height}`).toBe(true);
  });

  test('lays out a row as identity, status, coverage and its menu, stacking them at compact width', async ({ page }) => {
    await signIn(page);
    // The project's viewport covers desktop or compact; 900px is the explicit
    // mid-width breakpoint contract and is not provided by any project.
    const projectViewport = page.viewportSize()!;
    for (const viewport of [projectViewport, { width: 900, height: 900 }]) {
      await page.setViewportSize(viewport);
      await page.goto('/de/reading');
      const row = page.locator('.library-books .library-book').filter({ has: page.locator('.library-book__author') }).first();
      const title = row.locator('.bibliographic-title');
      const author = row.locator('.library-book__author');
      const cover = row.locator('.book-cover-media');
      const state = row.locator('.library-book__state');
      const notes = row.locator('.library-book__notes');
      const actions = row.locator('.library-book__actions');
      const geometry = await Promise.all([title, author, cover, state, notes, actions].map(locator => locator.boundingBox()));
      const [titleBox, authorBox, coverBox, stateBox, notesBox, actionsBox] = geometry;
      expect(titleBox && authorBox && coverBox && stateBox && notesBox && actionsBox).toBeTruthy();
      expect(Math.abs(titleBox!.x - authorBox!.x)).toBeLessThanOrEqual(1);
      expect(coverBox!.x + coverBox!.width).toBeLessThanOrEqual(titleBox!.x);
      expect(coverBox!.width).toBeCloseTo(52, 0);
      const menu = actions.locator('summary');
      const menuBox = (await menu.boundingBox())!;
      expect(menuBox.width).toBeGreaterThanOrEqual(44);
      expect(menuBox.height).toBeGreaterThanOrEqual(44);
      if (viewport.width <= 640) {
        expect(stateBox!.y).toBeGreaterThanOrEqual(authorBox!.y + authorBox!.height);
        expect(notesBox!.y).toBeGreaterThanOrEqual(stateBox!.y + stateBox!.height);
        expect(actionsBox!.y).toBeGreaterThanOrEqual(notesBox!.y);
      } else {
        expect(stateBox!.x).toBeGreaterThan(titleBox!.x + titleBox!.width - 1);
        expect(notesBox!.x).toBeGreaterThan(stateBox!.x);
        expect(actionsBox!.x).toBeGreaterThan(notesBox!.x);
        expect(Math.abs(stateBox!.y - titleBox!.y)).toBeLessThanOrEqual(24);
      }
    }
    await page.emulateMedia({ forcedColors: 'active' });
    const pill = page.locator('.library-book__membership .status-pill').first();
    await expect(pill).toBeVisible();
    expect(await pill.evaluate(element => getComputedStyle(element).borderTopStyle)).toBe('solid');
  });

  test('wraps long multilingual Book identity at compact width and 200% text size', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 375, height: 667 });
    await page.goto('/de/reading');
    const book = page.locator('.library-books .library-book').filter({ has: page.locator('.library-book__author') }).first();
    const title = book.locator('.bibliographic-title');
    const author = book.locator('.library-book__author');
    const longGreekTitle = 'Una storia straordinariamente lunga: Donaudampfschifffahrtselektrizitätenhauptbetriebswerkbauunterbeamtengesellschaft; Μια εξαιρετικά μακριά ελληνική βιβλιογραφική περιγραφή';
    const longGermanAuthor = 'Autorin mit einem außergewöhnlich langen deutschen Familiennamen';
    await title.evaluate((element, text) => { element.textContent = text; }, longGreekTitle);
    await author.evaluate((element, text) => { element.textContent = text; }, longGermanAuthor);
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });

    const dimensions = await page.evaluate(() => ({
      viewport: document.documentElement.clientWidth,
      document: document.documentElement.scrollWidth,
    }));
    expect(dimensions.document).toBeLessThanOrEqual(dimensions.viewport);
    await expect(title).toHaveText(longGreekTitle);
    await expect(author).toHaveText(longGermanAuthor);
    expect(await title.evaluate(element => element.scrollWidth)).toBeLessThanOrEqual(await title.evaluate(element => element.clientWidth));
    expect(await author.evaluate(element => element.scrollWidth)).toBeLessThanOrEqual(await author.evaluate(element => element.clientWidth));
    await expect(book.locator('summary', { hasText: 'More actions' })).toBeVisible();
  });

  test('browses and searches only the active study language', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const switcher = page.getByLabel('Study language');
    if (await switcher.inputValue() !== 'de') await switcher.selectOption('de');

    await expect(page.getByLabel('Search Reading')).toBeVisible();
    await expect(page.locator('#library-page-title')).toHaveText('Reading');
    await expect(page.locator('.library-language-context')).toHaveText('German collection');
    await expect(page.getByRole('navigation', { name: 'Languages' })).toHaveCount(0);
    await expect(page.getByText('All languages')).toHaveCount(0);
    await expect(page.locator('ul.library-books').first()).toBeVisible();
    await expect(page.locator('ul[role="grid"]')).toHaveCount(0);
    await expect(page.locator('.library-books .bibliographic-title', { hasText: 'Der lange Weg nach Hause' })).toBeVisible();
    await expect(page.locator('.library-books .bibliographic-title', { hasText: 'Empty chapter' })).toHaveCount(0);
    await expect(page.locator('#library-results')).not.toContainText('language:');
    await expect(page.locator('.library-books .library-book__membership').first()).toBeVisible();
    await expect(page.locator('.library-books button.library-book__journey-action')).toHaveCount(0);
    await page.getByLabel('Search Reading').fill('Der lange');
    await page.getByRole('button', { name: 'Search' }).click();
    await expect(page).toHaveURL(/q=Der(%20|\+)lange/);
    await expect(page.locator('#library-results')).toBeFocused();
    await page.goto('/de/reading');
    const firstBook = page.locator('.library-books .library-book').first();
    await firstBook.locator('summary', { hasText: 'More actions' }).click();
    await expect(firstBook.getByText('Set aside', { exact: true })).toHaveCount(0);

    await page.getByLabel('Search Reading').fill('Der lange');
    await page.getByRole('button', { name: 'Search' }).click();
    await expect(page.locator('#library-results .library-books').getByText('Der lange Weg nach Hause', { exact: true })).toBeVisible();
    await expect(page.locator('#primary-goal-section')).toBeVisible();

    await page.getByLabel('Search Reading').fill('no-local-book-matches-this-term');
    await page.getByRole('button', { name: 'Search' }).click();
    await expect(page.getByText(/No Books in German match/)).toBeVisible();
    await expect(page.getByRole('link', { name: 'Clear search' })).toBeVisible();

    await page.goto('/de/reading');
    await switcher.selectOption('it');
    await expect(page).toHaveURL('/it/reading');
    await expect(page.locator('#library-page-title')).toHaveText('Reading');
    await expect(page.locator('.library-language-context')).toHaveText('Italian collection');
    await expect(page.locator('.library-books .bibliographic-title', { hasText: 'Empty chapter' })).toBeVisible();
    await expect(page.locator('.library-books .bibliographic-title', { hasText: 'Der lange Weg nach Hause' })).toHaveCount(0);
    await switcher.selectOption('de');
  });

  test('Reading search keeps its native GET fallback and submits enhanced updates', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const form = page.getByRole('search');
    await expect(form).toHaveAttribute('method', 'get');
    await expect(form).toHaveAttribute('action', /\/reading/);
    await expect(form.locator('input[name="q"]')).toHaveAttribute('type', 'search');
    await page.getByLabel('Search Reading').fill('Der lange');
    await page.getByRole('button', { name: 'Search' }).click();
    await expect(page).toHaveURL(/q=Der(%20|\+)lange/);
    await expect(page.locator('#library-results .library-books')).toContainText('Der lange Weg nach Hause');
  });

  test('keeps the server-rendered list usable without JavaScript', async ({ browser, baseURL }) => {
    const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
    try {
      const page = await context.newPage();
      await signIn(page);
      await page.goto('/de/reading?q=Der%20lange');
      await expect(page.locator('ul.library-books')).toBeVisible();
      await expect(page.locator('.library-books .bibliographic-title', { hasText: 'Der lange Weg nach Hause' })).toBeVisible();
      await page.goto('/de/reading?q=Fehlgeschlagene');
      const book = page.locator('.library-books .library-book').filter({ hasText: 'Fehlgeschlagene Analyse' });
      await expect(book).toBeVisible();
      await book.locator('summary', { hasText: 'More actions' }).click();
      await expect(book.getByRole('button', { name: 'Remove from Reading', exact: true })).toBeVisible();
      await expect(book.getByText('Set aside', { exact: true })).toHaveCount(0);
      await expect(book.getByRole('button', { name: 'Confirm set aside' })).toHaveCount(0);
      await expect(page.getByRole('link', { name: /Set Aside/ })).toHaveCount(0);
      await expect(page.locator('.library-books .bibliographic-title', { hasText: 'Fehlgeschlagene Analyse' })).toBeVisible();
    } finally {
      await context.close();
    }
  });

  test('restores pushed Reading history from a full server response', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    await page.getByLabel('Search Reading').fill('Der lange');
    await page.getByRole('button', { name: 'Search' }).click();
    await expect(page).toHaveURL(/q=Der(%20|\+)lange/);

    const historyResponse = page.waitForResponse(response => {
      const url = new URL(response.url());
      return url.pathname === '/de/reading' && !url.searchParams.has('q');
    });
    await page.goBack();
    const response = await historyResponse;
    expect(await response.text()).toContain('<!doctype html>');
    await expect(page.locator('#library-results .library-books').getByText('Der lange Weg nach Hause', { exact: true })).toBeVisible();
  });

  test('navigates to a complete corrected page after enhanced browse redirects', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');

    for (const [requestPath, correctedPath] of [
      ['/reading?q=Der', '/de/reading?q=Der'],
      ['/de/reading?page=999', '/de/reading?page=999'],
    ]) {
      await page.goto('/de/reading');
      await page.evaluate(({ requestPath }) => {
        document.querySelector('[data-test-browse-correction]')?.remove();
        const link = document.createElement('a');
        link.href = requestPath;
        link.textContent = 'Test corrected browse navigation';
        link.setAttribute('data-test-browse-correction', '');
        link.setAttribute('data-reading-enhanced', '');
        link.setAttribute('hx-get', requestPath);
        link.setAttribute('hx-target', '#library-results');
        link.setAttribute('hx-swap', 'outerHTML');
        document.querySelector('#library-results')?.append(link);
      }, { requestPath });

      const navigation = page.waitForNavigation();
      await page.locator('[data-test-browse-correction]').click();
      const destination = await navigation;
      expect(destination?.status()).toBe(200);
      expect(await destination?.text()).toContain('<!doctype html>');
      await expect(page).toHaveURL(correctedPath);
      await expect(page.locator('#library-results')).toBeVisible();
      await expect(page.locator('#library-results .library-books').getByText('Der lange Weg nach Hause', { exact: true })).toBeVisible();
      if (correctedPath === '/de/reading?q=Der') {
        await page.goBack();
        await expect(page).toHaveURL('/de/reading');
        await page.goForward();
        await expect(page).toHaveURL(correctedPath);
        await expect(page.locator('#library-results .library-books').getByText('Der lange Weg nach Hause', { exact: true })).toBeVisible();
      }
    }
  });

  test('shows actionable errors from a failed Reading handler in the enhanced results region', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    await page.getByLabel('Search Reading').fill('fixture-handler-error');
    const failure = page.waitForResponse(response => new URL(response.url()).searchParams.get('q') === 'fixture-handler-error');
    await page.getByRole('button', { name: 'Search' }).click();
    const response = await failure;
    expect(response.status()).toBe(500);
    expect(await response.text()).toContain('Reading could not be loaded');
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    const alert = page.locator('#library-results [role="alert"]');
    await expect(alert).toContainText('Reading could not be loaded');
    expect(await alert.evaluate(node => getComputedStyle(node).color)).not.toBe(await alert.evaluate(node => getComputedStyle(node.parentElement!).color));
    await expect(page.locator('#library-results a', { hasText: 'Try again' })).toHaveAttribute('href', '/de/reading?q=fixture-handler-error');
  });

  test('keeps the current results when an enhancement request fails on the network', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const currentResults = page.locator('#library-results');
    await expect(currentResults.getByText('Der lange Weg nach Hause', { exact: true })).toBeVisible();
    await page.route('**/reading*', route => route.abort());
    await page.getByLabel('Search Reading').fill('network-error-check');
    const failedRequest = page.waitForEvent('requestfailed', request => new URL(request.url()).searchParams.get('q') === 'network-error-check');
    await page.getByRole('button', { name: 'Search' }).click();
    await failedRequest;
    await expect(currentResults.getByText('Der lange Weg nach Hause', { exact: true })).toBeVisible();
    await expect(page.locator('link[rel="stylesheet"][href="/static/app.css"]')).toHaveCount(1);
    const alert = page.locator('#library-recovery [role="alert"]');
    await expect(alert).toContainText('connection failed');
    expect(await alert.evaluate(node => getComputedStyle(node).color)).not.toBe(await alert.evaluate(node => getComputedStyle(node.parentElement!).color));
    await expect(page.locator('#library-recovery a', { hasText: 'Retry Reading request' })).toHaveAttribute('href', /network-error-check/);
  });

  test('ignores the retired needs-language and Inbox browse states', async ({ page }) => {
    await signIn(page);
    for (const retired of ['/reading?needs-language', '/reading?disposition=inbox']) {
      const response = await page.goto(retired);
      expect(response?.status(), retired).toBe(200);
    }

    await page.goto('/de/reading');
    await expect(page.locator('.library-filters')).toHaveCount(0);
    await expect(page.locator('aside.library-needs-language')).toHaveCount(0);
    await expect(page.locator('.library-section__heading').first()).toBeVisible();
  });
});

test.describe('Reading needs-action filter', () => {
  test('shows a status line on Books that need action and filters to them, kept in the address', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    await expect(page.locator('#book-row-fixture-failed [data-needs-action]')).toContainText('Analysis failed.');
    await expect(page.locator('#book-row-fixture-acquisition-failed [data-needs-action]')).toContainText('Acquisition failed.');
    await expect(page.locator('#book-row-fixture-book [data-needs-action]')).toHaveCount(0);

    await page.getByRole('link', { name: 'Show only Books that need action' }).click();
    await expect(page).toHaveURL(/needs=action/);
    await expect(page.locator('#book-row-fixture-failed')).toHaveCount(1);
    await expect(page.locator('#book-row-fixture-book')).toHaveCount(0);

    await page.reload();
    await expect(page).toHaveURL(/needs=action/);
    await expect(page.locator('#book-row-fixture-failed')).toHaveCount(1);
    await expect(page.locator('#book-row-fixture-book')).toHaveCount(0);

    await page.getByRole('link', { name: 'Show all Books' }).click();
    await expect(page).not.toHaveURL(/needs=action/);
    await expect(page.locator('#book-row-fixture-book')).toHaveCount(1);
  });
});
