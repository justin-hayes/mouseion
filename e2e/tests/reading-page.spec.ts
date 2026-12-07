import { expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Reading page: the Current reading hero with its Comprehension
// bar, one card per Reading section with a Status pill on every row, and each
// row's actions in a native menu. Every project runs it, so each check holds in
// the light and the dark theme, compact and wide.

async function openGermanReading(page: Page) {
  await signIn(page);
  await page.goto('/reading');
  await expect(page.getByRole('link', { name: 'Reading', exact: true })).toHaveAttribute('aria-current', 'page');
}

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
}

test.describe('the Reading page', () => {
  test('names each section in a card header and marks each Book with its Reading status', async ({ page }) => {
    await openGermanReading(page);
    for (const [section, label, row, tone] of [
      ['reading-started', 'Started', 'fixture-route-match', 'blue'],
      ['reading-on-hold', 'On hold', 'fixture-route-differs', 'neutral'],
      ['reading-read', 'Read', 'fixture-read-history', 'green'],
    ] as const) {
      const heading = page.locator(`#${section}-heading`);
      await expect(heading).toHaveText(new RegExp(`^${label} · \\d+$`));
      const pill = page.locator(`#${section} #book-row-${row} .status-pill`);
      await expect(pill).toHaveText(label);
      await expect(pill).toHaveClass(new RegExp(`status-pill--${tone}`));
      expect(await contrast(pill), `${label} pill`).toBeGreaterThanOrEqual(4.5);
    }
    await expect(page.locator('#reading-to-read .status-pill').first()).toHaveText('To Read');
    await expect(page.locator('#library-results')).not.toContainText('Paused');
    const card = page.locator('#reading-started');
    expect(await card.evaluate(node => getComputedStyle(node).borderTopLeftRadius)).toBe('16px');
    await expectNoPageOverflow(page);
  });

  test('shows no Recent lookups panel, which lives on Book detail', async ({ page }) => {
    await openGermanReading(page);
    await expect(page.locator('.current-hero')).toBeVisible();
    await expect(page.locator('#reading-recent-lookups')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Recent lookups' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'All lookups' })).toHaveCount(0);
  });

  test('shows the hero Comprehension bar in the theme colours with readable figures', async ({ page }) => {
    await openGermanReading(page);
    const hero = page.getByRole('region', { name: 'Der lange Weg nach Hause' });
    const bar = hero.getByRole('img', { name: '97.4% Mature, 0.0% in study, 2.6% not yet studied' });
    await expect(bar).toBeVisible();
    const tokens = await page.evaluate(() => {
      const resolve = (token: string) => {
        const probe = document.createElement('span');
        probe.style.backgroundColor = `var(${token})`;
        document.body.append(probe);
        const value = getComputedStyle(probe).backgroundColor;
        probe.remove();
        return value;
      };
      return { mature: resolve('--mature'), study: resolve('--in-study'), track: resolve('--track') };
    });
    const colours = await bar.locator('span').evaluateAll(nodes => nodes.map(node => getComputedStyle(node).backgroundColor));
    expect(colours).toEqual([tokens.mature, tokens.study]);
    expect(await bar.evaluate(node => getComputedStyle(node).backgroundColor)).toBe(tokens.track);
    expect(await bar.evaluate(node => node.getBoundingClientRect().height)).toBeCloseTo(12, 0);
    for (const figure of ['[data-comprehension-mature]', '[data-comprehension-in-study]', '[data-comprehension-gap]']) {
      expect(await contrast(hero.locator(figure)), figure).toBeGreaterThanOrEqual(4.5);
    }
    const open = hero.getByRole('link', { name: 'Book details' });
    const box = (await open.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(46);
    expect(await open.evaluate(node => getComputedStyle(node).borderTopLeftRadius)).toBe('10px');
  });

  test('shows row coverage as figures, and no figures or bar for a Book without coverage', async ({ page }) => {
    await openGermanReading(page);
    const analysed = page.locator('#book-row-fixture-book');
    await expect(analysed.locator('.library-book__coverage')).toHaveText('97.4% Mature · 0.0% in study');
    for (const figure of ['.library-book__mature', '.library-book__in-study']) {
      expect(await contrast(analysed.locator(figure)), figure).toBeGreaterThanOrEqual(4.5);
    }
    const withoutCoverage = page.locator('#book-row-fixture-route-differs');
    await expect(withoutCoverage).toContainText('Coverage updating.');
    await expect(withoutCoverage.locator('.library-book__coverage, .comprehension-bar')).toHaveCount(0);
    await expect(page.locator('.library-books .comprehension-bar')).toHaveCount(0);
  });

  test('opens More actions as a native menu that Escape and a click elsewhere close', async ({ page }) => {
    await openGermanReading(page);
    const row = page.locator('#book-row-fixture-route-match');
    const menu = row.locator('details.row-menu');
    const trigger = menu.locator('summary');
    await expect(trigger).toHaveText('More actions for Route match: familiar German');
    const box = (await trigger.boundingBox())!;
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);

    await trigger.focus();
    await page.keyboard.press('Enter');
    await expect(menu).toHaveAttribute('open', '');
    const remove = row.getByRole('button', { name: 'Remove from Reading', exact: true });
    await expect(remove).toBeVisible();
    const removeStyle = await remove.evaluate(node => ({ background: getComputedStyle(node).backgroundColor, color: getComputedStyle(node).color }));
    expect(removeStyle.background, 'a destructive action is red text, not a red fill').toBe('rgba(0, 0, 0, 0)');
    expect(await contrast(remove)).toBeGreaterThanOrEqual(4.5);
    const panel = (await row.locator('.row-menu__panel').boundingBox())!;
    const viewport = page.viewportSize()!;
    expect(panel.x).toBeGreaterThanOrEqual(0);
    expect(panel.x + panel.width).toBeLessThanOrEqual(viewport.width);

    await page.keyboard.press('Escape');
    await expect(menu).not.toHaveAttribute('open', '');
    await expect(trigger).toBeFocused();

    await trigger.click();
    await expect(menu).toHaveAttribute('open', '');
    await page.locator('#library-page-title').click();
    await expect(menu).not.toHaveAttribute('open', '');
  });

  test('shows no Reading time panel, since Book detail is its home', async ({ page }) => {
    await openGermanReading(page);
    await expect(page.locator('.current-hero')).toBeVisible();
    await expect(page.locator('#reading-time')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Reading time' })).toHaveCount(0);
    await expect(page.locator('.reading-time__bar')).toHaveCount(0);
  });

  test('restores the full-width hero and shows no Study today panel or Today aside', async ({ page }) => {
    await openGermanReading(page);
    await expect(page.locator('.current-hero')).toBeVisible();

    const heroWidthMatchesContent = async () => {
      const widths = await page.evaluate(() => {
        const main = document.querySelector<HTMLElement>('#main-content')!;
        const style = getComputedStyle(main);
        const content = main.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
        const hero = document.querySelector<HTMLElement>('.current-hero')!;
        return { hero: hero.getBoundingClientRect().width, content };
      });
      expect(widths.hero).toBeCloseTo(widths.content, 0);
    };
    await heroWidthMatchesContent();

    await expect(page.locator('#study-today')).toHaveCount(0);
    await expect(page.getByRole('heading', { name: 'Study today' })).toHaveCount(0);
    await expect(page.getByRole('complementary', { name: 'Today' })).toHaveCount(0);

    await expectNoPageOverflow(page);
    await page.setViewportSize({ width: 320, height: 812 });
    await heroWidthMatchesContent();
    await expectNoPageOverflow(page);
  });
});
