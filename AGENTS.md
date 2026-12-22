# AGENTS.md

## Project overview

Mouseion is a self-hosted reading environment for learning foreign languages. Go core web server (`cmd/server`) + Python NLP gRPC service (`nlp/`, Stanza) + PostgreSQL, with River as the durable job queue (analysis, enrichment, Study material and Review-context preparation). `cmd/fixtureserver` is an in-memory server for Playwright browser smoke tests only — it binds no Postgres/NLP/River.

## Sources of truth

- Feature documents: `doc/features/` — product behavior, motivation, scope.
- ADRs: `doc/adr/` — accepted architecture/product decisions, each file its own index entry. When creating one, take the next free number from `make adrs`; do not edit an index.
- Design docs: `doc/design/` — read `README.md`, `principles.md`, `design-system.md` before substantial frontend/UX work; don't introduce new UI patterns when an established one exists.
- `doc/documentation-governance.md` — where each kind of document lives; the repo is authoritative for stable decisions, and exploration notes kept outside it are never synced back.
- When docs conflict, executable truth wins; read README + Makefile + CI before assuming anything.

## Commands

Go from `go.mod` (the toolchain directive and the `go tool` tools), Python
from `.python-version` through uv, and every other standalone tool from
`make tools` (`mise.toml` verified by `mise.lock`, ADR 0189). Run `make tools`,
or any target that needs a tool: it installs the tool from the lock. Run a
tool directly with `bin/mise exec -- <tool>`. Java for EPUBCheck and Docker
for integration tests.

Python is held below 3.14 by a hold in `renovate.json5`: moving to it is its
own change, lifted by confirming the `grpcio` pinned in `nlp/pyproject.toml`
has wheels for it and raising the `python` image tag in `nlp/Dockerfile`,
`.python-version`, `requires-python`, and the hold bound together
(`doc/development.md`, Holds). templ's minimum Go version must stay at or
below the `go` directive in `go.mod`.

```sh
make setup            # .venv from nlp/uv.lock (locked, binary-only, CPU torch; uv from mise)
make tools            # install the standalone tools through bin/mise (ADR 0189)
make gen              # protobuf -> gen/go, gen/python (source of truth: proto/)
make templ            # templ generate -> internal/webapp/*_templ.go (committed)
make build            # go build ./... + python compileall
make test             # go test ./... + pytest (PYTHONPATH=nlp/src:gen/python)
make test-integration # go test -count=1 -tags=integration ./internal/...
make test-budget      # wall-clock budget tests, sequential with no race detector or coverage
make sqlc-vet         # vet every sqlc query against a migrated PostgreSQL (uses the integration tests' database; needs Docker or MOUSEION_TEST_DATABASE_URL)
make coverage-new     # make coverage, then preview Sonar's 80% new-code coverage gate (~4.5 min)
make coverage-new-ci PR=<n> # the same preview against PR <n>'s CI coverage reports, in seconds (needs the .venv from make setup for diff-cover)
make mutation-new     # mutation test the changed Go code with the unit tests and list survivors (MUTANT=<id> reruns one)
make lint-go          # mise-installed golangci-lint over the complete Go module
make lint             # lint-go + ruff check/format and mypy over the NLP sources/scripts and tools/*.py + Biome lint/format + the Playwright type check + the Calibre and KOReader plugin checks
make koreader-plugin-check # pinned luacheck + busted over koreader/; builds its own LuaJIT toolchain on first use (uv from mise; needs a C compiler)
make deadcode         # fail on functions no main package reaches (tests don't count), minus tools/deadcode-allowlist.txt
make browser-smoke    # Playwright against cmd/fixtureserver
make dev              # go run ./cmd/server (needs Postgres + object store + NLP running)
```

After changing a query in `sqlc/queries/` or a migration, run `make sqlc-vet`;
it checks every query against a migrated PostgreSQL. On failure, fix the query.
Exempt a query only when its statement cannot be planned, with
`-- @sqlc-vet-disable <rule>` naming the rule and a neighbouring comment
giving the reason; never use a bare `@sqlc-vet-disable`.

Non-obvious setup:
- Python's exact version is in `.python-version`, which uv reads; dependencies are declared in `nlp/pyproject.toml` and locked in `nlp/uv.lock`. `make setup` installs the uv that mise pins through `make tools` and runs `uv sync --project nlp --locked --no-build --group dev` into `.venv`. It installs only locked, binary-only wheels, CPU-only torch from the lock's explicit index, and never builds the NLP project. Do not run `pip` or `uv pip` against the environment. After changing a dependency, run `bin/mise exec -- uv lock --project nlp`, then `bin/mise exec -- uv lock --project nlp --check`; CI fails when the lock is stale.
- `make gen` depends on `make tools` and runs the locked `protoc`; `protoc-gen-go`, `protoc-gen-go-grpc`, and templ run via `go tool` from the `tool` directives in `go.mod` (no install step), and `grpcio-tools` comes from the dev group in `make setup`. Run `make gen` in the venv-configured shell; CI verifies it via `git diff --exit-code`.
- Python commands require `PYTHONPATH=nlp/src:gen/python` and the `.venv` from `make setup`.
- Format first-party JavaScript with `bin/mise exec -- biome format --write`; `make lint` checks lint and format with the Biome binary mise installs.
- Integration tests use Testcontainers (needs a working Docker daemon) or fall back to `MOUSEION_TEST_DATABASE_URL` (default `postgres://postgres@localhost:5432/mouseion_test`). Every supported integration command uses Go's `-count=1` flag, so repeated runs execute the packages again and never report `(cached)`; ordinary unit-test commands retain Go's normal result caching.
- Integration tests use one named, reusable Testcontainers PostgreSQL instance. `testutil.Postgres` migrates a template database once per migration set and gives every test its own clone, so tests are isolated and run in parallel, within and across packages; a full `make test-integration` takes about two minutes on a 16-core machine once compiled. An external `MOUSEION_TEST_DATABASE_URL` role therefore needs `CREATEDB`. A test that changes process-wide state stays sequential, opted out with a `//nolint:paralleltest // <reason>` comment (`doc/development.md`, Tests). Remove the reusable container with `docker rm -fv <container-name>` when it is no longer needed, using the name in `internal/testutil/postgres_integration.go` (it carries the PostgreSQL major version matching `compose.yaml`); also remove an old `mouseion-test-postgres` container (this also discards stale template databases; `-v` removes its data volume, which `-f` alone leaves behind).
- `make dev` requires a running Postgres (`MOUSEION_DATABASE_URL`), the S3-compatible object store (`MOUSEION_S3_*`, Garage under Compose) and NLP gRPC (`MOUSEION_NLP_ADDR`, default `localhost:50051`).

`make deadcode` runs the pinned `deadcode` (a `go.mod` tool) with `-generated -test=false` over every `main` package; `gen/` reports are ignored. To keep a function nothing reaches, add `<package path>.<Func or Type.Method> <one-line reason>` to `tools/deadcode-allowlist.txt`; an entry that no longer matches a report also fails, so delete it when the function goes. Otherwise delete the dead code. CI runs it on Go changes.

While iterating on Go, run `make lint-go` and the tests for the packages you
changed.

Before handoff of a branch that targets `main` (a ticket branch that merges into
an integration branch runs only its targeted checks; the integration branch
gets the full ones):
- Run `make preflight` once on the final clean tree, before pushing: it runs
  what CI runs for a full-change pull request (lint, the JavaScript and Python tests, the unit tests, deadcode,
  the ADR, Dockerfile and stylesheet checks, the Classical and Study frequency
  checks, generation freshness, the tools' tests, and the vulnerability scan), so
  a green run predicts a green CI. Add every new CI check to its prerequisites.
  The integration and browser suites are opt-in:
  `make preflight PREFLIGHT_INTEGRATION=1` adds `make test-integration` and
  `make sqlc-vet`, and `PREFLIGHT_BROWSER=1` adds `make browser-smoke`; plain
  `make preflight` does not run `make sqlc-vet` because it needs a database.
- When the change touches database or handler code, run the integration tests
  of the affected packages: `make test-go-integration PACKAGES="<packages>"`.
- Leave the full integration and browser suites and new-code coverage to CI.
  Cover new error returns (`if err != nil { return ... }`), the usual coverage
  miss, with a test that makes the call fail.
- When the change adds or changes Go code, run `make mutation-new` once the
  tests pass and before review, and account for every surviving mutant
  ([mutation testing](doc/agents/mutation-testing.md)).
- CI runs the SonarQube Cloud analysis on every push, drafts included. When
  its coverage condition fails, `make coverage-new-ci PR=<n>` lists the
  uncovered lines from that run's reports in seconds; add tests for enough of
  them to pass. `make coverage-new` is the slow local preview, for when there is
  no CI run to read.

SonarQube Cloud's gate stays the authority.
`make lint-go` verifies `.golangci.yml` with mise-installed golangci-lint's
`config verify` before it lints; `golangci-lint run --fast-only ./...` is
optional fast feedback, not a replacement for the final full-tree run.

For rendered UI investigation or browser-test debugging, see the
[interactive Playwright CLI workflow](e2e/README.md#interactive-browser-investigation).

## Generated artifacts

Regenerate rather than hand-edit. `internal/webapp/*_templ.go` (templ), `gen/{go,python}` (protobuf), and `gen/sqlc` (sqlc, via `make sqlc`) are committed and CI asserts they're current. After regenerating, review the diff to confirm it matches the source change. Migrations are embedded in the server binary via `migrations/embed.go`. Run `make templ` after any `.templ` change and commit both files; Go-compiling `make` targets also regenerate when the pinned templ resolves through `go tool`. Keep templates split by feature (`internal/webapp/*.templ`) instead of growing one file.

Never hand-resolve a merge or rebase conflict in a generated file. Generated templ output records source line and column positions, so it often conflicts when the `.templ` source merges cleanly. Resolve the source (`.templ`, `proto/`, `sqlc/queries/`, migrations), then regenerate (`make templ`, `make gen`, `make sqlc`) and `git add` the result; regeneration overwrites the conflicted file, markers included.

sqlc reads the schema from the baseline and successor migrations (`sqlc.yaml`, ADR 0070) and the annotated queries from `sqlc/queries/*.sql`; `make sqlc` regenerates `gen/sqlc`.

## Schema changes

See ADR 0038 and ADR 0070. Rules an agent will otherwise get wrong:
- `migrations/000001_initialize.{up,down}.sql` is the immutable current-state baseline. Never edit, delete, renumber, squash, or consolidate it; future migrations resume at `000002` and are immutable after shipping. Pre-baseline history is preserved at the `migrations/pre-baseline` Git tag.
- Settle consequential shape (new tables/columns, constraints, destructive changes, durable state machines) in an accepted issue/feature doc/ADR before writing SQL; low-risk additive fields are exempt only if non-breaking with one clear consumer.
- Keep data-only backfills separate from structural DDL and document ownership, idempotency, retry safety, and rollback/recovery.
- `down` migrations are not assumed safe for destructive production rollback.

## Human-review boundary

`.github/CODEOWNERS` requires human review for: `.github/` (workflows/CI and the ownership policy itself), `migrations/`, `doc/adr/`, `doc/product.md`, `internal/auth/`, `internal/webauth/`, `internal/security/`, `go.mod`/`go.sum`, `nlp/pyproject.toml`, `nlp/uv.lock`, Dockerfiles, compose files (`compose*.yml`, `compose*.yaml`, `docker-compose*.yml`, `docker-compose*.yaml`), `infra/`, `deploy/`, `.env*`, `AGENTS.md`, the quality-gate configuration (`.golangci.yml`, `.gremlins.yaml`, `tools/`, `Makefile`, `sonar-project.properties`, `sqlc.yaml`, `renovate.json5`, `e2e/playwright.config.ts`, `e2e/package.json`, `e2e/package-lock.json`, `koreader/.busted`, `koreader/.luacheckrc`, `calibre-plugin/pyproject.toml`), and the process documents (`doc/development.md`, `doc/autonomous-change-policy.md`). PRs touching these must not be auto-merged without that review. Do not modify secrets, production, rulesets, or branch protection.

## Repo conventions

- Conventional Commits: `type(scope): imperative summary`.
- Never commit directly to `main`; work on a feature branch and open a PR referencing the issue.
- Local learner accounts: first sign-in on a fresh install creates the account; there is no admin role and no public-registration setting (ADR 0017/0024).
- NLP language availability is discovered from the running service (capabilities), not a web-app allowlist. Deployment-supported languages are `de`, `it`, `el`, and `fr`; `make dev` default is `de` only.
- App is meant to be reachable only over the tailnet (ADR 0009); `MOUSEION_PUBLIC_URL` names the address Mouseion is reached at (ADR 0201).
- Study is the only vocabulary workflow: knowing a word means it is Mature in Study. Known vocabulary, the Prepared deck and Lemma review are retired; do not reintroduce them (ADR 0136). Their tables were dropped in #2746, and no production code may read or write them.

## Agent skills

### Issue tracker

Issues and specs live as GitHub issues in `justin-hayes/mouseion`, managed with the `gh` CLI. See `doc/agents/issue-tracker.md`.

### Triage labels

Issues use the five canonical triage labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `doc/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` at the repo root plus ADRs under `doc/adr/`. See `doc/agents/domain.md`.
