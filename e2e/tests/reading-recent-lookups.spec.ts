import { renderedTextContrast } from '../support/contrast';
import { expect, signIn, test } from '../support/test';

// The fixture server gives the Current reading seven Lookups from a Device,
// newest first; the first is resolved to a word. Reading shows the five newest.
// Every project runs this, so each check holds in the light and the dark theme.

test.describe('Reading: Recent lookups', () => {
  test('lists the Current reading five newest Lookups with an All lookups link', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    const panel = page.getByRole('region', { name: 'Recent lookups' });
    await expect(panel.getByRole('heading', { name: 'Recent lookups', level: 2 })).toBeVisible();
    const cards = panel.locator('li[data-lookup]');
    await expect(cards).toHaveCount(5);

    // Resolved: the word links to its Concordance and its sentence marks the surface.
    const resolved = cards.first();
    const word = resolved.getByRole('link', { name: 'lang', exact: true });
    await expect(word).toHaveAttribute('href', /\/de\/corpus\/concordance\?.*term=lang/);
    await expect(resolved.locator('mark')).toHaveText('lang');
    await expect(resolved.locator('[data-lookup-resolved-word]')).toHaveAttribute('lang', 'de');

    // Unresolved: the looked-up text alone, no link, the selection marked in its context.
    const unresolved = cards.nth(1);
    await expect(unresolved.locator('[data-lookup-word]')).toHaveText('Nachschlag1');
    await expect(unresolved.getByRole('link')).toHaveCount(0);
    await expect(unresolved.locator('mark')).toHaveText('Nachschläge1');

    // Newest first, each with a local date.
    await expect(cards.last().locator('[data-lookup-word]')).toHaveText('Nachschlag4');
    await expect(panel.locator('time').first()).toHaveAttribute('datetime', /^\d{4}-\d\d-\d\dT/);
    await expect(panel.locator('time').first()).toHaveAttribute('title', /\d{4}/);

    // The sixth and seventh Lookups are not shown.
    await expect(panel).not.toContainText('Nachschlag5');

    const all = panel.getByRole('link', { name: 'All lookups' });
    await expect(all).toHaveAttribute('href', '/books/fixture-book#book-detail-lookups');
    await all.click();
    await expect(page).toHaveURL(/\/books\/fixture-book#book-detail-lookups$/);
    await expect(page.locator('#book-detail-lookups')).toBeVisible();
  });

  test('sits between the Started summary and Your books, readable and within the viewport', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    const panel = page.getByRole('region', { name: 'Recent lookups' });

    const order = await page.evaluate(() => {
      const top = (selector: string) => document.querySelector(selector)?.getBoundingClientRect().top ?? NaN;
      return [top('#primary-goal-section'), top('#reading-recent-lookups'), top('#reading-books-heading')];
    });
    expect(order[0]).toBeLessThan(order[1]);
    expect(order[1]).toBeLessThan(order[2]);

    expect(await panel.getByRole('heading', { name: 'Recent lookups' }).evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
    expect(await panel.getByRole('link', { name: 'All lookups' }).evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
    expect(await panel.locator('[data-lookup-context]').first().evaluate(renderedTextContrast)).toBeGreaterThanOrEqual(4.5);
    const box = await panel.getByRole('link', { name: 'All lookups' }).boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
});
