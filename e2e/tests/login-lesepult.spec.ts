import { expect, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Sign in page (doc/design/redesign/designs/Login.dc.html): a
// brand panel with the wordmark and tagline beside the form, stacked on compact
// widths. The fixture server always has a learner, so the first-account
// variant is covered by the Go rendering tests.
const compact = (projectName: string) => projectName.startsWith('compact');

test.describe('Sign in page', () => {
  test('signs in from the split layout and keeps the requested page', async ({ page }) => {
    await page.goto('/login?next=/catalogs');
    await expect(page.getByRole('heading', { level: 1, name: 'Sign in' })).toBeVisible();
    await expect(page.locator('.login-brand__wordmark')).toHaveText('Μουσεῖον');
    await expect(page.locator('.login-brand__submark')).toHaveText('/muˈsi.on/');
    await expect(page.locator('.login-brand__wordmark')).toBeVisible();
    await expect(page.locator('.login-brand__submark')).toBeVisible();
    await page.getByLabel('Username').fill('fixture-learner');
    await page.getByLabel('Password').fill('fixture-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL(/\/catalogs/);
  });

  test('shows a failed sign-in as an alert', async ({ page }) => {
    await page.goto('/login');
    await page.getByLabel('Username').fill('fixture-learner');
    await page.getByLabel('Password').fill('wrong-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('alert')).toBeVisible();
    await expect(page.getByLabel('Username')).toHaveAttribute('autocomplete', 'username');
    await expect(page.getByLabel('Password')).toHaveAttribute('autocomplete', 'current-password');
  });

  test('puts the brand panel beside the form wide and above it compact', async ({ page }, testInfo) => {
    await page.goto('/login');
    const brand = (await page.locator('.login-brand').boundingBox())!;
    const form = (await page.locator('.login-form').boundingBox())!;
    if (compact(testInfo.project.name)) {
      expect(brand.y + brand.height).toBeLessThanOrEqual(form.y + 1);
      expect(brand.width).toBeGreaterThanOrEqual((page.viewportSize()?.width ?? 0) - 1);
      expect(brand.height).toBeLessThan(200);
    } else {
      expect(brand.x + brand.width).toBeLessThanOrEqual(form.x + 1);
    }
    for (const control of [page.getByLabel('Username'), page.getByLabel('Password'), page.getByRole('button', { name: 'Sign in' })]) {
      expect((await control.boundingBox())!.height).toBeGreaterThanOrEqual(44);
    }
  });

  test('keeps text readable in dark theme and focus visible', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.goto('/login');
    const contrast = (selector: string) => page.locator(selector).first().evaluate(renderedTextContrast);
    for (const selector of ['.login-form h1', '.login-screen__intro', '.login-field', 'input[name="username"]', '.login-screen button', '.login-brand__tagline', '.login-brand__submark', '.login-brand__foot']) {
      expect(await contrast(selector), selector).toBeGreaterThanOrEqual(4.5);
    }
    await page.getByLabel('Username').focus();
    expect(await page.getByLabel('Username').evaluate((node) => getComputedStyle(node).outlineStyle)).toBe('solid');
  });

  test('does not overflow horizontally at 200% text', async ({ page }) => {
    await page.goto('/login');
    await page.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    expect(await page.evaluate(() => document.body.scrollWidth <= window.innerWidth)).toBe(true);
  });
});
