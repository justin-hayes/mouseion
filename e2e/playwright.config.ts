import { defineConfig, devices } from '@playwright/test';

// WebKit runs the native-controls journey, the Analysis evidence situations,
// including the Current reading over a failed re-analysis, the Book states
// on Reading and the compact shell (tab bar and back links); the remaining
// specs run in Chromium only.
const webkitSpecs = ['**/webkit-native.spec.ts', '**/analysis-evidence.spec.ts', '**/analysis-evidence-current-reading.spec.ts', '**/reading-book-states.spec.ts', '**/shell-mobile.spec.ts', '**/book-page.spec.ts', '**/installed-app.spec.ts'];
// The fixture always has a Book in preparation, so a signed-in page can show
// the header's running pill with its endlessly spinning icon. Headless WebKit
// repaints each frame of it into Playwright's trace and video screencasts,
// which starves a CI runner and pushes these journeys past the test timeout.
// The WebKit projects request reduced motion, which stops the spinner; they
// cover native controls, not motion.
const webkit = { ...devices['Desktop Safari'], browserName: 'webkit' as const, reducedMotion: 'reduce' as const };

export default defineConfig({
  testDir: './tests',
  fullyParallel: false,
  // CI runners vary in size (2 vCPUs for private repositories, 4 for public);
  // each worker drives a browser and its own fixture server, so match cores.
  workers: process.env.CI ? '100%' : 4,
  timeout: 15_000,
  // A stalled CI shard used to be cancelled at the job's 20-minute timeout with
  // no diagnosis. End the run at 10 minutes so Playwright fails and reports the
  // tests still in progress, leaving room in the job budget for the five-minute
  // image pull, setup, and the outer run limit in .github/workflows/ci.yml.
  // Local runs stay unlimited.
  globalTimeout: process.env.CI ? 10 * 60_000 : undefined,
  expect: { timeout: 5_000 },
  // One retry keeps a transient failure from failing the shard outright, but
  // a test that passes only on retry is flaky and must not pass CI.
  retries: process.env.CI ? 1 : 0,
  failOnFlakyTests: !!process.env.CI,
  // A committed .only would silently shrink the suite; fail instead.
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['html', { outputFolder: 'playwright-report', open: 'never' }], ['line']] : 'list',
  use: {
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    video: 'retain-on-failure',
    headless: true,
  },
  projects: [
    { name: 'desktop-light', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, colorScheme: 'light' } },
    { name: 'desktop-dark', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 }, colorScheme: 'dark' } },
    { name: 'compact-light', use: { ...devices['Desktop Chrome'], viewport: { width: 375, height: 667 }, colorScheme: 'light' } },
    { name: 'compact-dark', use: { ...devices['Desktop Chrome'], viewport: { width: 375, height: 667 }, colorScheme: 'dark' } },
    { name: 'webkit-desktop-light', testMatch: webkitSpecs, use: { ...webkit, viewport: { width: 1280, height: 800 }, colorScheme: 'light' } },
    { name: 'webkit-desktop-dark', testMatch: webkitSpecs, use: { ...webkit, viewport: { width: 1280, height: 800 }, colorScheme: 'dark' } },
    { name: 'webkit-compact-light', testMatch: webkitSpecs, use: { ...webkit, viewport: { width: 375, height: 667 }, colorScheme: 'light' } },
    { name: 'webkit-compact-dark', testMatch: webkitSpecs, use: { ...webkit, viewport: { width: 375, height: 667 }, colorScheme: 'dark' } },
  ],
});
