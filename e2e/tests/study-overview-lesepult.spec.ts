import { expect, Page, signIn, test } from '../support/test';
import { finishToday } from '../support/study';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Study overview (doc/design/redesign/designs/Study.dc.html and
// StudyMobile.dc.html): a card per language with the Study status switch.
function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

const card = (page: Page, language: string) => page.locator(`#study-overview .study-overview__row[data-language="${language}"]`);

// choose sets a language's Study status through its form. The fixture server
// is shared by the specs of this file, so every test starts from a known state.
async function choose(page: Page, language: string, status: string) {
  const button = card(page, language).getByRole('button', { name: status, exact: true });
  if (!(await button.isVisible())) await page.locator('.study-overview__paused summary').click();
  if (await button.isEnabled()) await button.click();
  await expect(card(page, language).getByRole('button', { name: status, exact: true })).toBeDisabled();
}

async function acquireAll(page: Page) {
  await page.goto('/study');
  for (const language of ['de', 'it', 'fr', 'grc']) await choose(page, language, 'Acquiring');
  await page.goto('/study');
}

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

test('a card names the Study status control and describes each status in the glossary terms', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  const de = card(page, 'de');
  await expect(de.getByRole('heading', { level: 2, name: 'German' })).toBeVisible();
  const group = de.getByRole('group', { name: 'German Study status: Acquiring' });
  await expect(group.getByRole('button', { name: 'Acquiring' })).toHaveAttribute('aria-pressed', 'true');
  await expect(group.getByRole('button', { name: 'Maintaining' })).toHaveAttribute('aria-pressed', 'false');
  await expect(group.getByRole('button', { name: 'Paused' })).toHaveAttribute('aria-pressed', 'false');
  await expect(de.getByText('Study status for German')).toBeVisible();
  await expect(page.getByText(/\bmode\b/i)).toHaveCount(0);
  await expect(de.getByText('Today plans new words up to New words a day, blended into the reviews.')).toBeVisible();
  const maintaining = de.getByText('Today offers its reviews and finishes; no new words.');
  const paused = de.getByText('Its reviews still fall due.');
  if (isCompact(test.info().project.name)) {
    // Compact screens show the meaning of the chosen status only.
    await expect(maintaining).toBeHidden();
    await expect(paused).toBeHidden();
  } else {
    await expect(maintaining).toBeVisible();
    await expect(paused).toBeVisible();
  }
  await expect(de.getByRole('link', { name: 'Reported words in German' })).toHaveAttribute('href', '/de/study/reports');
  await expect(de.getByRole('link', { name: 'Continue German' })).toHaveAttribute('href', '/de/study');
  await expect(de.locator('.study-overview__new-words')).toHaveText(/^(none|\d+ words?)$/);
});

test('choosing a Study status posts the form and the card shows it', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  const de = card(page, 'de');
  await de.getByRole('button', { name: 'Maintaining' }).click();
  await expect(page.locator('#study-status-notice')).toHaveText('German is now Maintaining.');
  await expect(card(page, 'de').getByRole('group', { name: 'German Study status: Maintaining' })).toBeVisible();
  await expect(card(page, 'de').getByRole('button', { name: 'Maintaining' })).toHaveAttribute('aria-pressed', 'true');
  await expect(card(page, 'de').locator('.study-overview__new-words')).toHaveText(/\d+ words?/);
  await expectNoPageOverflow(page);
});

test('the Study status switch works without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false, viewport: test.info().project.use.viewport ?? undefined, colorScheme: test.info().project.use.colorScheme ?? undefined });
  const page = await context.newPage();
  try {
    await signIn(page);
    await page.goto('/study');
    await choose(page, 'it', 'Acquiring');
    await page.goto('/study');
    await card(page, 'it').getByRole('button', { name: 'Paused' }).click();
    await expect(page.locator('#study-status-notice')).toHaveText('Italian is now Paused.');
    await expect(page.locator('.study-overview__paused summary')).toContainText('paused');
  } finally {
    await context.close();
  }
});

test('the done state names the next Study day once nothing is left to study', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  await expect(page.locator('#study-overview-done')).toHaveCount(0);
  await finishToday(page);
  await page.goto('/study');
  for (const language of ['de', 'it', 'fr', 'grc']) await choose(page, language, 'Maintaining');
  const done = page.locator('#study-overview-done');
  await expect(done.getByRole('heading', { name: "You're done for today" })).toBeVisible();
  await expect(done).toContainText('No reviews are due. Your next ones start with the next Study day, at 5:00.');
  await expect(done.getByRole('link', { name: 'Back to reading' })).toHaveAttribute('href', /\/reading$/);
  // The cards stay, so a status can be changed back.
  await expect(card(page, 'de')).toBeVisible();
  await expectNoPageOverflow(page);
});

test('the compact card keeps 44px targets and fits the screen', async ({ page }) => {
  test.skip(!isCompact(test.info().project.name), 'the stacked card is the compact layout');
  await signIn(page);
  await acquireAll(page);
  const de = card(page, 'de');
  for (const control of [de.getByRole('button', { name: 'Maintaining' }), de.getByRole('button', { name: 'Paused' }), de.getByRole('link', { name: 'Continue German' }), de.getByRole('link', { name: 'Reported words in German' })]) {
    const box = await control.boundingBox();
    expect(box?.height).toBeGreaterThanOrEqual(44);
  }
  const switchBox = await de.locator('.study-overview__switch').boundingBox();
  const cardBox = await de.boundingBox();
  expect(switchBox!.width).toBeGreaterThan(cardBox!.width * 0.8);
  await expectNoPageOverflow(page);
});

test('the overview keeps readable contrast in this colour scheme', async ({ page }) => {
  await signIn(page);
  await acquireAll(page);
  const de = card(page, 'de');
  const samples = [
    de.locator('.study-overview__language'),
    de.locator('.study-overview__figures dt').first(),
    de.locator('.study-overview__due'),
    de.locator('.study-overview__new-words'),
    de.locator('.study-overview__status-label'),
    de.getByRole('button', { name: 'Acquiring' }),
    de.getByRole('button', { name: 'Maintaining' }),
    de.locator('.study-overview__meaning[data-current]'),
    de.getByRole('link', { name: 'Reported words in German' }),
    de.getByRole('link', { name: 'Continue German' }),
    page.locator('.study-overview__more'),
  ];
  for (const sample of samples) {
    await sample.scrollIntoViewIfNeeded();
    await expect(sample).toBeVisible();
    expect(await sample.evaluate(renderedTextContrast), await sample.evaluate(element => element.outerHTML.slice(0, 80))).toBeGreaterThanOrEqual(4.5);
  }
  expect(await de.getByRole('link', { name: 'Continue German' }).evaluate(renderedTextContrast, true)).toBeGreaterThanOrEqual(3);
});
