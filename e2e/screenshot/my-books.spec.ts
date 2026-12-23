// Learner workflow for the documentation screenshots. It creates the first
// account, a Calibre library and a KOReader Device, pushes each scenario Book
// from that library the way the Calibre plugin does, waits for covers and each
// analysis, then seeds the reading facts as the Device plugin does: a Book
// status report and Page visits for the target, and a Finished status for every
// Book the scenario leaves Read. It then captures the Current reading's Book
// detail page and the Reading page (from the top, and its Read section) in
// light and dark schemes, then looks up the configured lemma and captures the
// Concordance and one sentence Study. Every
// input comes from the environment set by run.mjs, and every wait is bounded and
// reports the Book or step that stalled.
import { expect, test, type Page } from '@playwright/test';
import { createHash } from 'node:crypto';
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
// Finishing a Book changes no vocabulary (ADR 0136): a word becomes Mature only
// through Study, and the scenario studies nothing, so the target's Mature
// coverage must read exactly 0%. Anything else means completion leaked into
// Study progress.
const EXPECTED_MATURE_PERCENT = 0;

const COVER_TIMEOUT_MS = 6 * 60_000;
// Stanza analysis of full-length EPUBs runs on CPU and the Books are analyzed
// in parallel, so this bounds the whole To Read analysis set.
const ANALYSIS_TIMEOUT_MS = 30 * 60_000;
const COUNTS_TIMEOUT_MS = 5 * 60_000;
const MEMBERSHIP_TIMEOUT_MS = 60_000;
const POLL_INTERVAL_MS = 5_000;
const MAX_SCREENSHOT_HEIGHT = 1600;
// Space kept above and below a section captured on its own.
const SECTION_MARGIN = 16;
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
  await expect(page).toHaveURL(/\/reading$/, { timeout: 30_000 });
}

// A generated login, as the Devices page shows it once.
interface PluginCredential {
  username: string;
  password: string;
}

// Adds the Calibre library on the Devices page and reads the credential it
// shows once, as a learner copies it into the plugin.
async function addCalibreLibrary(page: Page): Promise<PluginCredential> {
  await page.goto('/devices');
  await page.getByLabel('Calibre library name').fill(calibreLibraryName);
  await page.getByRole('button', { name: 'Add Calibre library' }).click();
  await expect(page.locator('#calibre-credential')).toBeVisible({ timeout: 30_000 });
  return {
    username: ((await page.locator('#calibre-username').textContent()) ?? '').trim(),
    password: ((await page.locator('#calibre-password').textContent()) ?? '').trim(),
  };
}

// Adds a KOReader Device on the Devices page and reads the credential it shows
// once, as a learner copies it into the plugin.
async function addDevice(page: Page): Promise<PluginCredential> {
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
async function pushFromCalibre(page: Page, credential: PluginCredential, book: ManifestBook): Promise<void> {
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

// Reading is one page per study language: the Current reading hero, then the
// Preparing, Started, On hold, To Read and Read sections.
const READING = `/${manifest.language}/reading`;
const READ_SECTION = '#reading-read';

function myBookItem(page: Page, book: ManifestBook) {
  return page.locator('#library-results li.library-book', {
    has: page.getByRole('heading', { name: book.title, exact: true }),
  });
}

// Opens Reading and returns the Book's row, or null when it is not listed.
async function openBookRow(page: Page, book: ManifestBook) {
  await page.goto(READING);
  const item = myBookItem(page, book);
  return (await item.count()) > 0 ? item : null;
}

// KOReader names a file by its Document digest: the MD5 of up to twelve
// 1024-byte samples at offsets 0, 1 KiB, 4 KiB, 16 KiB and so on by factors of
// four (internal/download/partialmd5.go). The plugin computes it from the file
// on the Device, so the scenario computes it from the EPUB it pushed. The first
// Device report of the digest links it to the one Book that carries it.
function documentDigest(book: ManifestBook): string {
  const data = readFileSync(join(booksDir, `${book.gutenberg}.epub`));
  const hash = createHash('md5');
  for (let index = 0; index < 12; index++) {
    const offset = index === 0 ? 0 : 1024 * 4 ** (index - 1);
    if (offset >= data.length) break;
    hash.update(data.subarray(offset, Math.min(offset + 1024, data.length)));
  }
  return hash.digest('hex');
}

// KOReader signs every request with the Device username and, as its key, the
// lower-case MD5 hex of the password (internal/auth/devices.go DeviceKey).
function deviceHeaders(device: PluginCredential): Record<string, string> {
  return { 'X-Auth-User': device.username, 'X-Auth-Key': createHash('md5').update(device.password).digest('hex') };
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
  device: PluginCredential,
  book: ManifestBook,
  digest: string,
  status: 'reading' | 'complete',
): Promise<void> {
  const response = await page.request.post('/koreader/v1/book-statuses', {
    headers: deviceHeaders(device),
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
  device: PluginCredential,
  book: ManifestBook,
  digest: string,
): Promise<void> {
  const response = await page.request.post('/koreader/v1/page-visits', {
    headers: deviceHeaders(device),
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

// A To Read Book's row in the To Read section carries its coverage evidence.
function toReadItem(page: Page, book: ManifestBook) {
  return page.locator('#reading-to-read .library-book', {
    has: page.getByRole('heading', { name: book.title, exact: true }),
  });
}

// Reads the Book's row on the Reading page already open.
async function bookStatus(page: Page, book: ManifestBook): Promise<'missing' | 'no-cover' | 'ready'> {
  const item = myBookItem(page, book);
  if ((await item.count()) === 0) return 'missing';
  const cover = item.locator('img.book-cover-media__image');
  if ((await cover.count()) === 0) return 'no-cover';
  const loaded = await cover.first().evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth > 0);
  return loaded ? 'ready' : 'no-cover';
}

async function waitForScenarioBooks(page: Page): Promise<void> {
  const statuses = new Map<number, 'missing' | 'no-cover' | 'ready'>();
  await pollUntil(
    async () => {
      await page.goto(READING);
      for (const book of manifest.books) {
        statuses.set(book.gutenberg, await bookStatus(page, book));
      }
      return [...statuses.values()].every(status => status === 'ready');
    },
    COVER_TIMEOUT_MS,
    'every scenario book with its pushed cover in Reading',
  ).catch(() => undefined);

  const unresolved = manifest.books
    .filter(book => statuses.get(book.gutenberg) !== 'ready')
    .map(book => `${book.title} (${statuses.get(book.gutenberg) ?? 'not checked'})`);
  expect(unresolved, 'scenario books missing from Reading or without a loaded cover').toEqual([]);
}

// The Reading row's Status pill names the Book's status (To Read, Started, Read).
// Reading the page fresh keeps the check current.
async function workflowLabel(page: Page, book: ManifestBook): Promise<string> {
  const item = await openBookRow(page, book);
  if (!item) return 'missing';
  return (await item.locator('.library-book__membership').innerText()).replace(/\s+/g, ' ').trim();
}

// Pushes a Book from Calibre and waits for its row to appear in Reading. A new
// Book is listed under Preparing until its analysis completes and it moves to
// To Read; waitForAnalyses waits for that. Device facts are seeded after every
// analysis has finished.
async function addFromCalibre(page: Page, credential: PluginCredential, book: ManifestBook): Promise<void> {
  await pushFromCalibre(page, credential, book);
  await pollUntil(
    async () => (await openBookRow(page, book)) !== null,
    MEMBERSHIP_TIMEOUT_MS,
    `${book.title} to appear in Reading after the Calibre push`,
  );
}

// A To Read Book's analysis is complete once its row in the To Read section
// shows its Mature and in-study coverage. Until then it is listed under
// Preparing (or Needs your attention), and its row text is reported if it never
// gets there.
async function analysisState(page: Page, book: ManifestBook): Promise<string> {
  const item = toReadItem(page, book);
  if ((await item.count()) === 0) {
    const elsewhere = page.locator(`#library-results li.library-book, #reading-attention li`, { hasText: book.title });
    if ((await elsewhere.count()) === 0) return 'not listed in Reading';
    return `not ready: ${(await elsewhere.first().innerText()).replace(/\s+/g, ' ').trim().slice(0, 160)}`;
  }
  const text = (await item.innerText()).replace(/\s+/g, ' ').trim();
  if (/(\d+(?:\.\d+)?)% Mature · /.test(text)) return 'ready';
  return `not ready: ${text.slice(0, 160)}`;
}

async function waitForAnalyses(page: Page, books: ManifestBook[]): Promise<void> {
  const states = new Map<number, string>();
  await pollUntil(
    async () => {
      await page.goto(READING);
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

// The To Read section shows each To Read Book's Mature coverage. The Current
// reading is measured here, before it is started, while it is still a To Read
// row.
async function measureCoverage(page: Page, book: ManifestBook): Promise<number> {
  let percent = Number.NaN;
  await pollUntil(
    async () => {
      await page.goto(READING);
      const item = toReadItem(page, book);
      if ((await item.count()) === 0) return false;
      const match = /(\d+(?:\.\d+)?)% Mature · /.exec((await item.innerText()).replace(/\s+/g, ' '));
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
// Book is skipped so the capture keeps its manifest bucket. The target's Mature
// coverage must stay at EXPECTED_MATURE_PERCENT, or the run fails with the
// completed readings and the measured value.
async function recordCompletions(
  page: Page,
  device: PluginCredential,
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
  console.log(`Reading completions: ${summary}`);
  if (measured !== EXPECTED_MATURE_PERCENT) {
    throw new Error(`Mature coverage of ${target.title} is not ${EXPECTED_MATURE_PERCENT}% after completions alone: ${summary}`);
  }
}

// Makes the target the Current reading with a Reading Book status and a
// ten-minute Page visit after 00:00 Berlin of the status date.
async function startReading(
  page: Page,
  device: PluginCredential,
  digests: Map<number, string>,
  book: ManifestBook,
): Promise<void> {
  const digest = digestFor(digests, book);
  await postBookStatus(page, device, book, digest, 'reading');
  await postPageVisit(page, device, book, digest);
  await page.goto(READING);
  await expect(currentReadingTitle(page), `${book.title} is the Current reading`).toHaveText(book.title, { timeout: 30_000 });
}

// The Current reading hero's title at the top of Reading.
function currentReadingTitle(page: Page) {
  return page.locator('#primary-goal-section .current-hero #current-reading-title');
}

// The Current reading hero's title opens its Book detail page, which lists the
// Book's words by Study state.
async function openBookDetail(page: Page, title: string): Promise<void> {
  await page.goto(READING);
  await currentReadingTitle(page).getByRole('link', { name: title, exact: true }).click();
  await expect(page).toHaveURL(/\/books\//);
}

// The hero's comprehension block draws the Comprehension bar once the counts
// are ready; a word in place of the figures means they are not.
async function assertCurrentReadingCoverage(page: Page, book: ManifestBook): Promise<void> {
  await page.goto(READING);
  const comprehension = page.locator('.current-hero__comprehension');
  await expect(comprehension, `the Current reading hero of ${book.title} shows its coverage`).toBeVisible({ timeout: 30_000 });
  await expect(
    comprehension.getByText('Coverage returns when the counts are ready.'),
    `the coverage counts of ${book.title} are ready in the hero`,
  ).toHaveCount(0);
  await expect(comprehension.locator('.current-hero__occurrences')).toContainText('word occurrences');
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

  const summary = page.locator('#vocabulary-workflow');
  await expect(summary.getByRole('heading', { name: 'Words in this book', exact: true }), `the Words in this book summary for ${book.title}`).toBeVisible({
    timeout: COUNTS_TIMEOUT_MS,
  });
  await expect(summary.locator('[data-lemma-count]'), `a non-empty Words in this book summary for ${book.title}`).toHaveText(/^[1-9][\d,]* lemmas$/, {
    timeout: COUNTS_TIMEOUT_MS,
  });
  await expect(
    summary.getByRole('list', { name: 'Words by Study state' }).getByRole('link').first(),
    `a non-empty Study state count for ${book.title}`,
  ).toBeVisible({ timeout: COUNTS_TIMEOUT_MS });
}

// Looks up the configured lemma as a learner would: type it into the
// Concordance form and submit. The applied lookup must be a lemma lookup, whose
// heading reads "Forms of <lemma>" and may name its part of speech.
async function lookUpLemma(page: Page): Promise<void> {
  await page.goto(`/${manifest.language}/corpus/concordance`);
  await page.getByLabel('Lemma or word form').fill(concordance.lemma);
  await page.getByRole('button', { name: 'Find', exact: true }).click();
  await expect(
    page.locator('#concordance-summary'),
    `the Concordance did not apply "${concordance.lemma}" as a lemma; the analyzed corpus has no evidenced lemma of that form`,
  ).toHaveText(new RegExp(`^Forms of ${concordance.lemma}\\s*(· \\S.*)?$`), { timeout: 30_000 });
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

// Captures the page from the top, or, when `section` is given, the full-width
// band around that element, so a section further down the page gets its own
// image. Either is at most MAX_SCREENSHOT_HEIGHT tall.
async function settleAndCapture(
  page: Page,
  outputPath: string,
  colorScheme: ColorScheme = 'light',
  section?: string,
): Promise<void> {
  await page.emulateMedia({ colorScheme });
  // The app follows the operating-system scheme, so the capture must render the
  // scheme it is named after: check the rendered surface token, not just the media query.
  const surface = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--ground').trim());
  expect(surface, `the rendered surface follows the ${colorScheme} color scheme before ${outputPath} is captured`).toBe(
    colorScheme === 'dark' ? '#12181E' : '#F5F6F3',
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
  let top = 0;
  let bottom = height;
  if (section) {
    const box = await page.locator(section).evaluate(element => {
      const rect = element.getBoundingClientRect();
      return { top: rect.top + window.scrollY, bottom: rect.bottom + window.scrollY };
    });
    top = Math.max(0, Math.floor(box.top) - SECTION_MARGIN);
    bottom = Math.min(height, Math.ceil(box.bottom) + SECTION_MARGIN);
  }
  await page.screenshot({
    path: outputPath,
    fullPage: true,
    clip: { x: 0, y: top, width: 1280, height: Math.min(bottom - top, MAX_SCREENSHOT_HEIGHT) },
    type: 'png',
  });
}

// Captures Reading in one color scheme after the same status checks, so the
// dark variant is held to the same standard as the light capture. The first
// path is the page from the top (the Current reading hero and the first
// sections), the second its Read section, which lists exactly the Books the
// scenario leaves Read.
async function captureReading(page: Page, colorScheme: ColorScheme, topPath: string, readPath: string): Promise<void> {
  for (const book of manifest.books) {
    expect(await workflowLabel(page, book), `${book.title} status in Reading`).toBe(WORKFLOW_LABEL[book.journey]);
  }
  await page.goto(READING);
  await expect(page.locator('#library-page-title'), 'Reading shows its masthead, not the onboarding checklist').toHaveText('Reading');
  await expect(page.locator('#reading-attention'), 'no scenario Book needs attention').toHaveCount(0);
  const readTitles = manifest.books
    .filter(book => book.journey === 'read' || isPreviouslyRead(book))
    .map(book => book.title)
    .sort();
  const listed = (await page.locator(`${READ_SECTION} li.library-book h2`).allInnerTexts()).map(title => title.trim()).sort();
  expect(listed, 'the Read section lists exactly the Books the scenario leaves Read').toEqual(readTitles);
  await settleAndCapture(page, topPath, colorScheme);
  await settleAndCapture(page, readPath, colorScheme, READ_SECTION);
}

test('the scenario Books are analyzed, Device facts seed the reading state, and Reading, Book detail, Concordance, and Study are captured', async ({ page }) => {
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
    digests.set(book.gutenberg, documentDigest(book));
  }

  await recordCompletions(page, device, digests, currentBook);

  await startReading(page, device, digests, currentBook);
  await assertCurrentReadingCoverage(page, currentBook);
  await assertBookVocabulary(page, currentBook);
  await expect(
    page.locator(`#book-detail-documents li[data-document-link="${digestFor(digests, currentBook)}"]`),
    `the Device's reports linked ${currentBook.title} to the pushed file's Document digest`,
  ).toBeVisible();
  await settleAndCapture(page, readingOutputPath);

  await captureReading(page, 'light', myBooksOutputPath, myBooksReadOutputPath);
  await captureReading(page, 'dark', myBooksDarkOutputPath, myBooksReadDarkOutputPath);

  await lookUpLemma(page);
  await assertConcordanceCorpus(page);
  await settleAndCapture(page, concordanceOutputPath);

  await openSentenceStudy(page);
  await settleAndCapture(page, studyOutputPath);
});
