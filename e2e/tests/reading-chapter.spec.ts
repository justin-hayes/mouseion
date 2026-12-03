import { expect, signIn, test } from '../support/test';

// The fixture server pushes a Device position into the third spine item of the
// analysed file of this Book, whose text has a unit for it titled "Zweites
// Kapitel". Its entry on Reading shows the percentage like any other position.
const detail = '/books/fixture-route-match';

test('Book detail shows the chapter a Device position points into', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  // The Reading position is the first key figure.
  const summary = page.locator('#reading-position');
  await expect(summary.locator('[data-reading-position]')).toHaveText('43%');
  await expect(summary.locator('[data-reading-chapter]')).toHaveText('Zweites Kapitel');
  // The chapter sits between the fraction and the source wording.
  expect(await summary.innerText()).toMatch(/43%\s+in Zweites Kapitel\s+from Palma, /);

  // The line fits every layout, compact included.
  await expect(summary).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('Book detail quotes the sentence a Device position is anchored to, shortened at a word', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const quote = page.locator('#book-detail-reading-share [data-reading-sentence]');
  // The anchored sentence is longer than the quote, so it is cut at a word with an ellipsis.
  await expect(quote).toHaveText(/^Mein Vater, mein Vater, und siehst du nicht dort Erlkönigs Töchter am düstern Ort\? Mein Sohn, .*[^ ]…$/);
  expect((await quote.innerText()).length).toBeLessThanOrEqual(160);
  // It sits in What you've read, captioned as the Reading position's place.
  const where = page.locator('#book-detail-reading-share figure.book-progress__position');
  await expect(where.locator('figcaption')).toHaveText('Where your Reading position is');
  await expect(where.locator('[data-reading-sentence]')).toBeVisible();

  for (const viewport of [{ width: 320, height: 640 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    await expect(quote).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});

test('a quote holding a long unbroken word wraps on Book detail', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-italian-goal');
  await expect(page.locator('#book-detail-reading-share [data-reading-sentence]')).toContainText('Donaudampfschifffahrtsgesellschaftskapitaensmuetzenfabrikationsvorschriftenzusammenfassung');
  for (const viewport of [{ width: 320, height: 640 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});

test('a Device position with no anchored sentence shows only the chapter', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-route-tie-b');
  await expect(page.locator('[data-reading-sentence]')).toHaveCount(0);
});

test('a long unbroken chapter heading wraps on Book detail and the Current reading', async ({ page }) => {
  // The fixture server gives the Italian Current reading, which no other spec
  // reads, a Device position in a chapter with a long unbroken heading.
  await signIn(page);
  await page.goto('/books/fixture-italian-goal');
  const heading = 'Donaudampfschifffahrtsgesellschaftskapitaensmuetzenfabrikationsvorschriftenzusammenfassung';
  await expect(page.locator('#reading-position [data-reading-chapter]')).toHaveText(heading);

  for (const viewport of [{ width: 320, height: 640 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    await expect(page.locator('#reading-position [data-reading-position]')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }

  await page.goto('/it/reading');
  await expect(page.locator('[data-reading-chapter]')).toHaveText(heading);
  for (const viewport of [{ width: 320, height: 640 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});

test('a Book with no Device position shows no chapter', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-route-tie-b');
  await expect(page.locator('#reading-position')).toBeVisible();
  await expect(page.locator('[data-reading-chapter]')).toHaveCount(0);
});

test('the Current reading hero shows the chapter beside the fraction, compact and wide', async ({ page }) => {
  await signIn(page);
  await page.goto('/it/reading');

  const hero = page.getByRole('region', { name: 'Una meta italiana' });
  const summary = hero.locator('[data-reading-position]');
  const heading = 'Donaudampfschifffahrtsgesellschaftskapitaensmuetzenfabrikationsvorschriftenzusammenfassung';
  await expect(summary.locator('[data-reading-chapter]')).toHaveText(heading);
  await expect(summary).toHaveText(/^21% · in Donaudampfschifffahrtsgesellschaftskapitaensmuetzenfabrikationsvorschriftenzusammenfassung · from Palma, /);
  // Only the Current reading's hero carries a chapter, not the Reading list rows.
  await expect(page.locator('[data-reading-chapter]')).toHaveCount(1);
  // Book detail quotes the Device position's sentence; the Current reading does not.
  await expect(page.locator('[data-reading-sentence]')).toHaveCount(0);

  for (const viewport of [{ width: 390, height: 844 }, { width: 1280, height: 800 }]) {
    await page.setViewportSize(viewport);
    await expect(summary).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  }
});

test('a Current reading with no Device position shows no chapter', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/reading');
  await expect(page.getByRole('region', { name: 'Der lange Weg nach Hause' }).getByText('No position yet')).toBeVisible();
  await expect(page.locator('[data-reading-chapter]')).toHaveCount(0);
});
