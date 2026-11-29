import { readNext } from '../support/reading';
import { expect, Page, test } from '../support/test';

// The fixture server pushes a Device position into the third spine item of the
// analysed file of this Book, whose text has a unit for it titled "Zweites
// Kapitel". Its entry on Reading shows the percentage like any other position.
const detail = '/books/fixture-route-match';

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

test('Book detail shows the chapter a Device position points into', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const summary = page.locator('#reading-position [data-reading-position]');
  await expect(summary).toContainText('43%');
  await expect(summary.locator('[data-reading-chapter]')).toHaveText('Zweites Kapitel');
  // The chapter sits between the fraction and the source wording.
  await expect(summary).toHaveText(/^43% · in Zweites Kapitel · from Palma, /);

  // The line fits every layout, compact included.
  await expect(summary).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('a Book with no Device position shows no chapter', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-route-tie-b');
  await expect(page.locator('#reading-position')).toBeVisible();
  await expect(page.locator('[data-reading-chapter]')).toHaveCount(0);
});

test('the Current reading hero shows the chapter beside the fraction, compact and wide', async ({ page }) => {
  await signIn(page);
  await readNext(page, 'Route match: familiar German');
  await page.goto('/de/reading');

  const hero = page.getByRole('region', { name: 'Route match: familiar German' });
  const summary = hero.locator('[data-reading-position]');
  await expect(summary.locator('[data-reading-chapter]')).toHaveText('Zweites Kapitel');
  await expect(summary).toHaveText(/^43% · in Zweites Kapitel · from Palma, /);
  // Only the Current reading's hero carries a chapter, not the Reading list rows.
  await expect(page.locator('[data-reading-chapter]')).toHaveCount(1);

  for (const viewport of [{ width: 390, height: 844 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    await expect(summary).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});

test('a Current reading with no Device position shows no chapter', async ({ page }) => {
  await signIn(page);
  await readNext(page, 'Route tie B');
  await page.goto('/de/reading');
  await expect(page.locator('[data-reading-position="none"]')).toBeVisible();
  await expect(page.locator('[data-reading-chapter]')).toHaveCount(0);
});
