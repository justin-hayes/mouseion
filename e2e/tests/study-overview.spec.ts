import { expect, signIn, test } from '../support/test';

test.describe('Study tab opens the Study overview', () => {
  test('lists both languages and a language with nothing planned opens its empty Today', async ({ page }) => {
    await signIn(page);
    const navigation = page.getByRole('navigation', { name: 'Primary navigation' });
    await navigation.getByRole('link', { name: /^Study/ }).click();
    await expect(page).toHaveURL(url => url.pathname === "/study");
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('aria-current', 'page');

    const german = page.locator('#study-overview .study-overview__row[data-language="de"]');
    const italian = page.locator('#study-overview .study-overview__row[data-language="it"]');
    await expect(german).toHaveCount(1);
    await expect(italian).toHaveCount(1);
    await expect(german.getByRole('link', { name: 'Continue German' })).toHaveAttribute('href', '/de/study');
    await expect(german.getByRole('link', { name: /^Marked known words in German, / })).toHaveAttribute('href', '/de/corpus/held#study-known-marks-heading');
    await expect(german.getByRole('link', { name: 'Details', exact: true })).toHaveAttribute('href', '/de/study/details');
    await expect(german.locator('form[action="/study/status"]')).toHaveCount(0);
    await expect(german.locator('.study-overview__new-words')).toHaveCount(0);

    // Italian's plan has never held a card, so it is not finished: it shows
    // Nothing yet rather than Done, and its Study page shows the ordinary
    // empty state (ADR 0193 A4).
    await expect(italian.locator('.study-overview__due')).toHaveText('Nothing yet');
    await expect(page.locator('#study-overview-done')).toHaveCount(0);
    await italian.locator('.study-overview__link').click();
    await expect(page).toHaveURL(url => url.pathname === "/it/study");
    await expect(page.getByText('Nothing to study right now.')).toBeVisible();
    await expect(page.locator('#study-finished')).toHaveCount(0);
    await expect(page.locator('#study-completion-notice')).toHaveCount(0);
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('href', '/study');
    await expect(navigation.getByRole('link', { name: /^Study/ })).toHaveAttribute('aria-current', 'page');
  });
});
