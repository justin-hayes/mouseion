import { expect, Locator } from '@playwright/test';

// Nothing in a Reading position section records a position any more (spec
// #3085): no percentage or page entry and no Record button.
export async function expectNoPositionForm(section: Locator) {
  await expect(section.getByLabel('Percentage read')).toHaveCount(0);
  await expect(section.getByLabel('Page', { exact: true })).toHaveCount(0);
  await expect(section.getByLabel('Page count')).toHaveCount(0);
  await expect(section.getByRole('button', { name: 'Record Reading position' })).toHaveCount(0);
}
