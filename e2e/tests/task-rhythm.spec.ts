import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test.describe('compact task rhythm', () => {
  test('job status keeps its task identity, timestamps, progress, and recovery together', async ({ page }) => {
    await signIn(page);
    await page.goto('/jobs/43');

    const status = page.locator('#job-status');
    await expect(page.getByRole('heading', { name: /Analysis job #\d+/ })).toBeVisible();
    await expect(status).toContainText('Failed');
    await expect(status.locator('.operational-metadata')).toContainText('Created');
    await expect(status.locator('.operational-metadata')).toContainText('Attempt');
    await expect(status.locator('.operational-metadata')).toContainText('Fehlgeschlagene Analyse');
    await expect(status.getByRole('progressbar')).toBeVisible();
    await expect(status.getByRole('button', { name: 'Retry analysis' })).toBeVisible();

    await page.goto('/jobs');
    await expect(page.getByRole('region', { name: 'Book preparations' })).toContainText('Fehlgeschlagene Analyse');
  });
});
