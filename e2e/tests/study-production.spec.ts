import { expect, signIn, test } from '../support/test';
import { openMore, revealInPlace } from '../support/study';

test.describe('Production cards', () => {
  test('blank a Mature word, reveal its answer, choose, undo and grade it in Today', async ({ page }) => {
    await signIn(page);
    await page.goto('/de/study');

    // Today's plan serves the first Production card in the focus layout with
    // Today's header.
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
    await expect(page.locator('.study-session-header')).toBeVisible();
    await expect(page.locator('#study-keep-going-label')).toHaveCount(0);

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

    // Before the answer the More menu is hidden with the answer side, and the
    // m shortcut does nothing.
    await expect(page.locator('#study-more')).toBeHidden();
    await page.keyboard.press('m');
    await expect(page.locator('#study-more')).not.toHaveAttribute('open', '');

    // Show answer fills the blank in place with Space: the word shows where the
    // blank was and the sentence is not repeated. The revealed answer region
    // takes focus without a focus ring; the grade controls keep theirs.
    await revealInPlace(page, () => page.keyboard.press('Space'), page.locator('#study-production-answer'));
    await expect(page.locator('#study-production-answer')).toHaveCSS('outline-style', 'none');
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
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: /^Again/ })).toBeFocused();
    expect(await page.getByRole('button', { name: /^Again/ }).evaluate(el => getComputedStyle(el).outlineStyle)).not.toBe('none');

    // Once the answer is shown the More menu gathers the card's secondary
    // actions in order, and m opens it and moves focus to its summary.
    const more = page.locator('#study-more');
    await expect(more).toBeVisible();
    const moreSummary = page.locator('#study-more > summary');
    await expect(moreSummary).toHaveAttribute('aria-keyshortcuts', 'm');
    await page.keyboard.press('m');
    await expect(more).toHaveAttribute('open', '');
    await expect(moreSummary).toBeFocused();
    await page.keyboard.press('m');
    await expect(more).not.toHaveAttribute('open', '');
    await openMore(page);
    const moreActions = more.locator('.study-more__actions > *');
    await expect(moreActions).toHaveCount(4);
    await expect(moreActions.nth(0).locator('#study-dont-practise-producing')).toBeVisible();
    await expect(moreActions.nth(1).locator('#study-discard')).toBeVisible();
    await expect(moreActions.nth(2).locator('#study-mark-known')).toBeVisible();
    await expect(moreActions.nth(3)).toHaveAttribute('id', 'study-report');
    await expect(moreActions.nth(3).locator('summary')).toBeVisible();
    const report = more.locator('#study-report');
    await expect(report.locator('summary')).toHaveText('Report Haus (noun)');
    await report.locator('summary').click();
    await expect(report).toHaveAttribute('open', '');
    await expect(report.locator('form')).toBeVisible();
    await expect(report.locator('input[name="kind"][value="wrong_word"]')).toBeChecked();
    await expect(report.locator('input[name="kind"][value="unsuitable_context"]')).toBeVisible();
    await report.locator('summary').click();
    await expect(report).not.toHaveAttribute('open', '');

    // Discard from the menu holds the word, removes its Production plan entry
    // and offers Undo; Undo restores the card.
    const discard = page.locator('#study-discard');
    await expect(discard).toContainText('Never study Haus (noun)');
    await discard.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !!url.searchParams.get('discarded'));
    await expect(page.locator('#study-discarded')).toBeVisible();
    await expect(page.locator('#study-discarded')).toContainText('Discarded Haus (noun) everywhere.');
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Wald');
    await page.locator('#study-discarded-undo').click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('discarded'));
    await expect(page.locator('#study-discarded')).toHaveCount(0);
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Haus');

    // Reveal the restored card again; Don't practise producing on the answer
    // side excludes the word and offers an immediate Undo above the next
    // Production card.
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click(), page.locator('#study-production-answer'));
    await openMore(page);
    const dontPractise = page.locator('#study-dont-practise-producing');
    await expect(dontPractise).toBeVisible();
    await expect(dontPractise).toContainText("Don't practise producing Haus (noun)");
    await dontPractise.click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !!url.searchParams.get('production-undo'));
    await expect(page.locator('#study-production-choice-undo')).toBeVisible();
    await expect(page.locator('#study-production-choice-undo')).toContainText('Stopped practising producing Haus (noun).');
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Wald');
    await expect(page.locator('#study-production-translation')).toHaveText('The forest is quiet.');

    // Undo restores the choice and the word's Production card.
    await page.locator('#study-production-choice-undo-button').click();
    await expect(page).toHaveURL(url => url.pathname === '/de/study' && !url.searchParams.has('production-undo'));
    await expect(page.locator('#study-production-choice-undo')).toHaveCount(0);
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Haus');

    // Got it grades only the Production progress and moves on to the next card.
    await revealInPlace(page, () => page.getByRole('button', { name: 'Show answer' }).click(), page.locator('#study-production-answer'));
    await page.getByRole('button', { name: 'Got it' }).click();
    await expect(page).toHaveURL(/\/de\/study$/);
    await expect(page.getByRole('heading', { level: 2, name: 'Production', exact: true })).toBeVisible();
    await expect(page.locator('#study-production-sentence')).toContainText('Wald');
    await expect(page.locator('#study-production-translation')).toHaveText('The forest is quiet.');
  });
});
