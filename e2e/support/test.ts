import { spawn, type ChildProcess } from 'node:child_process';
import net from 'node:net';
import { setTimeout as delay } from 'node:timers/promises';
import { test as base, expect, type Page } from '@playwright/test';

async function availableLoopbackPort(): Promise<number> {
  const server = net.createServer();
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const address = server.address();
  await new Promise<void>((resolve, reject) => server.close(error => error ? reject(error) : resolve()));
  if (!address || typeof address === 'string') throw new Error('Could not select a loopback port for fixture server');
  return address.port;
}

const FIXTURE_READY_TIMEOUT_MS = 30_000;
const FIXTURE_HEALTH_TIMEOUT_MS = 5_000;

async function waitForFixture(url: string, server: ChildProcess): Promise<void> {
  const deadline = Date.now() + FIXTURE_READY_TIMEOUT_MS;
  let lastError: unknown;
  server.once('error', error => { lastError = error; });
  while (Date.now() < deadline) {
    if (lastError && server.pid === undefined) throw new Error(`Could not start fixture server: ${String(lastError)}`);
    if (server.exitCode !== null) throw new Error(`Fixture server exited before becoming ready (code ${server.exitCode})`);
    const remaining = deadline - Date.now();
    if (remaining <= 0) break;
    try {
      const response = await fetch(`${url}/healthz`, {
        signal: AbortSignal.timeout(Math.min(FIXTURE_HEALTH_TIMEOUT_MS, remaining)),
      });
      if (response.ok) return;
      lastError = new Error(`Fixture server health check returned ${response.status}`);
    } catch (error) {
      lastError = error;
    }
    await delay(100);
  }
  throw new Error(`Fixture server did not become ready within ${FIXTURE_READY_TIMEOUT_MS / 1000}s at ${url}: ${String(lastError)}`);
}

async function stopFixture(server: ChildProcess): Promise<void> {
  if (server.exitCode !== null || server.signalCode !== null) return;
  if (server.pid === undefined) return;
  try {
    process.kill(-server.pid, 'SIGTERM');
  } catch {
    server.kill('SIGTERM');
  }
  const exited = new Promise<void>(resolve => server.once('exit', () => resolve()));
  await Promise.race([exited, delay(5_000)]);
  if (server.exitCode === null && server.signalCode === null) {
    try {
      process.kill(-server.pid, 'SIGKILL');
    } catch {
      server.kill('SIGKILL');
    }
  }
}

type WorkerFixtureServer = {
  forFile: (file: string) => Promise<string>;
  close: () => Promise<void>;
};

export const test = base.extend<{}, { fixtureServer: WorkerFixtureServer }>({
  // waitForFixture has its own 30-second readiness diagnostic; keep it below
  // this timeout instead of the 15-second per-test timeout so a server that
  // never becomes ready names that startup step.
  fixtureServer: [async ({}, use, workerInfo) => {
    const externalURL = process.env.MOUSEION_REUSE_FIXTURE === '1'
      ? process.env.MOUSEION_FIXTURE_URL ?? (process.env.MOUSEION_FIXTURE_ADDR && `http://${process.env.MOUSEION_FIXTURE_ADDR}`)
      : undefined;
    if (process.env.MOUSEION_REUSE_FIXTURE === '1' && !externalURL) {
      throw new Error('Set MOUSEION_FIXTURE_URL or MOUSEION_FIXTURE_ADDR when MOUSEION_REUSE_FIXTURE=1.');
    }
    if (externalURL && workerInfo.config.workers !== 1) {
      throw new Error('External fixture review requires --workers=1 to avoid shared mutable state.');
    }

    let activeFile: string | undefined;
    let activeURL: string | undefined;
    let activeProcess: ChildProcess | undefined;
    const fixtureServer: WorkerFixtureServer = {
      forFile: async file => {
        if (externalURL) {
          if (activeFile && activeFile !== file) {
            throw new Error('External fixture mode supports one spec file per invocation; restart it between files.');
          }
          activeFile = file;
          return externalURL;
        }
        if (activeFile === file && activeURL) return activeURL;
        if (activeProcess) await stopFixture(activeProcess);

        const port = await availableLoopbackPort();
        const addr = `127.0.0.1:${port}`;
        const url = `http://${addr}`;
        const binary = process.env.MOUSEION_FIXTURE_BIN;
        activeProcess = spawn(binary ?? 'go', binary ? [] : ['run', '../cmd/fixtureserver'], {
          cwd: process.cwd(),
          env: { ...process.env, MOUSEION_FIXTURE_ADDR: addr, ...(file.endsWith('study-forms-italian.spec.ts') ? { MOUSEION_FIXTURE_STUDY_IT_VERB: '1' } : {}), ...(file.endsWith('study-forms-ancient-greek.spec.ts') ? { MOUSEION_FIXTURE_STUDY_GRC_NOUN: '1' } : {}), ...(file.endsWith('study-forms-ancient-greek-adjective.spec.ts') ? { MOUSEION_FIXTURE_STUDY_GRC_ADJ: '1' } : {}), ...(file.endsWith('study-forms-ancient-greek-verb.spec.ts') ? { MOUSEION_FIXTURE_STUDY_GRC_VERB: '1' } : {}), ...(file.endsWith('study-due-chip.spec.ts') ? { MOUSEION_FIXTURE_STUDY_DUE: '12', MOUSEION_FIXTURE_STUDY_DUE_IT: '5' } : {}), ...(file.endsWith('poetry-presentation.spec.ts') ? { MOUSEION_FIXTURE_STUDY_POETRY: '1' } : {}), ...(file.endsWith('study-separable-particle.spec.ts') ? { MOUSEION_FIXTURE_STUDY_SEPARABLE: '1' } : {}), ...(file.endsWith('study-reports.spec.ts') ? { MOUSEION_FIXTURE_STUDY_REPORTS: '1' } : {}), ...(file.endsWith('study-session.spec.ts') || file.endsWith('study-session-nojs.spec.ts') || file.endsWith('study-details.spec.ts') ? { MOUSEION_FIXTURE_STUDY_SESSION: '1' } : {}), ...(file.endsWith('study-production.spec.ts') || file.endsWith('study-production-nojs.spec.ts') || file.endsWith('study-known-marks.spec.ts') ? { MOUSEION_FIXTURE_STUDY_PRODUCTION: '1' } : {}), ...(file.endsWith('study-production-exclude.spec.ts') ? { MOUSEION_FIXTURE_STUDY_PRODUCTION_CHOICE: '1' } : {}), ...(file.endsWith('study-production-idiom.spec.ts') ? { MOUSEION_FIXTURE_STUDY_PRODUCTION_IDIOM: '1' } : {}), ...(file.endsWith('study-hero-reviews.spec.ts') ? { MOUSEION_FIXTURE_STUDY_DUE: '2' } : {}), ...(file.endsWith('devices-lesepult.spec.ts') ? { MOUSEION_FIXTURE_DEVICE_SEEN: '1' } : {}), ...(file.endsWith('devices-document-tabs.spec.ts') || file.endsWith('devices-document-tabs-no-js.spec.ts') ? { MOUSEION_FIXTURE_DOCUMENT_TABS: '1' } : {}), ...(file.endsWith('devices-read-spans.spec.ts') ? { MOUSEION_FIXTURE_READ_SPANS: '1' } : {}), ...(file.endsWith('device-completion.spec.ts') ? { MOUSEION_FIXTURE_DEVICE_COMPLETION: '1' } : {}), ...(file.endsWith('current-reading-hero.spec.ts') ? { MOUSEION_FIXTURE_READING_STANDIN: '1' } : {}), ...(file.endsWith('reading-all-languages.spec.ts') ? { MOUSEION_FIXTURE_READING_SIX_BOOKS: '1' } : {}), ...(file.endsWith('reading-unavailable.spec.ts') ? { MOUSEION_FIXTURE_UNAVAILABLE_BOOK: '1', MOUSEION_FIXTURE_NOTHING_NEEDS_ACTION: '1' } : {}), ...(file.endsWith('site-header.spec.ts') || file.endsWith('empty-states.spec.ts') ? { MOUSEION_FIXTURE_NOTHING_NEEDS_ACTION: '1' } : {}), ...(file.endsWith('onboarding.spec.ts') ? { MOUSEION_FIXTURE_EMPTY_LEARNER: '1' } : {}), ...(file.endsWith('onboarding-book.spec.ts') ? { MOUSEION_FIXTURE_EMPTY_LEARNER: 'to-read' } : {}) },
          stdio: ['ignore', 'ignore', 'inherit'],
          detached: true,
        });
        await waitForFixture(url, activeProcess);
        activeFile = file;
        activeURL = url;
        return url;
      },
      close: async () => {
        if (activeProcess) await stopFixture(activeProcess);
      },
    };
    try {
      await use(fixtureServer);
    } finally {
      await fixtureServer.close();
    }
  }, { scope: 'worker', timeout: 45_000 }],
  // Match the worker fixture's timeout so its readiness diagnostic wins over the
  // 15-second per-test timeout.
  baseURL: [async ({ fixtureServer }, use, testInfo) => {
    await use(await fixtureServer.forFile(testInfo.file));
  }, { scope: 'test', timeout: 45_000 }],
});

export { expect };
export type { Page, Locator } from '@playwright/test';

// isCompactProject reports whether the running project uses a compact viewport.
export const isCompactProject = () => test.info().project.name.startsWith('compact');

// signIn signs the fixture learner in and waits for the Reading page.
export async function signIn(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill('fixture-learner');
  await page.getByLabel('Password').fill('fixture-password');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page).toHaveURL(/\/reading/);
}

// Book detail folds Linked documents and Analysis behind a disclosure on compact
// screens (open already for a Book that needs action); open it where it shows.
export async function openBookSide(page: Page) {
  const summary = page.locator('#book-side-more > summary');
  if (!(await summary.isVisible())) return;
  if ((await page.locator('#book-side-more').getAttribute('open')) === null) await summary.click();
}

// activityPill is the header's background activity pill in the layout the page
// has: the summary of the Background activity popover from 768px, the plain
// link to Activity below it. Both forms are in the page; CSS shows one.
export function activityPill(page: Page) {
  const compact = page.viewportSize()!.width < 768;
  return page.locator('#site-header-activity').locator(compact ? 'a.activity-pill' : 'summary');
}

// pagerTop is where the named pager sits in the viewport.
export async function pagerTop(page: Page, name: string) {
  const box = await page.getByRole('navigation', { name }).boundingBox();
  return box!.y;
}

// expectSteady checks that paging a list in place left the pager under the
// pointer, unless the page reached the end of its scroll range, where the
// browser has to move it.
export async function expectSteady(page: Page, name: string, before: number) {
  const after = await pagerTop(page, name);
  const atLimit = await page.evaluate(
    () => window.scrollY <= 0 || window.scrollY >= document.documentElement.scrollHeight - window.innerHeight - 1,
  );
  if (!atLimit) expect(Math.abs(after - before)).toBeLessThanOrEqual(1);
}
