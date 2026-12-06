import { expect, Page, signIn, test } from '../support/test';

// prepare pauses French, which the fixture gives a review and no Book, and opens
// German and Italian Today once each: opening Today is what prepares a
// language's new words, and a run only visits languages with a batch on hand.
async function prepare(page: Page) {
  await signIn(page);
  await page.goto('/study');
  await page.locator('.study-overview__row[data-language="fr"]').getByRole('button', { name: 'Paused' }).click();
  await page.goto('/de/study');
  await page.goto('/it/study');
}

test.describe('Study run', () => {
  test('Start all walks German then Italian and ends on All done for today', async ({ page }) => {
    await prepare(page);
    await page.goto('/study');
    // Below 48rem the focus card's action is the run's entry point; Start all
    // is hidden there.
    if (test.info().project.name.startsWith('compact')) {
      await page.getByRole('link', { name: 'Learn new words' }).click();
    } else {
      await page.getByRole('button', { name: 'Start all' }).click();
    }

    await expect(page).toHaveURL(url => url.pathname === '/de/study' && url.searchParams.get('run') === '1');
    await expect(page.locator('#study-run')).toHaveText('Start all: German, then Italian');
    await page.getByRole('button', { name: 'Not today' }).click();

    // The handoff takes Fluency's place.
    await expect(page.getByRole('heading', { name: 'German done' })).toBeVisible();
    await expect(page.locator('#study-run-next')).toHaveText('Next: Italian, 0 due');
    await expect(page.locator('#study-nothing-mature')).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'Stay for Fluency in German' })).toHaveAttribute('href', '/de/study');
    await expect(page.getByRole('link', { name: 'Stop' })).toHaveAttribute('href', '/study');

    // Stay for Fluency leaves the run: Today is plain, with Fluency.
    await page.getByRole('link', { name: 'Stay for Fluency in German' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('run'));
    await expect(page.locator('#study-run')).toHaveCount(0);
    await expect(page.locator('#study-nothing-mature')).toBeVisible();

    await page.goBack();
    await page.getByRole('link', { name: 'Continue to Italian' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/it/study' && url.searchParams.get('run') === '1');
    await expect(page.locator('#study-run')).toHaveText('Start all: Italian');

    // Revealing in place keeps the run: the answer page keeps run=1, and
    // grading the revealed cards stays in Italian until the batch is done.
    await page.getByRole('button', { name: 'Learn these words' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/it/study' && url.searchParams.get('run') === '1');
    await page.keyboard.press('Space');
    await expect(page.locator('#study-gloss')).toBeVisible();
    await expect(page).toHaveURL(url => url.pathname === '/it/study' && url.searchParams.get('answer') === '1' && url.searchParams.get('run') === '1');
    await page.keyboard.press('2');
    await expect(page).toHaveURL(url => url.pathname === '/it/study' && url.searchParams.get('run') === '1' && !url.searchParams.has('answer'));
    await expect(page.locator('#study-run')).toHaveText('Start all: Italian');
    await page.keyboard.press('Space');
    await page.keyboard.press('2');
    await expect(page).toHaveURL(url => url.pathname === '/it/study' && url.searchParams.get('run') === '1' && url.searchParams.get('batch') === 'done');
    await page.getByRole('link', { name: 'Continue' }).click();

    await expect(page.getByRole('heading', { name: 'All done for today' })).toBeVisible();
    await page.getByRole('link', { name: 'Back to Study' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/study');
    await expect(page.getByRole('button', { name: 'Start all' })).toHaveCount(0);
  });
});
