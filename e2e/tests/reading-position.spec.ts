import { expect, Page, test } from '../support/test';

// A Book no other spec reads, so the position entered here (the fixture store
// is shared across the server run) leaks nowhere; each test undoes its entries.
const detail = '/books/fixture-route-tie-a';
// The undo test uses its own Book and leaves it with no position.
const undoDetail = '/books/fixture-route-tie-b';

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

test('the learner enters a percentage on Book detail and sees it as the Reading position', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const section = page.locator('#reading-position');
  await expect(section.getByRole('heading', { level: 2, name: 'Reading position' })).toBeVisible();
  await expect(section).toContainText('No position yet');

  const field = section.getByLabel('Percentage read');
  await expect(field).toHaveAttribute('inputmode', 'decimal');
  await field.fill('101');
  await section.getByRole('button', { name: 'Record Reading position' }).click();
  await expect(page.getByRole('alert')).toContainText('must be from 0 to 100');
  await expect(page.locator('#reading-position').getByLabel('Percentage read')).toHaveValue('101');
  await expect(page.locator('#reading-position')).toContainText('No position yet');

  await page.locator('#reading-position').getByLabel('Percentage read').fill('35.7');
  await page.locator('#reading-position').getByRole('button', { name: 'Record Reading position' }).click();
  await expect(page).toHaveURL(/\/books\/fixture-route-tie-a\?message=/);
  const recorded = page.locator('#reading-position');
  await expect(recorded).toContainText('35%');
  await expect(recorded).toContainText('entered by you');
  await expect(recorded.locator('time')).toHaveAttribute('datetime', /^\d{4}-\d{2}-\d{2}$/);
  await expect(recorded).not.toContainText('No position yet');

  // The form fits every layout, compact included.
  await expect(recorded.getByRole('button', { name: 'Record Reading position' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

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

test('the learner undoes the last manual entry', async ({ page }) => {
  await signIn(page);
  await page.goto(undoDetail);
  const section = () => page.locator('#reading-position');
  await expect(section()).toContainText('No position yet');
  await expect(section().getByRole('button', { name: 'Undo last entry' })).toHaveCount(0);

  for (const value of ['20', '55']) {
    await section().getByLabel('Percentage read').fill(value);
    await section().getByRole('button', { name: 'Record Reading position' }).click();
    await expect(section()).toContainText(`${value}%`);
  }

  await section().getByRole('button', { name: 'Undo last entry' }).click();
  await expect(page).toHaveURL(/\/books\/fixture-route-tie-b\?message=/);
  await expect(page.locator('.feedback--success')).toContainText('Last entry undone.');
  await expect(section()).toContainText('20%');

  await section().getByRole('button', { name: 'Undo last entry' }).click();
  await expect(section()).toContainText('No position yet');
  await expect(section().getByRole('button', { name: 'Undo last entry' })).toHaveCount(0);
});

test('the learner enters a page and the page count is remembered', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const form = () => page.locator('#reading-position');
  await expect(form().getByLabel('Page', { exact: true })).toHaveAttribute('inputmode', 'numeric');
  await expect(form().getByLabel('Page count')).toHaveAttribute('inputmode', 'numeric');

  await form().getByLabel('Page', { exact: true }).fill('900');
  await form().getByLabel('Page count').fill('340');
  await form().getByRole('button', { name: 'Record Reading position' }).click();
  await expect(page.getByRole('alert')).toContainText('page must be from 0 to the page count');
  await expect(form().getByLabel('Page', { exact: true })).toHaveValue('900');
  await expect(form().getByLabel('Page count')).toHaveValue('340');

  await form().getByLabel('Page', { exact: true }).fill('120');
  await form().getByRole('button', { name: 'Record Reading position' }).click();
  await expect(page).toHaveURL(/\/books\/fixture-route-tie-a\?message=/);
  await expect(form()).toContainText('35%');
  await expect(form()).toContainText('page 120 of 340');
  await expect(form()).toContainText('entered by you');
  await expect(form().getByLabel('Page count')).toHaveValue('340');
  await expect(form().getByLabel('Page', { exact: true })).toHaveValue('');
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
