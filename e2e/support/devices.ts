import { expect, Locator, Page } from '@playwright/test';

// The fixture server's document digests the worklist specs act on
// (cmd/fixtureserver): one confirmed link, three Unlinked documents and two
// ambiguous documents.
export const confirmedDocument = 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee';
export const titledDocument = '#unlinked-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
export const untitledDocument = '#unlinked-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
export const ambiguousLinkDocument = '#ambiguous-abababababababababababababababab';
export const ambiguousDismissDocument = '#ambiguous-cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd';

// On compact screens a document row shows its actions only once it is expanded.
export async function expand(row: Locator) {
  const toggle = row.locator('.doc-row__toggle summary');
  if (await toggle.isVisible()) await toggle.click();
}

export async function expectDocumentsTab(page: Page, label: RegExp) {
  await expect(page.getByRole('navigation', { name: 'Document state' }).locator('[aria-current="page"]')).toHaveText(label);
}
