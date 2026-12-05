import type { Locator } from '@playwright/test';
import { expect, Page, test } from '../support/test';

// The fixture server seeds two Unlinked documents (cmd/fixtureserver): one
// with metadata that this spec links, and one without that stays.
const titled = '#unlinked-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const untitled = '#unlinked-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
// Its title matches the Book "Route differs: new German", which it suggests.
const suggested = '#unlinked-cccccccccccccccccccccccccccccccc';
// A Book no other spec reads a position from.
const linkedBook = '/books/fixture-italian-route';

// On compact screens a document row shows its actions only once it is expanded.
async function expand(row: Locator) {
  const toggle = row.locator('.doc-row__toggle summary');
  if (await toggle.isVisible()) await toggle.click();
}

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).press('Enter');
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Unlinked documents', () => {
  test('lists documents with and without metadata and fits a compact layout', async ({ page }) => {
    await signIn(page);
    await page.setViewportSize({ width: 375, height: 667 });
    await page.goto('/devices');

    const section = page.locator('#unlinked-documents');
    await expect(page.getByRole('heading', { level: 2, name: 'Documents from your e-reader' })).toBeVisible();
    await expect(section.locator(untitled)).toContainText('Untitled document');
    await expect(section.locator(untitled)).toContainText('bbbbbbbb');
    await expect(section.locator(untitled)).toContainText('7% from Fixture Kobo');
    await expect(section.locator(untitled).locator('time')).toHaveAttribute('datetime', /^\d{4}-\d{2}-\d{2}T/);

    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(1);
    await expand(section.locator(untitled));
    const controls = section.locator('select, button[type="submit"]').locator('visible=true');
    const sizes = await controls.evaluateAll((nodes) => nodes.map((node) => node.getBoundingClientRect().height));
    expect(sizes.length).toBeGreaterThan(0);
    for (const height of sizes) expect(height).toBeGreaterThanOrEqual(44);
  });

  test('links an Unlinked document to a Book and shows its position there', async ({ page }) => {
    await signIn(page);
    await page.goto(linkedBook);
    await expect(page.locator('#reading-position')).toContainText('No position yet');

    await page.goto('/devices');
    const row = page.locator(titled);
    await expect(row).toContainText('Una storia da collegare');
    await expect(row).toContainText('Elena Riva');
    await expect(row).toContainText('42% from Fixture Kobo');
    await expand(row);
    await row.getByLabel(/^Book to link/).selectOption({ label: 'Italian route baseline' });
    await row.getByRole('button', { name: /^Link/ }).click();

    await expect(page).toHaveURL(/\/devices\?documents=unlinked&notice=linked$/);
    await expect(page.getByText('Document linked.')).toBeVisible();
    await expect(page.locator(titled)).toHaveCount(0);
    await expect(page.locator(untitled)).toBeVisible();

    await page.goto(linkedBook);
    const position = page.locator('#reading-position');
    await expect(position).toContainText('42%');
    await expect(position).toContainText('Fixture Kobo');
  });

  test('suggests the Book with the same title and links it only when pressed', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');
    const row = page.locator(suggested);
    await expect(row).toContainText('ROUTE DIFFERS (German Edition)');
    await expect(row.locator('[data-suggestion]')).toContainText('Route differs: new German');
    await expect(page.locator(titled).locator('[data-suggestion]')).toHaveCount(0);
    await expect(page.locator(untitled).locator('[data-suggestion]')).toHaveCount(0);

    await expand(row);
    await row.getByRole('button', { name: /to suggested Book/ }).click();
    await expect(page).toHaveURL(/\/devices\?documents=unlinked&notice=linked$/);
    await expect(page.locator(suggested)).toHaveCount(0);

    await page.goto('/books/fixture-route-differs');
    const position = page.locator('#reading-position');
    await expect(position).toContainText('64%');
    await expect(position).toContainText('Fixture Kobo');
  });
});
