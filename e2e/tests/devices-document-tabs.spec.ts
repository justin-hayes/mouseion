import { expect, signIn, test } from '../support/test';
import {
  ambiguousDismissDocument,
  ambiguousLinkDocument,
  confirmedDocument,
  expectDocumentsTab,
  expand,
  titledDocument,
  untitledDocument,
} from '../support/devices';

// Acting on a document in the Devices worklist returns to the tab it was taken
// from, with the usual notice, even when that tab is now empty. This spec works
// through one action per tab and control; the fixture's documents are described
// in support/devices.ts. Unlink runs first, while the seeded link is the only
// one, so it can prove the empty Linked tab.
test('Unlink returns to Linked, which keeps its empty state', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices?documents=linked');

  const row = page.locator(`[data-confirmed-link="${confirmedDocument}"]`);
  await expand(row);
  await row.getByText('Unlink document eeeeeeee').click();
  await row.getByRole('button', { name: /^Unlink this document/ }).click();

  await expect(page).toHaveURL('/devices?documents=linked&notice=unlinked');
  await expect(page.getByText('Document unlinked.')).toBeVisible();
  await expectDocumentsTab(page, /^Linked/);
  await expect(page.locator(`[data-confirmed-link="${confirmedDocument}"]`)).toHaveCount(0);
  await expect(page.getByText('You have not confirmed any document links yet.')).toBeVisible();
});

test('Link from Not linked returns to Not linked', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices?documents=unlinked');

  const row = page.locator(titledDocument);
  await expand(row);
  await row.getByLabel(/^Book to link/).selectOption({ label: 'Italian route baseline' });
  await row.getByRole('button', { name: /^Link/ }).click();

  await expect(page).toHaveURL('/devices?documents=unlinked&notice=linked');
  await expect(page.getByText('Document linked.')).toBeVisible();
  await expectDocumentsTab(page, /^Not linked/);
  await expect(page.locator(titledDocument)).toHaveCount(0);
});

test('Dismiss from Not linked returns to Not linked', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices?documents=unlinked');

  const row = page.locator(untitledDocument);
  await expand(row);
  await row.locator('summary').filter({ hasText: /^Dismiss / }).click();
  await row.getByRole('button', { name: /^Dismiss this document/ }).click();

  await expect(page).toHaveURL('/devices?documents=unlinked&notice=dismissed');
  await expect(page.getByText('Document dismissed.')).toBeVisible();
  await expectDocumentsTab(page, /^Not linked/);
  await expect(page.locator(untitledDocument)).toHaveCount(0);
});

test('Link from Several matches returns to Several matches', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices?documents=several');

  const row = page.locator(ambiguousLinkDocument);
  await expand(row);
  await row.getByLabel(/^Book to link/).selectOption({ label: 'Route tie A' });
  await row.getByRole('button', { name: /^Link/ }).click();

  await expect(page).toHaveURL('/devices?documents=several&notice=linked');
  await expect(page.getByText('Document linked.')).toBeVisible();
  await expectDocumentsTab(page, /^Several matches/);
  await expect(page.locator(ambiguousLinkDocument)).toHaveCount(0);
});

test('Dismiss from Several matches returns to Several matches', async ({ page }) => {
  await signIn(page);
  await page.goto('/devices?documents=several');

  const row = page.locator(ambiguousDismissDocument);
  await expand(row);
  await row.locator('summary').filter({ hasText: /^Dismiss / }).click();
  await row.getByRole('button', { name: /^Dismiss this document/ }).click();

  await expect(page).toHaveURL('/devices?documents=several&notice=dismissed');
  await expect(page.getByText('Document dismissed.')).toBeVisible();
  await expectDocumentsTab(page, /^Several matches/);
  await expect(page.locator(ambiguousDismissDocument)).toHaveCount(0);
  await expect(page.getByText('No document matches several of your Books.')).toBeVisible();
});
