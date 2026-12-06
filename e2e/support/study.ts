import { expect, Page } from '@playwright/test';

// revealInPlace runs a Show answer action and asserts it revealed the card in
// place: no document request, the page's identity and history entry survive,
// and focus moved to the revealed card back. The caller asserts what the
// answer side now shows.
export async function revealInPlace(page: Page, reveal: () => Promise<void>) {
  await page.evaluate(() => document.documentElement.setAttribute('data-reveal-marker', 'kept'));
  let documentRequests = 0;
  page.on('request', request => {
    if (request.isNavigationRequest()) documentRequests++;
  });
  const historyLength = await page.evaluate(() => history.length);
  await reveal();
  await expect(page.locator('html')).toHaveAttribute('data-reveal-marker', 'kept');
  expect(documentRequests).toBe(0);
  await expect(page.locator('.study-card__back')).toBeFocused();
  expect(await page.evaluate(() => history.length)).toBe(historyLength);
}
