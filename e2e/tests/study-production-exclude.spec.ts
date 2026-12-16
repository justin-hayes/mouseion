import { expect, signIn, test } from '../support/test';
import { openMore, revealInPlace } from '../support/study';

// The fixture server seeds an in-band Mature recognition card (buch, Zipf
// 4.2), so the recognition card's secondary actions offer Don't practise
// producing.
test.describe('Production choice on an in-band recognition card', () => {
  test("Don't practise producing excludes the word and Undo restores it", async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click());

    await openMore(page);
    const dontPractise = page.locator('#study-dont-practise-producing');
    await expect(dontPractise).toBeVisible();
    await expect(dontPractise).toContainText("Don't practise producing Buch (noun)");
    await expect(page.locator('#study-practise-producing')).toHaveCount(0);
    await dontPractise.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1' && !!url.searchParams.get('production-undo'));
    await expect(page.locator('#study-production-choice-undo')).toBeVisible();
    await expect(page.locator('#study-production-choice-undo')).toContainText('Stopped practising producing Buch (noun).');
    await expect(page.locator('.study-card__back')).toBeVisible();

    // Undo deletes the row when there was no earlier choice and returns to the
    // revealed card, now offering Don't practise producing again.
    await page.locator('#study-production-choice-undo-button').click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1' && !url.searchParams.has('production-undo'));
    await expect(page.locator('#study-production-choice-undo')).toHaveCount(0);
    await expect(page.locator('.study-card__back')).toBeVisible();
    await openMore(page);
    await expect(page.locator('#study-dont-practise-producing')).toBeVisible();
  });

  test.describe('without JavaScript', () => {
    test.use({ javaScriptEnabled: false });

    test("Don't practise producing excludes the word and Undo restores it", async ({ page }) => {
      await signIn(page);
      await page.goto('/de/study');
      await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
      await page.getByRole('button', { name: 'Show answer' }).click();
      await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1');
      await expect(page.locator('.study-card__back')).toBeVisible();

      await openMore(page);
      const dontPractise = page.locator('#study-dont-practise-producing');
      await expect(dontPractise).toBeVisible();
      await expect(dontPractise).toContainText("Don't practise producing Buch (noun)");
      await expect(page.locator('#study-practise-producing')).toHaveCount(0);
      await dontPractise.click();
      await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1' && !!url.searchParams.get('production-undo'));
      await expect(page.locator('#study-production-choice-undo')).toBeVisible();
      await expect(page.locator('.study-card__back')).toBeVisible();

      await page.locator('#study-production-choice-undo-button').click();
      await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('answer') === '1' && !url.searchParams.has('production-undo'));
      await expect(page.locator('#study-production-choice-undo')).toHaveCount(0);
      await expect(page.locator('.study-card__back')).toBeVisible();
      await openMore(page);
      await expect(page.locator('#study-dont-practise-producing')).toBeVisible();
    });
  });
});
