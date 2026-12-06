import { expect, Locator, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.startsWith('compact');

test.describe('Study overview focus card', () => {
  test('shows the next language with its New-word action at compact width only', async ({ page }) => {
    await signIn(page);
    await page.goto('/study');

    const hero = page.locator('#study-hero');
    if (!isCompact()) {
      await expect(hero).toBeHidden();
      await expect(page.getByRole('button', { name: 'Start all' })).toBeVisible();
      return;
    }

    await expect(hero).toBeVisible();
    await expect(hero).toHaveAttribute('data-language', 'fr');
    await expect(hero.locator('.study-hero__language')).toHaveText('French');
    await expect(hero).toContainText('Reviews done');
    await expect(hero).toContainText('new-word batches left');
    // The card repeats the French row's real batch count.
    const rowBatches = await page.locator('#study-overview .study-overview__row[data-language="fr"] .study-overview__batches').innerText();
    const batches = rowBatches.match(/^\d+/)?.[0];
    expect(batches).toBeTruthy();
    await expect(hero.locator('.study-hero__count')).toHaveText(batches!);
    // The learner's Current reading is in another language, so French has none.
    await expect(hero).not.toContainText('Reading:');

    // The card's action is the run's entry point, so Start all gives way to it.
    const learn = hero.getByRole('link', { name: 'Learn new words' });
    await expect(learn).toHaveAttribute('href', '/fr/study?run=1');
    await expect(page.locator('#study-run-start')).toBeHidden();

    // Every kind of text on the card keeps 4.5:1 on the focus surface.
    for (const text of [hero.locator('.study-hero__language'), hero.locator('.study-hero__done'), hero.locator('.study-hero__figure'), learn]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }

    await learn.click();
    await expect(page).toHaveURL(url => url.pathname === '/fr/study' && url.searchParams.get('run') === '1');

    // Opening German's Today prepares its batch; Pausing French then makes
    // German lead, and its Current reading is named on the card.
    await page.goto('/de/study');
    await page.goto('/study');
    await page.locator('#study-overview .study-overview__row[data-language="fr"]').getByRole('button', { name: 'Paused' }).click();
    await expect(hero).toHaveAttribute('data-language', 'de');
    await expect(hero).toContainText('Reading: Der lange Weg nach Hause');
  });
});
