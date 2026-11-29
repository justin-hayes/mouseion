import { expect, Page, test } from '../support/test';

// The fixture server seeds two Unlinked documents (cmd/fixtureserver): one
// with metadata that this spec links, and one without that stays.
const titled = '#unlinked-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const untitled = '#unlinked-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
// A Book no other spec reads a position from.
const linkedBook = '/books/fixture-italian-route';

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
    await expect(section.getByRole('heading', { level: 2, name: 'Unlinked documents' })).toBeVisible();
    await expect(section.locator(untitled)).toContainText('Untitled document');
    await expect(section.locator(untitled)).toContainText('bbbbbbbb');
    await expect(section.locator(untitled)).toContainText('7% from Fixture Kobo');
    await expect(section.locator(untitled).locator('time')).toHaveAttribute('datetime', /^\d{4}-\d{2}-\d{2}T/);

    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    expect(overflow).toBeLessThanOrEqual(1);
    const controls = section.locator('select, button[type="submit"]');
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
    await row.getByLabel(/^Book to link/).selectOption({ label: 'Italian route baseline' });
    await row.getByRole('button', { name: /^Link/ }).click();

    await expect(page).toHaveURL(/\/devices\?notice=linked$/);
    await expect(page.getByText('Document linked.')).toBeVisible();
    await expect(page.locator(titled)).toHaveCount(0);
    await expect(page.locator(untitled)).toBeVisible();

    await page.goto(linkedBook);
    const position = page.locator('#reading-position');
    await expect(position).toContainText('42%');
    await expect(position).toContainText('from Fixture Kobo');
  });
});
