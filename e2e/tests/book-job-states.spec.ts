import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// The fixture server dates its running jobs from its own start, so elapsed
// times are matched as ranges rather than exact minutes.
test.describe('Book job states on Reading and the Book page', () => {
  test('a running analysis says how long it has run', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const row = page.locator('#book-row-fixture-running');
    await expect(row.locator('.library-book__evidence')).toHaveText(/^Analysis running for 1[2-9] min\.$/);
    await expect(row.locator('.library-book__evidence')).not.toContainText('UTC');
    await expect(row.locator('[data-needs-action]')).toHaveCount(0);

    await page.goto('/books/fixture-running');
    await expect(page.locator('#book-detail-analysis .library-book__evidence')).toHaveText(/^Analysis running for 1[2-9] min\.$/);
  });

  test('a run past its threshold is taking longer than usual and needs action', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const row = page.locator('#reading-attention #book-row-fixture-reanalysis-running');
    await expect(row.locator('.attention-row__message')).toContainText(
      /Re-analysis running for 2\d min\. Taking longer than usual · Usually takes about 10 minutes\./,
    );
    await expect(row.locator('.attention-row__state')).toHaveText('· taking longer than usual');
    await expect(row.getByRole('button', { name: /^(Retry|Restart) / })).toHaveCount(0);

    await page.goto('/de/reading?filter=needs-action');
    await expect(page.locator('#book-row-fixture-reanalysis-running')).toHaveCount(1);
  });

  test('an orphaned analysis stopped unexpectedly, needs action and offers Restart', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading?filter=needs-action');
    const row = page.locator('#reading-attention #book-row-fixture-orphaned');
    await expect(row.locator('.attention-row__message')).toHaveText(
      'Analysis stopped unexpectedly. The analysis job disappeared partway through.',
    );
    await expect(row.locator('.attention-row__state')).toHaveText('· stopped unexpectedly');
    const restart = row.getByRole('button', { name: 'Restart analysis', exact: true });
    await expect(restart).toBeVisible();
    await expect(restart.locator('xpath=..')).toHaveAttribute('action', '/reading/books/fixture-orphaned/reanalyze');

    await page.goto('/books/fixture-orphaned');
    const analysis = page.locator('#book-detail-analysis');
    await expect(analysis.locator('.library-book__evidence')).toHaveText(
      'Analysis stopped unexpectedly. The analysis job disappeared partway through.',
    );
    await expect(analysis.getByRole('button', { name: 'Restart analysis', exact: true })).toBeVisible();
  });

  test('a failed publication is its own state with Retry and needs action', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading');
    const row = page.locator('#reading-attention #book-row-fixture-publication-failed');
    await expect(row.locator('.attention-row__message')).toHaveText(
      "Couldn't save analysis. The analysis finished but publishing it failed.",
    );
    await expect(row.locator('.attention-row__state')).toHaveText("· couldn't save analysis");
    const retry = row.getByRole('button', { name: 'Retry analysis', exact: true });
    await expect(retry).toBeVisible();
    await expect(retry.locator('xpath=..')).toHaveAttribute('action', '/reading/books/fixture-publication-failed/reanalyze');

    await page.goto('/de/reading?filter=needs-action');
    await expect(page.locator('#book-row-fixture-publication-failed')).toHaveCount(1);
  });

  test('a cancelled analysis needs action and starts again', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/reading?filter=needs-action');
    const row = page.locator('#reading-attention #book-row-fixture-cancelled');
    await expect(row.locator('.attention-row__state')).toHaveText('· analysis cancelled');
    await expect(row.locator('.attention-row__message')).toHaveText(
      'Analysis cancelled. Start it again when you want to read this book.',
    );
    const startAgain = row.getByRole('button', { name: 'Start again', exact: true });
    await expect(startAgain).toBeVisible();
    await expect(startAgain.locator('xpath=..')).toHaveAttribute('action', '/reading/books/fixture-cancelled/reanalyze');
  });
});
