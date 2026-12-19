import { expect, Page, signIn, test } from '../support/test';

// The fixture server links a Document to the lemma-flag Book and gives it twelve
// Read spans its current analysis cannot place: eight from another file and four
// placed only to their unit. A thirteenth span is still waiting for placement and
// is not counted. The Book's current Library file became current before those
// spans arrived, so the eight another-file spans also name Fixture Boox as
// reading an older copy.
const detail = '/books/fixture-lemma-flag-book';

async function expectNoPageOverflow(page: Page, label: string) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), label).toBe(true);
}

test('Book detail explains the Read spans it could not place', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  // The line closes the What you've read card.
  const section = page.locator('#book-detail-reading-share');
  await expect(section.locator('#book-detail-read-spans[data-read-spans-unplaced]')).toHaveText(
    "12 reading stretches couldn't be placed: another file (8), position too coarse (4)",
  );
  await expectNoPageOverflow(page, 'Read spans fit the viewport');
});

test('Book detail names the Device reading an older copy', async ({ page }) => {
  await signIn(page);
  await page.goto(detail);

  const notice = page.locator('#book-detail-reading-share #book-detail-old-copy-devices[data-old-copy-devices]');
  const device = notice.locator('[data-old-copy-device]');
  await expect(device).toContainText('Fixture Boox is reading an older copy of this Book.');
  await expect(device).toContainText("isn't counting (8 reading stretches).");
  await expect(notice.locator('[data-old-copy-instructions]')).toContainText('Download the Book again from the Reading feed');
  await expect(notice.locator('[data-old-copy-instructions]')).toContainText('reset the book if it keeps reading the old copy');
  await expect(notice.locator('a[href="/devices#preparing-epubs"]')).toBeVisible();
  await expectNoPageOverflow(page, 'Old copy notice fits the viewport');
});

test('Book detail wraps a long unbroken Device name at 320px', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto(detail);

  const name = 'K'.repeat(60);
  await page.locator('[data-old-copy-device]').evaluate((element, deviceName) => {
    element.textContent = `${deviceName} is reading an older copy of this Book. Its reading since February 1, 2026 isn't counting (8 reading stretches).`;
  }, name);
  await expect(page.locator('[data-old-copy-device]')).toContainText(name);
  expect(await page.locator('[data-old-copy-device]').evaluate(element => getComputedStyle(element).overflowWrap)).toBe('anywhere');
  await expectNoPageOverflow(page, 'Long Device name fits 320px');
});

test('a Book with no unplaced Read spans shows no Read spans line', async ({ page }) => {
  await signIn(page);
  await page.goto('/books/fixture-book');

  await expect(page.locator('#book-detail-summary')).toBeVisible();
  await expect(page.locator('#book-detail-read-spans')).toHaveCount(0);
  await expect(page.locator('#book-detail-old-copy-devices')).toHaveCount(0);
});
