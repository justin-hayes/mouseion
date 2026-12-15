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
    // it, and the part of speech sits below the translation. The word is
    // present but hidden behind the blank.
    const sentence = page.locator('#study-production-sentence');
    await expect(sentence.locator('.study-card__blank')).toBeVisible();
    await expect(sentence.locator('.study-card__target')).toBeHidden();
    await expect(sentence).toContainText('Haus');
    await expect(page.locator('#study-production-translation')).toHaveText('Here stands the house in the sentence.');
    await expect(page.locator('#study-production-translation mark')).toHaveText('house');
    await expect(page.locator('#study-production-pos')).toHaveText('Noun');
    await expect(page.locator('#study-production-headword')).toBeHidden();
    const sentenceBox = await sentence.boundingBox();
    const translationBox = await page.locator('#study-production-translation').boundingBox();
    const posBox = await page.locator('#study-production-pos').boundingBox();
    const blankBox = await sentence.locator('.study-card__blank').boundingBox();
    expect(translationBox!.y).toBeGreaterThan(sentenceBox!.y);
    expect(posBox!.y).toBeGreaterThan(translationBox!.y);

    // Show answer fills the blank in place: the word shows where the blank was
    // and the sentence is not repeated.
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click(), page.locator('#study-production-answer'));
    await expect(sentence.locator('.study-card__blank')).toBeHidden();
    const target = sentence.locator('.study-card__target');
    await expect(target).toBeVisible();
    await expect(target).toHaveText('Haus');
    await expect(page.locator('.study-card__sentence')).toHaveCount(1);
    const targetBox = await target.boundingBox();
    expect(targetBox!.x).toBeGreaterThanOrEqual(blankBox!.x - 1);
    expect(targetBox!.x).toBeLessThan(blankBox!.x + blankBox!.width);

    // The answer reads as one face: the part-of-speech hint gives way to the
    // headword row, the Meaning follows beneath it, and there is no back
    // panel, divider or tinted answer background.
    await expect(page.locator('#study-production-pos')).toBeHidden();
    await expect(page.locator('.study-card__face #study-production-answer')).toHaveCount(1);
    await expect(page.locator('#study-production-headword')).toBeVisible();
    await expect(page.locator('#study-production-headword')).toHaveText('Haus');
    await expect(page.locator('#study-production-gloss')).toBeVisible();
    await expect(page.locator('#study-production-gloss')).toHaveText('a building');
    await expect(page.locator('.study-card__back')).toHaveCount(0);
    const headwordBox = await page.locator('#study-production-headword').boundingBox();
    const glossBox = await page.locator('#study-production-gloss').boundingBox();
    expect(glossBox!.y).toBeGreaterThan(headwordBox!.y);
    const answerStyle = await page.locator('#study-production-answer').evaluate(el => {
      const style = getComputedStyle(el);
      return { borderTopWidth: style.borderTopWidth, backgroundColor: style.backgroundColor };
    });
    expect(answerStyle.borderTopWidth).toBe('0px');
    expect(answerStyle.backgroundColor).toBe('rgba(0, 0, 0, 0)');

    // Don't practise producing on the answer side excludes the word and offers
    // an immediate Undo on the next card. Undo deletes the row and restores
    // the in-band word's Production card.
    const dontPractise = page.locator('#study-dont-practise-producing');
    await expect(dontPractise).toBeVisible();
    await expect(dontPractise).toContainText("Don't practise producing Haus (noun)");
    await dontPractise.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && !!url.searchParams.get('production-undo'));
    await expect(page.locator('#study-production-choice-undo')).toBeVisible();
    await expect(page.locator('#study-production-choice-undo')).toContainText('Stopped practising producing Haus (noun).');
    await expect(page.locator('#study-production-heading')).toHaveCount(0);
    // The next card is Wald's recognition card, and the Undo form keeps it.
    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
    await expect(page.locator('.study-card__target')).toHaveText('Wald');
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click());
    await page.locator('#study-production-choice-undo-button').click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going'
      && url.searchParams.get('answer') === '1'
      && !!url.searchParams.get('card')
      && !url.searchParams.get('production-undo'));
    await expect(page.locator('.study-card__back')).toBeVisible();
    await expect(page.locator('#study-production-choice-undo')).toHaveCount(0);
    // A fresh pull serves the restored Production card again.
    await page.goto('/de/study/keep-going');
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Haus');
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click(), page.locator('#study-production-answer'));

    // Got it grades only the Production progress and stays in Keep going.
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    await expect(page.locator('#study-keep-going-label')).toHaveText('Keep going');
    await expect(page.locator('#study-production-heading')).toHaveCount(0);

    // The next pull serves the out-of-band recognition word; its answer side
    // offers Practise producing, which returns to the same revealed card.
    await expect(page.getByRole('heading', { level: 2, name: 'Review', exact: true })).toBeVisible();
    await expect(page.locator('.study-card__target')).toHaveText('Wald');
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click());
    const practise = page.locator('#study-practise-producing');
    await expect(practise).toBeVisible();
    await expect(practise).toContainText('Practise producing Wald (noun)');
    await practise.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && url.searchParams.get('answer') === '1' && url.searchParams.get('keep-going') === '1');
    await expect(page.locator('.study-card__back')).toBeVisible();
    await expect(page.locator('#study-practise-producing')).toHaveCount(0);
    const dontPractiseWald = page.locator('#study-dont-practise-producing');
    await expect(dontPractiseWald).toBeVisible();
    await expect(dontPractiseWald).toContainText("Don't practise producing Wald (noun)");

    // Excluding an included word from its recognition card offers Undo, which
    // restores include and the revealed card.
    await dontPractiseWald.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && url.searchParams.get('answer') === '1' && !!url.searchParams.get('production-undo'));
    await expect(page.locator('#study-production-choice-undo')).toBeVisible();
    await expect(page.locator('.study-card__back')).toBeVisible();
    await page.locator('#study-production-choice-undo-button').click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going' && url.searchParams.get('answer') === '1' && !url.searchParams.get('production-undo'));
    await expect(page.locator('.study-card__back')).toBeVisible();
    await expect(page.locator('#study-dont-practise-producing')).toBeVisible();
    await expect(page.locator('#study-practise-producing')).toHaveCount(0);

    // Grading the recognition card leaves its Production card in Keep going.
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study/keep-going');
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Wald');
    await expect(page.locator('#study-production-translation')).toHaveText('The forest is quiet.');
  });
});
