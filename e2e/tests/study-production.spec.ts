import { expect, Page, signIn, test } from '../support/test';
import { revealInPlace } from '../support/study';

// done declines the fixture's New-word batch, so German's Today is Done and
// offers Keep going.
async function done(page: Page) {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Not today' }).click();
  await expect(page.getByRole('link', { name: 'Keep going' })).toBeVisible();
}

test.describe('Production cards', () => {
  test('blank a Mature word, reveal its answer and grade it in Keep going', async ({ page }) => {
    await done(page);
    await page.getByRole('link', { name: 'Keep going' }).click();

    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    await expect(page.locator('#study-keep-going-label')).toHaveText('Keep going');
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();

    // Before the answer: the sentence leads, the translation is the cue below
    // it, and the part of speech sits below the translation.
    await expect(page.locator('.study-card__blank')).toBeVisible();
    await expect(page.locator('#study-production-sentence')).not.toContainText('Haus');
    await expect(page.locator('#study-production-translation')).toHaveText('Here stands the house in the sentence.');
    await expect(page.locator('#study-production-translation mark')).toHaveText('house');
    await expect(page.locator('#study-production-pos')).toHaveText('Noun');
    await expect(page.locator('#study-production-headword')).toBeHidden();
    const sentenceBox = await page.locator('#study-production-sentence').boundingBox();
    const translationBox = await page.locator('#study-production-translation').boundingBox();
    const posBox = await page.locator('#study-production-pos').boundingBox();
    expect(translationBox!.y).toBeGreaterThan(sentenceBox!.y);
    expect(posBox!.y).toBeGreaterThan(translationBox!.y);

    // Show answer reveals the word, its Gloss and its forms line in place.
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click());
    await expect(page.locator('#study-production-headword')).toBeVisible();
    await expect(page.locator('#study-production-headword')).toHaveText('Haus');
    await expect(page.locator('#study-production-gloss')).toHaveText('a building');

    // Got it grades only the Production progress and stays in Keep going.
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    await expect(page.locator('#study-keep-going-label')).toHaveText('Keep going');
    await expect(page.locator('#study-production-heading')).toHaveCount(0);
  });
});
