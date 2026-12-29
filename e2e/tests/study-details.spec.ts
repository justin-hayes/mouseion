import { expect, signIn, test } from '../support/test';

test.describe('Study details page', () => {
  test('is reachable from the overview row and the session header and holds settings and links', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');
    const row = page.locator('#study-overview .study-overview__row[data-language="de"]');
    const details = row.getByRole('link', { name: 'Details' });
    await expect(details).toHaveAttribute('href', '/de/study/details');
    await details.click();

    await expect(page).toHaveURL(/\/de\/study\/details$/);
    await expect(page.getByRole('heading', { level: 1, name: 'Study details' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Back to Study' })).toHaveAttribute('href', '/de/study');
    await expect(page.getByRole('group', { name: 'German Study status: Acquiring' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Acquiring', exact: true })).toBeDisabled();
    await expect(page.getByRole('combobox', { name: 'New words a day' })).toHaveValue('10');
    await expect(page.getByRole('link', { name: 'Reported words in German' })).toHaveAttribute('href', '/de/study/reports');
    await expect(page.getByRole('link', { name: /^Discarded words in German, / })).toHaveAttribute('href', '/de/corpus/held#study-discards-heading');
    await expect(page.getByRole('link', { name: /^Marked known words in German, / })).toHaveAttribute('href', '/de/corpus/held#study-known-marks-heading');
    await expect(page.getByRole('link', { name: 'Study evidence for German' })).toHaveAttribute('href', '/de/study/evidence');

    await page.goto('/de/study');
    const headerDetails = page.getByRole('link', { name: 'Details' });
    await expect(headerDetails).toHaveAttribute('href', '/de/study/details');
    await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
    await headerDetails.click();
    await expect(page).toHaveURL(/\/de\/study\/details$/);
  });

  test('the status switch and New words a day work without JavaScript and return with a message', async ({ browser, baseURL }) => {
    const context = await browser.newContext({
      baseURL,
      javaScriptEnabled: false,
      viewport: test.info().project.use.viewport ?? undefined,
      colorScheme: test.info().project.use.colorScheme ?? undefined,
    });
    const page = await context.newPage();
    try {
      await signIn(page);
      await page.goto('/de/study/details');
      await page.getByRole('group', { name: 'German Study status: Acquiring' }).getByRole('button', { name: 'Paused' }).click();
      await expect(page).toHaveURL(/\/de\/study\/details\?saved=status$/);
      await expect(page.locator('#study-details-notice')).toHaveText('German is now Paused.');
      await expect(page.getByRole('group', { name: 'German Study status: Paused' }).getByRole('button', { name: 'Paused' })).toBeDisabled();

      await page.getByRole('combobox', { name: 'New words a day' }).selectOption('20');
      await page.getByRole('button', { name: 'Save' }).click();
      await expect(page).toHaveURL(/\/de\/study\/details\?saved=new-words-per-day-next-day$/);
      await expect(page.locator('#study-details-notice')).toHaveText('German: New words a day is now 20. The extra words start with your next Study day.');
      await expect(page.getByRole('combobox', { name: 'New words a day' })).toHaveValue('20');

      await page.getByRole('combobox', { name: 'New words a day' }).selectOption('5');
      await page.getByRole('button', { name: 'Save' }).click();
      await expect(page).toHaveURL(/\/de\/study\/details\?saved=new-words-per-day$/);
      await expect(page.locator('#study-details-notice')).toHaveText('German: New words a day is now 5.');

      await page.getByRole('group', { name: 'German Study status: Paused' }).getByRole('button', { name: 'Acquiring' }).click();
      await expect(page).toHaveURL(/\/de\/study\/details\?saved=status-next-day$/);
      await expect(page.locator('#study-details-notice')).toHaveText('German is now Acquiring. New cards start with your next Study day.');
    } finally {
      await context.close();
    }
  });
});
