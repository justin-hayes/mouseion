import { expect, Page, test } from '../support/test';

// A Book no other spec reads, with a Device position seeded by the fixture
// server (the fixture store is shared across the server run).
const detail = '/books/fixture-route-tie-a';
// A Book with no position at all.
const bareDetail = '/books/fixture-route-tie-b';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
  await page.getByLabel('Study language').selectOption('de');
  const noScriptSwitch = page.getByRole('button', { name: 'Switch language' });
  if (await noScriptSwitch.isVisible().catch(() => false)) await noScriptSwitch.click();
  await expect(page).toHaveURL(/\/reading$/);
}

test('Book detail shows the stored Device position and no position form', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#reading-position');
  await expect(section.getByRole('heading', { level: 2, name: 'Reading position' })).toBeVisible();
  await expect(section).toContainText('35%');
  await expect(section).toContainText('from Palma');
  await expect(section.locator('[data-reading-position] time')).toHaveCount(1);
  await expect(section).not.toContainText('No position yet');

  // Nothing on the page records a Reading position any more.
  await expect(section.getByLabel('Percentage read')).toHaveCount(0);
  await expect(section.getByLabel('Page', { exact: true })).toHaveCount(0);
  await expect(section.getByLabel('Page count')).toHaveCount(0);
  await expect(section.getByRole('button', { name: 'Record Reading position' })).toHaveCount(0);

  for (const viewport of [{ width: 320, height: 640 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }

  // Reading shows the position on the Book's entry as a whole percentage, and
  // nothing on an entry with no position, in every layout.
  await page.goto('/de/reading');
  const entry = page.locator('#book-row-fixture-route-tie-a');
  await expect(entry.locator('[data-reading-position]')).toHaveText('35% read');
  await expect(entry.locator('[data-reading-position]')).toBeVisible();
  const others = page.locator('.library-book:not(#book-row-fixture-route-tie-a)');
  expect(await others.count()).toBeGreaterThan(0);
  // The fixture server also pushes a device position for fixture-route-match
  // (reading-chapter.spec.ts) and gives fixture-lemma-flag-book a statistics
  // position (statistics-position.spec.ts); no other entry shows one.
  await expect(page.locator('.library-book [data-reading-position]')).toHaveCount(3);
  await expect(page.locator('#book-row-fixture-route-match [data-reading-position]')).toHaveText('43% read');
  await expect(page.locator('#book-row-fixture-lemma-flag-book [data-reading-position]')).toHaveText('1% read');
  const box = await entry.boundingBox();
  const marker = await entry.locator('[data-reading-position]').boundingBox();
  expect(box && marker && marker.x + marker.width <= box.x + box.width + 1).toBe(true);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('a Book with no position says so and offers no form', async ({ page }) => {
  await signIn(page);
  await page.goto(bareDetail);

  const section = page.locator('#reading-position');
  await expect(section).toBeVisible();
  await expect(section).toContainText('No position yet');
  await expect(section.getByLabel('Percentage read')).toHaveCount(0);
  await expect(section.getByLabel('Page', { exact: true })).toHaveCount(0);
  await expect(section.getByLabel('Page count')).toHaveCount(0);
  await expect(section.getByRole('button', { name: 'Record Reading position' })).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
