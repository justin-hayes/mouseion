# Browser acceptance smoke

The harness uses a Go in-memory fixture server and Playwright, as decided in
ADR 0033. It binds no PostgreSQL, River, NLP, or other network service.
The fixture credentials are `fixture-learner` / `fixture-password` and are
testing data only.

From the repository root, run `make browser-smoke`. The command installs the
locked Node through `make tools`, installs the locked npm dependencies from
`package-lock.json` when needed, installs Chromium and WebKit, and starts the
fixture server through Playwright. Chromium continues
to run the complete existing suite on desktop and compact viewports in light
and dark colour schemes. WebKit runs only the specs named in `webkitSpecs` in
`playwright.config.ts` (`webkit-native`, `analysis-evidence`,
`analysis-evidence-current-reading`, `reading-book-states` and `shell-mobile`)
in the same four viewport/appearance combinations, so the complete workflow
suite is not multiplied by a second engine. Its projects request reduced motion,
because the fixture always has a Book in preparation and the header's running
pill would otherwise repaint every frame into the traces. Run only that focused
matrix with `make browser-smoke-webkit` (or `cd e2e && npm run smoke:webkit`).

The Playwright projects own the desktop/compact × light/dark matrix. An
ordinary test reads its project's viewport (`page.viewportSize()`) and colour
scheme instead of looping over them, so each combination runs once per project.
A test keeps its own width only when that width is the contract: a named
breakpoint or special width (for example 320px, 768px, or 900px), a 200% text
check, or a transition between widths within one test. Tests that open their own
WebKit browser context read the project's viewport and scheme from
`test.info().project.use`. Tests that switch the OS colour scheme or the app's
`data-theme` attribute within one page keep those in-test switches, because the
projects do not drive those mechanisms.

Playwright runs four workers locally and one per CPU core in CI. Each worker starts and owns an independent
in-memory fixture server on a loopback port for its current spec file; it stops
that server and starts a fresh one at the next file boundary. Tests in a file
remain ordered and may share state; different files and projects start from a
fresh fixture baseline and cannot depend on execution order. The test fixture
provides each test's worker URL as Playwright `baseURL`, including
manually-created browser contexts and pages. The runner never attaches to an
existing server.

For manual visual or screenshot review, the recommended path is to let
Playwright manage the per-worker fixture servers, and capture all desired states
in one invocation and browser session. If an external fixture server is needed,
start it yourself and run one worker, for example:

```sh
cd e2e
MOUSEION_FIXTURE_ADDR=127.0.0.1:8099 go run ../cmd/fixtureserver
# In another terminal, from e2e:
MOUSEION_REUSE_FIXTURE=1 MOUSEION_FIXTURE_URL=http://127.0.0.1:8099 \
  npx playwright test tests/typography.spec.ts --workers=1 --project=desktop-light
```

External-fixture mode rejects parallel workers and multiple spec files because
that server has one mutable store. Use one spec file per invocation and restart
the external server between invocations. If source or embedded assets change,
rebuild and restart the external server before capturing the updated UI.

## Interactive browser investigation

Use the bundled Playwright CLI when a ticket calls for inspecting rendered UI,
reproducing an interaction, or debugging a browser test. It is optional and
uses the locked `@playwright/test` dependency's `npx playwright cli` through
the mise-managed Node; do not add a separate browser automation package.

1. If needed, run `make tools` from the repository root, then install the
   locked npm dependencies and Chromium from `e2e/`:

   ```sh
   ../bin/mise exec -- npm ci --ignore-scripts
   ../bin/mise exec -- npx --no-install playwright install chromium
   ```

2. In a separate terminal at the repository root, start a dedicated fixture
   server for this task on an unused loopback port. `8099` is only an example:
   pick a port no other process is using and use that same port consistently
   for the rest of the task. Keep this process separate from the acceptance
   runner:

   ```sh
   mkdir -p "$HOME/.cache/gotmp"
   GOTMPDIR="$HOME/.cache/gotmp" MOUSEION_FIXTURE_ADDR=127.0.0.1:8099 go run ./cmd/fixtureserver
   ```

   Use the fixture sign-in page with the fixture credentials above
   (`fixture-learner` / `fixture-password`, testing data only) to browse
   authenticated fixture states. The fixture server is deterministic and
   in-memory, with canned states that are illustrative rather than
   production-parity evidence (ADR 0033, ADR 0088): a fixture state can show
   how the UI renders but cannot establish that a production job reached it.
   Use an isolated dev stack only when the behavior depends on real services,
   and verify real job transitions through the integration path.

3. From `e2e/`, pick a session name unique to the task (`reading-focus` below
   is only an example), keep browser state and CLI output in task-specific
   scratch, and open a named headless session with Chromium. The locked CLI
   defaults to headless, so do not pass `--headed`:

   ```sh
   export PLAYWRIGHT_CLI_SESSION=reading-focus
   export PLAYWRIGHT_MCP_OUTPUT_DIR="$HOME/.cache/scratch/mouseion-playwright-cli/$PLAYWRIGHT_CLI_SESSION"
   mkdir -p "$PLAYWRIGHT_MCP_OUTPUT_DIR"
   ../bin/mise exec -- npx --no-install playwright cli open http://127.0.0.1:8099 --browser=chromium
   ../bin/mise exec -- npx --no-install playwright cli resize 375 667
   ../bin/mise exec -- npx --no-install playwright cli snapshot --filename="$PLAYWRIGHT_MCP_OUTPUT_DIR/compact-signin.yml"
   ```

   Confirm the compact snapshot file is in the scratch directory after the
   resize: `snapshot` without `--filename` returns the snapshot inline instead
   of writing a file, so pass an absolute path under
   `$PLAYWRIGHT_MCP_OUTPUT_DIR`. Use
   `../bin/mise exec -- npx --no-install playwright cli --help` for commands
   such as `find`, `press`, and `screenshot`. To step through focus or
   navigation, for example `press Tab` then `snapshot` to see where focus
   moved. To inspect a failing browser test, see the failure-artifact section
   below: failed runs retain traces and screenshots under `playwright-report/`
   and `test-results/`. Browser state and fixture data reset independently:
   close and reopen the browser session to clear sign-in and browser storage;
   restart the fixture process to reset fixture data.

4. Clean up only what this task owns. Close only your own named session with
   `../bin/mise exec -- npx --no-install playwright cli close` (do not use
   `close-all` or `kill-all`) and stop only the fixture process you started.
   Share a selected screenshot or trace only when it helps review a visual
   change or explain a finding, and keep exploratory artifacts out of Git.

When browser behavior is an acceptance criterion, use the existing focused
Playwright spec in `e2e/tests/` where possible and add an assertion if the
behavior is uncovered. Run that spec with its runner-managed fixture rather
than the task's fixture process; for example, from `e2e/`:

```sh
../bin/mise exec -- npx --no-install playwright test tests/keyboard-focus.spec.ts --project=compact-light
```

The runner starts its own fixture by default: do not set
`MOUSEION_REUSE_FIXTURE` for this command, because an inherited
`MOUSEION_REUSE_FIXTURE=1` switches to external-fixture mode or fails.

In the handoff, report the browser question, the page or state you observed,
the concrete finding or diagnosis (or that the CLI did not resolve it), the
viewport when relevant, and the focused test result separately from the
interactive findings. Pilot this on the next two frontend tickets that need
browser investigation; a screenshot alone is not a benefit.

## Browser setup and CI

WebKit requires its browser binary and Linux runtime libraries. Locally,
`make browser-smoke` downloads the browsers with `npx playwright install chromium
webkit`; the system libraries for WebKit on a supported Linux host come from
`cd e2e && npx playwright install-deps webkit`, which needs administrator
privileges.

CI does not install browsers or system packages per shard. A `browser-fixture`
job builds the commit-matched fixture server once per run, and each of the four
`--shard=n/4` jobs downloads it and installs the locked npm dependencies on the
runner. The shard then runs `npx playwright test` inside the official Playwright
image pinned by digest in `.github/workflows/ci.yml` (`PLAYWRIGHT_IMAGE`). That image
provides Chromium, WebKit, and their Linux runtime libraries. The run passes
`--network=host` for the loopback fixture server, `--ipc=host` for Chromium
shared memory, `--init` for process cleanup, and the runner's own UID so
reports, traces, and screenshots stay writable for the failure-artifact upload.
To reproduce a shard locally, run `make templ`, build `.tmp/fixtureserver` with
`go build -o .tmp/fixtureserver ./cmd/fixtureserver`, and run `npm ci
--ignore-scripts` in `e2e/`. Then run the same command from the repository root,
with `PLAYWRIGHT_IMAGE` set to the workflow's value:

```sh
docker run --rm --init --ipc=host --network=host --user "$(id -u):$(id -g)" \
  -e CI=true -e HOME=/tmp -e MOUSEION_FIXTURE_BIN=/work/.tmp/fixtureserver \
  -v "$PWD:/work" -w /work/e2e "$PLAYWRIGHT_IMAGE" \
  npx playwright test --shard=1/4
```

A shard must not wait out the whole job before saying where it stalled. Each
shard pulls the Playwright image through `tools/browser-image-pull.sh` with a
five-minute deadline; a pull that times out or fails names the image step
instead of consuming the job's 20-minute timeout. The container run is bounded
at 11 minutes by `tools/browser-smoke-run.sh`: Playwright's `globalTimeout` in
`playwright.config.ts` stops a stalled CI test run at 10 minutes and reports the
tests still in progress as interrupted, while the outer limit catches a
container that stalls before Playwright starts or before its report is written,
naming the start-up step. The fixture server has its own 30-second readiness
check whose message names the server as the step that did not become ready; the
worker and `baseURL` fixture timeouts sit above it so the generic 15-second
per-test timeout cannot mask that message. Normal shards take about 3 to 8
minutes.

A missing browser or library makes the job fail, because Playwright stops at
launch rather than skipping the project. The `Browser smoke` aggregate check
still requires every shard to pass.

Dependency and update policy: the image tag must equal the locked
`@playwright/test` version. Renovate opens one `build(deps)` PR covering
`e2e/package.json`, `e2e/package-lock.json`, and the image tag and digest in
`.github/workflows/ci.yml` (the image is matched by a regex manager in
`renovate.json5`), so the two never move separately; the image registry
publishes no release timestamp, so the group waits for the npm package's
three-day release age. When reviewing the PR, confirm the new image contains
the browser builds that version expects. The
`Verify Playwright image matches locked version` step still fails CI if they
differ. Image provisioning and pull time are part of the CI cost; compare
end-to-end shard timings against the previous run before claiming a speedup.

The WebKit journey covers server-rendered sign-in and invalid-credential
recovery, the authenticated shell and native language/navigation forms,
keyboard-operable confirmation disclosure, compact/desktop overflow and target
geometry, focus, and a JavaScript-disabled sign-in/navigation/form/disclosure
path. The journey restores the active study language before finishing. Each
spec file has a fresh fixture store, while the ordered scenario sequence within
the file stays deterministic.

The focused Concordance journey also runs in all four WebKit projects. It checks
the applied lookup and Book scope, occurrence-list semantics in Playwright's
browser accessibility snapshot, native context disclosures, sentence-study
navigation/return, and the JavaScript-disabled server-rendered path. An
accessibility snapshot is browser automation evidence, not a real VoiceOver
validation; assistive-technology verification must be reported separately.

Screenshots, video, traces, and the HTML report are retained for failures only.

`@playwright/test` is updated through ordinary dependency changes with the
lockfile committed. This suite complements, and does not replace, Go tests.

Reading acceptance includes the Reading page's Current reading hero and its
sections (Preparing, Started, On hold, To Read, Read), Book states and their
recovery actions, the Device-supplied position on the Book detail page (there is
no position form), Device completion and Previously read history, focus
restoration, reduced-motion preference, and the retired-route refusals.
Activity, Devices & sync, and Study each have their own specs. The Classical
catalog fixture journey adds a whole Work from the built-in catalog, checks its
grouped Reading row and numbered Book strip, moves the Work to To Read, and
opens a prepared constituent Book from Reading's grouped rows. Read-only
assertions run across desktop/compact and light/dark projects, as do the
stateful finish/history/reread flows, which each receive a fresh file-scoped
fixture. Migration tests separately assert retained active snapshot contents
and completion provenance.

## Browser rendering and contrast checks

`tests/migration-coverage.spec.ts` verifies the one embedded application
stylesheet, absence of retired Pico/split stylesheets, and removal of Pico CSS
tokens. It intentionally does not ban generic utility class names: those are
implementation details, while the responsive/theme suite checks representative
pages for their semantic content, usable controls, and layout behavior.

Rendered text contrast assertions use `support/contrast.ts`. It measures the
browser-computed foreground and composites translucent foreground/background
colors through transparent element ancestors before calculating WCAG sRGB
contrast; a fully transparent document canvas uses the browser's white default.
CSS colors accepted by the browser (including RGB and modern color syntax such
as OKLCH) are converted through a 1×1 canvas to sRGB. A non-solid background
image or unresolvable color fails with a diagnostic instead of producing a
ratio. This deliberately does not attempt to sample images/gradients, account
for ancestor `opacity`, blend modes, pseudo-elements, or prove text is actually
visible; those require different rendering evidence. Automated DOM and contrast
checks do not establish real VoiceOver behavior.

The Book detail page's degraded word-list states (counts updating, counts
unavailable and no current analysis) are reached through
`POST /fixture/vocabulary-browse-scenario` with a `scenario` form value, which
exists only in the fixture server. The empty value restores the default fixture.
`book-detail.spec.ts` sets a scenario per test and resets it afterwards.

## Responsive/theme snapshots and failure artifacts

The responsive/theme suite primarily uses geometry, ARIA, and computed-style
assertions. Add a visual snapshot only for a stable, high-value region whose
structure is not adequately covered by those checks; keep dynamic identifiers,
dates, and progress values masked. Snapshot changes require explicit human
review for hierarchy and semantic regressions. Never update snapshots
automatically in CI.

From `e2e/`, update reviewed baselines explicitly with
`npx playwright test --update-snapshots` (or the equivalent project wrapper).
Committed baselines belong under `e2e/tests/**/__snapshots__/`. Failed runs
retain reviewable output in `playwright-report/` and `test-results/`; traces,
screenshots, and videos are retained there according to the Playwright config.

## Documentation screenshots of Reading, Concordance, and Study

`make screenshot-my-books` builds the documentation screenshots
`doc/images/my-books.png`, `doc/images/my-books-dark.png` (the Reading page
from the top), `doc/images/my-books-read.png`,
`doc/images/my-books-read-dark.png` (its Read section),
`doc/images/reading.png` (the Current reading's Book detail page),
`doc/images/concordance.png`, and `doc/images/sentence-study.png` on an isolated
Compose stack. It is separate from
`make browser-smoke` and CI. Nothing is written unless every assertion passes.
The procedure, durations, and clean-up are in the
[development guide](../doc/development.md#regenerating-screenshots).

- The learner workflow adds a Calibre library and a KOReader Device on Devices,
  then pushes every scenario Book from the library, as the Calibre plugin does
  (`POST /calibre/v1/books` with the EPUB and cover). It waits for each
  analyzed Book through Reading, computes each Book's Document digest from its
  EPUB as the KOReader plugin does (the first Device report links it), and seeds the reading facts as the Device plugin does: a
  Finished Book status for every Book the manifest leaves Read, then a Reading
  Book status and a ten-minute Page visit for the `current` Book so it becomes
  the Current reading. It then asserts the `current` Book's title, a non-empty
  Words in this book summary (lemma count and at least one Study-state count),
  and the linked Document digest on its Book detail page before capturing it.
  Reading is then captured in the light and dark color schemes, once from the
  top (with the Current reading) and once for the Read section, which must list
  exactly the Books the manifest leaves Read, and each capture asserts every
  Book's bucket first.
- The Concordance lookup types the lemma configured in the `concordance` block of
  `screenshot/manifest.json` into the Concordance form. The capture fails unless
  the analyzed corpus yields at least `minimumOccurrences` lines from at least
  `minimumBooks` Books. The sentence Study opens the first result, within the
  first page, whose identified token has the configured part of speech, and
  checks its lemma and dependency evidence.
- The run fails unless the `current` Book's Mature coverage, shown on its To
  Read row before it is started, is exactly 0%: finishing Books changes no
  vocabulary (ADR 0136) and the scenario studies nothing. The finished readings
  and the measured coverage are printed.
- Each wait is bounded and names the Book or step that stalled. Analysis of the
  full set is bounded at 30 minutes; the Playwright test budget is 75 minutes.
- Source books are pinned Project Gutenberg editions in
  `screenshot/manifest.json`, cached under the ignored `.tmp/screenshot/`.
  A checksum mismatch stops the run; review the manifest before changing a pin.
- The stack uses its own Compose project (`mouseion-screenshot`), binds the web
  port to `127.0.0.1`, generates secrets per run, provisions German only, and
  never reads the maintainer's `.env`.
- The Stanza and Hugging Face model volumes are reused across runs. Run
  `make screenshot-my-books-clean` to remove the project's containers and
  volumes, including those model caches.
- Requires Docker with Compose v2.24.4 or newer and network access to
  www.gutenberg.org on the first run; the target installs the locked Node
  through `make tools`.
