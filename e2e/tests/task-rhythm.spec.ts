import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('compact task rhythm', () => {
  test('a Book that needs attention keeps its identity, state, time, details and recovery together', async ({ page }) => {
    await signIn(page);
    await page.goto('/activity');

    const card = page.locator('#activity-book-fixture-unusable-file');
    await expect(card.getByRole('heading', { name: 'Unbrauchbare Datei' })).toBeVisible();
    await expect(card.locator('.status-pill')).toHaveText('New file');
    await expect(card.locator('.activity-card__meta').last()).toHaveText(/^Found today, \d\d:\d\d$/);
    await card.getByText('Technical details', { exact: true }).click();
    const details = card.getByRole('region', { name: 'Jobs for Unbrauchbare Datei' });
    await expect(details).toContainText('Created (UTC)');
    await expect(details).toContainText('Attempt');
    await expect(details).toContainText('source_format_unknown');
    await expect(card.getByRole('link', { name: 'How to push again' })).toBeVisible();

    await page.goto('/jobs');
    await expect(page.locator('#activity-attention')).toContainText('Fehlgeschlagene Analyse');
  });
});
