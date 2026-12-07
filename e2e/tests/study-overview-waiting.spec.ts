import { expect, signIn, test } from '../support/test';

// The fixture gives German more ready new words than today's batches take
// (MOUSEION_FIXTURE_STUDY_WAITING), and Italian none.
test.describe('Study overview waiting words', () => {
  test('an Acquiring card says how many new words are ready beyond today, and no other card does', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');

    const german = page.locator('#study-overview .study-overview__row[data-language="de"]');
    const waiting = german.locator('.study-overview__waiting');
    await expect(waiting).toHaveText(/^\d+ more new words? (is|are) ready$/);

    // 40 words are ready; the batches left today take ten each, and the
    // line counts the rest.
    const batches = Number((await german.locator('.study-overview__batches').innerText()).match(/^\d+/)?.[0]);
    const shown = Number((await waiting.innerText()).match(/^\d+/)?.[0]);
    expect(shown).toBe(Math.max(0, 40 - batches * 10));

    // Italian has nothing prepared.
    await expect(page.locator('.study-overview__row[data-language="it"] .study-overview__waiting')).toHaveCount(0);

    // Maintaining offers no new words, so the line goes.
    await german.getByRole('button', { name: 'Maintaining' }).click();
    await expect(page.locator('#study-overview .study-overview__row[data-language="de"] .study-overview__waiting')).toHaveCount(0);

    // Paused does not show it either.
    await page.locator('#study-overview .study-overview__row[data-language="de"]').getByRole('button', { name: 'Paused' }).click();
    await expect(page.locator('.study-overview__waiting')).toHaveCount(0);
  });
});
