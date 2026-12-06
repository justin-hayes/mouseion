import { expect, signIn, test } from '../support/test';

// The fixture server seeds Haus's reading: the learner met it three times across
// two Books and last two days ago, so the card's answer side can say so while its
// question side cannot.
test('Study card shows Met N× in your reading only after the answer', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');
  await page.getByRole('button', { name: 'Learn these words' }).click();

  let found = false;
  for (let i = 0; i < 4; i++) {
    await expect(page.locator('[data-study-encounters]')).not.toBeVisible();
    await page.getByRole('button', { name: 'Show answer' }).click();
    if ((await page.locator('#study-headword').innerText()) === 'Haus') {
      await expect(page.locator('[data-study-encounters]')).toHaveText('Met 3× in your reading · last 2 days ago');
      found = true;
      break;
    }
    await page.getByRole('button', { name: 'Got it' }).click();
  }
  expect(found, 'the fixture batch includes the word the reading gave').toBe(true);
});
