import { expect, Locator, Page } from '@playwright/test';

// revealInPlace runs a Show answer action and asserts it revealed the card in
// place: no document request, the page's identity and history entry survive,
// and focus moved to the revealed answer — a recognition card's back panel by
// default, or the Production card's answer region inside its single face. The
// caller asserts what the answer side now shows.
export async function revealInPlace(page: Page, reveal: () => Promise<void>, answer: Locator = page.locator('.study-card__back')) {
  await page.evaluate(() => document.documentElement.setAttribute('data-reveal-marker', 'kept'));
  let documentRequests = 0;
  page.on('request', request => {
    if (request.isNavigationRequest()) documentRequests++;
  });
  const historyLength = await page.evaluate(() => history.length);
  await reveal();
  await expect(page.locator('html')).toHaveAttribute('data-reveal-marker', 'kept');
  expect(documentRequests).toBe(0);
  await expect(answer).toBeFocused();
  expect(await page.evaluate(() => history.length)).toBe(historyLength);
}
