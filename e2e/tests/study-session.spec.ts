import { expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';
import { revealInPlace } from '../support/study';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.startsWith('compact');

async function expectNoOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
}

test('the Study session serves a blended review, new word and Production card with keyboard shortcuts', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');

  // Today opens directly on the blended session's first card, the recognition
  // review, in the focus layout.
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
  await expect(page.locator('a.skip-link')).toHaveAttribute('href', '#main-content');
  await expect(page.locator('main#main-content')).toHaveCount(1);
  await expect(page.getByRole('progressbar', { name: 'Batch progress' })).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
  await expect(page.locator('.study-card__target')).toBeVisible();
  await expect(page.locator('.study-card__sentence')).toHaveCSS('font-family', /Literata/);
  await expect(page.locator('#study-forecast')).toHaveText(/^About \d+ reviews? tomorrow$/);
  if (!isCompact()) {
    const header = await page.locator('.study-session-header__inner').boundingBox();
    const control = await page.locator('.study-no-new-words').boundingBox();
    expect(header).not.toBeNull();
    expect(control).not.toBeNull();
    expect(control!.x).toBeGreaterThan(header!.x + header!.width / 2);
  }
  await page.getByRole('button', { name: 'No new words today' }).click();
  await expect(page.getByRole('button', { name: 'Undo No new words today' })).toBeVisible();
  await page.getByRole('button', { name: 'Undo No new words today' }).click();
  await expect(page.getByRole('button', { name: 'No new words today' })).toBeVisible();
  await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
  await expectNoOverflow(page);

  // Before Show answer the answer side and grades are hidden.
  await expect(page.locator('#study-gloss')).toBeHidden();
  await expect(page.getByRole('button', { name: /^Again/ })).not.toBeVisible();
  await page.evaluate(() => document.documentElement.setAttribute('data-grade-marker', 'kept'));
  await page.keyboard.press('1');
  await expect(page.locator('html')).toHaveAttribute('data-grade-marker', 'kept');
  await expect(page.locator('#study-gloss')).toBeHidden();

  await revealInPlace(page, () => page.getByRole('button', { name: /Show answer/ }).click());
  await expect(page.locator('#study-gloss')).toBeVisible();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1' && !url.searchParams.has('run'));
  const again = page.getByRole('button', { name: /^Again/ });
  const gotIt = page.getByRole('button', { name: /^Got it/ });
  await expect(again).toHaveAttribute('aria-keyshortcuts', '1');
  await expect(gotIt).toHaveAttribute('aria-keyshortcuts', '2');
  await expect(page.getByRole('button', { name: /^Already known/ })).toHaveCount(0);
  if (isCompact()) {
    for (const grade of [again, gotIt]) expect((await grade.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  } else {
    await expect(again.locator('.study-key')).toBeVisible();
  }
  await expectNoOverflow(page);

  // 2 is Got it; the blended session serves the planned new word next.
  await page.keyboard.press('2');
  await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
  await expect(page.locator('#study-gloss')).toBeHidden();
  await revealInPlace(page, () => page.getByRole('button', { name: /Show answer/ }).click());
  const known = page.getByRole('button', { name: /^Already known/ });
  await expect(known).toHaveAttribute('aria-keyshortcuts', '3');
  if (isCompact()) {
    for (const grade of [page.getByRole('button', { name: /^Again/ }), page.getByRole('button', { name: /^Got it/ }), known]) {
      expect((await grade.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }
  }
  await page.keyboard.press('2');

  // The Production card follows in the same blended session.
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.locator('#study-production-sentence')).toContainText('Wald');
  await expect(page.locator('#study-production-translation')).toHaveText('The forest is quiet.');
  await expectNoOverflow(page);

  // Answering the last planned card lands on the Study overview with a
  // completion message naming the language.
  await page.getByRole('button', { name: 'Show answer' }).click();
  await page.getByRole('button', { name: /^Got it/ }).click();
  for (let i = 0; i < 5; i++) {
    if ((await page.getByRole('button', { name: 'Show answer' }).count()) === 0) break;
    await page.getByRole('button', { name: 'Show answer' }).first().click();
    await page.getByRole('button', { name: /^Got it/ }).click();
  }
  await expect(page).toHaveURL(url => url.pathname === '/study' && url.searchParams.get('finished') === 'today' && url.searchParams.get('language') === 'de');
  await expect(page.locator('#study-completion-notice')).toHaveText("German: today's study is complete.");
});
