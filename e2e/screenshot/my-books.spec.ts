// Learner workflow for the documentation screenshots. It creates the first
// account and a Calibre library, pushes each scenario Book from that library
// the way the Calibre plugin does (POST /calibre/v1/books, sent as read for a
// Previously read text) and waits for covers and each analysis, seeds the Known
// vocabulary baseline by finishing a reading of every baseline Book (ADR 0092's
// only source of Known vocabulary), starts the target Book, and then captures
// the Reading view and the My Books To Read and Read tabs in light and dark
// schemes, then looks up the configured lemma and captures the Concordance and one sentence Study. Every
// input comes from the environment set by run.mjs, and every wait is bounded and
// reports the Book or step that stalled.
import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

// `previously-read` is a Book pushed from Calibre as read: it is recorded as
// Previously read and lands in the Read tab.
type Journey = 'to-read' | 'read' | 'current' | 'previously-read';

interface ManifestBook {
  gutenberg: number;
  title: string;
  author: string;
  journey: Journey;
}

interface ManifestConcordance {
  lemma: string;
  upos: string;
  minimumOccurrences: number;
  minimumBooks: number;
}

function requiredEnv(name: string): string {
  const value = process.env[name];
  if (!value) throw new Error(`${name} is required; run this spec through make screenshot-my-books`);
  return value;
}

const username = requiredEnv('MOUSEION_SCREENSHOT_USERNAME');
const password = requiredEnv('MOUSEION_SCREENSHOT_PASSWORD');
const calibreLibraryName = requiredEnv('MOUSEION_SCREENSHOT_CALIBRE_LIBRARY_NAME');
const booksDir = requiredEnv('MOUSEION_SCREENSHOT_BOOKS_DIR');
const coversDir = requiredEnv('MOUSEION_SCREENSHOT_COVERS_DIR');
const myBooksOutputPath = requiredEnv('MOUSEION_SCREENSHOT_OUTPUT');
const myBooksDarkOutputPath = requiredEnv('MOUSEION_SCREENSHOT_DARK_OUTPUT');
const myBooksReadOutputPath = requiredEnv('MOUSEION_SCREENSHOT_READ_OUTPUT');
const myBooksReadDarkOutputPath = requiredEnv('MOUSEION_SCREENSHOT_READ_DARK_OUTPUT');
const readingOutputPath = requiredEnv('MOUSEION_SCREENSHOT_READING_OUTPUT');
const concordanceOutputPath = requiredEnv('MOUSEION_SCREENSHOT_CONCORDANCE_OUTPUT');
const studyOutputPath = requiredEnv('MOUSEION_SCREENSHOT_STUDY_OUTPUT');
const manifest = JSON.parse(readFileSync(requiredEnv('MOUSEION_SCREENSHOT_MANIFEST'), 'utf8')) as {
  language: string;
  books: ManifestBook[];
  concordance: ManifestConcordance;
};
const { concordance } = manifest;

// Known vocabulary comes only from Reading completion (ADR 0092). The scenario
// finishes every baseline Book (every analyzed Book except the target) and
// returns the finished To Read Books to To Read with Read again. Known
// identities from completion are exact (canonical lemma plus analyzed part of
// speech), unlike the retired lemma-wide import, so the pinned corpus covers
// about 84.5% of the target's running content words (deterministic: the books
// and the Stanza analysis are pinned). The band is a regression guard around
// that value; it no longer assumes the 94–98% the lemma-wide import produced.
const COVERAGE_MIN_PERCENT = 82;
const COVERAGE_MAX_PERCENT = 88;

const COVER_TIMEOUT_MS = 6 * 60_000;
// Stanza analysis of full-length EPUBs runs on CPU and the Books are analyzed
// in parallel, so this bounds the whole To Read analysis set.
const ANALYSIS_TIMEOUT_MS = 30 * 60_000;
const COUNTS_TIMEOUT_MS = 5 * 60_000;
const MEMBERSHIP_TIMEOUT_MS = 60_000;
const POLL_INTERVAL_MS = 5_000;
const MAX_SCREENSHOT_HEIGHT = 1600;
// One Concordance page holds 25 results; the Study capture searches only these.
const STUDY_CANDIDATE_LIMIT = 25;

const WORKFLOW_LABEL: Record<Journey, string> = {
  'to-read': 'To Read',
  read: 'Read',
  'previously-read': 'Read',
  current: 'Currently reading',
};

async function pollUntil(check: () => Promise<boolean>, timeoutMs: number, description: string): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await check()) return;
    await new Promise(resolve => setTimeout(resolve, POLL_INTERVAL_MS));
  }
  throw new Error(`Timed out after ${timeoutMs / 1000}s waiting for ${description}`);
}

// A Previously read Book is pushed as read: it joins the Corpus, but it is never
// finished in the scenario or used for the Known vocabulary baseline.
function isPreviouslyRead(book: ManifestBook): boolean {
  return book.journey === 'previously-read';
}

function booksWithJourney(journey: Journey): ManifestBook[] {
  return manifest.books.filter(book => book.journey === journey);
}

async function createAccount(page: Page): Promise<void> {
  await page.goto('/login');
  const onboarding = await page.getByRole('heading', { name: 'Create your account' }).isVisible();
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: onboarding ? 'Create account' : 'Sign in' }).click();
  await expect(page).toHaveURL(/\/library/, { timeout: 30_000 });
}

interface CalibreCredential {
  username: string;
  password: string;
}

// Adds the Calibre library on the Devices page and reads the credential it
// shows once, as a learner copies it into the plugin.
async function addCalibreLibrary(page: Page): Promise<CalibreCredential> {
  await page.goto('/devices');
  await page.locator('#add-calibre-library input[name="name"]').fill(calibreLibraryName);
  await page.getByRole('button', { name: 'Add Calibre library' }).click();
  await expect(page.locator('#calibre-credential')).toBeVisible({ timeout: 30_000 });
  return {
    username: ((await page.locator('#calibre-username').textContent()) ?? '').trim(),
    password: ((await page.locator('#calibre-password').textContent()) ?? '').trim(),
  };
}

// The Calibre book UUID is stable per Gutenberg number, so a rerun against the
// same database would reach the same Book.
function calibreUUID(book: ManifestBook): string {
  return `00000000-0000-4000-8000-${String(book.gutenberg).padStart(12, '0')}`;
}

// Pushes one scenario Book exactly as the plugin does: metadata first, then the
// unchanged EPUB and the cover.
async function pushFromCalibre(page: Page, credential: CalibreCredential, book: ManifestBook): Promise<void> {
  const response = await page.request.post('/calibre/v1/books', {
    headers: { 'X-Auth-User': credential.username, 'X-Auth-Key': credential.password },
    multipart: {
      metadata: JSON.stringify({
        uuid: calibreUUID(book),
        title: book.title,
        authors: [book.author],
        languages: ['deu'],
        plugin_version: '0.2.0',
      }),
      epub: { name: `${book.gutenberg}.epub`, mimeType: 'application/epub+zip', buffer: readFileSync(join(booksDir, `${book.gutenberg}.epub`)) },
      cover: { name: `${book.gutenberg}.png`, mimeType: 'image/png', buffer: readFileSync(join(coversDir, `${book.gutenberg}.png`)) },
    },
  });
  expect(response.status(), `Calibre push of ${book.title}: ${await response.text()}`).toBe(200);
}

const TO_READ_TAB = '/library?disposition=to_read';
const READ_TAB = '/library?history=read';

function myBookItem(page: Page, book: ManifestBook) {
  return page.locator('li.library-book', {
    has: page.getByRole('heading', { name: book.title, exact: true }),
  });
}

// My Books has two tabs: To Read (which includes the Current reading) and Read.
// Opens the tab that lists the Book, trying To Read first, and returns its row,
// or null when neither tab lists it.
async function openBookTab(page: Page, book: ManifestBook) {
  for (const tab of [TO_READ_TAB, READ_TAB]) {
    await page.goto(tab);
    const item = myBookItem(page, book);
    if ((await item.count()) > 0) return item;
  }
  return null;
}

// Reading is not a page: a To Read Book's row on My Books carries Read next and
// its coverage evidence.
function chooserItem(page: Page, book: ManifestBook) {
  return page.locator('.library-books .library-book', {
    has: page.getByRole('heading', { name: book.title, exact: true }),
  });
}

async function bookStatus(page: Page, book: ManifestBook): Promise<'missing' | 'no-cover' | 'ready'> {
  const item = await openBookTab(page, book);
  if (!item) return 'missing';
  const cover = item.locator('img.book-cover-media__image');
  if ((await cover.count()) === 0) return 'no-cover';
  const loaded = await cover.first().evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth > 0);
  return loaded ? 'ready' : 'no-cover';
}

async function waitForScenarioBooks(page: Page): Promise<void> {
  const statuses = new Map<number, 'missing' | 'no-cover' | 'ready'>();
  await pollUntil(
    async () => {
      for (const book of manifest.books) {
        statuses.set(book.gutenberg, await bookStatus(page, book));
      }
      return [...statuses.values()].every(status => status === 'ready');
    },
    COVER_TIMEOUT_MS,
    'every scenario book with its pushed cover in My Books',
  ).catch(() => undefined);

  const unresolved = manifest.books
    .filter(book => statuses.get(book.gutenberg) !== 'ready')
    .map(book => `${book.title} (${statuses.get(book.gutenberg) ?? 'not checked'})`);
  expect(unresolved, 'scenario books missing from My Books or without a loaded cover').toEqual([]);
}

// The My Books membership badge names the Book's status (To Read, Currently
// reading, Read). Reading the page fresh keeps the check current.
async function workflowLabel(page: Page, book: ManifestBook): Promise<string> {
  const item = await openBookTab(page, book);
  if (!item) return 'missing';
  return (await item.locator('.library-book__membership').innerText()).replace(/\s+/g, ' ').trim();
}

// Pushes a Book from Calibre and waits for it to appear in My Books as To Read.
// A push never places a Book as Read, so a Previously read Book is then marked
// previously read from My Books, as a learner does.
async function addFromCalibre(page: Page, credential: CalibreCredential, book: ManifestBook): Promise<void> {
  await pushFromCalibre(page, credential, book);
  await pollUntil(
    async () => (await workflowLabel(page, book)) === WORKFLOW_LABEL['to-read'],
    MEMBERSHIP_TIMEOUT_MS,
    `${book.title} to appear in My Books after the Calibre push`,
  );
  if (isPreviouslyRead(book)) await markPreviouslyRead(page, book);
}

async function markPreviouslyRead(page: Page, book: ManifestBook): Promise<void> {
  await page.goto(TO_READ_TAB);
  const item = myBookItem(page, book);
  await item.locator('details.more-actions > summary').click();
  await item.locator('details.more-actions summary', { hasText: 'Mark as previously read' }).click();
  await item.getByRole('button', { name: 'Confirm previously read' }).click();
  await pollUntil(
    async () => (await workflowLabel(page, book)) === WORKFLOW_LABEL['previously-read'],
    MEMBERSHIP_TIMEOUT_MS,
    `${book.title} to move to Read after Mark as previously read`,
  );
}

// A To Read Book is ready for Reading once its candidate shows current known
// vocabulary coverage. Until then it stays in the chooser's in-progress or
// not-assessed group, and the group text is reported if it never gets there.
async function analysisState(page: Page, book: ManifestBook): Promise<string> {
  const item = chooserItem(page, book);
  if ((await item.count()) === 0) return 'not listed in My Books';
  const text = (await item.innerText()).replace(/\s+/g, ' ').trim();
  if ((await item.getByRole('button', { name: 'Read next' }).count()) > 0) return 'ready';
  return `not ready: ${text.slice(0, 160)}`;
}

async function waitForAnalyses(page: Page, books: ManifestBook[]): Promise<void> {
  const states = new Map<number, string>();
  await pollUntil(
    async () => {
      await page.goto('/de/library?disposition=to_read');
      for (const book of books) {
        states.set(book.gutenberg, await analysisState(page, book));
      }
      return [...states.values()].every(state => state === 'ready');
    },
    ANALYSIS_TIMEOUT_MS,
    'the analysis of every To Read scenario book to complete',
  ).catch(() => undefined);

  const stalled = books
    .filter(book => states.get(book.gutenberg) !== 'ready')
    .map(book => `${book.title} (${states.get(book.gutenberg) ?? 'not checked'})`);
  expect(stalled, 'To Read scenario books whose analysis did not complete').toEqual([]);
}

// The chooser shows each To Read Book's Known coverage. The Current reading is
// measured here, before it is started, because the app stops showing coverage
// for the Book once it is the Current reading.
async function measureCoverage(page: Page, book: ManifestBook): Promise<number> {
  let percent = Number.NaN;
  await pollUntil(
    async () => {
      await page.goto('/de/library?disposition=to_read');
      const item = chooserItem(page, book);
      if ((await item.count()) === 0) return false;
      const match = /(\d+(?:\.\d+)?)% of running words Mature/.exec((await item.innerText()).replace(/\s+/g, ' '));
      if (!match) return false;
      percent = Number(match[1]);
      return true;
    },
    COUNTS_TIMEOUT_MS,
    `Mature vocabulary coverage for ${book.title} to appear in Reading`,
  );
  return percent;
}

// Read again returns a finished Book to To Read without starting it, so a
// baseline Book that the manifest keeps in To Read stays there. Its completion
// history and the Known vocabulary it accepted are unchanged.
async function readAgain(page: Page, book: ManifestBook): Promise<void> {
  await page.goto(READ_TAB);
  const item = myBookItem(page, book);
  await item.locator('details.more-actions > summary').click();
  await item.getByRole('button', { name: 'Read again' }).click();
  await pollUntil(
    async () => (await workflowLabel(page, book)) === WORKFLOW_LABEL['to-read'],
    MEMBERSHIP_TIMEOUT_MS,
    `${book.title} to return to To Read after finishing`,
  );
}

// Seeds Known vocabulary the only way ADR 0092 allows: by finishing readings.
// Every baseline Book (every analyzed Book except the target) is finished in
// manifest order, so My Books still shows the `read` Books as Read; each
// finished `to-read` Book is returned to To Read with Read again. The target's
// coverage is measured once, before it is started, and must land inside
// COVERAGE_MIN_PERCENT–COVERAGE_MAX_PERCENT, or the run fails with the finished
// readings and the measured value.
async function seedKnownVocabulary(page: Page, target: ManifestBook): Promise<void> {
  const finished: string[] = [];

  // Every Book the scenario analyzes (everything but the Previously read Books)
  // except the target.
  const baseline = manifest.books.filter(book => !isPreviouslyRead(book) && book.title !== target.title);
  for (const book of baseline) {
    await startReading(page, book);
    await finishReading(page, book);
    if (book.journey === 'to-read') await readAgain(page, book);
    finished.push(book.title);
  }

  const measured = await measureCoverage(page, target);
  const summary =
    `${finished.length} reading(s) finished (${finished.join(', ')}); ` +
    `${target.title} Known coverage ${measured.toFixed(1)}%`;
  console.log(`Known vocabulary baseline: ${summary}`);
  if (measured < COVERAGE_MIN_PERCENT || measured > COVERAGE_MAX_PERCENT) {
    throw new Error(`Known coverage of ${target.title} is outside ${COVERAGE_MIN_PERCENT}–${COVERAGE_MAX_PERCENT}%: ${summary}`);
  }
}

async function startReading(page: Page, book: ManifestBook): Promise<void> {
  await page.goto('/de/library?disposition=to_read');
  const start = chooserItem(page, book).getByRole('button', { name: 'Read next' });
  await expect(start, `${book.title} has a Read next control`).toHaveCount(1, { timeout: 30_000 });
  await start.click();
  await expect(page, `starting ${book.title} as the Current reading`).toHaveURL(/\/library\?message=/, { timeout: 30_000 });
}

async function finishReading(page: Page, book: ManifestBook): Promise<void> {
  await page.goto('/de/library');
  const goal = page.locator('#primary-goal-section');
  await expect(goal.getByRole('heading', { level: 2 }), `${book.title} is the Current reading`).toContainText(book.title, {
    timeout: 30_000,
  });
  const finish = goal.locator('details').filter({ hasText: 'Mark reading finished' }).first();
  await finish.locator('summary').click();
  await finish.getByRole('button', { name: 'Mark reading finished' }).click();
  await expect(page.getByRole('heading', { name: /Reading finished/i }), `finishing ${book.title}`).toBeVisible({
    timeout: 30_000,
  });
}

// The Current reading's title on My Books opens its Book detail page, which
// lists the Book's words by Study state.
async function openBookDetail(page: Page, title: string): Promise<void> {
  await page.goto('/de/library');
  await page.locator('#primary-goal-section').getByRole('link', { name: title }).click();
  await expect(page).toHaveURL(/\/books\//);
}

// Counts that report themselves as updating are waited on first.
async function assertBookVocabulary(page: Page, book: ManifestBook): Promise<void> {
  await pollUntil(
    async () => {
      await openBookDetail(page, book.title);
      const status = page.locator('#vocabulary-counts-status');
      if ((await status.count()) === 0) return true;
      const text = await status.innerText();
      if (text.includes('unavailable')) {
        throw new Error(`Vocabulary counts for ${book.title} are unavailable: ${text.replace(/\s+/g, ' ').trim()}`);
      }
      return !text.includes('Updating');
    },
    COUNTS_TIMEOUT_MS,
    `vocabulary counts for ${book.title} to finish updating`,
  );

  const table = page.getByRole('table', { name: 'Words by Study state' });
  await expect(table.locator('tbody tr').first(), `a non-empty Book vocabulary table for ${book.title}`).toBeVisible({
    timeout: COUNTS_TIMEOUT_MS,
  });
}

// Looks up the configured lemma as a learner would: type it into the
// Concordance form and submit. The applied lookup must be a lemma lookup.
async function lookUpLemma(page: Page): Promise<void> {
  await page.goto('/de/corpus/concordance');
  await page.getByLabel('Lemma or word form').fill(concordance.lemma);
  await page.getByRole('button', { name: 'Find', exact: true }).click();
  await expect(
    page.locator('#concordance-summary'),
    `the Concordance did not apply "${concordance.lemma}" as a lemma; the analyzed corpus has no evidenced lemma of that form`,
  ).toHaveText(`Forms of ${concordance.lemma}`, { timeout: 30_000 });
}

// The Concordance must show enough lines from enough Books to be a credible
// example. Fewer means the corpus, the analysis, or the configured lemma changed.
async function assertConcordanceCorpus(page: Page): Promise<void> {
  const lines = await page.locator('li.concordance-result').count();
  const books = new Set(
    (await page.locator('.concordance-source-title').allTextContents()).map(title => title.trim()).filter(Boolean),
  );
  if (lines < concordance.minimumOccurrences || books.size < concordance.minimumBooks) {
    throw new Error(
      `The analyzed corpus yields ${lines} Concordance line(s) from ${books.size} Book(s) for lemma "${concordance.lemma}"; ` +
        `the screenshot needs at least ${concordance.minimumOccurrences} lines from ${concordance.minimumBooks} Books. ` +
        'Check the concordance lemma in e2e/screenshot/manifest.json and the analysis results.',
    );
  }
}

// The Concordance has no part-of-speech control, so the lemma's occurrences
// include nominalised and other forms. Opens the first result, within the first
// page, whose identified token is the configured part of speech, then checks
// that the token shows lemma and dependency evidence and resolves to the lemma.
// Each result is opened in turn and the browser goes back between them.
async function openSentenceStudy(page: Page): Promise<void> {
  const concordanceSummary = page.locator('#concordance-summary');
  const links = page.getByRole('link', { name: 'Study this sentence' });
  const candidates = Math.min(await links.count(), STUDY_CANDIDATE_LIMIT);
  expect(candidates, `the Concordance for "${concordance.lemma}" has no results to study`).toBeGreaterThan(0);

  const skipped: string[] = [];
  for (let index = 0; index < candidates; index++) {
    await links.nth(index).click();
    await expect(page.locator('#sentence-study-heading'), 'the sentence Study view opened').toBeVisible({ timeout: 30_000 });
    const alternative = page.locator('#sentence-study-text-alternative');
    await expect(alternative, 'the complete text alternative is closed by default').not.toHaveAttribute('open', '');
    await alternative.locator('summary').click();
    await expect(alternative, 'the complete text alternative opens as a native disclosure').toHaveAttribute('open', '');
    const target = alternative.locator('ol.sentence-study-tokens li', { has: page.getByText('identified target') });
    await expect(target, 'the sentence Study does not identify the target token').toHaveCount(1);
    const upos = (await target.locator('code').first().innerText()).trim();
    if (upos !== concordance.upos) {
      skipped.push(upos);
      await page.goBack();
      await expect(concordanceSummary, 'returned to the Concordance results').toBeVisible({ timeout: 30_000 });
      continue;
    }

    const evidence = (await target.innerText()).replace(/\s+/g, ' ').trim();
    expect(evidence, 'the target token lacks analyzer lemma evidence').toContain('analyzer lemma');
    expect(evidence, `the target token does not resolve to the lemma "${concordance.lemma}"`).toContain(
      `effective lemma ${concordance.lemma}`,
    );
    expect(evidence, 'the target token lacks dependency evidence').toContain('dependency');
    return;
  }
  throw new Error(
    `None of the first ${candidates} Concordance results for "${concordance.lemma}" identifies a ${concordance.upos} token ` +
      `(found: ${skipped.join(', ')}). Check the concordance lemma in e2e/screenshot/manifest.json.`,
  );
}

type ColorScheme = 'light' | 'dark';

async function settleAndCapture(page: Page, outputPath: string, colorScheme: ColorScheme = 'light'): Promise<void> {
  await page.emulateMedia({ colorScheme });
  // The app follows the operating-system scheme, so the capture must render the
  // scheme it is named after: check the rendered surface token, not just the media query.
  const surface = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--mouseion-color-surface').trim());
  expect(surface, `the rendered surface follows the ${colorScheme} color scheme before ${outputPath} is captured`).toBe(
    colorScheme === 'dark' ? '#111a22' : '#f3f6f7',
  );
  await page.evaluate(() => document.fonts.ready);
  await page.waitForFunction(() => document.querySelectorAll('.htmx-request').length === 0, undefined, { timeout: 15_000 });
  // Covers below the fold are lazy-loaded, so scroll the whole page once to make
  // every image request, then return to the top before measuring.
  await page.evaluate(async () => {
    for (let y = 0; y < document.body.scrollHeight; y += 400) {
      window.scrollTo(0, y);
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    window.scrollTo(0, 0);
  });
  await page.waitForFunction(
    () => Array.from(document.images).every(image => image.complete && image.naturalWidth > 0),
    undefined,
    { timeout: 30_000 },
  );

  const height = await page.evaluate(() => document.documentElement.scrollHeight);
  await page.screenshot({
    path: outputPath,
    fullPage: true,
    clip: { x: 0, y: 0, width: 1280, height: Math.min(height, MAX_SCREENSHOT_HEIGHT) },
    type: 'png',
  });
}

// Captures both My Books tabs in one color scheme after the same status checks,
// so the dark variant is held to the same standard as the light capture. The
// first path is the To Read tab (with the Current reading) and the second the
// Read tab.
async function captureMyBooks(page: Page, colorScheme: ColorScheme, toReadPath: string, readPath: string): Promise<void> {
  for (const book of manifest.books) {
    expect(await workflowLabel(page, book), `${book.title} status in My Books`).toBe(WORKFLOW_LABEL[book.journey]);
  }
  await page.goto(TO_READ_TAB);
  await settleAndCapture(page, toReadPath, colorScheme);
  await page.goto(READ_TAB);
  await settleAndCapture(page, readPath, colorScheme);
}

test('the scenario Books are analyzed, readings seed Known vocabulary, and Reading, My Books, Concordance, and Study are captured', async ({ page }) => {
  const [currentBook] = booksWithJourney('current');
  expect(booksWithJourney('read'), 'manifest has exactly one read Book').toHaveLength(1);
  expect(booksWithJourney('current'), 'manifest has exactly one current Book').toHaveLength(1);
  expect(booksWithJourney('previously-read').length, 'manifest keeps at least one Previously read Book').toBeGreaterThan(0);
  expect(booksWithJourney('to-read').length, 'manifest keeps at least one To Read Book').toBeGreaterThan(0);

  await createAccount(page);
  const credential = await addCalibreLibrary(page);

  for (const book of manifest.books) {
    await addFromCalibre(page, credential, book);
  }
  await waitForScenarioBooks(page);

  const toRead = manifest.books.filter(book => !isPreviouslyRead(book));
  await waitForAnalyses(page, toRead);

  await seedKnownVocabulary(page, currentBook);

  await startReading(page, currentBook);
  await assertBookVocabulary(page, currentBook);
  await expect(page.locator('#primary-goal-section').getByRole('heading', { level: 2 })).toContainText(currentBook.title);
  await openBookDetail(page, currentBook.title);
  await settleAndCapture(page, readingOutputPath);

  await captureMyBooks(page, 'light', myBooksOutputPath, myBooksReadOutputPath);
  await captureMyBooks(page, 'dark', myBooksDarkOutputPath, myBooksReadDarkOutputPath);

  await lookUpLemma(page);
  await assertConcordanceCorpus(page);
  await settleAndCapture(page, concordanceOutputPath);

  await openSentenceStudy(page);
  await settleAndCapture(page, studyOutputPath);
});
