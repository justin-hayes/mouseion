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

// The tab a worklist action was taken from travels in the form itself, so it
// works without JavaScript. This spec acts from every tab in turn; the
// fixture's documents are described in support/devices.ts.
test('every worklist action returns to the tab it was taken from without JavaScript', async ({ browser, baseURL }) => {
  // Follow the project's viewport, so compact projects exercise the native
  // row disclosure as well as the tabs.
  const compact = test.info().project.name.startsWith('compact');
  const viewport = compact ? { width: 375, height: 667 } : { width: 1280, height: 800 };
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, viewport });
  const page = await context.newPage();
  try {
    await signIn(page);

    // Unlink from Linked, whose last row leaves it empty.
    await page.goto('/devices?documents=linked');
    const linked = page.locator(`[data-confirmed-link="${confirmedDocument}"]`);
    await expand(linked);
    await linked.locator('summary').filter({ hasText: /^Unlink document/ }).click();
    await linked.getByRole('button', { name: /^Unlink this document/ }).click();
    await expect(page).toHaveURL('/devices?documents=linked&notice=unlinked');
    await expect(page.getByText('Document unlinked.')).toBeVisible();
    await expectDocumentsTab(page, /^Linked/);
    await expect(page.getByText('You have not confirmed any document links yet.')).toBeVisible();

    // Link, then Dismiss, from Not linked.
    await page.goto('/devices?documents=unlinked');
    const linkRow = page.locator(titledDocument);
    await expand(linkRow);
    await linkRow.getByLabel(/^Book to link/).selectOption({ label: 'Italian route baseline' });
    await linkRow.getByRole('button', { name: /^Link/ }).click();
    await expect(page).toHaveURL('/devices?documents=unlinked&notice=linked');
    await expect(page.getByText('Document linked.')).toBeVisible();
    await expectDocumentsTab(page, /^Not linked/);

    const dismissRow = page.locator(untitledDocument);
    await expand(dismissRow);
    await dismissRow.locator('summary').filter({ hasText: /^Dismiss / }).click();
    await dismissRow.getByRole('button', { name: /^Dismiss this document/ }).click();
    await expect(page).toHaveURL('/devices?documents=unlinked&notice=dismissed');
    await expect(page.getByText('Document dismissed.')).toBeVisible();
    await expectDocumentsTab(page, /^Not linked/);

    // Link, then Dismiss, from Several matches.
    await page.goto('/devices?documents=several');
    const resolveRow = page.locator(ambiguousLinkDocument);
    await expand(resolveRow);
    await resolveRow.getByLabel(/^Book to link/).selectOption({ label: 'Route tie A' });
    await resolveRow.getByRole('button', { name: /^Link/ }).click();
    await expect(page).toHaveURL('/devices?documents=several&notice=linked');
    await expect(page.getByText('Document linked.')).toBeVisible();
    await expectDocumentsTab(page, /^Several matches/);

    const ambiguousDismissRow = page.locator(ambiguousDismissDocument);
    await expand(ambiguousDismissRow);
    await ambiguousDismissRow.locator('summary').filter({ hasText: /^Dismiss / }).click();
    await ambiguousDismissRow.getByRole('button', { name: /^Dismiss this document/ }).click();
    await expect(page).toHaveURL('/devices?documents=several&notice=dismissed');
    await expect(page.getByText('Document dismissed.')).toBeVisible();
    await expectDocumentsTab(page, /^Several matches/);
    await expect(page.getByText('No document matches several of your Books.')).toBeVisible();
  } finally {
    await context.close();
  }
});
