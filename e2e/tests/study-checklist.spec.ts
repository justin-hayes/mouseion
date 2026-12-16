import { expect, Page, test } from '../support/test';
import { openMore } from '../support/study';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// The Checklist landing page lists the language's sources, and each source
// starts on its present-tense Checklist page (ADR 0191 §1-§3).
test.describe('Study Checklist', () => {
  test('the Study page, Done page and overview row show one Checklist link with each offered source figure', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    // A New-word batch on offer takes the focus layout; declining it reaches
    // the Done page with Today's details.
    await expect(page.locator('#study-finished')).toBeVisible();
    await expect(page.locator('#study-done-priming')).toHaveCount(0);
    await expect(page.locator('#study-checklist-link')).toHaveCount(1);

    const link = page.locator('#study-checklist-link');
    const checklistLink = link.getByRole('link', { name: 'Checklist' });
    await expect(checklistLink).toBeVisible();
    await expect(checklistLink).toHaveAttribute('href', '/de/study/checklist');
    await expect(link.locator('#study-checklist-link-coming-up')).toHaveText('12 coming up in Der lange Weg nach Hause');
    await expect(link.locator('#study-checklist-link-most-common')).toHaveText('42 common words to check · 0 words checked');

    await page.goto('/study');
    const row = page.locator('#study-language-de');
    const overviewLink = row.locator('.study-overview__checklist');
    await expect(overviewLink).toBeVisible();
    await expect(overviewLink).toHaveAttribute('href', '/de/study/checklist');
    await expect(overviewLink).toHaveAttribute('aria-label', 'Checklist for German: 12 coming up in Der lange Weg nach Hause · 42 common words to check · 0 words checked');
    await expect(overviewLink).toContainText('Checklist');
    await expect(overviewLink.locator('#study-checklist-link-coming-up')).toHaveText('12 coming up in Der lange Weg nach Hause');
    await expect(overviewLink.locator('#study-checklist-link-most-common')).toHaveText('42 common words to check · 0 words checked');
    await expect(row.locator('.study-overview__priming')).toHaveCount(0);
  });

  test('the landing page starts Most common, which shows the words in order', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/checklist');

    await expect(page.locator('#study-checklist-most-common-waiting')).toHaveText('42 words waiting');
    await expect(page.locator('#study-checklist-most-common-checked')).toHaveText('0 words checked');
    await expect(page.locator('#study-checklist-coming-up-book')).toContainText('Der lange Weg nach Hause');
    await expect(page.locator('#study-checklist-coming-up-spans input[type=radio]')).toHaveCount(3);
    await expect(page.locator('#study-checklist-coming-up-spans input[type=radio]').nth(1)).toBeChecked();
    await expect(page.locator('#study-checklist-coming-up-start')).toBeVisible();
    await page.locator('#study-checklist-most-common-start').click();

    await expect(page).toHaveURL(/\/de\/study\/checklist\/most-common$/);
    await expect(page.locator('#study-checklist-heading')).toHaveText('Most common');
    await expect(page.locator('#study-checklist-count')).toHaveText('Showing 40 of 42 words.');
    const words = page.locator('#study-checklist-words > li');
    await expect(words).toHaveCount(40);
    await expect(words.nth(0)).toContainText('das Haus');
    await expect(words.nth(1)).toContainText('Hund');
    await expect(words.nth(2)).toContainText('der Tisch');
    await expect(words.nth(3)).toContainText('das Fenster');
    await expect(words.first().locator('.study-checklist__pos')).toHaveText('Noun');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);
  });

  test('Coming up checks its words on a Checklist page then serves Not-yet Primer cards', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/checklist');

    await expect(page.locator('#study-checklist-coming-up-book')).toContainText('Der lange Weg nach Hause');
    const spans = page.locator('#study-checklist-coming-up-spans input[type=radio]');
    await expect(spans).toHaveCount(3);
    await expect(spans.nth(1)).toBeChecked();
    await expect(page.locator('#study-checklist-coming-up-spans .study-checklist-coming-up__span-words')).toHaveText(['12 words', '12 words', '12 words']);
    await page.locator('#study-checklist-coming-up-start').click();

    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=/);
    const words = page.locator('#study-checklist-words > li');
    await expect(words).toHaveCount(12);
    await expect(page.locator('#study-checklist-count')).toHaveText('12 words.');
    await expect(words.first()).toContainText('Garten');
    await expect(words.first().locator('.study-checklist__pos')).toHaveText('Noun');
    await expect(page.locator('.study-card__sentence')).toHaveCount(0);

    // The first word is Not yet, the second Discarded, and the rest Already
    // known (the page's default).
    await words.nth(0).getByRole('checkbox', { name: /Not yet/ }).check();
    await words.nth(1).getByRole('checkbox', { name: /Discard/ }).check();
    await page.locator('#study-checklist-confirm').click();

    await expect(page.locator('#study-primer-headword')).toHaveText('Garten');
    await expect(page.locator('#study-checklist-coming-up-progress-label')).toHaveText('Word 1 of 1');
    await expect(page.locator('#study-primer-already-known')).toHaveCount(0);
    await expect(page.locator('#study-pre-screened')).toHaveCount(0);
    await expect(page.getByRole('button', { name: /Already known/ })).toHaveCount(0);
    await expect(page.getByText('Already known')).toHaveCount(0);
    await expect(page.locator('#study-more')).toHaveCount(0);
    await expect(page.locator('#study-primer-discard')).toHaveCount(0);
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-primer-gloss')).toHaveText('the meaning of garten');
    await expect(page.getByRole('button', { name: /^Again/ })).toBeVisible();
    await expect(page.getByRole('button', { name: /^Got it/ })).toBeVisible();
    await expect(page.locator('#study-primer-discard')).toBeHidden();
    await openMore(page);
    const discard = page.locator('#study-primer-discard');
    await expect(discard).toHaveCount(1);
    await expect(discard).toBeVisible();
    await expect(discard).toContainText('Never study Garten (noun)');
    await expect(page.getByText('Already known')).toHaveCount(0);

    // Discard from the More menu leaves the card step and its Undo restores it.
    await discard.click();
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=.+&discarded=/);
    await expect(page.locator('#study-discarded')).toBeVisible();
    await expect(page.locator('#study-discarded')).toContainText('Discarded Garten (noun) everywhere.');
    await page.locator('#study-discarded-undo').click();
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=[^&]+$/);
    await expect(page.locator('#study-discarded')).toHaveCount(0);
    await expect(page.locator('#study-primer-headword')).toHaveText('Garten');

    // Again keeps the card in its session and as a word for a later session.
    await page.getByRole('button', { name: /^Again/ }).click();
    await expect(page.locator('#study-primer-headword')).toHaveText('Garten');
    await expect(page.locator('#study-more')).toHaveCount(0);
    await expect(page.locator('#study-primer-already-known')).toHaveCount(0);
    await expect(page.getByText('Already known')).toHaveCount(0);
    await page.getByRole('link', { name: 'Leave session' }).click();
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up$/);
  });

  test('Coming up Primer card reports a wrong word from its More menu', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/checklist');
    await page.locator('#study-checklist-coming-up-start').click();
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=/);
    const words = page.locator('#study-checklist-words > li');
    await words.first().getByRole('checkbox', { name: /Not yet/ }).check();
    await page.locator('#study-checklist-confirm').click();

    await expect(page.locator('#study-primer-headword')).toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#study-more')).toBeVisible();
    await expect(page.locator('#study-report')).toBeHidden();
    await openMore(page);
    await expect(page.locator('.study-report__form')).toBeHidden();
    await page.locator('#study-report > summary').click();
    await expect(page.locator('#study-report > summary')).toContainText(/^Report .+ \(noun\)$/);
    await expect(page.locator('.study-report__form')).toBeVisible();
    await expect(page.getByRole('radio', { name: /Wrong word/ })).toBeChecked();
    await expect(page.getByRole('radio', { name: /Unsuitable context/ })).toBeEnabled();
    await expect(page.locator('.study-report__form')).toContainText('unseen source sentence');
    await page.locator('.study-report__form .study-report__note textarea').fill('wrong lemma');
    await page.getByRole('button', { name: 'Send report' }).click();

    // The reported card leaves the Primer session and its count.
    await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=[^&]+$/);
    await expect(page.locator('#study-checklist-coming-up-done')).toBeVisible();
    await expect(page.locator('#study-primer-headword')).toHaveCount(0);

    // Reported words lists the Primer word with its remediation screen; Dismiss
    // releases it.
    await page.goto('/de/study/reports');
    const entry = page.locator('#study-reports li');
    await expect(entry).toHaveCount(1);
    await expect(entry).toContainText('wrong lemma');
    await expect(entry.getByRole('link', { name: 'Repair this word' })).toBeVisible();
    await entry.getByRole('button', { name: 'Dismiss' }).click();
    await expect(page.locator('#study-reports')).toHaveCount(0);
  });

  test.describe('without JavaScript', () => {
    test.use({ javaScriptEnabled: false });

    test('the landing and Checklist page are plain links and forms', async ({ page }) => {
      await signIn(page);
      await page.goto('/de/study/checklist');
      await expect(page.locator('#study-checklist-most-common-waiting')).toHaveText('42 words waiting');
      await page.locator('#study-checklist-most-common-start').click();

      await expect(page).toHaveURL(/\/de\/study\/checklist\/most-common$/);
      await expect(page.locator('#study-checklist-words > li')).toHaveCount(40);
      await expect(page.locator('#study-checklist-count')).toHaveText('Showing 40 of 42 words.');
      await expect(page.locator('#study-checklist-words input[type=checkbox]:checked')).toHaveCount(0);

      // A word toggles to Not yet and back with no script behind it.
      const toggle = page.locator('#study-checklist-words > li').first().getByRole('checkbox', { name: /Not yet/ });
      await toggle.check();
      await expect(toggle).toBeChecked();
      await toggle.uncheck();
      await expect(toggle).not.toBeChecked();

      // Every word also offers its own Discard answer, unchecked by default.
      const discard = page.getByRole('checkbox', { name: 'Discard Tisch (noun) everywhere' });
      await expect(discard).not.toBeChecked();

      // Confirming the page with no script records it and lands on the next
      // page, which holds the two words the page could not show.
      await discard.check();
      await page.locator('#study-checklist-confirm').click();
      await expect(page).toHaveURL(/\/de\/study\/checklist\/most-common$/);
      await expect(page.locator('#study-checklist-words > li')).toHaveCount(2);
      await expect(page.locator('#study-checklist-count')).toHaveText('2 words.');
    });

    test('Coming up is a plain picker, Checklist page and card step without script', async ({ page }) => {
      await signIn(page);
      await page.goto('/de/study/checklist');
      await expect(page.locator('#study-checklist-coming-up-start')).toBeVisible();
      await page.locator('#study-checklist-coming-up-start').click();

      await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=/);
      const words = page.locator('#study-checklist-words > li');
      await expect(words.first()).toBeVisible();
      const toggle = words.first().getByRole('checkbox', { name: /Not yet/ });
      await toggle.check();
      await expect(toggle).toBeChecked();
      await page.locator('#study-checklist-confirm').click();

      await expect(page.locator('#study-primer-headword')).toBeVisible();
      await expect(page.locator('#study-more')).toHaveCount(0);
      await expect(page.locator('#study-primer-already-known')).toHaveCount(0);
      await expect(page.getByText('Already known')).toHaveCount(0);
      await page.getByRole('button', { name: 'Show answer' }).click();
      await expect(page.locator('#study-primer-gloss')).toBeVisible();
      await expect(page.locator('#study-more')).toBeVisible();
      await expect(page.locator('#study-primer-discard')).toBeHidden();
      await openMore(page);
      await expect(page.locator('#study-primer-discard')).toHaveCount(1);
      await expect(page.locator('#study-primer-discard')).toBeVisible();
      await expect(page.getByText('Already known')).toHaveCount(0);

      // Without script, More is a plain disclosure and Discard's Undo still returns to the card.
      await page.locator('#study-primer-discard').click();
      await expect(page).toHaveURL(/discarded=/);
      await expect(page.locator('#study-discarded')).toBeVisible();
      await page.locator('#study-discarded-undo').click();
      await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=[^&]+$/);
      await expect(page.locator('#study-primer-headword')).toBeVisible();
    });

    test('Coming up Primer card reports an unsuitable context and undoes without script', async ({ page }) => {
      await signIn(page);
      await page.goto('/de/study/checklist');
      await page.locator('#study-checklist-coming-up-start').click();
      await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=/);
      const words = page.locator('#study-checklist-words > li');
      await words.first().getByRole('checkbox', { name: /Not yet/ }).check();
      await page.locator('#study-checklist-confirm').click();

      await expect(page.locator('#study-primer-headword')).toBeVisible();
      await page.getByRole('button', { name: 'Show answer' }).click();
      await openMore(page);
      await expect(page.locator('.study-report__form')).toBeHidden();
      await page.locator('#study-report > summary').click();
      await expect(page.locator('.study-report__form')).toBeVisible();
      await expect(page.locator('.study-report__form')).toContainText('unseen source sentence');
      await page.getByRole('radio', { name: /Unsuitable context/ }).check();
      await page.getByRole('button', { name: 'Send report' }).click();

      // The reported view shows Undo and Next and never the unseen sentence.
      await expect(page).toHaveURL(/reported=/);
      await expect(page.locator('#study-reported')).toBeVisible();
      await expect(page.locator('#study-reported')).toContainText('Reported as an unsuitable context.');
      await expect(page.locator('.study-card__sentence')).toHaveCount(0);
      await expect(page.locator('#study-primer-gloss')).toHaveCount(0);
      await expect(page.locator('#study-reported-undo')).toBeVisible();
      await expect(page.locator('#study-reported-next')).toBeVisible();

      await page.locator('#study-reported-undo').click();
      await expect(page).toHaveURL(/\/de\/study\/checklist\/coming-up\/session\?session=[^&]+$/);
      await expect(page.locator('#study-reported')).toHaveCount(0);
      await expect(page.locator('#study-primer-headword')).toBeVisible();
    });
  });

  // This test answers the rest of the source, so it runs last: the fixture
  // server is shared by every test in this file and keeps the confirmed state.
  test('a word turns to Not yet and confirming answers the rest of the source', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study/checklist');
    await expect(page.locator('#study-checklist-most-common-waiting')).toHaveText('2 words waiting');
    await expect(page.locator('#study-checklist-most-common-checked')).toHaveText('39 words checked');
    await page.locator('#study-checklist-most-common-start').click();
    await expect(page.locator('#study-checklist-words > li')).toHaveCount(2);

    // A word turns to Not yet and back before the page is confirmed.
    const toggle = page.locator('#study-checklist-words > li').nth(1).getByRole('checkbox', { name: /Not yet/ });
    await toggle.check();
    await expect(toggle).toBeChecked();
    await toggle.uncheck();
    await expect(toggle).not.toBeChecked();

    // Confirming the next page reaches the empty state: every waiting word was
    // answered, and the word discarded earlier left Study.
    await page.locator('#study-checklist-confirm').click();
    await expect(page).toHaveURL(/\/de\/study\/checklist\/most-common$/);
    await expect(page.getByRole('heading', { name: 'No words left to check' })).toBeVisible();
    await expect(page.locator('#study-checklist-words')).toHaveCount(0);

    await page.goto('/de/corpus');
    await expect(page.locator('#study-discards')).toContainText('Tisch');

    await page.goto('/de/study/checklist');
    await expect(page.locator('#study-checklist-most-common-empty')).toHaveText('No common words are waiting to check.');
    await expect(page.locator('#study-checklist-most-common-checked')).toHaveText('41 words checked');
    await expect(page.locator('#study-checklist-most-common-start')).toHaveCount(0);
  });
});
