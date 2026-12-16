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

// openMore opens a Study card's More menu disclosure, which gathers its
// secondary actions in the answer side.
export async function openMore(page: Page) {
  const more = page.locator('#study-more');
  await expect(more).toBeVisible();
  const open = await more.evaluate(details => (details as HTMLDetailsElement).open);
  if (!open) await page.locator('#study-more > summary').click();
  await expect(more).toHaveAttribute('open', '');
}

// finishToday empties Today's plan through its card controls. A Got it on the
// last card lands on the overview; a Discard leaves its Undo receipt on the
// ordinary Today page.
export async function finishToday(page: Page) {
  await page.goto('/de/study');
  for (;;) {
    const show = page.getByRole('button', { name: 'Show answer' });
    if ((await show.count()) === 0) return;
    await show.first().click();
    const discard = page.locator('#study-discard');
    if ((await discard.count()) > 0) {
      await openMore(page);
      await discard.click();
    } else {
      await page.getByRole('button', { name: 'Got it' }).click();
    }
  }
}
