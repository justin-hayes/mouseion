import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// The seeded German page lists the words the learner has met, most common
// first, as the citation headword and its part of speech, and nothing else
// (ADR 0179 §2).
test.describe('Study Screening', () => {
  test('the Study page links to the words waiting, and the page shows them in order', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');
    // A batch on offer takes the focus layout; declining it shows Today's
    // details, the Screening link among them.
    await page.getByRole('button', { name: 'Not today' }).click();

    await expect(page.locator('#study-screening-link')).toHaveCount(0);
    const link = page.locator('#study-checklist-link');
    await expect(link).toBeVisible();
    await expect(link.locator('#study-checklist-link-most-common')).toHaveText('42 common words to check · 0 words checked');

    await page.goto('/de/study/screening');
    await expect(page).toHaveURL(/\/de\/study\/screening/);
    await expect(page.locator('#study-screening-heading')).toHaveText('Words waiting');
    await expect(page.locator('#study-screening-count')).toHaveText('Showing 40 of 42 words waiting to be screened.');
    const words = page.locator('#study-screening-words > li');
    await expect(words).toHaveCount(40);
    await expect(words.nth(0)).toContainText('das Haus');
    await expect(words.nth(1)).toContainText('Hund');
    await expect(words.nth(2)).toContainText('der Tisch');
    await expect(words.nth(3)).toContainText('das Fenster');
    await expect(words.first().locator('.study-screening__pos')).toHaveText('Noun');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);
  });

  test('a language with no words to screen shows the empty state and no link', async ({ page }) => {
    await signIn(page);

    // French has Study progress and no Book, so it is Acquiring with frequency
    // data but nothing met in Read text. Declining the batch reaches Today's
    // details, where its offered sources show zero figures.
    await page.goto('/fr/study');
    const decline = page.getByRole('button', { name: 'Not today' });
    if ((await decline.count()) > 0) {
      await decline.first().click();
    }
    await expect(page.locator('#study-screening-link')).toHaveCount(0);
    await expect(page.locator('#study-checklist-link')).toBeVisible();
    await expect(page.locator('#study-checklist-link-most-common')).toHaveText('0 common words to check · 0 words checked');

    await page.goto('/fr/study/screening');
    await expect(page.getByRole('heading', { name: 'No words left to screen' })).toBeVisible();
    await expect(page.locator('#study-screening-words')).toHaveCount(0);
  });

  test.describe('without JavaScript', () => {
    test.use({ javaScriptEnabled: false });

    test('the seed page is a plain list the server renders', async ({ page }) => {
      await signIn(page);
      await page.goto('/de/study/screening');
      await expect(page.locator('#study-screening-words > li')).toHaveCount(40);
      await expect(page.locator('#study-screening-count')).toHaveText('Showing 40 of 42 words waiting to be screened.');
      await expect(page.locator('#study-screening-words input[type=checkbox]:checked')).toHaveCount(0);

      // A word toggles to Not yet and back with no script behind it.
      const toggle = page.locator('#study-screening-words > li').first().getByRole('checkbox', { name: /Not yet/ });
      await toggle.check();
      await expect(toggle).toBeChecked();
      await toggle.uncheck();
      await expect(toggle).not.toBeChecked();

      // Every word also offers its own Discard answer, unchecked by default.
      await expect(page.getByRole('checkbox', { name: 'Discard Tisch (noun) everywhere' })).not.toBeChecked();
    });
  });

  // This test answers the whole page, so it runs last: the fixture server is
  // shared by every test in this file and keeps the confirmed state.
  test('a word turns to Not yet, another is discarded, and confirming answers the rest', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/screening');
    await expect(page.locator('#study-screening-words > li')).toHaveCount(40);

    // A word turns to Not yet and back before the page is confirmed.
    const toggle = page.locator('#study-screening-words > li').nth(1).getByRole('checkbox', { name: /Not yet/ });
    await toggle.check();
    await expect(toggle).toBeChecked();
    await toggle.uncheck();
    await expect(toggle).not.toBeChecked();

    // One word is Discarded, so it leaves Screening and Study with the rest
    // answered Already known (ADR 0179 §10).
    await page.getByRole('checkbox', { name: 'Discard Tisch (noun) everywhere' }).check();
    await page.getByRole('button', { name: 'Confirm' }).click();

    // Confirming a full page lands on the next one, which holds the words the
    // page could not show.
    await expect(page).toHaveURL(/\/de\/study\/screening/);
    await expect(page.locator('#study-screening-words > li')).toHaveCount(2);
    await expect(page.locator('#study-screening-count')).toHaveText('2 words waiting to be screened.');

    // Confirming the next page reaches the empty state: every waiting word was
    // answered.
    await page.getByRole('button', { name: 'Confirm' }).click();
    await expect(page).toHaveURL(/\/de\/study\/screening/);
    await expect(page.getByRole('heading', { name: 'No words left to screen' })).toBeVisible();
    await expect(page.locator('#study-screening-words')).toHaveCount(0);

    await page.goto('/de/corpus');
    await expect(page.locator('#study-discards')).toContainText('Tisch');

    await page.goto('/de/study');
    await expect(page.locator('#study-screening-link')).toHaveCount(0);
    await expect(page.locator('#study-checklist-link-most-common')).toHaveText('0 common words to check · 41 words checked');
  });
});
