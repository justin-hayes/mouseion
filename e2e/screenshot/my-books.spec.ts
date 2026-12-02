// Learner workflow for the documentation screenshots. It creates the first
// account, a Calibre library and a KOReader Device, pushes each scenario Book
// from that library the way the Calibre plugin does, waits for covers and each
// analysis, then seeds the reading facts as the Device plugin does: a Book
// status report and Page visits for the target, and a Finished status for every
// Book the scenario leaves Read. It then captures the Reading view and the My
// Books To Read and Read sections in light and dark schemes, then looks up the
// configured lemma and captures the Concordance and one sentence Study. Every
// input comes from the environment set by run.mjs, and every wait is bounded and
// reports the Book or step that stalled.
import { expect, test, type Page } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

// `previously-read` is a Book finished on a Device without being the target: it
// is recorded as a completion and lands in the Read section.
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

// The scenario finishes every Book the manifest leaves Read (its `read` and
// `previously-read` journeys). A To Read Book is never finished and returned.
// Known identities from completion are exact (canonical lemma plus analyzed part of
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
  current: 'Started',
};

async function pollUntil(check: () => Promise<boolean>, timeoutMs: number, description: string): Promise<void> {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (await check()) return;
    await new Promise(resolve => setTimeout(resolve, POLL_INTERVAL_MS));
  }
  throw new Error(`Timed out after ${timeoutMs / 1000}s waiting for ${description}`);
}

// A Previously read Book is finished on a Device without being the target: it
// is never started as the Current reading or used for the coverage baseline.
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

// Adds a KOReader Device on the Devices page and reads the credential it shows
// once, as a learner copies it into the plugin.
async function addDevice(page: Page): Promise<CalibreCredential> {
  await page.goto('/devices');
  await page.getByLabel('Device name').fill('KOReader');
  await page.getByRole('button', { name: 'Add device' }).click();
  await expect(page.locator('#device-credential')).toBeVisible({ timeout: 30_000 });
  return {
    username: ((await page.locator('#device-username').textContent()) ?? '').trim(),
    password: ((await page.locator('#device-password').textContent()) ?? '').trim(),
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

// Reading lists every bucket on one page; the old tab query no longer filters.
// Opens Reading and returns the Book's row, or null when it is not listed.
async function openBookTab(page: Page, book: ManifestBook) {
  for (const tab of [TO_READ_TAB, READ_TAB]) {
    await page.goto(tab);
    const item = myBookItem(page, book);
    if ((await item.count()) > 0) return item;
  }
  return null;
}

// The Book detail page lists the digest its pushed file is linked under. A Book
// status report or Page visit names that digest, as the plugin does.
async function bookDigest(page: Page, book: ManifestBook): Promise<string> {
  const item = await openBookTab(page, book);
  if (!item) throw new Error(`${book.title} is not listed in My Books`);
  await item.getByRole('link', { name: book.title }).click();
  const link = page.locator('li[data-document-link]').first();
  await expect(link, `${book.title} has a Document link`).toBeVisible({ timeout: 30_000 });
  const digest = await link.getAttribute('data-document-link');
  if (!digest) throw new Error(`${book.title} has no Document digest`);
  return digest;
}

// Berlin's calendar date, as the Book status report's status_date.
function berlinDate(date: Date): string {
  return new Intl.DateTimeFormat('en-CA', {
    timeZone: 'Europe/Berlin',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(date);
}

// Posts one Book status report as the KOReader plugin does.
async function postBookStatus(
  page: Page,
  device: CalibreCredential,
  book: ManifestBook,
  digest: string,
  status: 'reading' | 'complete',
): Promise<void> {
  const response = await page.request.post('/koreader/v1/book-statuses', {
    headers: { 'X-Auth-User': device.username, 'X-Auth-Key': device.password },
    data: {
      documents: [{ digest, title: book.title, authors: book.author }],
      statuses: [{
        digest,
        status,
        status_date: berlinDate(new Date()),
        observed_at: Math.floor(Date.now() / 1000),
        backfill: false,
      }],
    },
  });
  expect(response.status(), `Book status report for ${book.title}: ${await response.text()}`).toBe(200);
}

// Posts one 10-minute Page visit as the KOReader statistics plugin does, so the
// Book has a qualifying Reading day and can be the Current reading.
async function postPageVisit(
  page: Page,
  device: CalibreCredential,
  book: ManifestBook,
  digest: string,
): Promise<void> {
  const response = await page.request.post('/koreader/v1/page-visits', {
    headers: { 'X-Auth-User': device.username, 'X-Auth-Key': device.password },
    data: {
      documents: [{ digest, title: book.title, authors: book.author, language: 'de', pages: 100 }],
      visits: [{
        digest,
        page: 1,
        total_pages: 100,
        start: Math.floor(Date.now() / 1000),
        duration: 10 * 60,
      }],
    },
  });
  expect(response.status(), `Page visit for ${book.title}: ${await response.text()}`).toBe(200);
}

// Reading is not a page: a To Read Book's row on My Books carries its coverage
// evidence.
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

// The My Books membership badge names the Book's status (To Read, Started, Read).
// Reading the page fresh keeps the check current.
async function workflowLabel(page: Page, book: ManifestBook): Promise<string> {
  const item = await openBookTab(page, book);
  if (!item) return 'missing';
  return (await item.locator('.library-book__membership').innerText()).replace(/\s+/g, ' ').trim();
}

// Pushes a Book from Calibre and waits for it to appear in My Books as To Read.
// Device facts are seeded after every analysis has finished.
async function addFromCalibre(page: Page, credential: CalibreCredential, book: ManifestBook): Promise<void> {
  await pushFromCalibre(page, credential, book);
  await pollUntil(
    async () => (await workflowLabel(page, book)) === WORKFLOW_LABEL['to-read'],
    MEMBERSHIP_TIMEOUT_MS,
    `${book.title} to appear in My Books after the Calibre push`,
  );
}

// A To Read Book is ready for Reading once its candidate shows current known
// vocabulary coverage. Until then it stays in the chooser's in-progress or
// not-assessed group, and the group text is reported if it never gets there.
async function analysisState(page: Page, book: ManifestBook): Promise<string> {
  const item = chooserItem(page, book);
  if ((await item.count()) === 0) return 'not listed in My Books';
  const text = (await item.innerText()).replace(/\s+/g, ' ').trim();
  if (/(\d+(?:\.\d+)?)% of running words Mature/.test(text)) return 'ready';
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

// The chooser shows each To Read Book's Mature coverage. The Current reading is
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

function digestFor(digests: Map<number, string>, book: ManifestBook): string {
  const digest = digests.get(book.gutenberg);
  if (!digest) throw new Error(`no Document digest for ${book.title}`);
  return digest;
}

// Records the Books the scenario leaves Read as Device completions, in manifest
// order, then measures the target's coverage before it is started. A To Read
// Book is skipped so the capture keeps its manifest bucket. The target's
// coverage must land inside COVERAGE_MIN_PERCENT–COVERAGE_MAX_PERCENT, or the
// run fails with the completed readings and the measured value.
async function seedKnownVocabulary(
  page: Page,
  device: CalibreCredential,
  digests: Map<number, string>,
  target: ManifestBook,
): Promise<void> {
  const finished: string[] = [];

  for (const book of manifest.books) {
    if (book.title === target.title) continue;
    if (book.journey !== 'read' && !isPreviouslyRead(book)) continue;
    await postBookStatus(page, device, book, digestFor(digests, book), 'complete');
    if (book.journey === 'read') finished.push(book.title);
  }

  const measured = await measureCoverage(page, target);
  const summary =
    `${finished.length} reading(s) completed (${finished.join(', ')}); ` +
    `${target.title} Mature coverage ${measured.toFixed(1)}%`;
  console.log(`Reading baseline: ${summary}`);
  if (measured < COVERAGE_MIN_PERCENT || measured > COVERAGE_MAX_PERCENT) {
    throw new Error(`Mature coverage of ${target.title} is outside ${COVERAGE_MIN_PERCENT}–${COVERAGE_MAX_PERCENT}%: ${summary}`);
  }
}

// Makes the target the Current reading with a Reading Book status and a
// ten-minute Page visit after 00:00 Berlin of the status date.
async function startReading(
  page: Page,
  device: CalibreCredential,
  digests: Map<number, string>,
  book: ManifestBook,
): Promise<void> {
  const digest = digestFor(digests, book);
  await postBookStatus(page, device, book, digest, 'reading');
  await postPageVisit(page, device, book, digest);
  await page.goto('/de/library');
  await expect(
    page.locator('#primary-goal-section').getByRole('heading', { level: 2 }),
    `${book.title} is the Current reading`,
  ).toContainText(book.title, { timeout: 30_000 });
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

// Captures both My Books sections in one color scheme after the same status
// checks, so the dark variant is held to the same standard as the light
// capture. The first path is the To Read section (with the Current reading) and
// the second the Read section.
async function captureMyBooks(page: Page, colorScheme: ColorScheme, toReadPath: string, readPath: string): Promise<void> {
  for (const book of manifest.books) {
    expect(await workflowLabel(page, book), `${book.title} status in My Books`).toBe(WORKFLOW_LABEL[book.journey]);
  }
  await page.goto(TO_READ_TAB);
  await settleAndCapture(page, toReadPath, colorScheme);
  await page.goto(READ_TAB);
  await settleAndCapture(page, readPath, colorScheme);
}

test('the scenario Books are analyzed, Device facts seed the reading state, and Reading, My Books, Concordance, and Study are captured', async ({ page }) => {
  const [currentBook] = booksWithJourney('current');
  expect(booksWithJourney('read'), 'manifest has exactly one read Book').toHaveLength(1);
  expect(booksWithJourney('current'), 'manifest has exactly one current Book').toHaveLength(1);
  expect(booksWithJourney('previously-read').length, 'manifest keeps at least one Previously read Book').toBeGreaterThan(0);
  expect(booksWithJourney('to-read').length, 'manifest keeps at least one To Read Book').toBeGreaterThan(0);

  await createAccount(page);
  const credential = await addCalibreLibrary(page);
  const device = await addDevice(page);

  for (const book of manifest.books) {
    await addFromCalibre(page, credential, book);
  }
  await waitForScenarioBooks(page);

  const toRead = manifest.books.filter(book => !isPreviouslyRead(book));
  await waitForAnalyses(page, toRead);

  const digests = new Map<number, string>();
  for (const book of manifest.books) {
    digests.set(book.gutenberg, await bookDigest(page, book));
  }

  await seedKnownVocabulary(page, device, digests, currentBook);

  await startReading(page, device, digests, currentBook);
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
