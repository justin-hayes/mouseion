import { activityPill, expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.includes('compact');

async function openActivity(page: Page, query = '') {
  await signIn(page);
  await page.goto(`/activity${query}`);
}

test.describe('Activity', () => {
  test('groups the Books by what they need: attention, in progress, done', async ({ page }) => {
    await openActivity(page);
    await expect(page.getByRole('heading', { name: 'Activity', level: 1 })).toBeVisible();
    const headings = await page.locator('.activity-section__heading').allInnerTexts();
    expect(headings.map(heading => heading.replace(/ · \d+$/, '').toLowerCase())).toEqual(['needs your attention', 'in progress', 'done']);

    const attention = page.getByRole('region', { name: /^Needs your attention · \d+$/ });
    const count = Number((await attention.locator('h2').innerText()).match(/(\d+)$/)![1]);
    await expect(attention.locator('article.activity-card')).toHaveCount(count);
    // The header pill and the section count the same Books.
    await expect(activityPill(page)).toHaveAccessibleName(`Background activity: ${count} books need attention`);

    const deadEnd = attention.locator('#activity-book-fixture-unusable-file');
    await expect(deadEnd.getByRole('heading', { name: 'Unbrauchbare Datei' })).toBeVisible();
    await expect(deadEnd.locator('.status-pill')).toHaveText('New file');
    await expect(deadEnd.locator('.activity-card__message')).toContainText("The pushed file isn't a usable EPUB");
    await expect(deadEnd.getByRole('link', { name: 'How to push again' })).toHaveAttribute('href', '/devices#calibre-plugin');
    await expect(deadEnd.getByRole('button', { name: 'Remove Unbrauchbare Datei from Reading' })).toBeVisible();
    await expect(deadEnd.getByRole('button', { name: /Retry/ })).toHaveCount(0);

    const progress = page.getByRole('region', { name: /^In progress · \d+$/ });
    await expect(progress.locator('#activity-book-fixture-running')).toBeVisible();
    await expect(progress.locator('#activity-book-fixture-not-analyzed').getByRole('button', { name: 'Start now' })).toBeVisible();

    const done = page.getByRole('region', { name: 'Done' });
    const ready = done.locator('#activity-book-fixture-book');
    await expect(ready.getByRole('link', { name: 'Der lange Weg nach Hause' })).toHaveAttribute('href', '/books/fixture-book');
    await expect(ready.locator('.activity-ready')).toHaveText('Ready to read');
    await expect(ready.locator('.activity-card__meta')).toContainText(/ready since today, \d\d:\d\d/);
    const timeline = ready.getByRole('list', { name: 'Timeline for Der lange Weg nach Hause' });
    await expect(timeline.locator('.activity-event')).toHaveCount(5);
    await expect(timeline.locator('.activity-event').last()).toContainText('succeeded on the 2nd try');
    const left = done.locator('#activity-book-fixture-left-reading');
    await expect(left).toContainText('no longer in Reading');
    await expect(left.getByRole('link', { name: 'Ausgelesener Roman' })).toHaveCount(0);
    await expect(left.locator('.activity-event', { hasText: 'Book file received' })).toContainText("From Justin's Library (Calibre)");
    await expect(ready).not.toContainText('(Calibre)');

    for (const action of await page.locator('.activity-card__actions :is(a, button)').all()) {
      const box = (await action.boundingBox())!;
      expect(box.height, await action.innerText()).toBeGreaterThanOrEqual(44);
    }
  });

  test('a Book without a cover image shows the generated cover, which fits its thumbnail', async ({ page }) => {
    await openActivity(page);
    const covers = page.locator('.activity-card__cover .generated-cover');
    await expect(covers.first()).toBeVisible();
    const count = await covers.count();
    for (let index = 0; index < count; index++) {
      const cover = covers.nth(index);
      const thumbnail = (await cover.locator('xpath=..').boundingBox())!;
      const box = (await cover.boundingBox())!;
      // The cover stays inside its thumbnail box, at the compact width too.
      expect(box.width).toBeLessThanOrEqual(thumbnail.width + 0.5);
      // Its text is clipped to the cover, never spilling out of it.
      const overflow = await cover.evaluate(element =>
        [element, ...Array.from(element.querySelectorAll<HTMLElement>('*'))].filter(node => node.scrollWidth > node.clientWidth + 1).map(node => node.className),
      );
      expect(overflow, 'overflowing generated cover parts').toEqual([]);
    }
  });

  test('Step progress shows the real percent and time elapsed, and no invented figures', async ({ page }) => {
    await openActivity(page);
    const running = page.locator('#activity-book-fixture-running');
    const steps = running.getByRole('list', { name: 'Preparation steps' }).locator('li');
    await expect(steps).toHaveCount(3);
    await expect(steps.nth(0)).toHaveAttribute('data-step-state', 'done');
    await expect(steps.nth(0).locator('.activity-step__detail')).toHaveText(/^Done · \d\d:\d\d$/);
    await expect(steps.nth(1)).toHaveAttribute('data-step-state', 'running');
    await expect(steps.nth(1).locator('.activity-step__detail')).toHaveText(/^35% · running · 1\d min$/);
    await expect(steps.nth(1).locator('.activity-step__fill')).toHaveAttribute('style', 'width:35%;');
    await expect(steps.nth(2).locator('.activity-step__detail')).toHaveText('Waiting');
    await expect(running.locator('.activity-card__typical')).toHaveText('Usually takes about 10 minutes');

    // A result being published reports no percent of its own.
    const publishing = page.locator('#activity-book-fixture-publication-pending');
    await expect(publishing.locator('.activity-step__fill')).toHaveCount(0);
    await expect(publishing.locator('[data-step-state="running"] .activity-step__detail')).not.toContainText('%');
    // A job running longer than usual keeps its steps on its attention card.
    const takingLong = page.locator('#activity-book-fixture-reanalysis-running');
    await expect(takingLong.locator('.status-pill')).toHaveText('Taking long');
    await expect(takingLong.locator('[data-step-state="running"] .activity-step__detail')).toHaveText(/^Running · 2\d min$/);
  });

  test('codes, stages and UTC are only behind Technical details', async ({ page }) => {
    await openActivity(page);
    const card = page.locator('#activity-book-fixture-unusable-file');
    const details = card.locator('details.activity-technical');
    await expect(details).not.toHaveAttribute('open', '');
    await expect(card.getByText('source_format_unknown')).toBeHidden();
    await expect(page.locator('main')).not.toContainText('UTC', { useInnerText: true });
    await details.locator('summary').click();
    const table = card.getByRole('region', { name: 'Jobs for Unbrauchbare Datei' });
    await expect(table).toBeVisible();
    await expect(table.getByRole('columnheader')).toHaveText(['Kind', 'Status', 'Stage', 'Code', 'Attempt', 'Created (UTC)', 'Finished (UTC)']);
    await expect(table.getByRole('row').nth(1)).toContainText('source_format_unknown');
    const summary = details.locator('summary');
    expect((await summary.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  });

  test('Done keeps the last seven days and offers the rest', async ({ page }) => {
    await openActivity(page);
    const done = page.getByRole('region', { name: 'Done' });
    const window = done.getByRole('navigation', { name: 'Show finished Books' });
    await expect(window.getByRole('link', { name: 'Last 7 days' })).toHaveAttribute('aria-current', 'page');
    await expect(done.locator('#activity-book-fixture-stale')).toHaveCount(0);
    await done.getByRole('link', { name: 'Show 1 older Book' }).click();
    await expect(page).toHaveURL(/\/activity\?done=all#activity-done$/);
    await expect(window.getByRole('link', { name: 'All' })).toHaveAttribute('aria-current', 'page');
    await expect(page.locator('#activity-book-fixture-stale')).toBeVisible();
  });

  test('the former Jobs addresses land on Activity', async ({ page }) => {
    await signIn(page);
    await page.goto('/jobs');
    await expect(page).toHaveURL(/\/activity$/);
    await page.goto('/jobs/59');
    await expect(page).toHaveURL(/\/activity\?done=all#activity-book-fixture-running$/);
    await expect(page.locator('#activity-book-fixture-running')).toBeVisible();
    await page.goto('/jobs/42/status');
    await expect(page).toHaveURL(/\/activity\?done=all#activity-book-fixture-book$/);

    const account = page.locator('details.site-header__account');
    await account.locator('summary').click();
    await expect(account.getByRole('link', { name: 'Activity' })).toHaveAttribute('href', '/activity');

    // A job page opened before Activity replaced it keeps polling its status
    // fragment; htmx follows the redirect header instead of swapping a page in.
    await page.goto('/de/corpus');
    await page.evaluate(() => {
      const poll = document.createElement('div');
      poll.setAttribute('hx-get', '/jobs/42/status');
      poll.setAttribute('hx-trigger', 'load');
      poll.setAttribute('hx-swap', 'outerHTML');
      document.body.append(poll);
      (window as unknown as { htmx: { process: (element: Element) => void } }).htmx.process(poll);
    });
    await expect(page).toHaveURL(/\/activity\?done=all#activity-book-fixture-book$/);
  });

  test('text and controls keep their contrast in both themes', async ({ page }) => {
    await openActivity(page);
    const samples = [
      page.locator('.activity-section--attention .activity-section__heading'),
      page.locator('.activity-section--progress .activity-section__heading'),
      page.locator('#activity-book-fixture-running .activity-card__meta').first(),
      page.locator('#activity-book-fixture-publication-pending [data-step-state="done"] .activity-step__label').first(),
      page.locator('#activity-book-fixture-publication-pending [data-step-state="running"] .activity-step__label'),
      page.locator('#activity-book-fixture-not-analyzed [data-step-state="waiting"] .activity-step__detail').first(),
      page.locator('#activity-book-fixture-book .activity-ready'),
      page.locator('#activity-book-fixture-book .activity-event__when').first(),
      page.locator('#activity-book-fixture-book .activity-technical > summary'),
      page.locator('#activity-book-fixture-unusable-file .activity-card__message'),
    ];
    for (const sample of samples) {
      expect(await contrast(sample), await sample.innerText()).toBeGreaterThanOrEqual(4.5);
    }
  });

  test('compact screens show one column with paired actions', async ({ page }) => {
    test.skip(!isCompact(), 'the compact layout');
    await openActivity(page);
    const sizes = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: window.innerWidth }));
    expect(sizes.document).toBeLessThanOrEqual(sizes.viewport);

    const deadEnd = page.locator('#activity-book-fixture-unusable-file');
    const push = (await deadEnd.getByRole('link', { name: 'How to push again' }).boundingBox())!;
    const remove = (await deadEnd.getByRole('button', { name: 'Remove Unbrauchbare Datei from Reading' }).boundingBox())!;
    expect(Math.abs(push.y - remove.y)).toBeLessThan(2);
    expect(Math.abs(push.width - remove.width)).toBeLessThan(2);
    const card = (await deadEnd.boundingBox())!;
    expect(push.width + remove.width).toBeGreaterThan(card.width * 0.7);

    const cards = page.locator('article.activity-card');
    const first = (await cards.nth(0).boundingBox())!;
    const second = (await cards.nth(1).boundingBox())!;
    expect(second.y).toBeGreaterThan(first.y + first.height - 1);
    const steps = page.locator('#activity-book-fixture-running [data-step-state]');
    const a = (await steps.nth(0).boundingBox())!;
    const c = (await steps.nth(2).boundingBox())!;
    expect(Math.abs(a.y - c.y)).toBeLessThan(2);
  });

  // Last: it finishes the running fixture Book, which the earlier tests read.
  test('a Book that finishes while a page is open gets a polite ready notice', async ({ page }) => {
    // The pill polls every five seconds, so the test waits for one poll.
    test.setTimeout(30_000);
    await signIn(page);
    await page.goto('/de/corpus');
    const notices = page.locator('#book-ready-notices');
    await expect(notices).toHaveAttribute('role', 'status');
    await expect(notices).toHaveAttribute('aria-live', 'polite');
    await expect(notices.locator('.ready-notice')).toHaveCount(0);
    await expect(page.locator('#site-header-activity')).toHaveAttribute('hx-get', '/shell/activity?preparing=fixture-running');

    const finished = await page.request.post('/fixture/finish-preparation', { form: { book_id: 'fixture-running' } });
    expect(finished.status()).toBe(204);

    const notice = notices.locator('.ready-notice');
    await expect(notice).toHaveCount(1, { timeout: 12_000 });
    await expect(notice.locator('.ready-notice__text')).toHaveText('Analyse läuft is ready to read · View');
    await expect(notice.getByRole('link', { name: 'View Analyse läuft' })).toHaveAttribute('href', '/books/fixture-running');
    expect(await contrast(notice.locator('.ready-notice__text'))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(notice.getByRole('link', { name: 'View Analyse läuft' }))).toBeGreaterThanOrEqual(4.5);
    const box = (await notice.boundingBox())!;
    const viewport = page.viewportSize()!;
    expect(box.x).toBeLessThan(viewport.width / 2);
    // Bottom left, and on compact screens just above the tab bar.
    const tabs = page.locator('.site-header__navigation');
    const floor = (await tabs.evaluate(node => getComputedStyle(node).position)) === 'fixed'
      ? (await tabs.boundingBox())!.y
      : viewport.height;
    expect(box.y + box.height).toBeLessThanOrEqual(floor);
    expect(box.y + box.height).toBeGreaterThan(floor - 48);
    const dismiss = notice.getByRole('button', { name: 'Dismiss' });
    expect((await dismiss.boundingBox())!.height).toBeGreaterThanOrEqual(44);

    // The poll stopped: nothing is preparing any more.
    await expect(page.locator('#site-header-activity')).not.toHaveAttribute('hx-get', /.*/);
    await dismiss.click();
    await expect(notice).toHaveCount(0);

    // A page load never repeats it.
    await page.reload();
    await expect(page.locator('#book-ready-notices .ready-notice')).toHaveCount(0);
    await page.goto('/activity');
    await expect(page.locator('#activity-done #activity-book-fixture-running')).toBeVisible();
  });
});
