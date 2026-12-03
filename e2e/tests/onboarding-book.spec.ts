import { expect, signIn, test } from '../support/test';

// The new-user checklist beside a Book (doc/design/redesign/designs/Onboarding.dc.html).
// The fixture server is started with one unstarted To Read Book and no word in
// Study (MOUSEION_FIXTURE_EMPTY_LEARNER=to-read): the checklist stays until the
// learner starts a Book or finishes all three steps.
test.describe('new-user checklist beside a Book', () => {
  test('stays visible with step 1 done and the Book list below it', async ({ page }) => {
    await signIn(page);
    await expect(page.getByRole('heading', { level: 1, name: "Let's set up your reading desk" })).toBeVisible();

    const steps = page.getByRole('list', { name: 'Setup steps' }).getByRole('listitem');
    await expect(steps).toHaveCount(3);
    await expect(steps.nth(0)).toHaveAttribute('data-step-state', 'done');
    await expect(steps.nth(0).getByRole('link')).toHaveCount(0);
    await expect(steps.nth(1)).toHaveAttribute('data-step-state', 'todo');
    await expect(steps.nth(2)).toHaveAttribute('data-step-state', 'todo');
    await expect(steps.nth(1)).toHaveAttribute('aria-current', 'step');
    await expect(steps.nth(2).getByRole('link', { name: 'Open Study' })).toHaveAttribute('href', '/study');

    const book = page.getByRole('link', { name: 'Der erste Band' });
    await expect(book).toBeVisible();
    const checklistBox = (await page.locator('#onboarding-title').boundingBox())!;
    const bookBox = (await book.boundingBox())!;
    expect(bookBox.y).toBeGreaterThan(checklistBox.y);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test('step 3 leads to Study', async ({ page }) => {
    await signIn(page);
    await page.getByRole('link', { name: 'Open Study' }).click();
    await expect(page).toHaveURL(/\/study/);
  });
});
