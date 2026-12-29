import { expect, Page, test } from '../support/test';

async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: /sign in|log in/i }).click();
  await expect(page).toHaveURL(/\/reading/);
}

test('Corpus heading keeps the compact hierarchy and switches between the two views', async ({ page }) => {
  await signIn(page);
  await page.setViewportSize({ width: 1280, height: 800 });
  // /corpus opens Vocabulary; the peer switch reaches Concordance and back.
  await page.goto('/de/corpus');
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  const header = page.locator('.vocabulary-page-header');
  const heading = header.getByRole('heading', { name: 'Corpus', exact: true });
  await expect(heading).toBeVisible();
  const language = header.getByLabel('Study language');
  await expect(language).toBeVisible();
  await expect(header.locator('.site-header__language-label')).toBeVisible();
  await expect(header.locator('.site-header__language-label')).toHaveText('Study language');
  await expect(header.getByRole('link', { name: 'Discarded and Marked known', exact: true })).toHaveAttribute('href', '/de/corpus/held#study-discards-heading');
  const views = header.getByRole('navigation', { name: 'Corpus views' });
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).toHaveAttribute('href', '/de/corpus/vocabulary');
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).toHaveAttribute('href', '/de/corpus/concordance');
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).not.toHaveAttribute('aria-current', 'page');
  const desktopLayout = await header.evaluate(element => {
    const title = element.querySelector('h1')!.getBoundingClientRect();
    const select = element.querySelector('#active-study-language')!.getBoundingClientRect();
    const panel = element.querySelector('nav[aria-label="Corpus views"]')!.getBoundingClientRect();
    const subtitle = element.querySelector('.vocabulary-page-header__subtitle')!.getBoundingClientRect();
    const held = element.querySelector('.vocabulary-page-header__held')!.getBoundingClientRect();
    return {
      titleSize: getComputedStyle(element.querySelector('h1')!).fontSize,
      titleCenter: (title.top + title.bottom) / 2,
      selectCenter: (select.top + select.bottom) / 2,
      titleRight: title.right,
      selectLeft: select.left,
      panelTop: panel.top,
      titleBottom: title.bottom,
      selectBottom: select.bottom,
      subtitleCenter: (subtitle.top + subtitle.bottom) / 2,
      heldCenter: (held.top + held.bottom) / 2,
      subtitleRight: subtitle.right,
      heldLeft: held.left,
    };
  });
  expect(desktopLayout.titleSize).toBe('40px');
  expect(Math.abs(desktopLayout.titleCenter - desktopLayout.selectCenter)).toBeLessThan(20);
  expect(desktopLayout.selectLeft).toBeGreaterThanOrEqual(desktopLayout.titleRight);
  expect(desktopLayout.panelTop).toBeGreaterThanOrEqual(Math.max(desktopLayout.titleBottom, desktopLayout.selectBottom));
  expect(Math.abs(desktopLayout.subtitleCenter - desktopLayout.heldCenter)).toBeLessThan(5);
  expect(desktopLayout.heldLeft).toBeGreaterThanOrEqual(desktopLayout.subtitleRight);

  await views.getByRole('link', { name: 'Concordance', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/concordance$/);
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).not.toHaveAttribute('aria-current', 'page');

  await views.getByRole('link', { name: 'Vocabulary', exact: true }).click();
  await expect(page).toHaveURL(/\/de\/corpus\/vocabulary$/);
  await expect(page.locator('#vocabulary-results-heading')).toBeVisible();
  await expect(views.getByRole('link', { name: 'Vocabulary', exact: true })).toHaveAttribute('aria-current', 'page');
  await expect(views.getByRole('link', { name: 'Concordance', exact: true })).not.toHaveAttribute('aria-current', 'page');

  await page.setViewportSize({ width: 375, height: 667 });
  await expect(heading).toBeVisible();
  await expect(language).toBeVisible();
  await expect(header.getByRole('link', { name: 'Discarded and Marked known', exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('Concordance query and applied results summary fit the first desktop and compact viewport', async ({ page }) => {
  // The project's viewport is either the desktop or the compact layout under test.
  await signIn(page);
  const viewport = page.viewportSize()!;
  await page.goto('/de/corpus/concordance?term=Haus');
  await expect(page.locator('#concordance-term')).toHaveValue('Haus');
  await expect(page.locator('#concordance-summary')).toBeVisible();
  const initiallyVisible = await page.evaluate(() => {
    const selectors = [
      '#concordance-term',
      '.concordance-query button[type="submit"]',
      '#concordance-summary',
      '.corpus-hits__head .concordance-results-summary',
      '#concordance-native-results li:first-child .concordance-row > summary',
    ];
    return Object.fromEntries(selectors.map(selector => {
      const bounds = document.querySelector(selector)!.getBoundingClientRect();
      return [selector, bounds.bottom > 0 && bounds.top < window.innerHeight];
    }));
  });
  expect(initiallyVisible, `query and result summary intersect ${viewport.width}x${viewport.height}`).toEqual({
    '#concordance-term': true,
    '.concordance-query button[type="submit"]': true,
    '#concordance-summary': true,
    '.corpus-hits__head .concordance-results-summary': true,
    '#concordance-native-results li:first-child .concordance-row > summary': true,
  });
  const bookLabel = page.locator('.concordance-source').first();
  await expect(bookLabel).toContainText('occurrences on this page');
  await expect(bookLabel.locator('.concordance-source-title')).toBeVisible();
  const rowPresentation = await page.locator('.concordance-row summary').first().evaluate(summary => {
    const before = summary.querySelector('.concordance-before')!;
    const target = summary.querySelector('.concordance-surface')!;
    const after = summary.querySelector('.concordance-after')!;
    const bounds = (element: Element) => element.getBoundingClientRect();
    return {
      beforeRight: bounds(before).right,
      targetLeft: bounds(target).left,
      targetRight: bounds(target).right,
      afterLeft: bounds(after).left,
      beforeDisplay: getComputedStyle(before).display,
      sourceFont: getComputedStyle(summary).fontFamily,
    };
  });
  expect(rowPresentation.sourceFont).toContain('Literata');
  if (viewport.width >= 768) {
    expect(rowPresentation.beforeRight).toBeLessThanOrEqual(rowPresentation.targetLeft);
    expect(rowPresentation.afterLeft).toBeGreaterThanOrEqual(rowPresentation.targetRight);
  } else {
    expect(rowPresentation.beforeDisplay).toBe('inline');
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('Concordance shows the reading history of a met lemma and marks each occurrence', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/concordance?term=Haus');

  const summaries = page.locator('#concordance-encounters [data-concordance-encounter]');
  await expect(summaries).toHaveCount(1);
  await expect(summaries.first()).toContainText('Haus · noun');
  await expect(summaries.first()).toContainText('Met 3× in 2 Books');
  await expect(summaries.first()).toContainText(/first [A-Z][a-z]+ \d{1,2}, \d{4}/);
  await expect(summaries.first()).toContainText('last 2 days ago');
  await expect(summaries.first()).toContainText('looked up 2×');
  await expect(page.locator('[data-concordance-last-met]').first()).toContainText('last met 2 days ago');

  // A lemma the fixture learner never met keeps the page quiet.
  await page.goto('/de/corpus/concordance?term=heim');
  await expect(page.locator('#concordance-summary')).toBeVisible();
  await expect(page.locator('[data-concordance-encounter]')).toHaveCount(0);
  await expect(page.locator('[data-concordance-last-met]')).toHaveCount(0);

  // A form lookup shows no summary, but still marks each occurrence met.
  await page.goto('/de/corpus/concordance?term=Haus&as=form');
  await expect(page.locator('#concordance-summary')).toBeVisible();
  await expect(page.locator('[data-concordance-encounter]')).toHaveCount(0);
  await expect(page.locator('[data-concordance-last-met]').first()).toContainText('last met 2 days ago');
});

test('Concordance groups and KWIC rows wrap long German, Italian, and Greek text', async ({ page }) => {
  await signIn(page);
  const examples = [
    {
      title: 'Der außergewöhnlich lange Titel einer umfassenden deutschen Ausgabe',
      target: 'Donaudampfschifffahrtselektrizitätenhauptbetriebswerkbauunterbeamtengesellschaft',
      before: '… zwischen außergewöhnlich langen zusammengesetzten deutschen Wörtern',
      after: ' und weiteren sorgfältig ausgewählten Beispielen aus dem Text.',
      passage: 'Am Anfang stand ein langer deutscher Satz, der sich mit vielen zusätzlichen Wörtern und erklärenden Gedanken fortsetzt.',
    },
    {
      title: 'Una storia straordinariamente lunga: edizione italiana annotata',
      target: 'precipitevolissimevolmente',
      before: '… attraverso un contesto italiano particolarmente articolato',
      after: ' e una frase che continua con ulteriori dettagli significativi.',
      passage: 'All’inizio c’era una frase italiana molto lunga, con accenti, parole composte e un contesto che continua con chiarezza.',
    },
    {
      title: 'Μια εξαιρετικά μακριά ελληνική βιβλιογραφική περιγραφή',
      target: 'ηλεκτροεγκεφαλογραφήματος',
      before: '… μέσα σε μια εξαιρετικά εκτενή ελληνική πρόταση',
      after: ' και με πρόσθετες λέξεις που συνεχίζουν το νόημα.',
      passage: 'Στην αρχή υπήρχε μια μεγάλη ελληνική πρόταση με τόνους, διαλυτικά και αρκετές επιπλέον λέξεις για το πλήρες νόημα.',
    },
  ];

  // Runs at the project's viewport; desktop and compact are separate projects.
  const viewport = page.viewportSize()!;
  for (const example of examples) {
    await page.goto('/de/corpus/concordance?term=Haus');
    await page.locator('.concordance-row').first().evaluate((row, content) => {
      row.closest('.concordance-result')!.querySelector('.concordance-source-title')!.textContent = content.title;
      row.querySelector('.concordance-before')!.textContent = content.before;
      row.querySelector('.concordance-surface')!.textContent = content.target;
      row.querySelector('.concordance-after')!.textContent = content.after;
      row.querySelector('.concordance-context p')!.textContent = content.passage;
    }, example);
    const firstRow = page.locator('.concordance-row').first();
    await expect(page.locator('.concordance-source-title').first()).toHaveText(example.title);
    await firstRow.locator('summary').click();
    await expect(firstRow.locator('.concordance-context p')).toHaveText(example.passage);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `${viewport.width}px ${example.title}`).toBe(true);
  }
});

test('Read by you narrows Concordance before paging and its links keep the filter', async ({ page }) => {
  await signIn(page);
  await page.goto('/de/corpus/concordance?term=Gewissen');
  await expect(page.locator('#concordance-summary')).toContainText('Forms of');
  await expect(page.locator('.concordance-row')).toHaveCount(25);
  // Five occurrences sit on page 2 unfiltered; three of them were never read.
  await page.getByRole('navigation', { name: 'Concordance pages' }).getByRole('link', { name: 'Next' }).click();
  await expect(page.locator('.concordance-row')).toHaveCount(5);

  await page.goto('/de/corpus/concordance?term=Gewissen');
  await page.getByLabel("Only sentences I've read").check();
  await page.getByRole('button', { name: 'Find', exact: true }).click();
  await expect(page).toHaveURL(/read=you/);
  await expect(page.locator('.concordance-row')).toHaveCount(25);
  await expect(page.locator('#concordance-encounters [data-concordance-encounter]')).toContainText('Met 27× in 1 Book');

  const pages = page.getByRole('navigation', { name: 'Concordance pages' });
  await pages.getByRole('link', { name: 'Next' }).click();
  await expect(page).toHaveURL(/read=you/);
  await expect(page).toHaveURL(/page=2/);
  await expect(page.locator('.concordance-row')).toHaveCount(2);
  await expect(pages.getByRole('link', { name: 'Next' })).toHaveCount(0);
  await expect(pages.getByRole('link', { name: 'Previous' })).toBeVisible();
});

test('Read by you works without JavaScript', async ({ browser, baseURL }) => {
  const context = await browser.newContext({ baseURL, javaScriptEnabled: false });
  const page = await context.newPage();
  try {
    await signIn(page);
    await page.goto('/de/corpus/concordance?term=Gewissen');
    await page.getByLabel("Only sentences I've read").check();
    await page.getByRole('button', { name: 'Find', exact: true }).click();
    await expect(page).toHaveURL(/read=you/);
    await expect(page.locator('.concordance-row')).toHaveCount(25);

    const pages = page.getByRole('navigation', { name: 'Concordance pages' });
    await pages.getByRole('link', { name: 'Next' }).click();
    await expect(page).toHaveURL(/read=you/);
    await expect(page.locator('.concordance-row')).toHaveCount(2);

    await page.goto('/de/corpus/concordance?term=Gewissen&read=you');
    await expect(page.getByLabel("Only sentences I've read")).toBeChecked();
  } finally {
    await context.close();
  }
});
