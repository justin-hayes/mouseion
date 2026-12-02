import { expect, Locator, Page } from '@playwright/test';

// Read next replaces the Current reading from the book's row on Reading
// (ADR 0136 §4). Starting and switching are the same transition.
export async function readNext(page: Page, title: string, language = 'de') {
  await page.goto(`/${language}/reading?disposition=to_read`);
  const row = page.locator('.library-books .library-book').filter({ hasText: title });
  await row.getByRole('button', { name: 'Read next' }).click();
  await expect(page).toHaveURL(/\/reading\?message=/);
}

// Nothing in a Reading position section records a position any more (spec
// #3085): no percentage or page entry and no Record button.
export async function expectNoPositionForm(section: Locator) {
  await expect(section.getByLabel('Percentage read')).toHaveCount(0);
  await expect(section.getByLabel('Page', { exact: true })).toHaveCount(0);
  await expect(section.getByLabel('Page count')).toHaveCount(0);
  await expect(section.getByRole('button', { name: 'Record Reading position' })).toHaveCount(0);
}
