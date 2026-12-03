import { expect, Locator, Page, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

const contrast = (element: Locator) => element.evaluate(renderedTextContrast);
const isCompact = () => test.info().project.name.startsWith('compact');

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// openFluency signs in and opens Fluency: the fixture's server state carries
// across a spec file, so the offer is declined only if it is still there.
async function openFluency(page: Page) {
  await signIn(page);
  await page.goto('/de/study');
  const decline = page.getByRole('button', { name: 'Not today' });
  if (await decline.count()) await decline.click();
}

// The fixture server for this spec has one mature word with two Fluency
// contexts, plus the usual three new words on offer.
test.describe('Study Fluency', () => {
  test('opens after the offered batch is answered and shows a card without grading', async ({ page }) => {
    const noOverflow = async () => {
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    };

    await signIn(page);
    await page.goto('/de/study');

    // Nothing is due, but the day's batch is on offer: Fluency waits for it to
    // be taken or declined.
    await expect(page.locator('#study-finished')).toBeVisible();
    await expect(page.locator('#study-offer')).toBeVisible();
    await expect(page.getByRole('heading', { level: 2, name: 'Fluency' })).toHaveCount(0);

    await page.getByRole('button', { name: 'Not today' }).click();

    // A Fluency card: the sentence with the word marked, and the answer hidden.
    await expect(page.getByRole('heading', { level: 2, name: 'Fluency' })).toBeVisible();
    await expect(page.locator('.study-card--fluency .study-card__target')).toBeVisible();
    await expect(page.locator('#fluency-gloss')).toHaveCount(0);

    // The Study session's focus layout: no main navigation, a way out to
    // Study, the sentence large in Literata, readable in either scheme.
    await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toHaveCount(0);
    await expect(page.getByRole('link', { name: 'End session' })).toHaveAttribute('href', '/study');
    await expect(page.locator('.study-session-header__label')).toHaveText('Fluency');
    await expect(page.locator('.study-card__sentence')).toHaveCSS('font-family', /Literata/);
    for (const text of [page.locator('.study-card__sentence'), page.locator('.study-card__target'), page.locator('.study-card__kind'), page.locator('.study-session-header__end')]) {
      expect(await contrast(text), await text.innerText()).toBeGreaterThanOrEqual(4.5);
    }
    if (isCompact()) {
      // Show answer sits at the foot of the screen, within thumb reach.
      const box = (await page.getByRole('button', { name: /Show answer/ }).boundingBox())!;
      expect(Math.abs(box.y + box.height + 16 - page.viewportSize()!.height)).toBeLessThanOrEqual(24);
    }
    await expect(page.getByRole('button', { name: /^Recognised( 2)?$/ })).toHaveCount(0);
    await noOverflow();

    await page.getByRole('button', { name: 'Show answer' }).click();
    await expect(page.locator('#fluency-gloss')).toHaveText('to go');
    await expect(page.locator('#fluency-translation')).toBeVisible();
    await expect(page.locator('#fluency-headword')).toBeVisible();
    // Ungraded: two answers about recognition, and no Again or Got it.
    await expect(page.getByRole('button', { name: /^Recognised( 2)?$/ })).toBeVisible();
    await expect(page.getByRole('button', { name: "Didn't recognise it" })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Got it' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Again' })).toHaveCount(0);
    await noOverflow();

    const grades = page.getByRole('group', { name: 'Did you recognise it?' });
    const gradesBox = (await grades.boundingBox())!;
    if (isCompact()) {
      expect(Math.abs(gradesBox.y + gradesBox.height - page.viewportSize()!.height)).toBeLessThanOrEqual(1);
      for (const grade of await grades.getByRole('button').all()) expect((await grade.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }
    for (const grade of await grades.locator('.study-grade__label').all()) expect(await contrast(grade)).toBeGreaterThanOrEqual(4.5);

    const first = await page.locator('.study-card--fluency .study-card__sentence').innerText();
    await page.getByRole('button', { name: "Didn't recognise it" }).click();

    // The next card is another context of the word.
    await expect(page.getByRole('heading', { level: 2, name: 'Fluency' })).toBeVisible();
    await expect(page.locator('#fluency-gloss')).toHaveCount(0);
    const second = await page.locator('.study-card--fluency .study-card__sentence').innerText();
    expect(second).not.toEqual(first);
    await page.getByRole('button', { name: 'Show answer' }).click();
    await page.getByRole('button', { name: /^Recognised( 2)?$/ }).click();

    // Round robin: the first context comes round again.
    await expect(page.locator('.study-card--fluency .study-card__sentence')).toHaveText(first);
    await noOverflow();
  });

  test('the way out returns to Study', async ({ page }) => {
    await openFluency(page);
    await expect(page.locator('.study-card--fluency')).toBeVisible();
    await page.getByRole('link', { name: 'End session' }).click();
    await expect(page).toHaveURL(/\/study$/);
    await expect(page.getByRole('navigation', { name: 'Primary navigation' })).toBeVisible();
  });

  test('keyboard shortcuts reveal and answer a Fluency card', async ({ page }) => {
    await openFluency(page);
    await expect(page.getByRole('button', { name: /Show answer/ })).toHaveAttribute('aria-keyshortcuts', 'Space');
    await page.keyboard.press('Space');
    await expect(page.locator('#fluency-gloss')).toBeVisible();
    await expect(page.getByRole('button', { name: /^Recognised/ })).toHaveAttribute('aria-keyshortcuts', '2');
    await page.keyboard.press('2');
    await expect(page.locator('#fluency-gloss')).toHaveCount(0);
  });
});

test.describe('Study Fluency without JavaScript', () => {
  test.use({ javaScriptEnabled: false });

  test('reveals and answers a card with plain forms', async ({ page }) => {
    await openFluency(page);
    const show = page.getByRole('button', { name: 'Show answer' });
    await expect(show.locator('.study-key')).toBeHidden();
    await show.click();
    await expect(page.locator('#fluency-gloss')).toBeVisible();
    const recognised = page.getByRole('button', { name: /^Recognised/ });
    await expect(recognised.locator('.study-key')).toBeHidden();
    await recognised.click();
    await expect(page.locator('#fluency-gloss')).toHaveCount(0);
    await expect(page.locator('.study-card--fluency')).toBeVisible();
  });
});
