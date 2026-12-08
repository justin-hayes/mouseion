import { expect, signIn, test } from '../support/test';

// A separable verb's Study card marks the verb and its particle (ADR 0067
// decision 3): aufstehen's stehe and auf are two marked spans.
// The fixture server seeds the card with MOUSEION_FIXTURE_STUDY_SEPARABLE.
test('A Study card marks a separable verb and its particle', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/study');

  const marks = page.locator('.study-card__sentence .study-card__target');
  await expect(marks).toHaveCount(2);
  await expect(marks.first()).toHaveText('stehe');
  await expect(marks.nth(1)).toHaveText('auf');
});
