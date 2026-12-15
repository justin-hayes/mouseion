import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
}

// The fixture store is file-scoped, so the journey stays ordered.
test.describe.configure({ mode: 'serial' });

test.describe('Reading pins the Current reading', () => {
  test('the Current reading is pinned above the sections with its coverage', async ({ page }) => {
    await signIn(page);
    const pinned = page.locator('#primary-goal-section');
    await expect(pinned).toBeVisible();
    const hero = page.getByRole('region', { name: 'Der lange Weg nach Hause' });
    await expect(hero).toBeVisible();
    await expect(hero).toHaveAttribute('id', 'primary-goal-section');
    await expect(pinned.getByRole('heading', { level: 2, name: 'Der lange Weg nach Hause' })).toBeVisible();
    await expect(pinned.locator('.current-hero__label')).toContainText('Currently reading');
    await expect(pinned.locator('.current-hero__status')).toHaveCount(0);

    await expect(pinned.locator('[data-comprehension-mature]')).toHaveText('97.4%');
    await expect(pinned.locator('[data-comprehension-in-study]')).toHaveText('0.0%');
    await expect(pinned.getByRole('img', { name: '97.4% Mature, 0.0% in study, 2.6% not yet studied' })).toBeVisible();
    await expect(pinned).toContainText('1,000 word occurrences');
    await expect(pinned).not.toContainText('Target coverage');

    expect(await pinned.evaluate((node) => Boolean(node.compareDocumentPosition(document.querySelector('#library-results')!) & Node.DOCUMENT_POSITION_FOLLOWING))).toBe(true);
    await expect(pinned.locator('form[action="/reading/finish"]')).toHaveCount(0);
    await expect(pinned.locator('form[action="/reading/end"]')).toHaveCount(0);
    await expect(pinned.getByRole('link', { name: 'Switch current reading' })).toHaveCount(0);
    await expect(pinned.getByRole('link', { name: 'Book details' })).toHaveAttribute('href', '/books/fixture-book');
    await expect(pinned.getByRole('link', { name: 'Open Book' })).toHaveCount(0);
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    await expectNoPageOverflow(page);
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
  });

  test('the sections show Preparing, then Started, On hold, To Read and Read in order', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    for (const [id, label] of [
      ['reading-started', 'Started'],
      ['reading-on-hold', 'On hold'],
      ['reading-to-read', 'To Read'],
      ['reading-read', 'Read'],
    ] as const) {
      await expect(page.locator(`#${id} .library-section__heading`)).toContainText(label);
    }
    const positions = await page.locator('#library-results section.library-section').evaluateAll((nodes) => nodes.map((node) => node.id));
    expect(positions).toEqual(['reading-preparing', 'reading-started', 'reading-on-hold', 'reading-to-read', 'reading-read']);
    await expect(page.locator('.library-filters'), 'the retired tab strip is gone').toHaveCount(0);
  });

  test('Reading is the first shell destination and the retired Switch address returns to Reading', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await expect(navigation.locator('.site-header__navigation a')).toHaveText(['Reading', /^Study(?: \d+)?$/, 'Corpus', 'Catalog']);

    for (const [path, expected] of [
      ['/reading', /\/reading$/],
      ['/reading/switch', /\/reading$/],
      ['/reading?message=Saved', /\/reading\?message=Saved$/],
      ['/de/reading', /\/reading\?language=de$/],
      ['/it/reading', /\/reading\?language=it$/],
      ['/de/reading/switch', /\/reading$/],
    ] as const) {
      await page.goto(path);
      await expect(page, path).toHaveURL(expected);
    }
    await page.goto('/reading');
  });

});
