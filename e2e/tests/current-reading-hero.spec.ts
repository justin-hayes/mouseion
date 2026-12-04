import { expectNoPositionForm } from '../support/reading';
import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

async function expectNoOverflow(page: Page) {
  const sizes = await page.evaluate(() => ({ document: document.documentElement.scrollWidth, viewport: window.innerWidth }));
  expect(sizes.document).toBeLessThanOrEqual(sizes.viewport + 1);
}

// The fixture store is file-scoped, so the states run in order.
test.describe.configure({ mode: 'serial' });

test.describe('the Current reading hero', () => {
  for (const colorScheme of ['light', 'dark'] as const) {
    test(`shows the Comprehension bar and its figures compact and wide, ${colorScheme}`, async ({ page }) => {
      await page.emulateMedia({ colorScheme });
      await signIn(page);
      await page.goto('/de/reading');
      const hero = page.getByRole('region', { name: 'Der lange Weg nach Hause' });
      const mature = hero.locator('[data-comprehension-mature]');
      const inStudy = hero.locator('[data-comprehension-in-study]');
      const bar = hero.getByRole('img', { name: '37.0% Mature, 5.1% in study, 57.9% not yet studied' });

      for (const viewport of [{ width: 390, height: 844 }, { width: 1280, height: 800 }]) {
        await page.setViewportSize(viewport);
        await expect(mature).toHaveText('37.0%');
        await expect(inStudy).toHaveText('5.1%');
        await expect(hero.getByText('How much of this book you can read', { exact: true })).toBeVisible();
        await expect(hero.getByText('123,456 word occurrences', { exact: true })).toBeVisible();
        await expect(hero.locator('[data-comprehension-gap]')).toHaveText('71,606 words');
        await expect(bar).toBeVisible();
        const widths = await bar.locator('span').evaluateAll((nodes) => nodes.map((node) => node.getBoundingClientRect().width));
        const total = await bar.evaluate((node) => node.getBoundingClientRect().width);
        expect(widths[0] / total).toBeCloseTo(0.37, 2);
        expect(widths[1] / total).toBeCloseTo(0.051, 2);
        const colours = await bar.locator('span').evaluateAll((nodes) => nodes.map((node) => getComputedStyle(node).backgroundColor));
        const track = await bar.evaluate((node) => getComputedStyle(node).backgroundColor);
        expect(new Set([...colours, track]).size, `Mature, study and track colours differ (${colorScheme})`).toBe(3);
        await expectNoOverflow(page);
      }
    });
  }

  test('keeps the cover, title, both figures and every action on the first screen at 390px', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 390, height: 844 });
    for (const colorScheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme });
      await page.goto('/de/reading');
      const hero = page.getByRole('region', { name: 'Der lange Weg nach Hause' });
      const parts = {
        cover: hero.locator('.current-hero__cover'),
        title: hero.getByRole('heading', { level: 2 }),
        mature: hero.locator('[data-comprehension-mature]'),
        inStudy: hero.locator('[data-comprehension-in-study]'),
        open: hero.getByRole('link', { name: 'Book details' }),
      };
      await expect(hero.getByText('Mark reading finished', { exact: true })).toHaveCount(0);
      await expect(hero.getByText('End current reading', { exact: true })).toHaveCount(0);
      for (const [name, locator] of Object.entries(parts)) {
        await expect(locator, `${name} (${colorScheme})`).toBeVisible();
        const box = (await locator.boundingBox())!;
        expect(box.y, `${name} starts on the first screen (${colorScheme})`).toBeGreaterThanOrEqual(0);
        expect(box.y + box.height, `${name} ends on the first screen (${colorScheme})`).toBeLessThanOrEqual(844);
      }
      const cover = (await hero.locator('.book-cover-media').boundingBox())!;
      const title = (await parts.title.boundingBox())!;
      expect(cover.width, `compact cover width (${colorScheme})`).toBeCloseTo(6.5 * 16, 0);
      expect(title.x, `title beside the cover (${colorScheme})`).toBeGreaterThanOrEqual(cover.x + cover.width);
      await expectNoOverflow(page);
    }
  });

  test('boosts the Current reading, returns to Reading and shows its progress compact and wide', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const hero = page.getByRole('region', { name: 'Der lange Weg nach Hause' });
    await expect(hero.locator('[data-current-reading-boost]')).toHaveCount(0);

    await hero.getByRole('button', { name: 'Boost', exact: true }).click();
    await expect(page).toHaveURL(/\/de\/reading\?message=/);
    await expect(page.getByText(/Boosted \d+ words?\./)).toBeVisible();
    await expect(hero.locator('[data-current-reading-boost]')).toHaveCount(1);
    await expect(hero.locator('[data-current-reading-boost]')).toHaveText(/^Boost: 0 of \d+$/);

    for (const viewport of [{ width: 390, height: 844 }, { width: 1280, height: 800 }]) {
      await page.setViewportSize(viewport);
      await expect(hero.getByRole('button', { name: 'Boost', exact: true })).toBeVisible();
      await expect(hero.locator('[data-current-reading-boost]')).toBeVisible();
      await expectNoOverflow(page);
    }

    await hero.getByRole('button', { name: 'Boost', exact: true }).click();
    await expect(page).toHaveURL(/\/de\/reading\?error=/);
    await expect(page.getByText('Every word of this Book is already in study.')).toBeVisible();
    await expect(hero.locator('[data-current-reading-boost]')).toHaveCount(1);
  });

  test('shows no position yet and no position form, compact and wide', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const position = () => page.getByRole('region', { name: 'Der lange Weg nach Hause' }).getByRole('region', { name: 'Reading position' });
    await expect(position()).toContainText('No position yet');

    for (const viewport of [{ width: 390, height: 844 }, { width: 1280, height: 800 }]) {
      await page.setViewportSize(viewport);
      await expectNoPositionForm(position());
      await expectNoOverflow(page);
    }
    await expect(page.locator('.current-hero')).toHaveCount(1);
  });

  test('keeps its shape with the title plate when a section row has no cover', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const row = page.locator('.library-books .library-book').filter({ hasText: 'Route tie A' });
    await expect(row.locator('.book-cover-media__placeholder')).toBeVisible();
    await expect(row.locator('.book-cover-media__image')).toHaveCount(0);
    await expect(row.getByRole('link', { name: 'Route tie A' })).toBeVisible();
  });

  test('reads Unavailable, not zero, when a Book has no statistics', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const row = page.locator('.library-books .library-book').filter({ hasText: 'Route differs: new German' });
    await expect(row).toContainText('Coverage updating.');
    await expect(row).not.toContainText('0.0%');
    await expect(row.locator('[data-coverage], .comprehension-bar')).toHaveCount(0);
  });

  test('shows a Classical Work once, as To Read, with its Work title and original title', async ({ page }) => {
    await signIn(page);
    await page.goto('/grc/reading');
    const row = page.locator('.library-books .library-book').filter({ hasText: 'Iliad' }).first();
    await expect(row).toBeVisible();
    await expect(page.locator('.current-hero')).toHaveCount(0);
    await expect(row.getByText('To Read', { exact: true })).toBeVisible();
    await expect(row).toContainText('Ἰλιάς');
    await expect(row).toContainText('Homer');
  });

  test('shows a recently read Started Book as a stand-in hero', async ({ page }) => {
    await signIn(page);
    await page.goto('/el/reading');
    const hero = page.getByRole('region', { name: 'Ένα ξεκινημένο βιβλίο' });
    await expect(hero.getByText('Currently reading', { exact: true })).toBeVisible();
    await expect(hero.getByRole('heading', { level: 2 })).toHaveText('Ένα ξεκινημένο βιβλίο');
    await expect(hero.locator('.book-cover-media__image')).toBeVisible();
    await expect(hero.locator('[data-comprehension-mature]')).toBeVisible();
    await expect(hero.locator('.current-hero__since')).toContainText('January 2, 2026');
    await expect(hero.getByRole('link', { name: 'Book details' })).toBeVisible();
    await expect(hero.getByRole('button', { name: 'Boost', exact: true })).toBeVisible();
    await expect(hero.getByRole('region', { name: 'Reading position' })).toBeVisible();
  });

  test('has no hero in a language with no Current reading', async ({ page }) => {
    await signIn(page);
    await page.goto('/fr/reading');
    await expect(page.locator('.current-hero')).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Current reading' })).toHaveCount(0);
  });
});
