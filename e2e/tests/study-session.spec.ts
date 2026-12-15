import { expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';
import { revealInPlace } from '../support/study';

// The fixture offers one batch of three new words, so the journey runs once
// per project: the card flow in its focus layout, the batch progress, the
// keyboard shortcuts and the batch summary.

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.startsWith('compact');

async function expectReadable(page: Page) {
  const texts = [
    page.locator('.study-card__sentence'),
    page.locator('.study-card__target'),
    page.locator('.study-card__kind'),
    page.locator('.study-session-header__label > :visible').first(),
    page.locator('.study-session-header__end'),
  ];
  for (const text of texts) expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
}

async function expectNoOverflow(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
}

test('the Study session grades a Production card, then a batch with keyboard shortcuts and ends with its summary', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');

  // Today's plan serves the Production card first, in the focus layout with
  // Today's header and the plan's remaining count.
  await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
  await expect(page.locator('.study-session-header')).toBeVisible();
  await expect(page.locator('#study-remaining')).toHaveText('1 review left today.');
  await expect(page.locator('#study-production-sentence')).toContainText('Buch');
  await expect(page.locator('#study-production-sentence .study-card__blank')).toBeVisible();
  await expect(page.locator('#study-production-translation')).toHaveText('The book lies on the table.');
  await expect(page.locator('#study-production-translation mark')).toHaveText('book');
  await expect(page.locator('#study-production-pos')).toHaveText('Noun');
  await expect(page.locator('#study-dont-practise-producing')).not.toBeVisible();
  await expectReadable(page);
  await expectNoOverflow(page);
  await revealInPlace(page, () => page.getByRole('button', { name: /Show answer/ }).click(), page.locator('#study-production-answer'));
  await expect(page.locator('#study-production-headword')).toHaveText('Buch');
  await expect(page.locator('#study-production-gloss')).toBeVisible();
  await expect(page.getByRole('button', { name: /^Already known/ })).toHaveCount(0);
  await expect(page.locator('#study-discard')).toHaveCount(0);
  await expect(page.locator('#study-report')).toHaveCount(0);
  await page.getByRole('button', { name: /^Got it/ }).click();
  await expect(page).toHaveURL(/\/de\/study$/);

  await page.getByRole('button', { name: 'Learn these words' }).click();

  // Focus layout: no main navigation, a way back to Study and the skip link.
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
  await expect(page.locator('a.skip-link')).toHaveAttribute('href', '#main-content');
  await expect(page.locator('main#main-content')).toHaveCount(1);

  // One segment per word of the real batch.
  const progress = page.getByRole('progressbar', { name: 'Batch progress' });
  await expect(progress).toHaveAttribute('aria-valuemax', '3');
  await expect(progress).toHaveAttribute('aria-valuenow', '0');
  await expect(progress).toHaveAttribute('aria-valuetext', 'Word 1 of 3');
  await expect(progress.locator('.study-progress__segment')).toHaveCount(3);
  await expect(page.locator('.study-card__target')).toBeVisible();
  await expect(page.locator('.study-card__sentence')).toHaveCSS('font-family', /Literata/);
  await expectReadable(page);
  await expectNoOverflow(page);

  // Before Show answer the answer side and the grades are rendered but hidden.
  await expect(page.locator('#study-gloss')).toBeHidden();
  await expect(page.getByRole('button', { name: /^Again/ })).not.toBeVisible();

  // A grade key on the question side does nothing: 1 must not answer a card
  // the learner has not checked.
  await page.evaluate(() => document.documentElement.setAttribute('data-grade-marker', 'kept'));
  await page.keyboard.press('1');
  await expect(page.locator('html')).toHaveAttribute('data-grade-marker', 'kept');
  await expect(page.locator('#study-gloss')).toBeHidden();
  await expect(progress).toHaveAttribute('aria-valuenow', '0');

  // Show answer reveals the answer in place, with no document request, keeps
  // the page's identity, moves focus to the answer and replaces the history
  // entry with the answer page's address.
  await expect(page.getByRole('button', { name: /Show answer/ })).toHaveAttribute('aria-keyshortcuts', 'Space');
  await revealInPlace(page, () => page.getByRole('button', { name: /Show answer/ }).click());
  await expect(page.locator('#study-gloss')).toBeVisible();
  await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1' && !url.searchParams.has('run'));

  // Space does nothing more once the answer is shown.
  await page.keyboard.press('Space');
  await expect(page.locator('#study-gloss')).toBeVisible();
  await expect(progress).toHaveAttribute('aria-valuenow', '0');

  // A reload asks the server for the revealed card and shows it revealed, and
  // Back leaves the answer page rather than keeping an extra entry.
  await page.reload();
  await expect(page.locator('#study-gloss')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Show answer' })).toHaveCount(0);
  await page.goBack();
  await expect(page).not.toHaveURL(url => url.searchParams.has('answer'));
  await page.goForward();
  await expect(page.locator('#study-gloss')).toBeVisible();
  const again = page.getByRole('button', { name: /^Again/ });
  const gotIt = page.getByRole('button', { name: /^Got it/ });
  const known = page.getByRole('button', { name: /^Already known/ });
  await expect(again).toHaveAttribute('aria-keyshortcuts', '1');
  await expect(gotIt).toHaveAttribute('aria-keyshortcuts', '2');
  await expect(known).toHaveAttribute('aria-keyshortcuts', '3');
  for (const grade of [again, gotIt, known]) expect(await contrast(grade.locator('.study-grade__label')), await grade.innerText()).toBeGreaterThanOrEqual(4.5);

  // Three equal grade buttons.
  const widths = await Promise.all([again, gotIt, known].map(async grade => (await grade.boundingBox())!.width));
  expect(Math.max(...widths) - Math.min(...widths)).toBeLessThanOrEqual(1);
  const cardBox = (await page.locator('.study-card__face').boundingBox())!;
  const gradesBox = (await page.getByRole('group', { name: 'How did it go?' }).boundingBox())!;
  const viewport = page.viewportSize()!;
  if (isCompact()) {
    // Within thumb reach: the grades sit at the foot of the screen.
    await expect(again.locator('.study-key')).toBeHidden();
    expect(Math.abs(gradesBox.y + gradesBox.height - viewport.height)).toBeLessThanOrEqual(1);
    for (const grade of [again, gotIt, known]) expect((await grade.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  } else {
    await expect(again.locator('.study-key')).toBeVisible();
    await expect(again).toHaveAccessibleName(/Again 1/);
    expect(gradesBox.y).toBeGreaterThanOrEqual(cardBox.y + cardBox.height);
  }
  await expectNoOverflow(page);

  // Quiet controls: Never study and the Report disclosure.
  await expect(page.locator('#study-discard')).toHaveText(/^Never study .+ \(.+\) everywhere$/);
  await expect(page.locator('#study-discard')).toHaveAccessibleName(/everywhere$/);
  expect(await contrast(page.locator('#study-discard'))).toBeGreaterThanOrEqual(4.5);
  const report = page.locator('#study-report');
  await report.locator('summary').click();
  await expect(page.getByRole('group', { name: "What's wrong?" })).toBeVisible();

  // No shortcut while typing, or with a modifier held.
  const note = page.getByLabel('Note (optional)');
  await note.fill('');
  await note.press('2');
  await expect(note).toHaveValue('2');
  await expect(progress).toHaveAttribute('aria-valuenow', '0');
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(report).not.toHaveAttribute('open', '');
  await expect(report.locator('summary')).toBeFocused();
  await page.locator('main').click({ position: { x: 1, y: 1 } });
  await page.keyboard.press('Alt+2');
  await expect(progress).toHaveAttribute('aria-valuenow', '0');

  // 2 is Got it.
  await page.keyboard.press('2');
  await expect(progress).toHaveAttribute('aria-valuenow', '1');
  await expect(progress).toHaveAttribute('aria-valuetext', 'Word 2 of 3');
  await expect(progress.locator('.study-progress__segment--answered')).toHaveCount(1);

  // 1 is Again, 3 is Already known.
  await page.keyboard.press('Space');
  await expect(page.locator('#study-gloss')).toBeVisible();
  await page.keyboard.press('1');
  await expect(progress).toHaveAttribute('aria-valuenow', '2');
  await page.keyboard.press('Space');
  await expect(page.locator('#study-gloss')).toBeVisible();
  await page.keyboard.press('3');

  // The batch summary, from the real first answers.
  await expect(page).toHaveURL(/\/de\/study\?batch=done$/);
  const summary = page.locator('#study-summary');
  await expect(summary.getByRole('heading', { level: 2 })).toHaveText('3 words added to your study');
  await expect(summary.locator('.study-summary__count--again dd')).toHaveText('1');
  await expect(summary.locator('.study-summary__count--got-it dd')).toHaveText('1');
  await expect(summary.locator('.study-summary__count--known dd')).toHaveText('1');
  await expect(summary.locator('#study-repeating')).toHaveCount(0);
  for (const count of await summary.locator('.study-summary__count dd, .study-summary__count dt').all()) {
    expect(await contrast(count)).toBeGreaterThanOrEqual(4.5);
  }
  await expect(page.getByRole('progressbar', { name: 'Batch progress' })).toHaveAttribute('aria-valuetext', 'Done');
  await expectNoOverflow(page);

  // Continue leads back to Today, which serves the pending Again repeat in the
  // focus layout rather than the summary.
  await summary.getByRole('link', { name: 'Continue' }).click();
  await expect(page).toHaveURL(/\/de\/study$/);
  await expect(page.locator('#study-summary')).toHaveCount(0);
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 2, name: 'New word', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Show answer' }).click();
  await page.getByRole('button', { name: 'Got it' }).click();

  // The repeat answered, the session ends on Today's ordinary page.
  await expect(page).toHaveURL(/\/de\/study$/);
  await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Show answer' })).toHaveCount(0);
});
