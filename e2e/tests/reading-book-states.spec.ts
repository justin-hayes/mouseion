import { activityPill, expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.includes('compact');

async function openGermanReading(page: Page, query = '') {
  await signIn(page);
  await page.goto(`/reading${query}`);
}

// segmentCount reads the number a filter segment shows, such as 9 in
// "Needs action · 9".
async function segmentCount(segment: Locator): Promise<number> {
  const match = (await segment.innerText()).match(/· (\d+)$/);
  expect(match, 'the segment shows a count').not.toBeNull();
  return Number(match![1]);
}

test.describe('Book states on Reading', () => {
  test('lists every Book that needs action above the list, each with its one main action', async ({ page }) => {
    await openGermanReading(page);
    const attention = page.getByRole('region', { name: 'Needs your attention' });
    await expect(attention).toBeVisible();
    const rows = attention.locator('.attention-row');
    const filter = page.getByRole('navigation', { name: 'Filter books' });
    const needsAction = await segmentCount(filter.getByRole('link', { name: /^Needs action/ }));
    await expect(rows).toHaveCount(needsAction);
    await expect(attention.locator('.reading-attention__summary')).toHaveText(/\d+ to retry · \d+ may be stuck · 1 needs a new file · \d+ stopped/);

    // A Book that needs action is listed above, never again in the list.
    await expect(page.locator('#library-results #book-row-fixture-failed')).toHaveCount(0);

    const failed = attention.locator('#book-row-fixture-failed');
    await expect(failed.locator('.status-pill')).toHaveText('Failed');
    await expect(failed.locator('.attention-row__state')).toHaveText('· analysis failed');
    await expect(failed.getByRole('button', { name: 'Retry analysis' })).toBeVisible();
    await expect(failed.getByRole('link', { name: 'Details for Fehlgeschlagene Analyse' })).toHaveAttribute('href', '/books/fixture-failed');

    const deadEnd = attention.locator('#book-row-fixture-unusable-file');
    await expect(deadEnd.locator('.status-pill')).toHaveText('New file');
    await expect(deadEnd.locator('.attention-row__message')).toContainText("The pushed file isn't a usable EPUB");
    await expect(deadEnd.getByRole('link', { name: 'How to push again' })).toHaveAttribute('href', '/devices#calibre-plugin');
    await expect(deadEnd.getByRole('button', { name: 'Remove Unbrauchbare Datei from Reading' })).toBeVisible();
    await expect(deadEnd.getByRole('button', { name: /Retry/ })).toHaveCount(0);

    const takingLong = attention.locator('#book-row-fixture-reanalysis-running');
    await expect(takingLong.locator('.status-pill')).toHaveText('Taking long');
    await expect(takingLong.locator('.attention-row__message')).toContainText('Taking longer than usual · Usually takes about 10 minutes.');
    await expect(takingLong.getByRole('button')).toHaveCount(0);

    const stopped = attention.locator('#book-row-fixture-cancelled');
    await expect(stopped.getByRole('button', { name: 'Start again' })).toBeVisible();

    for (const action of await attention.locator('.attention-row__actions :is(a, button)').all()) {
      const box = (await action.boundingBox())!;
      expect(box.height, await action.innerText()).toBeGreaterThanOrEqual(44);
    }
  });

  test('groups the remaining Books by state, Preparing first', async ({ page }) => {
    await openGermanReading(page);
    const preparing = page.locator('#reading-preparing');
    await expect(preparing.locator('.library-section__heading')).toContainText('Preparing');
    await expect(preparing.locator('#book-row-fixture-running .status-pill')).toHaveText('Analysing text');
    await expect(preparing.locator('#book-row-fixture-running .library-book__evidence')).toHaveText(/^Analysis running for \d+ min\.$/);
    await expect(preparing.locator('#book-row-fixture-running [data-preparation-progress]')).toHaveText(/^Step 2 of 3( · \d+%)? · (under a minute|\d+ min)$/);
    await expect(preparing.locator('#book-row-fixture-not-analyzed .status-pill')).toHaveText('Waiting to start');
    await expect(preparing.locator('#book-row-fixture-not-analyzed').getByRole('button', { name: 'Start now' })).toBeVisible();
    const headings = await page.locator('#library-results .library-section__heading').allInnerTexts();
    expect(headings[0]).toMatch(/^Preparing/);

    const notice = page.getByRole('region', { name: 'Updates' });
    await expect(notice).toContainText('a new analysis for Veraltete Analyse. Your progress is kept.');
    await expect(notice.getByRole('link', { name: 'Review updates' })).toHaveAttribute('href', /#book-row-/);
  });

  test('the segmented filter keeps its choice in the address', async ({ page }) => {
    await openGermanReading(page);
    const filter = page.getByRole('navigation', { name: 'Filter books' });
    await expect(filter.getByRole('link', { name: 'All', exact: true })).toHaveAttribute('aria-current', 'page');
    const preparingCount = await segmentCount(filter.getByRole('link', { name: /^Preparing/ }));
    const needsCount = await segmentCount(filter.getByRole('link', { name: /^Needs action/ }));

    await page.getByRole('link', { name: 'Show only these' }).click();
    await expect(page).toHaveURL(/\/reading\?filter=needs-action$/);
    await expect(filter.getByRole('link', { name: /^Needs action/ })).toHaveAttribute('aria-current', 'page');
    await expect(page.locator('#library-results .library-book')).toHaveCount(0);
    await expect(page.locator('#library-results')).toContainText(`Needs action · ${needsCount} (listed above)`);
    await expect(page.getByRole('link', { name: 'Show only these' })).toHaveCount(0);

    await filter.getByRole('link', { name: /^Preparing/ }).click();
    await expect(page).toHaveURL(/filter=preparing/);
    await expect(page.locator('#library-results .library-book')).toHaveCount(preparingCount);
    await expect(page.locator('#library-results .library-section')).toHaveCount(1);
    await expect(page.locator('.attention-row')).toHaveCount(needsCount);
    await page.reload();
    await expect(filter.getByRole('link', { name: /^Preparing/ })).toHaveAttribute('aria-current', 'page');

    await filter.getByRole('link', { name: 'All', exact: true }).click();
    await expect(page).toHaveURL(/\/reading$/);
    await expect(page.locator('#reading-started')).toBeVisible();

    // An enhanced search swaps the filter too, so its links carry the search.
    await page.getByLabel('Search Reading').fill('Noch');
    await page.getByRole('button', { name: 'Search', exact: true }).click();
    await expect(page).toHaveURL(/q=Noch/);
    await expect(filter.getByRole('link', { name: /^Preparing/ })).toHaveAttribute('href', '/reading?filter=preparing&q=Noch');

    for (const segment of await filter.getByRole('link').all()) {
      const box = (await segment.boundingBox())!;
      expect(box.height).toBeGreaterThanOrEqual(44);
    }
  });

  test('the filter works without JavaScript and the retired address still opens it', async ({ browser, baseURL }) => {
    const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
    const page = await context.newPage();
    try {
      await openGermanReading(page, '?needs=action');
      await expect(page).toHaveURL(/\/reading\?filter=needs-action$/);
      const filter = page.getByRole('navigation', { name: 'Filter books' });
      await expect(filter.getByRole('link', { name: /^Needs action/ })).toHaveAttribute('aria-current', 'page');
      await filter.getByRole('link', { name: /^Preparing/ }).click();
      await expect(page).toHaveURL(/filter=preparing/);
      await expect(page.locator('#reading-preparing')).toBeVisible();
      await expect(page.locator('#reading-started')).toHaveCount(0);

      await page.getByLabel('Search Reading').fill('Noch');
      await page.getByRole('button', { name: 'Search', exact: true }).click();
      await expect(page).toHaveURL(/filter=preparing&q=Noch/);
      await expect(page.locator('#library-results .library-book')).toHaveCount(1);
      await expect(page.locator('#book-row-fixture-not-analyzed')).toBeVisible();
    } finally {
      await context.close();
    }
  });

  test('the header says how many Books need attention and links to Activity', async ({ page }) => {
    await openGermanReading(page);
    // Both forms of the pill are in the page: the summary of the popover on
    // wide screens, the plain link below 768px.
    const link = page.locator('#site-header-activity a.activity-pill');
    await expect(link).toHaveAttribute('href', '/activity');
    const label = (await link.getAttribute('aria-label'))!;
    expect(label).toMatch(/^Background activity: \d+ books? needs? attention$/);
    const pill = activityPill(page);
    await expect(pill).toBeVisible();
    await expect(pill).toHaveAccessibleName(label);
    const total = Number(label.match(/(\d+) book/)![1]);
    // The header counts every language; Reading lists the German Books.
    expect(total).toBeGreaterThanOrEqual(await page.locator('.attention-row').count());
    if (isCompact()) {
      await expect(pill.locator('.activity-pill__count')).toHaveText(String(total));
      await expect(pill.locator('.activity-pill__text')).toBeHidden();
    } else {
      await expect(pill.locator('.activity-pill__text')).toHaveText(`${total} books need attention`);
    }
    const box = (await pill.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(44);

    await page.goto('/de/corpus');
    await expect(activityPill(page)).toHaveAccessibleName(label);
  });

  test('the attention block, notice, filter and header pill meet contrast in the dark theme', async ({ page }) => {
    await openGermanReading(page);
    await page.locator('html').evaluate(node => node.setAttribute('data-theme', 'dark'));
    const attention = page.getByRole('region', { name: 'Needs your attention' });
    const texts = [
      attention.getByRole('heading', { name: 'Needs your attention' }),
      attention.locator('.reading-attention__summary'),
      attention.locator('#book-row-fixture-failed .attention-row__title'),
      attention.locator('#book-row-fixture-failed .attention-row__state'),
      attention.locator('#book-row-fixture-failed .attention-row__message'),
      attention.locator('#book-row-fixture-failed .status-pill'),
      attention.locator('#book-row-fixture-reanalysis-running .status-pill'),
      attention.locator('#book-row-fixture-unusable-file .status-pill'),
      attention.locator('#book-row-fixture-cancelled .attention-row__quiet'),
      attention.locator('#book-row-fixture-failed .attention-row__quiet'),
      page.locator('.reading-notice__text'),
      page.locator('.reading-notice__link'),
      page.locator('#reading-preparing .status-pill').first(),
      ...(await page.locator('.segmented__option').all()),
      activityPill(page).locator(isCompact() ? '.activity-pill__count' : '.activity-pill__text'),
    ];
    for (const text of texts) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }
  });
});
