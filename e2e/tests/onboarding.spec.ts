import { expect, Locator, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The new-user checklist (doc/design/redesign/designs/Onboarding.dc.html) and
// the empty states (EmptyStates.dc.html). The fixture server is started with no
// Book in Reading and no word in Study (MOUSEION_FIXTURE_EMPTY_LEARNER), the
// learner a fresh install has.
const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.includes('compact');

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

// expectReadableEmptyState checks what an Empty state promises: the dashed
// outline, one sentence, one real action, readable text in either theme and
// a touch-sized action.
async function expectEmptyState(page: Page, scope: Locator, heading: string, action: { name: string; href: string | RegExp }) {
  const state = scope.locator('.empty-state').first();
  await expect(state).toBeVisible();
  await expect(state.getByRole('heading', { level: 2, name: heading })).toBeVisible();
  await expect(state).toHaveCSS('border-top-style', 'dashed');
  await expect(state.locator('.empty-state__icon svg')).toBeVisible();
  const link = state.getByRole('link', { name: action.name });
  await expect(link).toHaveAttribute('href', action.href);
  expect((await link.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  expect(await contrast(state.locator('h2'))).toBeGreaterThanOrEqual(4.5);
  expect(await contrast(state.locator('p'))).toBeGreaterThanOrEqual(4.5);
  expect(await contrast(link)).toBeGreaterThanOrEqual(4.5);
  await expectNoPageOverflow(page);
}

test.describe('new-user checklist', () => {
  test('a fresh learner sees three steps derived from what they have', async ({ page }) => {
    await signIn(page);
    await expect(page.getByRole('heading', { level: 1, name: "Let's set up your reading desk" })).toBeVisible();
    await expect(page.getByText('Welcome, fixture-learner')).toBeVisible();
    // The checklist replaces the Reading masthead and its empty state.
    await expect(page.getByRole('heading', { level: 1, name: 'Reading', exact: true })).toHaveCount(0);
    await expect(page.getByText('Find your first Book')).toHaveCount(0);

    const steps = page.getByRole('list', { name: 'Setup steps' }).getByRole('listitem');
    await expect(steps).toHaveCount(3);
    await expect(steps.nth(0)).toHaveAttribute('data-step-state', 'todo');
    await expect(steps.nth(0)).toHaveAttribute('aria-current', 'step');
    await expect(steps.nth(1)).toHaveAttribute('data-step-state', 'todo');
    await expect(steps.nth(2)).toHaveAttribute('data-step-state', 'locked');
    await expect(steps.nth(0).getByRole('link', { name: 'Browse the Catalog' })).toHaveAttribute('href', '/catalogs');
    await expect(steps.nth(0).getByRole('link', { name: 'Connect Calibre' })).toHaveAttribute('href', '/devices#connect-calibre');
    await expect(steps.nth(1).getByRole('link', { name: 'Connect e-reader' })).toHaveAttribute('href', '/devices#connect-ereader');
    await expect(steps.nth(1)).toContainText('Optional');
    await expect(steps.nth(2)).toContainText('After step 1');
    await expect(steps.nth(2).getByRole('link')).toHaveCount(0);
  });

  test('every action leads to a real page', async ({ page }) => {
    await signIn(page);
    await page.getByRole('link', { name: 'Browse the Catalog' }).click();
    await expect(page).toHaveURL(/\/catalogs/);

    await page.goBack();
    await page.getByRole('link', { name: 'Connect e-reader' }).click();
    await expect(page).toHaveURL(/\/devices#connect-ereader$/);
    await expect(page.locator('#connect-ereader')).toBeVisible();
  });

  test('text is readable and the page fits, in the light and dark themes and when compact', async ({ page }) => {
    await signIn(page);
    const steps = page.getByRole('list', { name: 'Setup steps' }).getByRole('listitem');
    for (const index of [0, 1, 2]) {
      expect(await contrast(steps.nth(index).locator('h2'))).toBeGreaterThanOrEqual(4.5);
      expect(await contrast(steps.nth(index).locator('p'))).toBeGreaterThanOrEqual(4.5);
    }
    expect(await contrast(steps.nth(1).locator('.onboarding-step__tag'))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(steps.nth(2).locator('.onboarding-step__tag'))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(steps.nth(0).getByRole('link', { name: 'Browse the Catalog' }))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(steps.nth(0).getByRole('link', { name: 'Connect Calibre' }))).toBeGreaterThanOrEqual(4.5);

    const how = page.getByRole('complementary', { name: 'How Mouseion works' });
    await expect(how).toBeVisible();
    expect(await contrast(how.locator('h2'))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(how.locator('li span').nth(1))).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(how.locator('.onboarding__how-number').first())).toBeGreaterThanOrEqual(4.5);
    expect(await contrast(how.locator('.onboarding__how-note'))).toBeGreaterThanOrEqual(4.5);

    for (const link of await steps.getByRole('link').all()) {
      expect((await link.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }
    await expectNoPageOverflow(page);
    if (isCompact()) {
      // The steps stack above the note and use the whole width.
      const box = (await steps.first().boundingBox())!;
      expect(box.width).toBeGreaterThan(300);
      expect(box.x).toBeGreaterThanOrEqual(0);
    }
  });
});

test.describe('empty states', () => {
  test('Study with no book says to add one first', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    await expectEmptyState(page, page.locator('#study-overview-empty'), 'Nothing to study yet', { name: 'Browse the Catalog', href: '/catalogs' });
    await expect(page.locator('#study-overview-empty')).toContainText('Study picks words from the books you read. Add a book first, then come back here.');
  });

  test('Activity with nothing running is quiet and points to the Catalog', async ({ page }) => {
    await signIn(page);
    await page.goto('/activity');
    await expectEmptyState(page, page.locator('#activity-empty'), 'All quiet', { name: 'Browse the Catalog', href: '/catalogs' });
    await expect(page.locator('#activity-empty')).toContainText('Nothing is being prepared right now.');
  });

  test('Devices with nothing connected offers the connect form', async ({ page }) => {
    await signIn(page);
    await page.goto('/devices');
    await expectEmptyState(page, page.locator('#connected'), 'No e-reader connected', { name: 'Connect e-reader', href: '#connect-ereader' });
    await page.locator('#connected').getByRole('link', { name: 'Connect e-reader' }).click();
    await expect(page).toHaveURL(/\/devices#connect-ereader$/);
  });
});
