import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
  const language = page.getByLabel('Study language');
  if (await language.inputValue() !== 'de') {
    await language.selectOption('de');
    await expect(page).toHaveURL(/\/de\/reading$/);
  }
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
    await expect(pinned.getByText('Currently reading', { exact: true })).toBeVisible();
    await expect(pinned.locator('.current-hero__status')).toHaveCount(0);

    await expect(pinned.locator('[data-current-reading-mature]')).toHaveText('37.0%');
    await expect(pinned.locator('[data-current-reading-in-study]')).toHaveText('42.1%');
    await expect(pinned.getByRole('img', { name: 'Mature 37.0%; with words in study 42.1%' })).toBeVisible();
    await expect(pinned).toContainText('45,678 of 123,456 word occurrences are Mature.');
    await expect(pinned).not.toContainText('Target coverage');

    expect(await pinned.evaluate((node) => Boolean(node.compareDocumentPosition(document.querySelector('#library-results')!) & Node.DOCUMENT_POSITION_FOLLOWING))).toBe(true);
    await expect(pinned.locator('form[action="/reading/finish"] input[name="language"]')).toHaveValue('de');
    await expect(pinned.locator('form[action="/reading/end"] input[name="language"]')).toHaveValue('de');
    await expect(pinned.getByRole('link', { name: 'Switch current reading' })).toHaveCount(0);
    await expect(pinned.getByRole('link', { name: 'Open Book' })).toHaveAttribute('href', '/books/fixture-book');
    await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
    await expectNoPageOverflow(page);
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    await expectNoPageOverflow(page);
  });

  test('the sections show Started, On hold, To Read and Read in order', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    for (const [id, label] of [
      ['reading-started', 'Started'],
      ['reading-on-hold', 'On hold'],
      ['reading-to-read', 'To Read'],
      ['reading-read', 'Read'],
    ] as const) {
      await expect(page.locator(`#${id} .library-section__heading`)).toContainText(label);
    }
    const positions = await page.locator('#library-results section.library-section').evaluateAll((nodes) => nodes.map((node) => node.id));
    expect(positions).toEqual(['reading-started', 'reading-on-hold', 'reading-to-read', 'reading-read']);
    await expect(page.locator('.library-filters')).toHaveCount(0, 'the retired tab strip is gone');
  });

  test('Reading is the first shell destination and the retired Switch address returns to Reading', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await expect(navigation.locator('.site-header__navigation a')).toHaveText(['Reading', 'Study', 'Corpus', 'Catalog']);

    for (const [path, expected] of [
      ['/de/reading', /\/de\/reading$/],
      ['/de/reading/switch', /\/de\/reading$/],
      ['/it/reading', /\/it\/reading$/],
      ['/it/reading/switch', /\/it\/reading$/],
      ['/de/reading?message=Saved', /\/de\/reading\?message=Saved$/],
    ] as const) {
      await page.goto(path);
      await expect(page, path).toHaveURL(expected);
    }
    await page.goto('/de/reading');
  });

  test('Finish records the reading and the Book leaves Started', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const finish = page.locator('#primary-goal-section details.confirmation').filter({ hasText: 'Mark reading finished' });
    await finish.locator('summary').click();
    await finish.getByRole('button', { name: 'Mark reading finished' }).click();
    await expect(page.getByRole('heading', { name: /Reading finished/i })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Choose a To Read book in Reading' })).toHaveAttribute('href', '/de/reading');
    await page.getByRole('link', { name: 'Choose a To Read book in Reading' }).click();
    await expect(page).toHaveURL(/\/de\/reading$/);
    await expect(page.locator('#primary-goal-section')).toHaveCount(0, 'the finished Book is no longer Started');
  });

  test('Read next no longer replaces the Current reading', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const candidate = page.locator('.library-books .library-book').filter({ hasText: 'Route tie A' });
    const readNext = candidate.getByRole('button', { name: 'Read next' });
    await expect(readNext).toBeVisible();
    expect((await readNext.boundingBox())?.height).toBeGreaterThanOrEqual(44);
    await expect(candidate.locator('details.confirmation form[action$="/start"]')).toHaveCount(0);

    await readNext.click();
    await expect(page).toHaveURL(/\/de\/reading\?message=/);
    await expect(page.getByRole('status').first()).toContainText('is now your current reading');
    await expect(page.locator('#primary-goal-section')).toHaveCount(0, 'the finished hero is not restored by Read next');
    await expect(candidate.getByText('To Read', { exact: true })).toBeVisible();
    await expectNoPageOverflow(page);
  });

  test("End leaves the projection's Current reading alone", async ({ browser, baseURL }) => {
    const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
    const page = await context.newPage();
    await signIn(page);
    await page.goto('/de/reading');
    await expect(page.locator('#primary-goal-section')).toHaveCount(0, 'there is no Current reading in German');
    await context.close();
  });
});
