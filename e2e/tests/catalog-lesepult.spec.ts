import { expect, Page, signIn, test } from '../support/test';
import { renderedTextContrast } from '../support/contrast';

// The Lesepult Catalog (doc/design/redesign/designs/Catalog.dc.html and
// CatalogMobile.dc.html): one filter bar with the language as toggle buttons,
// and generated covers that show the original title.
function isCompact(projectName: string) {
  return projectName.startsWith('compact');
}

const languageGroup = (page: Page) => page.getByRole('group', { name: 'Language', exact: true });
const entry = (page: Page, title: string) => page.locator('.catalog-entry', { has: page.getByRole('heading', { name: title, exact: true }) });

async function expectNoPageOverflow(page: Page) {
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
}

// expectFilterJourney drives the filter bar the way a learner does; it must
// behave the same with and without JavaScript.
async function expectFilterJourney(page: Page) {
  await page.goto('/catalogs');
  const languages = languageGroup(page);
  await expect(languages.getByRole('button', { name: 'All languages', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(entry(page, 'Against Catiline')).toBeVisible();
  await expect(entry(page, 'Odyssey')).toBeVisible();

  await languages.getByRole('button', { name: 'Latin', exact: true }).click();
  await expect(page).toHaveURL(/\/catalogs\?.*language=la/);
  await expect(languageGroup(page).getByRole('button', { name: 'Latin', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(languageGroup(page).getByRole('button', { name: 'Ancient Greek', exact: true })).toHaveAttribute('aria-pressed', 'false');
  await expect(entry(page, 'Against Catiline')).toBeVisible();
  await expect(entry(page, 'Odyssey')).toHaveCount(0);
  await expect(page.locator('#catalog-result-summary')).toHaveText('1 text from 1 source');

  await languageGroup(page).getByRole('button', { name: 'Ancient Greek', exact: true }).click();
  await expect(page).toHaveURL(/language=grc/);
  await expect(entry(page, 'Against Catiline')).toHaveCount(0);
  await expect(entry(page, 'Odyssey')).toBeVisible();

  // The query and the language travel together, and Enter in the search field
  // keeps the language instead of falling back to the first button.
  await page.getByLabel('Search the Catalog').fill('plato');
  await page.getByLabel('Search the Catalog').press('Enter');
  await expect(page).toHaveURL(/q=plato/);
  await expect(page).toHaveURL(/language=grc/);
  await expect(entry(page, 'Apology')).toBeVisible();
  await expect(entry(page, 'Odyssey')).toHaveCount(0);

  await page.getByRole('button', { name: 'Search', exact: true }).click();
  await expect(page).toHaveURL(/q=plato/);
  await expect(page).toHaveURL(/language=grc/);

  await languageGroup(page).getByRole('button', { name: 'All languages', exact: true }).click();
  await expect(page).toHaveURL(/q=plato/);
  await expect(page).toHaveURL(/language=(&|$)/);
  await expect(languageGroup(page).getByRole('button', { name: 'All languages', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByLabel('Search the Catalog')).toHaveValue('plato');
}

test('the filter bar filters by language and search and keeps its state in the URL', async ({ page }) => {
  await signIn(page);
  await expectFilterJourney(page);
});

test('the filter bar works without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const page = await context.newPage();
  try {
    await page.goto('/login');
    await page.getByLabel('Username').fill('fixture-learner');
    await page.getByLabel('Password').fill('fixture-password');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page).toHaveURL(/\/reading/);
    await expectFilterJourney(page);
  } finally {
    await context.close();
  }
});

test('a Catalog URL with a language and a search opens filtered', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs?language=la&q=cicero');
  await expect(languageGroup(page).getByRole('button', { name: 'Latin', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByLabel('Search the Catalog')).toHaveValue('cicero');
  await expect(entry(page, 'Against Catiline')).toBeVisible();
});

test('a generated cover shows the original title beside the real title and is decoration', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs');

  const latin = entry(page, 'Against Catiline');
  const latinCover = latin.locator('.generated-cover');
  await expect(latinCover).toHaveClass(/generated-cover--latin/);
  await expect(latinCover).toHaveAttribute('aria-hidden', 'true');
  await expect(latinCover.locator('.generated-cover__language')).toHaveText('Latin');
  await expect(latinCover.locator('.generated-cover__title')).toHaveText('In L. Catilinam');
  await expect(latinCover.locator('.generated-cover__title')).toHaveAttribute('lang', 'la');
  // The real title stays text beside the cover; the cover is not in the
  // accessibility tree.
  await expect(latin.getByRole('heading', { name: 'Against Catiline', exact: true })).toBeVisible();
  await expect(latin.getByRole('link', { name: 'Against Catiline', exact: true })).toBeVisible();
  await expect(latin.locator('.catalog-entry__cover')).toHaveAttribute('aria-hidden', 'true');
  expect(await latinCover.evaluate((node) => node.getBoundingClientRect().height / node.getBoundingClientRect().width)).toBeCloseTo(1.5, 1);

  const greek = entry(page, 'Odyssey').locator('.generated-cover');
  await expect(greek).toHaveClass(/generated-cover--greek/);
  await expect(greek.locator('.generated-cover__title')).toHaveText('Ὀδύσσεια');
  await expect(greek.locator('.generated-cover__title')).toHaveAttribute('lang', 'grc');
  const families = await greek.locator('.generated-cover__title').evaluate((node) => getComputedStyle(node).fontFamily);
  expect(families).toContain('Literata');

  // The two languages use two surfaces.
  const [greekSurface, latinSurface] = await Promise.all([greek, latinCover].map((cover) => cover.evaluate((node) => getComputedStyle(node).backgroundColor)));
  expect(greekSurface).not.toBe(latinSurface);
});

test('a long Greek title is fitted to the cover and never overflows it', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs?language=grc');
  const cover = entry(page, 'Apology').locator('.generated-cover');
  await expect(cover).toHaveClass(/generated-cover--longer/);
  await expect(cover.locator('.generated-cover__title')).toContainText('Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς');

  const fits = await cover.evaluate((node) => {
    const box = node.getBoundingClientRect();
    const inside = (selector: string) => {
      const inner = node.querySelector(selector)!.getBoundingClientRect();
      return inner.left >= box.left - 0.5 && inner.right <= box.right + 0.5 && inner.top >= box.top - 0.5 && inner.bottom <= box.bottom + 0.5;
    };
    const title = node.querySelector('.generated-cover__title') as HTMLElement;
    return {
      language: inside('.generated-cover__language'),
      body: inside('.generated-cover__body'),
      title: inside('.generated-cover__title'),
      coverScroll: node.scrollWidth <= node.clientWidth && node.scrollHeight <= node.clientHeight,
      titleWidth: title.scrollWidth <= title.clientWidth,
    };
  });
  expect(fits).toEqual({ language: true, body: true, title: true, coverScroll: true, titleWidth: true });
  await expectNoPageOverflow(page);
});

test('the cover text has at least 4.5:1 contrast on both language surfaces', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs');
  for (const title of ['Against Catiline', 'Odyssey']) {
    const cover = entry(page, title).locator('.generated-cover');
    for (const part of ['.generated-cover__language', '.generated-cover__title', '.generated-cover__author']) {
      expect(await cover.locator(part).evaluate(renderedTextContrast), `${title} ${part}`).toBeGreaterThanOrEqual(4.5);
    }
  }
});

test('the filter bar and cover grid fit the viewport', async ({ page }, testInfo) => {
  await signIn(page);
  await page.goto('/catalogs');
  await expectNoPageOverflow(page);
  const buttons = languageGroup(page).getByRole('button');
  await expect(buttons).toHaveCount(3);
  for (let index = 0; index < 3; index += 1) {
    const box = await buttons.nth(index).boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(box!.x + box!.width).toBeLessThanOrEqual(page.viewportSize()!.width);
  }
  const tops = await page.locator('.catalog-cover-grid > li').evaluateAll((items) => items.map((item) => Math.round(item.getBoundingClientRect().left)));
  const columns = new Set(tops).size;
  if (isCompact(testInfo.project.name)) {
    // The filter bar wraps: search on its own row, then the language toggle.
    const search = await page.locator('.catalog-filter__text').boundingBox();
    const toggle = await languageGroup(page).boundingBox();
    expect(toggle!.y).toBeGreaterThan(search!.y + search!.height - 1);
    expect(columns).toBe(2);
  } else {
    expect(columns).toBeGreaterThanOrEqual(4);
  }
});

test('the Work page keeps its cover, editions and add actions', async ({ page }) => {
  await signIn(page);
  await page.goto('/catalogs/classical/works/fixture-catiline');
  await expect(page.getByRole('heading', { level: 1, name: 'Against Catiline' })).toBeVisible();
  await expect(page.locator('.classical-work__cover .generated-cover')).toHaveAttribute('aria-hidden', 'true');
  await expect(page.locator('.classical-work__cover .generated-cover--latin .generated-cover__title')).toHaveText('In L. Catilinam');
  await expect(page.locator('.classical-opening')).toContainText('quo usque tandem');
  await expect(page.getByRole('button', { name: 'Add to Reading', exact: true })).toHaveCount(1);
  await expect(page.getByRole('button', { name: "I've read this", exact: true })).toHaveCount(1);
  await expect(page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link')).toHaveAttribute('href', '/catalogs?language=la');
  await expectNoPageOverflow(page);
});
