import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('Remove from Reading', () => {
  // This spec has its own fixture server, so the Add/Remove state it creates
  // never leaks into another spec file.
  test('removes a Classical Book and restores it from the Catalog', async ({ page }) => {
    await signIn(page);
    await page.goto('/catalogs?language=grc');

    const entry = page.locator('#catalog-source-classical .catalog-entry', { hasText: 'Odyssey' });
    await entry.getByRole('button', { name: 'Add to Reading', exact: true }).click();
    await expect(page.locator('#catalog-add-confirmation')).toBeVisible();
    await expect(entry.getByRole('link', { name: 'In Reading', exact: true })).toBeVisible();

    await page.goto('/reading');
    const row = page.locator('.library-book', { hasText: 'Odyssey' }).first();
    await expect(row).toBeVisible();
    await row.locator('summary', { hasText: 'More actions' }).click();
    await row.getByRole('button', { name: 'Remove from Reading', exact: true }).click();
    await expect(page).toHaveURL(/\/reading\?.*message=/);
    await expect(page.getByText(/Removed from Reading\. Its analysis and history are unchanged/)).toBeVisible();
    await expect(page.locator('.library-book', { hasText: 'Odyssey' })).toHaveCount(0);

    // The Catalog offers Add again, and Add restores the Book.
    await page.goto('/catalogs?language=grc');
    const addedAgain = page.locator('#catalog-source-classical .catalog-entry', { hasText: 'Odyssey' });
    await expect(addedAgain.getByRole('button', { name: 'Add to Reading', exact: true })).toBeVisible();
    await addedAgain.getByRole('button', { name: 'Add to Reading', exact: true }).click();
    await expect(addedAgain.getByRole('link', { name: 'In Reading', exact: true })).toBeVisible();
    await page.goto('/reading');
    await expect(page.locator('.library-book', { hasText: 'Odyssey' }).first()).toBeVisible();
  });

  test('removes the current reading without a refusal', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');

    const current = page.locator('#book-row-fixture-book');
    await expect(current.locator('.library-book__membership')).toContainText('Started');
    const hero = page.getByRole('region', { name: 'Der lange Weg nach Hause' });
    await expect(hero).toBeVisible();
    await current.locator('summary', { hasText: 'More actions' }).click();
    const remove = current.getByRole('button', { name: 'Remove from Reading', exact: true });
    await expect(remove).toBeEnabled();
    await remove.click();
    await expect(page).toHaveURL(/\/reading\?.*message=/);
    await expect(page.getByText(/Removed from Reading\. Its analysis and history are unchanged/)).toBeVisible();
    await expect(page.locator('#book-row-fixture-book')).toHaveCount(0);
    // The other qualifying Started Book becomes the one Current reading.
    await expect(page.getByRole('region', { name: 'Una meta italiana' })).toBeVisible();
  });

  test('removes a withdrawn Book without offering to restore it', async ({ page }) => {
    await signIn(page);
    await page.goto('/reading');
    const first = page.locator('#book-row-fixture-classical-fixture-iliad-1-fixture-learner');
    const second = page.locator('#book-row-fixture-classical-fixture-iliad-2-fixture-learner');
    await expect(first).toBeVisible();
    await expect(second).toBeVisible();
    await expect(page.getByRole('button', { name: 'Remove the work', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Move the work to To Read', exact: true })).toHaveCount(0);

    await first.locator('summary', { hasText: 'More actions' }).click();
    await first.getByRole('button', { name: 'Remove from Reading', exact: true }).click();
    await expect(page).toHaveURL(/\/reading\?.*message=/);
    await expect(page.getByText(/This Reading unit is no longer in the Catalog, so it can't be added back\./)).toBeVisible();
    await expect(first).toHaveCount(0);
    await expect(second).toBeVisible();

    // Owning a leftover Book does not block adding the whole Work.
    await page.goto('/catalogs/classical/works/fixture-iliad');
    const contents = page.getByRole('region', { name: /Contents of Iliad/ }).getByRole('table');
    await expect(contents.getByRole('row')).toHaveCount(4);
    await expect(contents.getByRole('button')).toHaveCount(0);
    const add = page.getByRole('button', { name: 'Add to Reading', exact: true });
    await expect(add).toHaveCount(1);
    await expect(page.getByRole('button', { name: "I've read this", exact: true })).toHaveCount(1);
    await add.click();
    await expect(page).toHaveURL(/\/catalogs\/classical\/works\/fixture-iliad\?/);
    await page.goto('/reading');
    await expect(first).toHaveCount(0);
    await expect(second).toBeVisible();
    await expect(page.locator('#book-row-fixture-classical-fixture-iliad-fixture-learner')).toBeVisible();
  });
});
