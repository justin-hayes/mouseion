# Development Guide

How to build, test, and change Mouseion. For running an installation, see the
[operations guide](operations.md).

## Toolchain

- Go: the toolchain version is the `go` directive in `go.mod`. Every Go tool
  the build runs is a `tool` directive in `go.mod`, invoked through `go tool`
  with no install step: templ, govulncheck, actionlint, deadcode, and the
  protobuf plugins `protoc-gen-go` and `protoc-gen-go-grpc`. The pinned templ's
  minimum Go version must stay at or below that `go` directive.
- Python: the exact interpreter is in `.python-version`, which uv reads for
  `uv sync`, `uv run`, `uv tool run` and `uv python install`; `requires-python`
  in `nlp/pyproject.toml` stays the package's compatibility range. Python is
  held below 3.14 in `renovate.json5`; moving to it is its own change, lifted
  as described under "Holds" under "Dependency updates".
- Everything else (uv, Node, protoc, sqlc, golangci-lint, Biome, ShellCheck and
  the Tailwind CLI): `make tools` installs them through mise at the versions
  pinned in `mise.toml` and verified against the committed `mise.lock`
  ([ADR 0189](adr/0189-developer-tools-pinned-by-mise-updated-by-renovate.md)).
  Any make target that needs a tool installs it from the lock on first use. Run
  a tool directly with `bin/mise exec -- <tool>`, or through its make target.
- Java 8 or newer for `make check-classical-epub`, which downloads the pinned
  EPUBCheck release into the shared tool cache described below.
- Docker, for the Testcontainers-based integration tests.

The pinned tools the repository downloads itself rather than through mise
(daisyUI for the frontend CSS build and EPUBCheck) are cached once per user in
`${MOUSEION_TOOL_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/mouseion/tools}`, keyed
by tool and version, so every worktree reuses the same files and a version bump
downloads beside the old one. Set `MOUSEION_TOOL_CACHE` to override the
location. The SHA-256 checksum pinned in the script is verified on every use,
including cached files. Frontend CSS still stages the unversioned daisyUI
plugin path under the per-worktree `.tmp/frontend-css/` directory because the
stylesheet source references it.

Go dependencies are pinned in `go.mod`/`go.sum`. Python dependencies are
declared in `nlp/pyproject.toml` and locked, with hashes, in `nlp/uv.lock`
([ADR 0089](adr/0089-nlp-python-dependency-locking.md)). `make setup` installs
the locked uv through `make tools`, reads `.python-version`, and runs `uv sync
--locked --no-build` to create `.venv`: binary-only wheels, CPU-only PyTorch
from the lock's explicit index, and no build of the NLP project. Python
commands need `PYTHONPATH=nlp/src:gen/python`. CI and the NLP image use the
same uv version, which `make check-dockerfiles` verifies.

```sh
make setup
make gen
make build
make test
make lint
make check-frontend-css
```

Formatting is enforced: `make lint` fails on unformatted Go, Python or
first-party JavaScript. Fix it with `bin/mise exec -- golangci-lint fmt ./...`,
`.venv/bin/ruff format nlp/src nlp/tests nlp/scripts tools/*.py`, and
`bin/mise exec -- biome format --write`.

`make lint` also type-checks the NLP service source and its developer scripts
(`nlp/src`, `nlp/scripts`), and the Python scripts in `tools/`, with mypy, using
the configuration in `nlp/pyproject.toml`. The generated protobuf package is on
the type search path, so the gRPC request and response messages are typed;
third-party libraries without stubs are listed in per-module overrides there.
Unannotated or partly annotated functions are rejected.

The Python lint also covers security (`S`, flake8-bandit) and size ceilings
(`PLR0911`, `PLR0912`, `PLR0913`, `PLR0915`). Their thresholds are set
explicitly in `nlp/pyproject.toml`; a function that genuinely needs more carries
a justified `# noqa` rather than a raised limit.

Complexity is measured as cognitive complexity, not path count: nesting is what
makes a function hard to hold in mind, and SonarQube Cloud's `python:S3776`
charges for it. `make python-complexity` closes that gap: it runs a pinned
complexipy over `nlp/src`, `nlp/scripts`, `tools/*.py` and the Calibre plugin
source at Sonar's limit of 15, the Python counterpart of `gocognit` in
`.golangci.yml`. Tests are exempt, as they are for `gocognit`. The `PLR0912`
branch ceiling caps wide branch chains that a cognitive score can under-weight.
`make lint` runs it, and so does CI on Python changes. Split a function it flags
rather than suppressing it.

## Common commands

| Command | Purpose |
| --- | --- |
| `make build` | `go build ./...` plus Python `compileall` |
| `make test` | Go unit tests and pytest |
| `make test-js` | First-party JavaScript unit tests under `internal/webapp/static/test/` (Node's built-in runner); `make test` runs it too |
| `make test-go RACE=1` | Go unit tests under the race detector; CI runs it with `GO_COVERAGE=1`, which also writes the coverage profile. `RACE=1` is shared with `make test` and the integration targets |
| `make coverage` | Python, JavaScript, and Go coverage reports in `.tmp/coverage/` (the Go integration part needs the `make test-integration` database prerequisites); `make coverage-python` and `make coverage-js` write only their part |
| `make coverage-new` | `make coverage`, then previews SonarQube Cloud's 80% new-code coverage gate for the lines changed since `origin/main` and lists the uncovered ones |
| `make coverage-new-ci PR=<n>` | The same preview for pull request `<n>`, against the coverage reports its latest successful CI run uploaded; lists the uncovered lines behind a failed coverage condition |
| `make mutation-new` | Mutation tests the Go code changed since `origin/main` (`MUTATION_BASE` overrides) with the unit tests and lists the surviving mutants; `MUTANT=<id>[,<id>...]` reruns those. Feedback for the author, not a gate; neither CI nor `make preflight` runs it (see [mutation testing](agents/mutation-testing.md)) |
| `make test-integration RACE=1` | PostgreSQL- and Garage-backed Go integration tests under the race detector; the same command CI runs (see the Tests section for the database prerequisites) |
| `make preflight` | Runs what CI runs for a full-change pull request: `make lint`, the JavaScript and Python tests, the Go unit tests, deadcode, `make actionlint`, `make check-tools`, `make check-codeowners`, `make check-shellcheck`, the ADR, Dockerfile, module-tidiness and stylesheet checks, the Classical and Study frequency checks, generation freshness (regenerate templ, protobuf and sqlc output, then fail on any diff), `uv lock --project nlp --check`, and `make vuln`. Each tool test runs once: the check targets' `-only` variants run the check without the test `make check-tools` already ran. Add every new CI check to its prerequisites. The Commit authors and PR-title checks are CI-only because they need a pull request title. It needs a clean checkout because of the diff check. The integration and browser suites are separate jobs, added with `PREFLIGHT_INTEGRATION=1` (which runs `make test-integration` and `make sqlc-vet`) and `PREFLIGHT_BROWSER=1` (which runs `make browser-smoke`); plain `make preflight` does not run `make sqlc-vet` because it needs a database |
| `make lint` | golangci-lint (including `gofumpt` and `goimports` formatting) over the whole module, `make calibre-plugin-check` (pinned `ruff` and `pytest` over `calibre-plugin/`, run by uv), `make koreader-plugin-check`, `make python-complexity`, plus `ruff check`, `ruff format --check`, and `mypy` over the NLP source and scripts and `tools/*.py`. Ruff enforces flake8-bandit security rules (`S`) and the `PLR0911`/`PLR0912`/`PLR0913`/`PLR0915` size rules on `nlp/src`, `nlp/tests` and `nlp/scripts`, with the thresholds set explicitly in `nlp/pyproject.toml`; Biome, installed by `make tools` via mise, over the first-party JavaScript sources and their tests (no npm packages); and `make e2e-typecheck` type-checks the Playwright specs, support code and configuration |
| `make python-complexity` | Pinned complexipy over `nlp/src`, `nlp/scripts`, `tools/*.py` and `calibre-plugin/mouseion_push`, failing on any function above SonarQube Cloud's cognitive-complexity limit of 15 (`python:S3776`); `make lint` runs it |
| `make koreader-plugin-check` | Pinned `luacheck` and `busted` over the KOReader plugin in `koreader/` (the LuaJIT commit and the `luacheck`, `busted` and `dkjson` pins are in the Makefile's `KOREADER_PLUGIN_*` variables; `dkjson` is the specs' JSON). On first use it builds that toolchain with hererocks (run by uv) into a per-user cache shared by every worktree; it needs a C compiler and network access then. `make lint` runs it, and CI runs it as its own job on `koreader/` changes |
| `make deadcode` | Fails on any function in the packages the `main` packages import that none of them reaches, with tests not counted (see "Dead code check"). CI runs it in "Build and test" on Go changes |
| `make vuln` | govulncheck over the whole module: fails on call-reachable vulnerabilities in dependencies or in the Go standard library and toolchain. CI runs it on Go changes |
| `make browser-smoke` | Playwright suite against the in-memory fixture server |
| `make browser-smoke-webkit` | Only the WebKit projects of that suite |
| `make screenshot-my-books` | Regenerate the README screenshots in `doc/images/` (see "Regenerating screenshots"; not part of CI) |
| `make check-dockerfiles` | Fail when the `Dockerfile`'s `golang` image is older than `go.mod`'s `go` directive, when `nlp/Dockerfile`'s `python` image's major.minor differs from `.python-version`, or when `nlp/Dockerfile`'s `uv==` pin differs from `mise.toml`'s `uv`; CI runs it on Go and Python changes |
| `make check-go-mod-tidy` | Fail when `go mod tidy` would change `go.mod` or `go.sum`, printing the diff; CI runs it on Go changes |
| `make check-tools` | Run every `tools/*_test.sh`, failing if any fails. CI's `changes` job runs it when `tools/` changes, so a new tool test runs with no workflow edit |
| `make check-migrations` | Fail when a shipped migration was edited, deleted or renamed, the baseline included, and name each offending file; add a new migration instead. Compares with `main` locally, or with the pull request's base commit in CI, which runs it on Go changes |
| `make actionlint` | Lint every workflow in `.github/workflows/` with the pinned actionlint. CI's `changes` job runs it when a workflow changes, so a workflow change cannot break a gate on an expression or syntax error |
| `make check-shellcheck` | Run the mise-installed ShellCheck over every `tools/*.sh`. CI's "Build and test" job runs it on build changes, which includes every tools change |
| `make dev` | Run the web server (needs PostgreSQL, the object store (`MOUSEION_S3_*`, Garage under Compose) and the NLP service) |
| `make gen` | Regenerate protobuf code from `proto/` |
| `make sqlc` | Regenerate `gen/sqlc` from `sqlc/queries/` and the migrations |
| `make sqlc-vet` | Run `sqlc vet` over every query in `sqlc/queries/` against a migrated PostgreSQL using the integration tests' database (Docker or `MOUSEION_TEST_DATABASE_URL`); fails, naming the query and PostgreSQL's error, when a query cannot be prepared or cannot be planned without an explicit rule exemption. CI runs it in the "Integration tests" job, and `make preflight PREFLIGHT_INTEGRATION=1` runs it locally |
| `make templ` | Regenerate `internal/webapp/*_templ.go` |
| `make classical-manifest` | Regenerate `internal/classical/manifest.jsonl` from `overrides.jsonl`, `layers.json` and the pinned upstream files named by `CLASSICAL_MANIFEST_UPSTREAM` |
| `make verify-classical-manifest` | Reproduce the committed Classical manifest byte-for-byte; CI runs this gate |
| `make check-classical-epub` | Validate the generator's golden EPUB fixtures under `internal/classicalepub/` with the EPUBCheck release pinned in `tools/epubcheck.sh`, failing on any error or warning; needs Java and fetches the release into the shared per-user tool cache. CI runs this gate on Go changes |
| `make study-frequency-tables` | Regenerate the Study frequency tables in `internal/domain/studyfrequency/` from the pinned wordfreq release |
| `make verify-study-frequency-tables` | Reproduce the committed Study frequency tables byte-for-byte; CI runs this gate with the regeneration checks |
| `make frontend-css` | Rebuild the committed stylesheet `internal/webapp/static/app.css` from `internal/webapp/styles/` |
| `make check-frontend-css` | Verify the Tailwind source boundary, rebuild the stylesheet, and fail if `static/app.css` differs from the committed file; CI runs it on frontend changes |
| `make check-templ-fmt` | Fail when any `internal/webapp/*.templ` differs from the pinned templ formatter's output; `go tool templ fmt internal/webapp` formats them and `make templ` regenerates the Go. CI runs it on template changes |

## Dead code check

golangci-lint's `unused` only finds unexported code that nothing references,
tests included. `make deadcode` closes the gap: it runs `deadcode` (pinned as a
`tool` in `go.mod`, run through `go tool`, so there is nothing to install) with
`-generated -test=false` over every `main` package, so exported functions and
code only tests reach are reported. Only packages the `main` packages import
are analyzed. Generated templ output is checked, because
its source is hand-written `.templ`; `gen/` (protobuf, gRPC, sqlc) is ignored.

To keep a function that nothing reaches, add a line to
`tools/deadcode-allowlist.txt`: the package import path and function
(`Type.Method` for a method), whitespace, then a one-line reason. Names carry no
line numbers. An allowlist entry that no longer matches a report fails the
check, so the list cannot go stale; delete the entry when the function is
removed or becomes reachable. `tools/deadcode-check_test.sh` tests the
comparison.

## Generated code

Regenerate rather than hand-edit:

- `internal/webapp/*_templ.go` (templ, from `internal/webapp/*.templ`),
  `gen/go` and `gen/python` (protobuf, from `proto/`), and `gen/sqlc` (sqlc)
  are committed; CI regenerates them and fails on any difference.
- `make sqlc` stays database-free: `sqlc.yaml` sets `analyzer.database: false`
  so regeneration never infers types from a database (which would change the
  generated Go) and works with `MOUSEION_SQLC_VET_DATABASE_URL` unset.
  `make sqlc-vet` checks the query layer against a migrated PostgreSQL instead.
- `internal/classical/manifest.jsonl` is generated from the hand-maintained
  `internal/classical/overrides.jsonl` and `layers.json` plus the pinned
  upstream files. Run
  `make classical-manifest CLASSICAL_MANIFEST_UPSTREAM=<dir>`, then commit the
  manifest. CI runs `make verify-classical-manifest` and fails on any byte
  difference. The real OGA and translation files never enter the repository or
  CI.
- `internal/domain/studyfrequency/*.txt` is generated by
  `tools/generate-study-frequency.py` from the pinned wordfreq release, run in a
  throwaway uv environment (ADR 0160). Run `make study-frequency-tables`, then
  commit the tables. CI runs `make verify-study-frequency-tables` with the
  regeneration checks and fails on any byte difference.
- Generating a Latin Work also runs ADR 0132's dictionary-match gate, which
  reads the Lewis & Short keys from a derived dictionary index: build one with
  `make dictionary-index` (with `DICTIONARY_LS_DIR` set) and pass it as
  `CLASSICAL_MANIFEST_LS_INDEX=<path>`. Verify never needs the index or the
  archive; it relies on the manifest generation committed. A Latin Work whose
  members sit inside a stored inner zip of the archive names that zip in the
  override (`source.container`, `source.citationContainer`); the generator
  pins such a member by its absolute offset in the outer archive, so
  preparation's single-level reader fetches it unchanged. A compressed inner
  zip is refused.
- Run `make templ` after changing a `.templ` file and commit both. Go-compiling
  `make` targets also regenerate templ output when the pinned templ is
  installed, and otherwise build the committed files, so a fresh checkout
  builds with plain `go build` and `go test`.
- Never hand-resolve a conflict in generated code. Resolve the source, then
  regenerate and stage the output. Generated templ output records source line
  and column positions, so it often conflicts even when the `.templ` edits
  merge cleanly.

### Code scanning

CodeQL runs with GitHub's default setup. Its Go autobuild compiles the
committed templ output, which is one reason that output is committed: without
it, CodeQL cannot type-check `internal/webapp`. Code behind the `integration`
build tag is not analysed.

## Tests

- **Unit tests** — `go test ./...` and `make test`. Results use Go's normal
  test cache. CI's "Build and test" job runs the unit suite under the race
  detector with `make test-go RACE=1`, the same switch a developer uses to
  reproduce a race failure locally. `RACE=1` is shared with the other Go test
  targets, so `make test`, `make test-go-integration`, and
  `make test-integration` all accept it.
- **JavaScript unit tests** — `make test-js` (also run by `make test`) runs the
  tests under `internal/webapp/static/test/` with Node's built-in runner (Node
  from `make tools`, no npm packages), using a hand-rolled fake DOM.
  `make coverage` also writes `.tmp/coverage/js.lcov`, which SonarQube Cloud
  reads. CI's Build and test job runs the same suite through `make coverage-js`
  whenever a frontend file changes, so the report reaches the pull-request
  analysis. List a new test file in `JS_TESTS` in the Makefile.

  First-party JavaScript is also linted and format-checked by the Biome binary
  mise installs from the lock (not an npm package). `make lint` runs both over
  `internal/webapp/static/*.js` and `internal/webapp/static/test/*.js` as
  configured in `biome.jsonc`, and CI runs them on frontend changes.
- **Integration tests** — `make test-integration` runs every package with the
  `integration` build tag and `-count=1`, so results are never cached. They use
  one named, reusable Testcontainers PostgreSQL instance; a template database is
  migrated once per migration set and every test gets its own clone, so tests
  are isolated and packages run in parallel. Without Docker, set
  `MOUSEION_TEST_DATABASE_URL` to a PostgreSQL role with `CREATEDB`. Where the
  test container is removed with the job (CI), set
  `MOUSEION_TEST_DISPOSABLE_CONTAINER=1`; the harness then skips the per-test
  drops described below and relies on the container's removal. It skips them
  only when it started or reused its own container, since an external server
  outlives the run, and it still forgets each finished clone's
  `pg_stat_statements` entries, because a run's clones stay live and a late
  measurement must not see another test's statements evicted. Leave it unset locally, where the named container is reused
  and skipped drops would accumulate `mouseion_t_*` databases until the 6-hour
  cleanup. Remove the
  reusable container and its data volume with `docker rm -fv <container-name>`,
  using the name in `internal/testutil/postgres_integration.go` (it carries the
  PostgreSQL major version matching `compose.yaml`); also remove an old
  `mouseion-test-postgres` container.
  Object-store integration tests call `testutil.Garage(t, ctx)`, which starts
  or reuses the named Testcontainers Garage container
  `mouseion-test-garage-2.6` (image `dxflrs/garage:v2.6.0`) and gives each test
  its own key prefix so tests run in parallel. Remove that reusable container
  with `docker rm -fv mouseion-test-garage-2.6` when its image or
  configuration changes.
  The harness cleans up after itself: the first time a process prepares a
  template, it drops `mouseion_t_*` test databases that have no
  open connection and are older than 6 hours (abandoned by a killed test
  process), and `mouseion_tmpl_*` templates other than the requested one that
  are older than 24 hours (superseded by a migration change or another
  worktree). A clone's name records its creating process and boot, so on a
  container the harness owns it also drops a clone whose process is gone as
  soon as it sees it, without waiting the 6 hours. Age is the database's creation time on disk
  (`pg_stat_file`). Each template is built under its own advisory lock (builds of
  different templates run concurrently, and one wanted by several processes is
  built once), under a scratch name that is renamed when complete. A process
  that has seen a template complete clones it without a lock. Cleanup skips a
  template whose lock is held, and nothing is forced, so a database in use is
  skipped; a run that needs a dropped template rebuilds
  it. Only those two name prefixes are touched, so it is safe on an external
  server, whose role needs the privilege to read `pg_stat_file` (a failed
  cleanup never fails a test). A reused container keeps the settings it was created with, so recreate it the
  same way after its configuration changes (for example, its 1 GB `/dev/shm`).
  A finished test does not wait for its clone's drop: the harness queues the drop
  on a bounded background pool that runs alongside later tests and coalesces
  PostgreSQL's forced checkpoints. The pool drops only clones its own process
  created. Go gives a library no process-exit hook without a `TestMain` in every
  package, so a clone still queued when a process exits is reaped by the 6-hour
  cleanup above.
  A test that needs the whole schema calls `testutil.Postgres(t, ctx, persistence.Migrate)`.
  A test that needs a partial schema state, such as the application schema
  before migration 000125, calls `testutil.PostgresAt(t, ctx, key, migrate)`
  with a key that states that state; `Postgres` rejects an anonymous migrate
  function, because a closure's runtime name cannot identify its schema. Tests
  that pass the same key share one template, so the key must determine the
  schema completely and `migrate` must not depend on a variable the key does
  not name. The template's identity also hashes the embedded migrations and the
  River and golang-migrate versions, so changing either builds a fresh
  template. An explicit key additionally hashes the running test binary's
  build, because a key may name a seeded fixture that no migration records;
  changed test code then rebuilds the fixture instead of cloning stale data.
  In `internal/persistence`, `postgresBefore` and `postgresAt` build the key
  from a migration version.
  CI's "Integration tests" job runs the suite under the race detector with
  `make test-integration RACE=1 GO_COVERAGE=1`, the same switch a developer
  uses to reproduce a race failure locally; `GO_COVERAGE=1` also writes the
  coverage profile (see "Test coverage").
- **sqlc query vetting** — `make sqlc-vet` runs the tests in
  `internal/persistence` whose files carry both the `integration` and `sqlcvet`
  build tags, so `make test-integration` and the other Go targets do not build
  them. They run `sqlc vet` over the committed queries and migrations against a
  migrated database from the integration harness, and prove the configured
  rules reject broken queries. It uses the integration tests' database,
  including `MOUSEION_TEST_DATABASE_URL` without Docker, and needs the
  mise-installed `sqlc`. The target runs only its two tests with `-count=1` and
  fails if either is not listed.
- **Study preparation** — a Study integration test prepares material with the
  harness's `prepare` step, which plans through the Study service and works the
  queued planning, material and Review-context jobs in-process, with no River
  client and no polling. A test keeps the real River client only when its subject
  is the job wiring: a page request queues one planning job, a repeat queues no
  duplicate, or a job is retried between attempts. The harness's settle check
  names every remaining Study job, so a client-backed timeout is diagnosable.
- **Wall-clock budget tests** — `make test-budget` runs the tests that hold a
  page request or query to an elapsed-time budget. Their files carry both the
  `integration` and `budget` build tags, so `make test-integration`,
  `make coverage` and CI's race-detector
  integration run do not build them. The target passes both tags, runs one
  package at a time (`-p 1`) with `-count=1`, and uses neither coverage nor the
  race detector, which would distort the measurements. It derives the packages
  and the `-run` pattern from the files carrying the `budget` build constraint,
  so only the budget tests run, and a new budget test cannot be left out.
  Each
  repeatable timed operation runs once by default; set
  `MOUSEION_TEST_BUDGET_REPETITIONS` to a positive whole number to run it that
  many times after its warm-up and judge the fastest, which separates a real
  regression from a slow moment. The Vocabulary Browse budget instead measures
  at least three runs after its warm-up when the variable is unset and judges
  the warm median, as ADR 0208 §6 requires. Every run is logged, and the
  operation's verdict line names its judged run (fastest or median) and
  budget. An operation that changes state runs once whatever the count, and its
  log line says so. An unset variable leaves `make test-budget` as it was.
  The budget tests run nightly against `main` in
  `.github/workflows/wall-clock-budget.yml`, and by hand on any branch or tag
  with `gh workflow run wall-clock-budget.yml --ref <branch-or-tag>`. A manual
  run's optional `ref` input (`-f ref=<branch-tag-or-sha>`) chooses the branch,
  tag, or commit SHA to test; checkout uses it, and the report names the commit
  actually tested.
  Pull-request CI does not run them. The nightly run sets the repetition count
  to 5 and keeps the Go test JSON output as an artifact for 90 days. A
  scheduled night ends early when `main` has not changed since the last
  successful run. A failing run, nightly or manual, opens the `budget-nightly`
  tracking issue, or comments on it when it is already open, with each failing
  test's judged run and budget; a later pass comments the recovery, and the
  issue is closed by hand. When a run fails before the budget tests report,
  including a setup failure, the issue says that instead of naming budget
  failures.
- **Harness checks** — alongside the page and query budgets, `make test-budget`
  runs `testutil`'s exhaustive harness checks: the statement-measurement test
  and the concurrency matrix for template builds and cleanup. Pull-request CI
  runs only the harness's correctness tests.
- **Database-work tests** — an integration test can hold a page request or
  store call to a database-block budget instead of an elapsed-time budget.
  `testutil.MeasureDatabaseWork` resets `pg_stat_statements` for the test's own
  database, runs the call, and returns the work its statements did: shared
  blocks hit plus shared blocks read plus temporary blocks read and written,
  per statement and in total. Block counts don't depend on CPU speed, and
  barely on concurrent load, so prefer a work budget when a wall-clock budget would flake;
  keep a wall-clock twin where elapsed latency itself is the claim. A work
  counterpart carries only the `integration` tag and runs in parallel in the
  ordinary integration suite, so pull-request CI gates on it while the
  wall-clock twin runs nightly. It
  excludes River's own polling and queue maintenance, and it must settle
  background preparation before measuring because the counters cover the whole
  test database. A work test too expensive at deployed scale may keep a smaller
  PR-time variant that proves the same claim and move the deployed-scale sweep
  behind the `budget` tag, where the nightly run holds it. Before each
  measurement it vacuums and analyzes the test
  database, so a call's plan and the pages it touches don't depend on whether
  autovacuum has reached a table yet, and it forgets the statements of dropped
  test databases, so the live ones stay under `pg_stat_statements.max`. A
  measurement during which `pg_stat_statements` evicted entries fails instead
  of under-counting. One measurement of a small call can still spike on a
  loaded test server (a single-row INSERT once counted 158 blocks, #3435), so
  `testutil.MeasureDatabaseWorkWithin` measures a call up to three times and
  keeps the first measurement within budget, or the lightest when none is; a
  regression stays over budget every time and fails with the lightest
  measurement's report. Use it only when every attempt does comparable work: a
  read, or a write whose `prepare` step, run outside the measurement, sets up a
  fresh equivalent request (such as answering the next card). A call whose
  first run does work a repeat would skip, such as a page that enqueues its
  jobs once or a post that changes what the next one does, keeps the
  single-run `testutil.MeasureDatabaseWork`, and so does a measurement a test
  compares rather than holds to a budget. The reusable Testcontainers server preloads
  `pg_stat_statements` and sets `pg_stat_statements.track=all`, and the
  template database creates the extension once, outside the application's
  migrations. An external `MOUSEION_TEST_DATABASE_URL` server needs the same
  settings (`shared_preload_libraries=pg_stat_statements`,
  `pg_stat_statements.track=all`, and `compute_query_id` auto or on), the
  extension created in every test database as a superuser, and a role allowed
  to run `pg_stat_statements_reset` (a superuser, or an explicit grant). A
  server without them fails, either while building the template database or
  when a measurement runs, with a message naming the fix.
- **Parallel tests** — every top-level test in a `_integration_test.go` file
  and in any `internal/webapp` test file calls `t.Parallel()`; its subtests may
  still walk one shared harness in order. The `paralleltest` linter enforces the
  rule in `make lint-go`; unit tests outside that scope are not checked. A test
  in scope that must stay sequential, because it changes process-wide state
  such as `log.SetOutput` or holds a wall-clock budget, opts out with
  `//nolint:paralleltest // <reason>` above the function.
- **Targeted runs** — `make test-go PACKAGES='./internal/webapp ./internal/foo'`
  or `make test-go-integration PACKAGES='./internal/persistence'`. Both put Go
  build temporary files in a per-run directory under `.tmp/go-test`. If a
  process is killed and leaves a directory behind, `make go-test-clean` removes
  only this user's `run.*` directories whose recorded process is no longer
  running.
- **Browser acceptance** — `make browser-smoke` runs Playwright against
  `cmd/fixtureserver`, a deterministic in-memory server with no PostgreSQL,
  River, or NLP ([ADR 0033](adr/0033-browser-acceptance-harness.md)). Chromium
  runs the full suite across desktop and compact viewports in light and dark
  schemes; WebKit runs a focused set of specs (native controls, Analysis
  evidence, Book states, the compact shell). See
  [`e2e/README.md`](../e2e/README.md).
- **Python** — pytest under `nlp/tests` covers the NLP producer, gRPC server,
  model provisioning, dictionary-index derivation, and the precision
  measurement script. Recovery precision reports claim no percentage until 15
  rewrites are reviewed and every closed-list lemma has a reviewed rewrite
  (`nlp/src/mouseion_nlp/precision_evidence.py`); otherwise they state
  `insufficient sample`.
- **Go assertions** — independent checks in one test are named `t.Run`
  subtests that use `require`, and dependent steps stay one sequence. See
  [assertion conventions](agents/assertion-conventions.md); the Calibre book alias
  migration test is the worked example.

### Where a Study test belongs

A Study test belongs at the lowest seam that proves its claim. An end-to-end
Study harness test costs a database, prepared material and a rendered page, so
it is kept only for an essential learner path.

The seams, lowest to highest:

1. **Domain** (`internal/domain`) — pure Study rules: ordering, placement,
   scheduling, batch composition, report outcomes, and the tier a word or Idiom
   is placed in. The rule runs with no store, no handler and no page.
2. **Handler, service and render** (`internal/webapp` and `internal/study`, no
   build tag) — what a handler or the preparation worker decides from the
   store's answers (a branch, a refusal, a redirect, a notice, which Book or
   sentence introduces a word) and what a page or card shows. Drive the code
   over a stub or fake store or the fixture store, and render the view
   directly; the test runs in the unit suite.
3. **Store** (`internal/persistence`, `integration` tag) — SQL behaviour:
   queries, counts, constraints, transactions, and the agreement between a
   whole-language read and its per-item form, tested next to the SQL.
4. **Study harness, end to end** (`internal/webapp`, `integration` tag) — one
   real learner path per feature, through PostgreSQL, the handler and the page,
   preparing synchronously (see "Study preparation" above).
5. **River client** — only where queueing, de-duplication or retries are the
   subject (see "Study preparation" above).

The keep-or-move rule:

- A test of ordering, placement, scheduling, batch composition, a report
  outcome or another pure rule moves to **domain**.
- A test of what a handler or the preparation worker chooses, renders or omits
  given the store's answers moves to a **handler, service or render** test over
  a stub or fake store or the fixture store.
- A test of what a query returns, counts or enforces moves to a **store**
  integration test.
- A test of queueing, de-duplication or retry stays with the **River client**.
- Only an essential learner path stays a **Study harness** test: one
  learner-visible workflow per feature, running through the database, the
  handler and the page, which no lower-seam test could replace with confidence.
  A ticket names its feature's paths (usually one to three) and adds them to
  the list below.
- A check that still matters and is duplicated at a lower seam is deleted, and
  the ticket names the test that now covers it. A check of retired behaviour is
  deleted with the ADR that retired it.

Every moved check asserts the same outcome at its new seam, not a weaker one,
and the ticket's PR lists every test it touched with its outcome — moved (to
which seam), kept as an essential path, kept for job wiring, or deleted — and
the test that now covers it. Before a ticket deletes the last test that reaches
a production line, it adds the lower-seam test that covers it and runs
`make coverage-new`; a store method left uncovered gets a store test.

**Stub stores.** A handler or service test's stub embeds the store interface
(or the narrower one the code reads), overrides only the methods the test needs
and leaves the rest to the embedded nil interface, so an unexpected dependency
panics instead of being hidden. The one exception is failure injection over a
working store: when a test needs every other read to behave, embed the fixture
store and override only the failing method, as `study_due_chip_test.go`'s
`dueCountFailure` does. Keep the stub in the test file that uses it
unless two tickets need the same one; the new-word reason tests
(`study_new_word_reason_test.go`) are the model, and the preparation worker's
`fakeStore` (`internal/study/worker_test.go`) is the model for the service
seam. Where the fixture store already holds the state, drive the handler over
it instead of writing a stub; `fixtureSessionWithStore` and
`performReadingRequest` build the session, and `study_status_handler_test.go`
is the worked example.

**Store interfaces.** A consumer declares the store methods it calls in an
interface beside it; the Study status store (`studyStatusStore` in
`internal/webapp/study_status.go`) is the worked example, with its family
aggregate, the smaller seams its shared helpers take (`studyStatusReadStore`,
`studyLastStudiedStore`, `studyDueCountStore`), and a write-only seam for a
write (`studyStatusWriteStore`). A consumer does not add a method to another
consumer's interface: a method a second consumer needs is declared in that
consumer's own interface. A composite exists only to wire one store value into
every consumer — the web app's `StudyStore` (`internal/webapp/study_store.go`)
is the wiring composite — and never to widen what a consumer may call. The lint width limit counts an
embedded interface as one entry while its methods still join the method set, so
a narrow entry does not narrow a seam; a test stub embeds the seam its handler
takes, and a composite-backed fake is for wiring tests only.

**The essential Study paths.** These are the end-to-end tests that stay. A
ticket adds its feature's paths here as it reviews them, so a later change
cannot quietly delete the last end-to-end test of a feature.

- **Automatic overview order** — the Study overview lists non-Paused served
  languages with cards left first, then the rest without, then the Paused group
  ordered the same way (cards left, then most recent review, then name), then
  languages Study does not serve by name; within the served groups the most
  recently studied language comes first (the latest recognition or Production
  review), then ties break by case-folded name. The focus card opens the first
  language with cards left in that order, falling back to a Paused language
  when no non-Paused one has cards left, and the old `/study/priority` form
  records nothing.
- **Upcoming in the Current reading leading Today** — a word coming up at least
  `UpcomingMinCount` times in the Current reading is prepared and offered
  before a more frequent word, its card says why before the answer shows, and
  the introduction card reads no Read text.
- **Read text before a new word** — a word whose only sentences lie outside
  Read text gets no Study material: material whose sentence now lies outside
  Read text is superseded on the next plan and the word prepared again from
  Read text, like an Idiom's. (That rule, and the frequency floor, are proved
  at the service seam in `internal/study/plan_test.go`.)
- **Today and its batches** — opening Today prepares the day's new words and
  offers the batch; taking it introduces them and shows the first card; grading
  the cards finishes the day.
- **The batch session** — the card flow shows the batch's progress, the answer
  that completes the batch leads to its summary, and the summary is shown once.
- **The card's met line and forms** — a word met while reading shows "Met N×
  in your reading · last …" and its dictionary forms on the answer side only:
  the question side shows neither, and the page credits Wiktionary.
- **The Study overview** — the overview lists each of the learner's languages
  by name with the reviews still due in it, links a served language into its
  Today, and marks a language with nothing due as Done. Opening it prepares
  nothing and records no report or batch offer.
- **Checking the words met in Read text** — an Acquiring language with
  frequency data links to its Checklist while Most common words wait; the
  Checklist page shows up to 40 words in frequency order (the order is proved at
  the domain and page-render seams), each only as its citation headword and part
  of speech, with words in study and Discarded words left out; Maintaining,
  Paused and a language without frequency data offer no Most common, and a
  learner with nothing met sees the empty state.
- **Confirming a Most-common Checklist page** — confirming answers every
  still-eligible word Already known in one transaction, so each is Mature at
  once and the Book's Mature coverage rises immediately, with its first review
  due on the next Study day; Today's daily plan membership and finish line are
  unchanged, and a word that became ineligible after the page was shown is left
  untouched while the rest confirms.
- **A screened word's first review** — when it comes due, its first Study
  material is prepared from a sentence in Read text and serves the review
  without a Corrected mark; Got it keeps it Mature and Again is an ordinary
  lapse, and a word with no passing sentence follows the withdrawn-word path
  until new evidence returns it.
- **Answering a Most-common word Not yet** — tapping a word turns it from
  Already known to Not yet and back without JavaScript; confirming the Not yet
  answer writes no Study progress and changes no coverage, the word never
  returns to Most common, and a New-word batch later introduces it with its
  ordinary Gloss.
- **Discarding a word on a Checklist page** — ticking a word's Discard and
  confirming applies the existing discard by vocabulary identity in the same
  transaction: the word claims no knowledge, leaves the Checklist and Study and
  the Book's analyzable-token total, and appears in the Corpus page's Discarded
  list, where Restore makes it eligible for Most common again.
- **A Paused language still serves its reviews** — a Paused language's Today
  still opens and serves its due reviews, while the Study tab's due chip leaves
  the language out.
- **Discards and restore** — a new word discarded from its card leaves the
  batch without being replaced, and no later Book offers it again (another part
  of speech of its lemma still is); the Corpus page lists it with Restore, and
  a restored word is a New-word candidate again.
- **A lemma correction** — confirming that a word's sentence holds another word
  replaces its material and re-introduces it there with its schedule and review
  history kept; the card says it was corrected until answered, and the identity
  the correction points to is not put into Study.
- **A refreshed sentence** — an Analysis update that changes a word's sentence
  prepares a replacement from the same occurrence, keeping the schedule and the
  earlier card in use until it is ready; the card examines the new sentence and,
  when its meaning changed, notes that until answered.
- **A sentence that uses a separable particle** — a ready new word whose
  occurrence is a Separable particle is not planned or introduced before
  preparation replaces its material from an Eligible occurrence, and a studied
  word whose introducing occurrence becomes one is re-introduced with its
  schedule kept before it is served; the stale particle card is never shown
  (spec #4401, `TestStudyReintroducesAWordWhoseSentenceUsesAParticle`).
- **Reports** — reporting a due card before answering holds the word without
  grading it, and Today advances; dismissing the report releases the word, due
  later by the time it was held. Reporting an unsuitable context replaces the
  sentence and re-introduces the word from another on the next Study day.
- **Repairing a reported word** — a lemma correction of the reported occurrence
  ends its Wrong-word report, releases the word and re-introduces it from new
  material at the start of the next Study day with the same Study progress.
- **Undo of a reported context** — an Unsuitable-context report's card offers
  Undo; Undo restores the word's reported material, schedule and card.
- **Discarding and reporting from a Production card** — a Production card's
  More menu offers Discard and Report: Discard holds the word and removes its
  Production plan entry with a same-day Undo, while Report validates the card's
  cue and holds the word, retires a used Review context (leaving recognition
  entries active), or re-introduces the material; Undo restores it while
  offered (proved in
  `internal/webapp/study_production_more_menu_integration_test.go`,
  `internal/webapp/study_reports_production_integration_test.go`,
  `e2e/tests/study-production.spec.ts` and
  `e2e/tests/study-production-nojs.spec.ts`).
- **Mature reviews rotate contexts** — a Mature review shows a ready Review
  context from text the learner has read, shows the word's Learned meaning as
  its Gloss, grades on the same schedule as an introducing sentence, and the
  next Mature review uses the next context; with none ready the review falls
  back to the introducing sentence.
- **The Production card** — Today's plan offers a Mature word a Production
  card with its sentence's word blanked and its translation's English target
  emphasised; Show answer fills the blank and names the word, and a grade
  writes only the word's Production state, leaving Study progress, maturity and
  the review log untouched.
- **An Idiom prepared alongside words** — a German Idiom whose words recur is
  prepared alongside the day's new words in stream order, counts as an item on
  Today, and is offered in the batch with them.
- **A refreshed Idiom sentence** — an Analysis update that changes the sentence
  holding an Idiom prepares a replacement from the same matched words, keeping
  the schedule and the earlier card in use until it is ready.
- **An Idiom waiting for new material** — with its language's Idiom switch off,
  an Idiom waiting for replacement material returns to its last material, so it
  is still due and its review is graded.
- **Idioms in Today** — Today prepares an Idiom beside the words and counts it
  as an item; taking the batch introduces it, and its card marks every matched
  word and is graded like a word with its own review log.
- **An Idiom's reported sentence** — reporting an unsuitable context on an
  Idiom replaces its sentence and re-introduces it from another on the next
  Study day, with its schedule kept and the retired sentence never shown again.
- **Discarding an Idiom** — discarding an Idiom on its introduction leaves its
  member words in study, and no later batch offers it again; the Corpus page
  lists it with Restore.
- **The classical-language cards** — Ancient Greek introduces a new word with
  the LSJ entry its Gloss cites, marks that sense on the card, credits the
  entry's pin and the passage's translation, and keeps its pin through a
  dictionary revision. Latin introduces a new word citing the one stacked
  Lewis & Short entry the pass chose, and keeps that citation on introduction.
- **Card actions after the Study day changes** — a card shown before 05:00 and
  acted on after it — a recognition Discard, Mark as known or Study report, or
  a Production Discard or Study report — is saved for the new Study day: the
  word is held or re-introduced, the new day's matching plan entry is removed
  (a Production Review-context report leaves a recognition entry active), the
  old plan is left as it stood, and Undo works on the new Study day (proved in
  `internal/webapp/study_day_plan_production_integration_test.go`,
  `internal/webapp/study_reports_integration_test.go`,
  `internal/webapp/study_reports_production_integration_test.go` and
  `internal/webapp/study_known_mark_card_integration_test.go`).
- **Card actions after a refreshed sentence** — a recognition Discard or Mark
  as known, or a Production Discard, posted after the word moved onto
  refreshed material of the same word is saved against the refreshed material;
  the mark's Undo restores the word and its plan entry in place (proved in
  `internal/webapp/study_day_plan_integration_test.go`,
  `TestStudyDiscardAfterARefreshIsSaved`, and
  `internal/webapp/study_known_mark_card_integration_test.go`,
  `TestStudyKnownMarkAfterARefreshIsSaved`).
- **A Production card answered in another tab** — a Production Discard whose
  form carries the Production rep count the card showed is refused as stale
  once another tab's grade moved it, on either side of 05:00, and writes
  nothing (proved in
  `internal/webapp/study_day_plan_production_integration_test.go`,
  `TestStudyProductionDiscardAfterAnotherTabAnswersRecordsNothing`).

### Test coverage

`make coverage` writes the NLP service's Python coverage as a Cobertura XML
report to `.tmp/coverage/python.xml`, measured over `nlp/src` and `nlp/scripts`
with pytest-cov (pinned in the `dev` group of `nlp/pyproject.toml`). Its file
paths are relative to the repository root, so SonarQube Cloud can match them to
sources. `make coverage-python` writes that report and the Calibre plugin's,
and `make coverage-js` the JavaScript one; `make coverage` runs both, then
`make test-go GO_COVERAGE=1` and `make test-integration GO_COVERAGE=1`.
`GO_COVERAGE=1` makes those two targets write coverage profiles, remove
generated code (`gen/` and `*_templ.go`) from them with
`tools/coverage-filter.sh`, and write the results to `.tmp/coverage/go-unit.out`
and `.tmp/coverage/go-integration.out`. `tools/coverage-filter_test.sh` checks
that filter. `.tmp/` is gitignored, so the reports are never committed. The
target fails before running any test when `.venv` or pytest is missing.

CI writes the same reports from the test runs it already makes: "Build and
test" runs `make test-go RACE=1 GO_COVERAGE=1`, `make coverage-python`, and
`make coverage-js`, and "Integration tests" runs
`make test-integration RACE=1 GO_COVERAGE=1`. Each job uploads its reports as an
artifact for the pull-request analysis (see "Static analysis"), so the suites
run once per push. Coverage adds about a tenth to the race-detector
integration run's time.

The integration profile uses `-coverpkg=./...`, so coverage is credited to every
module package the integration tests execute, such as the PostgreSQL store, not
only to the package under test. `make coverage` needs the same database
prerequisites as `make test-integration`: a running Docker daemon for
Testcontainers, or `MOUSEION_TEST_DATABASE_URL` pointing at a PostgreSQL role
with `CREATEDB`.

`make coverage-new` runs `make coverage` and then `tools/coverage-new.sh`, a
local preview of SonarQube Cloud's quality-gate condition, 80% coverage on new
code, so uncovered lines show up before a pull request is opened. It does not
run in CI: SonarQube Cloud's gate decides whether a pull request passes. It
converts the Go profiles to Cobertura XML with gocover-cobertura (a `tool`
directive in `go.mod`) and the JavaScript LCOV report with
`tools/lcov-to-cobertura.sh`, because diff-cover (the `dev` group of
`nlp/pyproject.toml`) does not mix LCOV and XML reports in one run. diff-cover
checks them, with the Python reports, against the lines changed since the merge
base with `origin/main`; set `COVERAGE_BASE` to compare with another branch,
such as an integration branch. The change is the working tree, staged and
unstaged; untracked files are not part of it. A line counts as covered when any
report covers it. Like SonarQube Cloud, the check passes when the change adds
fewer than 20 new lines of code; `tools/new-code-lines.sh` counts them. Sonar
decides which lines are new with its own diff, so the two line counts can differ
by a few lines, and Python and JavaScript files outside the coverage reports
(`tools`, and other tooling) count as uncovered in Sonar but are not checked
here. A full run takes about four and a half minutes on a 16-core machine and
repeats tests `make preflight` runs, so it is optional before handoff: CI
measures the same coverage, and `make coverage-new-ci` reads it.

`make coverage-new-ci PR=<n>` runs the same preview against the reports pull
request `<n>`'s latest CI run uploaded, so the whole branch is checked in
seconds without running the suites again (`tools/coverage-new-ci.sh`). Use it
to list the uncovered lines behind a failed coverage condition, file by file.
It needs a clean checkout of the pull request's head commit and a
successful CI run for that commit; it exits 3 while CI is still running. A
report CI did not upload belongs to a check the change did not need and is
skipped. The artifacts are kept for one day; after that, re-run CI.
`tools/coverage-new_test.sh` and `tools/coverage-new-ci_test.sh` test both, and
each target runs its test first; `make check-tools` runs both tests in CI.

Test coverage here means line and branch coverage: the share of statements the
tests execute and the share of conditional branches they take. The Cobertura
report carries the branch data, so SonarQube Cloud shows condition coverage for
the NLP service; the local `coverage-new` preview still counts lines only. It
is not vocabulary coverage, the learner-facing measure in
[#1732](https://github.com/justin-hayes/mouseion/issues/1732). The two are
unrelated, and a figure from one never describes the other.

### Static analysis (SonarQube Cloud)

SonarQube Cloud (organisation `justin-hayes`, project `justin-hayes_mouseion`)
analyses every pull request, drafts included, and every push to `main`.

- Pull requests: the `SonarQube Cloud analysis` job in `ci.yml` runs after
  "Build and test", "Go lint", and "Integration tests", downloads the coverage
  and lint reports they uploaded, and runs the official scan action. It runs
  whatever the change classes are; a report from a check the change did not
  run is absent, which the gate tolerates because it judges only new code. It
  does not run when one of those jobs failed, so the gate never sees partial
  coverage. Draft pull requests are analysed too, so gate findings surface
  while a branch is still being built. Each push re-runs the gate against
  `main`, and the latest push decides it; a newer push cancels the older run.
  `ci.yml` does not run on `ready_for_review`: marking a draft ready keeps the
  last push's results instead of running every suite again on the same commit.
  `make coverage-new` can preview the coverage condition locally before a push,
  and `make coverage-new-ci PR=<n>` lists the uncovered lines from a pull
  request's own CI reports.
- `main`: `.github/workflows/sonarqube.yml` runs on every push, with no change
  classification and no cancellation, so the analysis history has no gaps. It
  runs on a GitHub-hosted runner, which provides Docker for the integration
  tests' Testcontainers PostgreSQL. It runs the filter behavior test, sets up
  the Python environment the same way `ci.yml` does, runs `make coverage`
  (Python, JavaScript, Go unit, and Go integration), writes the golangci-lint
  and Ruff reports, and then runs the official scan action.

The scan's settings live in
`sonar-project.properties` at the repository root. Excluded paths are
generated code, vendored static assets, the generated stylesheet, the
immutable baseline migration, the deliberate EPUB and card-export test
fixtures, and the design artboards under `doc/design/redesign/designs/`, which
are reference material rather than shipped pages. Intended behaviour that Sonar flags is recorded there as
issue-ignore criteria, each scoped to one rule and one file, with its reason in
a comment. Python test files under `nlp/tests` are classified as tests, not
sources.

The scan reads the Go profiles from `sonar.go.coverage.reportPaths` and the
Python report from `sonar.python.coverage.reportPaths`, so coverage for both
languages reaches SonarQube Cloud as part of the same analysis.

The quality gate is a required check (see "Required checks"), reported by the
SonarQube Cloud app as `SonarCloud Code Analysis`. The workflow's own
`SonarQube Cloud analysis` job is not the gate: the scan action does not wait
for the quality gate, so the job succeeds even when the gate fails.

Fork pull requests cannot read repository secrets, so `SONAR_TOKEN` is
unavailable there. The scan step is skipped for them, and the coverage steps
still run, so the job succeeds without an analysis. Those pull requests get no
SonarQube Cloud analysis, so the required quality gate never reports and they
cannot merge as they are.

A same-repository pull request without `SONAR_TOKEN` fails the
`SonarQube Cloud analysis` job with a message naming the missing `SONAR_TOKEN`
secret and saying it belongs in repository Actions secrets, not Dependabot
secrets, instead of skipping the scan and leaving the required quality gate
unreported. Renovate pushes its branches to this repository, so its pull
requests read repository secrets and get an analysis like any other branch.

## Regenerating screenshots

`make screenshot-my-books` regenerates the README screenshots in `doc/images/`,
each 1280 pixels wide:

- `my-books.png` and `my-books-dark.png`: the Reading page from the top, with
  the Current reading hero and the first sections, in the light and dark
  schemes.
- `my-books-read.png` and `my-books-read-dark.png`: the Read section of the
  Reading page, in the light and dark schemes.
- `reading.png`: the Book detail page of the Current reading, with its words by
  Study state.
- `concordance.png`: a Concordance lookup of the lemma configured in
  `e2e/screenshot/manifest.json`.
- `sentence-study.png`: the sentence Study of one result of that lookup.

The `my-books` file names predate the rename of My Books to Reading. The images
come from a real run of Mouseion's analysis on pinned
public-domain German novels from Project Gutenberg, on an isolated Compose stack
(project `mouseion-screenshot`, web port bound to `127.0.0.1`). Nothing is
written unless every assertion passes. The tool is run by hand. It is **not part
of CI**: no CI job runs it, and changes under `e2e/screenshot/**` and `doc/**`
skip the build, test, and browser checks (see the CI change classes above).

Prerequisites:

- Docker with Compose v2.24.4 or newer, and a running daemon that your user can
  reach.
- The locked Node with npm from `make tools`. The target installs Playwright's
  Chromium.
- Network access to `www.gutenberg.org` on the first run, to fetch the pinned
  sources. Later runs use the cache in `.tmp/screenshot/sources`. The first run
  also downloads the Stanza and Hugging Face models into Docker volumes.

Run it from the repository root:

```sh
make screenshot-my-books
```

The run prints the readings it finished and the coverage it measured. Record that output in any pull request that changes the
committed images.

Duration, measured on the maintainer's workstation (16 cores, 31 GB RAM):

- First run, after `make screenshot-my-books-clean`, with the sources cache and
  built images removed (Docker's build cache kept): about 15 minutes. It
  re-downloads the pinned sources and the models.
- Repeat run, with the models and sources cached: about 15 minutes. The browser
  workflow itself took 13.8 minutes in both runs, and 12.8 minutes in the
  latest repeat run, which pushes every Book from a Calibre library.

The Playwright test budget is 75 minutes. A run on unchanged code reproduces the
committed PNGs byte for byte.

Disk usage, measured on the same runs:

- Stanza model volume about 330 MB and Hugging Face model volume about 330 MB.
  Both are kept between runs.
- Database volume about 860 MB. It is recreated on the next run.
- Built images: the `nlp` image is about 1.7 GB and the `web` image about 70 MB.
- Scratch files under `.tmp/screenshot/`, about 8 MB, including the cached
  sources.

Clean-up:

- `make screenshot-my-books-clean` removes the project's containers and volumes,
  including the model caches, so the next run downloads them again. It does not
  remove built images or `.tmp/screenshot/`.
- Built images can be removed with `docker image rm` for the
  `mouseion-screenshot-*` images, and `rm -rf .tmp/screenshot` drops the cached
  sources.

## Frontend

The web application is server-rendered with [templ](https://templ.guide/) and
enhanced with htmx and a few small scripts. All pages load one committed,
compiled stylesheet at `/static/app.css`, built from the sources under
`internal/webapp/styles/`:

- `app.css` is the build entry point. It imports the other files into the
  `components` cascade layer, in order, and enables the daisyUI `button`,
  `input` and `alert` components with its themes switched off.
- `tokens.css` holds the Lesepult design tokens (colors, spacing, radii,
  shadows and the font stacks) as custom properties on `:root`, with the dark
  scheme under `prefers-color-scheme: dark` and an explicit `data-theme`
  override. Their source is `doc/design/redesign/tokens.json`; the file adds
  `--control-line` for form-control boundaries. `mouseion.css` maps the tokens
  onto daisyUI's theme variables and the shared component rules, and
  `fonts.css` declares the embedded Commissioner and Literata faces.
- The rest is one file per area: `shell.css`, `building-blocks.css`,
  `login.css`, `my-books.css` (Reading), `catalog-ops.css`, `reading.css`,
  `vocabulary.css`, `corpus.css`, `study.css`, `book.css`, `activity.css` and
  `devices.css`.

Tailwind scans only authored `internal/webapp/*.templ` files,
`internal/webapp/components.go`, and `static/my-books.js`; generated
templates, tests, vendor assets, and temporary files are excluded.
After changing those inputs or the CSS sources, run `make frontend-css` and
verify with `make check-frontend-css`, which also checks that boundary. Go
builds and the fixture server use the committed output and need neither Node.js
nor a CSS compiler. Tailwind is pinned by mise (`mise.toml` and `mise.lock`);
the pinned plugin and shipped fonts are listed in
[`internal/webapp/static/vendor/README.md`](../internal/webapp/static/vendor/README.md).

First-party scripts live in `internal/webapp/static/` and are embedded with the
server: `my-books.js`, `ready-notice.js` and `layout.js` load on every page, and
`book.js`, `devices.js` and `study.js` only on the Book detail, Devices and
Study session pages. Every script has unit tests under `static/test/` (see
"Tests"); a page must stay usable with scripts disabled, and the browser suite
checks it. They are linted by the Biome binary mise installs from the lock; the
rules and any justified disables live in `biome.jsonc`, so no npm packages are
involved.

Concordance occurrences are rendered once by the server as native disclosures
with ordinary paging and study links
([ADR 0083](adr/0083-concordance-server-rendering-and-htmx-4.md)). Browser tests
exercise both enhanced requests and JavaScript-disabled navigation.

Read [`design/README.md`](design/README.md), the
[design principles](design/principles.md), and the
[design system](design/design-system.md) before substantial UI work.

## Schema changes

`migrations/000001_initialize.{up,down}.sql` is the immutable current-state
baseline; new migrations resume at `000002` and are immutable once shipped
([ADR 0070](adr/0070-migration-and-documentation-reboot.md)). Settle
consequential schema shape in an accepted feature document or ADR before
writing SQL, and keep data-only backfills separate from structural DDL
([ADR 0038](adr/0038-schema-change-governance.md)). `make check-migrations`
compares migrations with the merge base and fails when an existing migration was
edited, deleted or renamed, so change the schema by adding a new migration. It
also requires every migration to be named `<six-digit version>_<snake_case
name>.up.sql` or `.down.sql`, with each version appearing once and having both
directions.

## Continuous integration

CI runs on ephemeral GitHub-hosted Ubuntu runners (the image is pinned in the
workflows), so pull requests from forks never execute on maintainer
infrastructure. The build, lint,
vulnerability, integration, and browser-smoke jobs run in parallel; the Go
unit-test step in "Build and test" runs under the race detector through
`make test-go RACE=1`, and the "Integration tests" job runs through
`make test-integration RACE=1`. It installs the mise-installed tools from the
same cache the other jobs use, and after the integration tests it runs
`make sqlc-vet` with the same disposable-container and image-mirror
environment; that step still reports when the integration tests fail, unless
the job is cancelled, so both results are visible. The `Go vulnerability check`
job runs `make vuln` (govulncheck) over the whole module on every Go change, so
a call-reachable vulnerability in a dependency or in the Go standard library or
toolchain fails the change. A finding fixed only in a newer Go release is cleared by raising the
`go` directive in `go.mod` and the `golang:` tag in the `Dockerfile` together
(Manual bumps), not by ignoring the report. Browser smoke is split across four
Playwright shards behind a single `Browser smoke` check. Shards run the suite in
a digest-pinned Playwright image that already contains the browsers and their
system libraries, so they do not install APT packages or download browsers
([e2e/README.md](../e2e/README.md) describes the pin and its coupling to the
locked `@playwright/test` version). Each shard bounds the image pull at five
minutes and the container run at 11 minutes, with Playwright's run-level
`globalTimeout` at 10 minutes; those limits fit below the 20-minute shard job
timeout so a stalled start-up or test run fails early with the step or tests
still in progress instead of being cancelled with no diagnosis. The fixture
server also fails its own 30-second readiness check with a named message. Each
job
starts from a clean machine and restores the mise-installed tools from a GitHub
Actions cache keyed on `mise.lock` and `bin/mise`, plus Go modules and
golangci-lint's analysis cache from caches keyed on the corresponding lock and
configuration files.
A `changes` job classifies each pull request once and gates the other jobs on
the result, so a job a change cannot affect is skipped before any runner,
container, or browser is provisioned. Integration tests start PostgreSQL
through Testcontainers on the runner's Docker daemon. The `Commit authors` job
runs `tools/pr-title.sh` on the pull request title, which becomes the squash
commit message on `main`, and checks that every commit resolves to an allowed
GitHub account.

### Required checks

Two repository rulesets protect `main`:

- **Default** requires a pull request, squash merges, and code-owner review
  for the paths in `.github/CODEOWNERS`, and forbids deleting `main` and
  force-pushing to it. Repository admins can bypass it, but only when merging a
  pull request, never by pushing to `main` directly.
- **Required checks** requires `Build and test`, `Browser smoke`,
  `Integration tests`, `Go lint`, `Go vulnerability check`, `Commit authors`,
  `KOReader plugin lint and test`, `Dependency review`, and the SonarQube Cloud
  quality gate (`SonarCloud Code Analysis`). Nobody can bypass it. If CI
  itself is broken, the ruleset has to be disabled for the merge that fixes
  it. CodeQL is not required: it stays advisory, and its findings go to the
  **Security** tab (see "Code scanning").

A job that the change classifier skips counts as passing, which is why the
gated jobs fail rather than skip when classification fails, and why
`Browser smoke` runs `tools/ci-gate.sh` instead of mirroring its shards.

Verification runs in three tiers:

| Stage | What runs |
|---|---|
| Pull request, draft or ready | Every `ci.yml` job the changes call for, then the SonarQube Cloud analysis and its quality gate, on every push; a newer push cancels the older run |
| Push to `main` | The SonarQube Cloud analysis, which runs `make coverage` (Python, JavaScript, Go unit, and Go integration tests), and the main-build workflow ([ADR 0214](adr/0214-every-merge-to-main-is-published.md)), which plans what changed, runs its checks on the merged commit, publishes a `0.0.0-main.<run>.<attempt>` main build when needed, and verifies the published chart; neither is cancelled by a newer push |
| Push a version tag `v*` | The release workflow validates the tag, publishes the images and chart, and verifies the published chart anonymously ([operations guide](operations.md)) |

The quality gate reports on every push, drafts included, so gate findings are
fixed while the branch is built, before it is marked ready.

### CI change classes

`tools/ci-changes.sh` maps each changed path to the checks it affects; its
`case` table is the only definition. The first matching rule wins, so order
matters. A path no rule matches runs every check, and manual dispatch does too.
Mise tool pins (`mise.toml`, `mise.lock`) and build tooling (`Makefile`,
`tools/**`, `.github/workflows/**`) also run every check. "Build and test"
runs the Go steps for `go`, the Python steps for `python`, and the regeneration
checks for `generated`; `frontend` adds the stylesheet check. The `changes`
job classifies first, then runs its own checks on that result: every pull
request runs the classifier's test (`tools/ci-changes_test.sh`), checks the ADR
files themselves with
`make check-adr-only`, and checks CODEOWNERS coverage. A `tools/` change runs
`make check-tools`, which runs every `tools/*_test.sh`, so a new tool test is
picked up with no workflow edit; the classifier test then runs there instead of
on its own step, so it never runs twice. A workflow change sets up Go and lints
the workflows with `make actionlint`. After classifying, it runs
`tools/migration-guard.sh` on Go changes against the pull request's base
commit, failing when a shipped migration was edited, deleted or renamed.

| Change | Build and test | Go lint, vulnerability, and integration | Browser smoke |
| --- | --- | --- | --- |
| Documentation (`doc/**`, `*.md`, `CITATION.cff`, `LICENSE`, `SECURITY.md`) | skipped | skipped | skipped |
| Screenshot project (`e2e/screenshot/**`) | skipped | skipped | skipped |
| NLP code (`nlp/**`) | Python | skipped | skipped |
| NLP expectations read by Go tests (`nlp/tests/testdata/**`, `nlp/testdata/**`) | Go and Python | run | skipped |
| KOReader plugin specs and linter settings (`koreader/spec/**`, `koreader/.busted`, `koreader/.luacheckrc`) | skipped | skipped | skipped |
| KOReader plugin contract fixtures (`koreader/contract/**`) | Go | run | skipped |
| KOReader plugin source and its embed package (`koreader/**`, embedded into the server) | Go | run | run |
| KOReader plugin Go test (`koreader/*_test.go`) | Go | run | skipped |
| Calibre plugin tests and settings (`calibre-plugin/tests/**`, `calibre-plugin/pyproject.toml`) | Python (includes the plugin's lint and tests) | skipped | skipped |
| Calibre plugin contract fixtures (`calibre-plugin/contract/**`) | Go and Python | run | skipped |
| Calibre plugin source and its embed package (`calibre-plugin/**`, embedded into the server) | Go and Python | run | run |
| Calibre plugin Go test (`calibre-plugin/*_test.go`) | Go | run | skipped |
| Shared npm dependencies and Playwright configuration (`e2e/package*.json`, `e2e/playwright.config.ts`, `e2e/support/**`) | skipped | skipped | run |
| Browser tests (`e2e/tests/**`) | skipped | skipped | run |
| Stylesheet source (`internal/webapp/styles/**`) | stylesheet check | skipped | skipped |
| Templates (`*.templ`) | Go, stylesheet, and regeneration | run | run |
| Stylesheet classes and embedded assets (`internal/webapp/components.go`, `internal/webapp/static/**`) | Go and stylesheet | run | run |
| Fixture server and packages it compiles (`cmd/fixtureserver/**`, `internal/**` non-test code) | Go | run | run |
| Other Go code and Go test inputs (`cmd/**`, `.golangci.yml`, `*_test.go`, `testdata/**`, test helpers) | Go | run | skipped |
| Embedded Go data (`internal/canonicalization/german_post1996.json`) | Go | run | run |
| Embedded Study frequency data and its licence notice (`internal/domain/studyfrequency/**`) | Go and regeneration | run | run |
| Protobuf and sqlc inputs (`proto/**`, `sqlc/**`, `sqlc.yaml`) | Go and regeneration (Python for `proto/**`) | run | skipped |
| Committed generated Go, sqlc, and templ (`gen/go/**`, `gen/sqlc/**`, `internal/webapp/*_templ.go`) | Go and regeneration | run | run |
| Committed generated Python (`gen/python/**`) | Python and regeneration | skipped | skipped |
| Migrations (`migrations/**`) | Go and regeneration | run | run |
| Go dependencies (`go.mod`, `go.sum`) | Go and regeneration | run | run |
| Python dependencies (`nlp/pyproject.toml`, `nlp/uv.lock`) | Python and regeneration | skipped | skipped |
| Renovate config (`renovate.json5`) | every check | run | run |
| Mise tool pins (`mise.toml`, `mise.lock`) | every check | run | run |
| Build tooling, workflow, unmatched paths, manual dispatch | every check | run | run |

The `lua` class gates its own job, "KOReader plugin lint and test", which runs
`make koreader-plugin-check` (the pinned `luacheck` and `busted` on the LuaJIT
from the Makefile). It runs for every `koreader/` path except the embed
package's Go test, for build tooling, unmatched paths, and manual dispatch.

Browser smoke is a single required check. It passes when its four shards
succeed, or when they are skipped because the classification did not require
browser checks. A failed, cancelled, or unexpectedly skipped shard fails it,
and so does a failed change detection. `tools/ci-gate.sh` holds that rule.
Gated jobs that a change does not require are skipped as a whole, which GitHub
reports as passing for required checks; a failed change detection makes the
gated jobs run and fail instead.

When a build or embedding dependency changes, update the rules and the
expectations together:

- New `//go:embed` input: add its path to the matching rule in
  `tools/ci-changes.sh`. Find them with
  `grep -rn 'go:embed' --include=*.go internal cmd migrations`.
- New runtime file read by a Go test from outside its package (for example
  `../../nlp/testdata/`): add it to the Go rule. Find them with
  `grep -rn 'ReadFile("\.\./' --include=*_test.go internal cmd`.
- Browser inputs: the fixture server's compiled packages are
  `go list -deps ./cmd/fixtureserver`. Packages under `internal/` are covered
  by the browser rule except test helpers, and a new fixture dependency outside
  `internal/` or `cmd/fixtureserver/` needs its own rule.
- Add a case to `tools/ci-changes_test.sh` for each new class, with the job
  selection it must produce. The test also checks that each gated job's `if:`
  tests the expected class and that the change-detection guards are present.
  The `changes` job runs it before it classifies a pull request; run it locally
  with `tools/ci-changes_test.sh`.

### Browser fixture contract

The `Browser fixture` job builds
`cmd/fixtureserver` once per run attempt, only when browser inputs change or the
run is a manual dispatch. It uploads the binary, a `commit` file holding
`GITHUB_SHA`, and a `platform` file holding `uname -sm`, as the artifact
`browser-fixture-<sha>-<run id>-<run attempt>`. The artifact name is exposed as
a job output. The four `Browser smoke shard` jobs depend only on this job, not on
the build, lint, Python, or integration jobs. Each shard downloads that artifact
before any browser setup, verifies the commit and platform, restores the
executable bit, and runs Playwright with `MOUSEION_FIXTURE_BIN`. Playwright
still starts an independent fixture process per worker and spec file.

Re-running only failed jobs reuses the artifact from the earlier attempt, which
the job output still names; it stays bound to the same commit. Failure of the
fixture build skips the shards, and the `Browser smoke` check fails for that
skip. Runs whose change classification does not require browser checks skip the
fixture job, the upload and download, and the shards; the required check still
reports success. Local `make browser-smoke` is unchanged and still runs
`go run` through Playwright.

## Dependency updates

[Renovate](https://docs.renovatebot.com/), installed as the Mend-hosted GitHub
App on this repository only, opens every version-update pull request. Its
configuration is [`renovate.json5`](../renovate.json5); ADR 0189 records the
decision. Dependabot keeps only its alerts (see "Security alerts and
vulnerability fixes").

- **What it updates:** Go modules in `go.mod`, including the `tool` directives
  (`gomod`; indirect modules are listed but not updated); `nlp/pyproject.toml`
  together with `nlp/uv.lock` (`pep621`; the lock is regenerated with the uv
  version `mise.toml` pins); the Python interpreter in `.python-version`
  (`pyenv`); the browser suite's npm packages in `e2e/` (`npm`);
  the base images in `Dockerfile` and `nlp/Dockerfile` (`dockerfile`); the
  `compose.yaml` images (`docker-compose`); actions and runner labels in the
  workflows (`github-actions`); the tools in
  `mise.toml` together with `mise.lock` (`mise`); and, through regex managers,
  the pins outside those files: the KOReader Lua toolchain (LuaJIT commit,
  LuaRocks, hererocks, busted, luacheck), `TEMPL_VERSION`, `COMPLEXIPY_VERSION`,
  the Calibre plugin's ruff and pytest, daisyUI, EPUBCheck, and the Playwright
  image in `ci.yml`.
- **Schedule:** weekly, Monday between 06:00 and 06:59 Berlin time. The
  Dependency Dashboard issue can create a scheduled update early.
- **Release age:** no version is proposed until it has been public for three
  days. The LuaJIT commit and the Playwright image have no release timestamp,
  so they are not held; the dashboard's warning about a missing
  `releaseTimestamp` is expected and needs no action.
- **Grouping:** minor and patch updates share one pull request per manager
  (`go-modules`, `python-dependencies`, `mise-minor-patch`,
  `github-actions-minor-patch`, and so on). Major updates are not grouped, so
  each breaking change gets its own review. The groups that must move together
  are listed below.
- **Open pull request cap:** at most five open version-update pull requests
  across the repository, with no hourly cap.
- **Commit messages:** Conventional Commit prefixes, `ci(deps)` for GitHub
  Actions and `build(deps)` otherwise. The titles pass the pull request title
  check, and `renovate[bot]` is an allowed commit author.
- **Pinning:** GitHub Actions stay pinned to a full commit SHA with the version
  as a trailing comment. Renovate updates both together. A reason for keeping
  an action on an old version goes in a comment line above its `uses:` line,
  because Renovate rewrites the trailing comment.
- **Review:** no update is auto-merged. The configuration, workflows, and
  dependency manifests are in `.github/CODEOWNERS` and need human review.
- **Rebasing:** Renovate rebases a branch only when it conflicts with `main`.
  When two open pull requests touch the same file (for example `mise.toml` and
  `mise.lock`), merge one, wait for Renovate's next run (hourly) to rebase the
  other, and merge it once CI is green again. The rebase checkbox on the pull
  request or on the dashboard rebuilds a branch from scratch.
- **Closing an update:** Renovate does not reopen a closed pull request for the
  same version. The dashboard's "PR Closed (Blocked)" section can recreate it.

### Expected dependencies

CI's `Renovate extraction check` runs the pinned Renovate image in extract-only
mode over the checkout and compares what it finds with
[`tools/renovate-expected.txt`](../tools/renovate-expected.txt), one
`manager<TAB>file<TAB>dependency` line per pin. It fails on a missing or an
unexpected dependency and names each one. A pull request that adds, moves or
removes a pin updates the list in the same change, so every pin Renovate
watches is reviewed. A major Go update that changes the module path (for
example `github.com/yuin/goldmark` to `github.com/yuin/goldmark/v2`) also
changes its line.

### Groups that move together

| Group | Members | Finish the pull request by |
| --- | --- | --- |
| `protobuf-family` | `protoc` (mise), `google.golang.org/protobuf` and `protoc-gen-go-grpc` (gomod), `protobuf`, `grpcio` and `grpcio-tools` (pep621) | `make setup` and `make gen` (which runs the mise `protoc`), reviewing `git diff gen/` and committing it. The group is one pull request for every update type, because a `grpcio-tools` minor can require a `protobuf` major. |
| `templ` | the `github.com/a-h/templ` module and `TEMPL_VERSION` in the Makefile | Checking the release's minimum Go version against the `go` directive, then `make templ` and committing the regenerated `internal/webapp/*_templ.go`. Until then the build fails on the committed views. |
| `playwright` | `@playwright/test` and the `PLAYWRIGHT_IMAGE` tag and digest in `ci.yml` | Nothing extra: see [`e2e/README.md`](../e2e/README.md), "Dependency and update policy". |
| `uv` | `uv` in `mise.toml` | `mise.toml` is now uv's only source of truth; keep `nlp/Dockerfile`'s `uv==` pin equal by hand (see "Manual bumps"). The group rule in `renovate.json5` still names the removed `astral-sh/uv` member and will be cleaned up in a follow-up, so no grouped uv update arrives until then. |
| `go-toolchain` | the `go` directive in `go.mod` and the `golang` image in `Dockerfile` | Nothing extra; both stay within the held Go version (see "Holds"). |

Each group waits until at least two of its members have an update
(`minimumGroupSize: 2`), so a group never arrives half done.

### Pull requests a maintainer finishes

Besides the `protobuf-family` and `templ` groups above, two updates fail CI
until a maintainer adds the new release's checksum:

- **daisyUI** (`daisyui_version` in `tools/build-frontend-css.sh`): set
  `daisyui_sha256` to the SHA-256 of the release's `daisyui.mjs`, for example
  `gh release download vX.Y.Z --repo saadeghi/daisyui --pattern daisyui.mjs -O - | sha256sum`.
- **EPUBCheck** (`epubcheck_version` in `tools/epubcheck.sh`): set
  `epubcheck_sha256` to the SHA-256 of `epubcheck-X.Y.Z.zip` from the
  `w3c/epubcheck` release.

CI reports `Checksum verification failed` for both until the checksum is
committed. Review the release notes before trusting the new checksum.

### Holds

Each hold is an `allowedVersions` rule in `renovate.json5`, with a comment
naming this section.

| Hold | Applies to | Lift when |
| --- | --- | --- |
| Go hold (`allowedVersions` in `renovate.json5`) | the `go` directive and the `golang` image | The Go toolchain is raised by hand (see "Manual bumps"); move the bound up in the same change. |
| Python below 3.14 (`allowedVersions` in `renovate.json5`) | the `python` image in `nlp/Dockerfile`, `.python-version`, and `requires-python` in `nlp/pyproject.toml` | Moving to 3.14 is its own change, not a dependency update. Confirm the `grpcio` pinned in `nlp/pyproject.toml` has wheels for it, then raise the `python` image tag, `.python-version`, `requires-python`, and the bound together. |
| Node hold (`allowedVersions` in `renovate.json5`) | `node` in `mise.toml` | Moving off the held Node major is decided; that change removes the hold. |
| goldmark hold (`allowedVersions` in `renovate.json5`) | the `github.com/yuin/goldmark` replace in `go.mod` | The replace is dropped (`golang.org/x/tools` requires a fixed goldmark), or a dependency imports goldmark's next major module path, which needs its own require, not this replace. |

### Manual bumps

Renovate cannot update these pins. Bump each by hand, then regenerate and verify
as listed.

- **dkjson** (`KOREADER_PLUGIN_DKJSON` in the Makefile): it is not hosted on
  GitHub and Renovate has no LuaRocks datasource. Change the pin, then run
  `make koreader-plugin-check`.
- **mise** (the version `bin/mise` pins, and `min_version` in `mise.toml`):
  `bin/mise` is not managed (ADR 0189 §4). Regenerate it with
  `mise generate install-script --version X.Y.Z --write ./bin/mise`, raise
  `min_version` if the new mise is required, then run
  `make check-mise-bootstrap check-mise-config`.
- **Go toolchain** (the `go` directive in `go.mod`, the `golang:` tag in the
  `Dockerfile`, and the Go hold bound in `renovate.json5`): raise all three
  together. CI reads `go.mod`, so it follows without a separate edit;
  `make check-dockerfiles`, which CI runs on Go and Python changes, fails when
  the image is older than the `go` directive. A `make vuln` finding that is
  fixed only in a newer Go release, in the standard library or toolchain, is
  cleared the same way. A patch raise within the held Go minor arrives as a
  normal `go-toolchain` pull request.
- **NLP image uv** (the `uv==` pin in `nlp/Dockerfile`): the image installs uv
  before syncing the lock, so the pin stays; keep it equal to `uv` in
  `mise.toml`, which `make check-dockerfiles` verifies.

### Security alerts and vulnerability fixes

Known vulnerabilities in dependencies appear under the repository's
**Security** tab, in Dependabot alerts, which stay on together with the
dependency graph. Dependabot security updates are off: Renovate reads the
alerts and opens a fix pull request for each one it can, outside the weekly
schedule and the three-day release age. A held or manually bumped dependency
may get no fix pull request, so check its alerts by hand. Pull requests also
run dependency review (`.github/workflows/dependency-review.yml`), a required
check that fails on newly introduced vulnerable dependencies and dependencies
whose license is not allowed. The action posts its findings as a comment on the
pull request, so the job log is only needed for detail.

### License check

Dependency review checks the license of every dependency a pull request adds or
changes against the `allow-licenses` list in
`.github/workflows/dependency-review.yml`. That list is derived from the SPDX
licenses, compatible with this project's AGPL-3.0-only license, that the Go,
Python and npm dependency graphs use today. It was built from the repository's
dependency graph (the SPDX SBOM at
`/repos/{owner}/{repo}/dependency-graph/sbom`, or **Security → Dependency
graph → Export SBOM** in the UI); the pull request that added it records the
licenses found and how each unrecognised one was handled. Only runtime
dependencies are checked by default (`fail-on-scopes`).

A dependency whose license is not on the list, or whose detected license GitHub
cannot parse as an SPDX expression, fails the check and is named in the PR
comment. To handle a rejected license:

1. Read the dependency's own license files instead of trusting the detected
   string. A combined or `LicenseRef-`-prefixed result is often a detection
   artifact: a permissively licensed package can carry extra files (a patent
   grant, a data license, a developer certificate of origin) that GitHub folds
   into the expression.
2. If the dependency is compatible with AGPL-3.0-only and its reported
   expression is valid SPDX, add the missing identifier to `allow-licenses` in
   the same pull request, with a comment saying why. The `WITH …` exception
   forms (for example `Apache-2.0 WITH LLVM-exception`) are allowed.
3. If the report is a detection artifact that cannot be expressed as an SPDX
   identifier, exclude the package from the check with
   `allow-dependencies-licenses` (a list of package URLs) and record the reason,
   rather than adding the artifact to the allow list.
   The same list exempts CI-only tools that are never built into or shipped
   with Mouseion, such as the LGPL-3.0 `SonarSource/sonarqube-scan-action`, so
   their license does not have to be allowed for every runtime dependency.
4. If the license is genuinely incompatible, replace the dependency.

The workflow and the allow list are CODEOWNERS paths, so changing them needs
human review.

## Conventions

- [Conventional Commits](https://www.conventionalcommits.org/):
  `type(scope): imperative summary`. A pull request's title is checked, because
  the squash merge uses it as the commit message on `main`.
- Work on a feature branch and open a pull request that references its issue.
- Use the domain vocabulary in [`CONTEXT.md`](../CONTEXT.md).
- Record consequential decisions as ADRs in [`doc/adr/`](adr/), taking the next
  free number from `make adrs`.
- Paths listed in `.github/CODEOWNERS` (workflows, migrations, ADRs, auth and
  security code, dependency manifests, containers) require human review; see
  the [autonomous change policy](autonomous-change-policy.md).
