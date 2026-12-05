import { expect, Page, signIn, test } from '../support/test';

// One Reading page across every study language, read against the six-Book
// reference of doc/design/reading-all-languages/mockups/reading-A6-6-books:
// the fixture server seeds one Italian hero, a German, an Ancient Greek and a
// Latin card, and two more Books for the summary row. The fixture store is
// file-scoped, so the tests share its one server.
test.describe.configure({ mode: 'serial' });

const viewports = [
  { width: 390, height: 844 },
  { width: 1280, height: 800 },
] as const;

const readingTitle = 'Nel mare ci sono i coccodrilli';

async function openReading(page: Page) {
  await signIn(page);
  await page.goto('/reading');
  await expect(page.getByRole('heading', { level: 1, name: 'Reading' })).toBeVisible();
}

async function expectNoOverflow(page: Page) {
  const sizes = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: document.documentElement.clientWidth }));
  expect(sizes.document).toBeLessThanOrEqual(sizes.viewport);
}

function boxes(page: Page, selector: string) {
  return page.locator(selector).evaluateAll(nodes => nodes.map(node => {
    const box = node.getBoundingClientRect();
    return { x: box.x, y: box.y, width: box.width, height: box.height };
  }));
}

test.describe('Reading across all study languages', () => {
  test('shows one hero, three Also reading cards and a two-Book summary at 390 and 1280 px', async ({ page }) => {
    await openReading(page);
    await expect(page.getByText('4 languages · 6 started', { exact: true })).toBeVisible();

    // The hero is the Italian Current reading with its identity, language,
    // Last read, comprehension and actions.
    const hero = page.getByRole('region', { name: readingTitle });
    await expect(hero.getByRole('heading', { level: 2 })).toHaveText(readingTitle);
    const heroCover = hero.locator('.current-hero__cover .book-cover-media__image');
    await expect(heroCover).toBeVisible();
    await expect(heroCover).toHaveAttribute('alt', '');
    await expect(hero.locator('.current-hero__cover > a')).toHaveAttribute('aria-hidden', 'true');
    const heroLabel = hero.locator('.book-language-label');
    await expect(heroLabel).toHaveText('Italian');
    await expect(heroLabel).toHaveAttribute('data-book-language', 'it');
    expect(await heroLabel.getAttribute('lang'), 'the English language name is not in the Book language').toBeNull();
    await expect(hero.locator('.current-hero__last-read')).toContainText('read');
    await expect(hero.locator('.current-hero__last-read time')).toHaveAttribute('datetime', /^\d{4}-\d{2}-\d{2}T/);
    await expect(hero.getByRole('img', { name: '37.0% Mature, 5.1% in study, 57.9% not yet studied' })).toBeVisible();
    await expect(hero.getByRole('link', { name: 'Book details' })).toHaveAttribute('href', '/books/fixture-reading-italian');
    await expect(hero.getByRole('button', { name: 'Boost', exact: true })).toHaveCount(0);
    await expect(hero.getByRole('region', { name: 'Reading position' })).toContainText('3%');

    // Exactly three cards, most recently read first, with a language label and
    // their identity in the Book's own language.
    const also = page.getByRole('region', { name: /^Also reading/ });
    await expect(also.getByRole('heading', { level: 2 })).toHaveText(/^Also reading · 3$/);
    const cards = also.locator('.also-reading-card');
    await expect(cards).toHaveCount(3);
    await expect(also.locator('.also-reading-card__title')).toHaveText(['Der ferne Spiegel', 'Ὀδύσσεια', 'Commentarii de bello Gallico']);
    for (const [index, [language, label]] of ([['de', 'German'], ['grc', 'Ancient Greek'], ['la', 'Latin']] as const).entries()) {
      const card = cards.nth(index);
      await expect(card.locator('.also-reading-card__title')).toHaveAttribute('lang', language);
      await expect(card.locator('.also-reading-card__author')).toHaveAttribute('lang', language);
      await expect(card.locator('.book-language-label')).toHaveText(label);
      await expect(card.locator('.also-reading-card__last-read')).toContainText('read');
      await expect(card.locator('.comprehension-bar')).toHaveAttribute('role', 'img');
      await expect(card.getByRole('link', { name: 'Book details' })).toBeVisible();
      await expect(card.getByRole('button', { name: 'Boost', exact: true })).toHaveCount(0);
      for (const action of await card.locator('.also-reading-card__actions :is(a, button)').all()) {
        expect((await action.boundingBox())!.height, await action.innerText()).toBeGreaterThanOrEqual(44);
      }
    }

    // The two remaining Started Books fold into one summary row, in Last read
    // order.
    const summary = page.getByRole('region', { name: 'More started books' });
    await expect(summary).toContainText('2 more started books');
    await expect(summary).toContainText('Κύρου Ἀνάβασις');
    await expect(summary).toContainText('Metamorphoses');
    const summaryText = await summary.locator('.started-summary__text').innerText();
    expect(summaryText.indexOf('Κύρου Ἀνάβασις')).toBeLessThan(summaryText.indexOf('Metamorphoses'));
    await expect(summary.getByRole('link', { name: 'Show in Your books' })).toHaveAttribute('href', '/reading#reading-started');

    // All six Books, named in English, are the language filter's options.
    const filter = page.getByRole('navigation', { name: 'Filter books by language' });
    await expect(filter.getByRole('link')).toHaveText(['All · 6', 'Ancient Greek · 2', 'German · 1', 'Italian · 1', 'Latin · 2']);
    await expect(filter.getByRole('link', { name: 'All · 6', exact: true })).toHaveAttribute('aria-current', 'page');
    for (const option of await filter.getByRole('link').all()) {
      expect((await option.boundingBox())!.height, await option.innerText()).toBeGreaterThanOrEqual(44);
    }

    // Heading levels: h1 for the page, h2 for the hero, Also reading and Your
    // books, h3 for each card title.
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Reading');
    await expect(hero.getByRole('heading', { level: 2 })).toHaveAttribute('id', 'current-reading-title');
    await expect(page.getByRole('heading', { level: 2, name: 'Your books' })).toBeVisible();
    await expect(also.getByRole('heading', { level: 3 })).toHaveCount(3);

    for (const viewport of viewports) {
      await page.setViewportSize(viewport);
      await expectNoOverflow(page);
      const [first, second, third] = await boxes(page, '#also-reading .also-reading-card');
      const [heroCoverBox] = await boxes(page, '.current-hero__cover');
      const [comprehension] = await boxes(page, '.current-hero__comprehension');
      const [summaryText] = await boxes(page, '.started-summary__text');
      const [summaryLink] = await boxes(page, '.started-summary__link');
      const [identity] = await boxes(page, '#book-row-fixture-reading-italian .library-book__identity-link');
      const [state] = await boxes(page, '#book-row-fixture-reading-italian .library-book__state');

      if (viewport.width < 768) {
        // One-column cards, the summary link under its text, and the rows'
        // state below their identity.
        expect(second.x).toBeCloseTo(first.x, 0);
        expect(second.y).toBeGreaterThan(first.y);
        expect(third.x).toBeCloseTo(first.x, 0);
        expect(third.y).toBeGreaterThan(second.y);
        expect(summaryLink.y).toBeGreaterThanOrEqual(summaryText.y + summaryText.height - 1);
        expect(state.y).toBeGreaterThanOrEqual(identity.y + identity.height - 1);
        // The comprehension and actions stack across the card's full width
        // below the cover and identity row.
        expect(comprehension.x).toBeLessThan(heroCoverBox.x + heroCoverBox.width);
        const tabBar = page.getByRole('navigation', { name: 'Primary navigation' }).locator('.site-header__navigation');
        expect(await tabBar.evaluate(node => getComputedStyle(node).position)).toBe('fixed');
      } else {
        // Cards share a row, the summary link follows its text, and the row's
        // state sits beside its identity.
        expect(second.x).toBeGreaterThan(first.x);
        expect(second.y).toBeCloseTo(first.y, 0);
        expect(summaryLink.x).toBeGreaterThan(summaryText.x);
        expect(state.x).toBeGreaterThan(identity.x);
        expect(comprehension.x).toBeGreaterThanOrEqual(heroCoverBox.x + heroCoverBox.width);
        const tabBar = page.getByRole('navigation', { name: 'Primary navigation' }).locator('.site-header__navigation');
        expect(await tabBar.evaluate(node => getComputedStyle(node).position)).not.toBe('fixed');
      }
    }
  });

  test('filters Your books by language and keeps the cross-language hero', async ({ page }) => {
    await openReading(page);
    const filter = page.getByRole('navigation', { name: 'Filter books by language' });
    await filter.getByRole('link', { name: 'German · 1' }).click();
    await expect(page).toHaveURL(/\/reading\?language=de$/);
    await expect(filter.getByRole('link', { name: 'German · 1' })).toHaveAttribute('aria-current', 'page');
    await expect(page.getByRole('region', { name: readingTitle })).toBeVisible();
    await expect(page.locator('#reading-started .library-book')).toHaveCount(1);
    await expect(page.locator('#book-row-fixture-reading-german')).toBeVisible();
  });
});
