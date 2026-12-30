import { expect, Page, signIn, test } from '../support/test';
import { finishToday } from '../support/study';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Study overview (doc/design/redesign/designs/Study.dc.html and
// StudyMobile.dc.html): one card per language with its next step and Details.
function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

const card = (page: Page, language: string) => page.locator(`#study-overview .study-overview__row[data-language="${language}"]`);

// choose sets a language's Study status through its Study details page. The
// fixture server is shared by the specs of this file, so every test starts
// from a known state.
async function choose(page: Page, language: string, status: string) {
  await page.goto(`/${language}/study/details`);
  const button = page.locator('form.study-overview__status').getByRole('button', { name: status, exact: true });
  if (await button.isEnabled()) {
    // Studying more of a language starts with the next Study day, and the
    // notice says so (ADR 0193 A2).
    const order = ['Paused', 'Maintaining', 'Acquiring'];
    const previous = await page.locator('form.study-overview__status button:disabled').innerText();
    const saved = order.indexOf(status) > order.indexOf(previous.trim()) ? 'status-next-day' : 'status';
    await button.click();
    await expect(page).toHaveURL(new RegExp(`/${language}/study/details\\?saved=${saved}$`));
  }
}

async function acquireAll(page: Page) {
  await page.goto('/study');
  for (const language of ['de', 'it', 'fr', 'grc']) await choose(page, language, 'Acquiring');
  await page.goto('/study');
}

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

test('a card shows only the language, status when not Acquiring, cards, Done or Nothing yet, Continue, Marked known words and Details', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  const de = card(page, 'de');
  await expect(de.getByRole('heading', { level: 2, name: 'German' })).toBeVisible();
  await expect(de.locator('.study-overview__status-label')).toHaveCount(0);
  await expect(de.locator('.study-overview__due')).toHaveText(/\b(Done|Nothing yet|\d+ cards? left|Cards unavailable)\b/);
  await expect(de.getByRole('link', { name: 'Continue German' })).toHaveAttribute('href', '/de/study');
  await expect(de.getByRole('link', { name: /^Marked known words in German, / })).toHaveAttribute('href', '/de/corpus/held#study-known-marks-heading');
  await expect(de.getByRole('link', { name: 'Details', exact: true })).toHaveAttribute('href', '/de/study/details');
  await expect(de.locator('.study-overview__new-words')).toHaveCount(0);
  await expect(de.locator('.study-overview__evidence')).toHaveCount(0);
  await expect(de.locator('.study-overview__reported')).toHaveCount(0);
  await expect(de.locator('.study-overview__discarded')).toHaveCount(0);
  await expect(de.locator('form[action="/study/status"]')).toHaveCount(0);
  await expect(de.locator('.study-overview__meaning')).toHaveCount(0);
  await expect(de).not.toContainText('New words left');
  await expect(de).not.toContainText('Reported words');
  await expect(de).not.toContainText('Discarded words');
  await expect(de).not.toContainText('Study evidence');
  await expect(page.getByText(/\bmode\b/i)).toHaveCount(0);
});

// This runs before any status change: moving back to Acquiring returns no card
// to today's plan (ADR 0193 A2), so a later test would start already done.
// Only German's plan holds entries in the fixture, so the finished language is
// Done while the never-held plans stay Nothing yet and the overview is not done.
test('a finished language is Done while never-held plans keep the overview not done', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  await expect(page.locator('#study-overview-done')).toHaveCount(0);
  await finishToday(page);
  for (const language of ['de', 'it', 'fr', 'grc']) await choose(page, language, 'Maintaining');
  await page.goto('/study');
  await expect(card(page, 'de').locator('.study-overview__due')).toHaveText('Done');
  for (const language of ['it', 'fr', 'grc']) {
    await expect(card(page, language).locator('.study-overview__due')).toHaveText('Nothing yet');
  }
  await expect(page.locator('#study-overview-done')).toHaveCount(0);
  // The cards stay, so the status can be changed on Details.
  await expect(card(page, 'de')).toBeVisible();
  await expect(card(page, 'de').locator('.study-overview__status-label')).toHaveText('Study status: Maintaining');
  await expectNoPageOverflow(page);
});

test('changing Study status on Details returns with a message and the card shows the status label', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  await page.goto('/de/study/details');
  const group = page.getByRole('group', { name: 'German Study status: Acquiring' });
  await group.getByRole('button', { name: 'Maintaining', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/study\/details\?saved=status$/);
  await expect(page.locator('#study-details-notice')).toHaveText('German is now Maintaining.');
  await page.goto('/study');
  const de = card(page, 'de');
  await expect(de.locator('.study-overview__status-label')).toHaveText('Study status: Maintaining');
  await expect(de.locator('form[action="/study/status"]')).toHaveCount(0);
  await expectNoPageOverflow(page);
});

test('a Paused language sits in the collapsed group with its status label', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  await choose(page, 'de', 'Paused');
  await page.goto('/study');
  const group = page.locator('.study-overview__paused');
  await expect(group.locator('summary')).toContainText('paused');
  await expect(group.locator('details')).not.toHaveAttribute('open', '');
  await group.locator('summary').click();
  const de = card(page, 'de');
  await expect(de.locator('.study-overview__status-label')).toHaveText('Study status: Paused');
  await expect(de.locator('.study-overview__due')).toHaveText(/\b(Done|Nothing yet|\d+ cards? left|Cards unavailable)\b/);
  await expect(de.getByRole('link', { name: 'Continue German' })).toHaveAttribute('href', '/de/study');
  await expect(de.getByRole('link', { name: /^Marked known words in German, / })).toHaveAttribute('href', '/de/corpus/held#study-known-marks-heading');
  await expect(de.getByRole('link', { name: 'Details', exact: true })).toHaveAttribute('href', '/de/study/details');
});

test('the Study status switch works without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, viewport: test.info().project.use.viewport ?? undefined, colorScheme: test.info().project.use.colorScheme ?? undefined });
  const page = await context.newPage();
  try {
    await signIn(page);
    await acquireAll(page);
    await page.goto('/it/study/details');
    await page.getByRole('group', { name: 'Italian Study status: Acquiring' }).getByRole('button', { name: 'Paused' }).click();
    await expect(page).toHaveURL(/\/it\/study\/details\?saved=status$/);
    await expect(page.locator('#study-details-notice')).toHaveText('Italian is now Paused.');
    await page.goto('/study');
    await page.locator('.study-overview__paused summary').click();
    await expect(card(page, 'it').locator('.study-overview__status-label')).toHaveText('Study status: Paused');
  } finally {
    await context.close();
  }
});

test('the compact card keeps 44px targets and fits the screen', async ({ page }) => {
  test.skip(!isCompact(test.info().project.name), 'the stacked card is the compact layout');
  await signIn(page);
  await acquireAll(page);
  const de = card(page, 'de');
  for (const control of [
    de.getByRole('link', { name: 'Continue German' }),
    de.getByRole('link', { name: /^Marked known words in German, / }),
    de.getByRole('link', { name: 'Details', exact: true }),
  ]) {
    const box = await control.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
  }
  await expectNoPageOverflow(page);
});

test('the overview keeps readable contrast in this colour scheme', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  await choose(page, 'de', 'Maintaining');
  await page.goto('/study');
  const de = card(page, 'de');
  const samples = [
    de.locator('.study-overview__language'),
    de.locator('.study-overview__figures dt').first(),
    de.locator('.study-overview__due'),
    de.locator('.study-overview__status-label'),
    de.locator('.study-overview__link'),
    de.locator('.study-overview__known-marks'),
    de.locator('.study-overview__details'),
    page.locator('.study-overview__more'),
  ];
  for (const sample of samples) {
    await sample.scrollIntoViewIfNeeded();
    await expect(sample).toBeVisible();
    expect(await sample.evaluate(renderedTextContrast), await sample.evaluate(element => element.outerHTML.slice(0, 80))).toBeGreaterThanOrEqual(4.5);
  }
  expect(await de.getByRole('link', { name: 'Continue German' }).evaluate(renderedTextContrast, true)).toBeGreaterThanOrEqual(3);
});
