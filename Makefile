UV ?= uv
VENV := .venv
VENV_BIN := $(VENV)/bin
PROTO_FILE := proto/mouseion/v1/normalized_corpus.proto
# protoc-gen-go and protoc-gen-go-grpc are `tool` directives in go.mod, so their
# versions and checksums come from go.sum. `go tool -n` builds them (cached) and
# prints the binary path that protoc needs for --plugin.
PROTOC_GEN_GO = $(shell go tool -n protoc-gen-go)
PROTOC_GEN_GO_GRPC = $(shell go tool -n protoc-gen-go-grpc)
# sqlc is installed by `make tools` from mise (`mise.toml` and `mise.lock`);
# callers may override this with a locally installed executable.
SQLC ?= sqlc
# RACE=1 adds the race detector to the Go test targets (`test`, `test-go`,
# `test-go-integration` and `test-integration`). CI
# sets it for the unit suite, and the integration-test ticket (#1883) reuses the
# same switch.
RACE ?= 0
RACE_FLAG := $(if $(filter 1 true yes,$(RACE)),-race,)
# Coverage reports go to .tmp/coverage (gitignored), where SonarQube Cloud reads
# them (sonar-project.properties). GO_COVERAGE=1 makes `test-go` and
# `test-integration` also write the filtered Go profiles go-unit.out and
# go-integration.out there, so CI's pull-request analysis reuses the race-detector
# runs instead of running the suites again. `make coverage` sets it.
COVERAGE_DIR := .tmp/coverage
GO_COVERAGE ?= 0
GO_COVERAGE_ON := $(filter 1 true yes,$(GO_COVERAGE))
DICTIONARY_HOST_DIR ?= dictionary
DICTIONARY_OUTPUT ?= $(DICTIONARY_HOST_DIR)/dictionary-index.sqlite
DICTIONARY_DUMP_DATE ?=
DICTIONARY_EXTRACTION_DATE ?= $(shell date -u +%Y-%m-%d)
DICTIONARY_WIKTEXTRACT_COMMIT ?= unknown
DICTIONARY_VERSION ?= dump=$(DICTIONARY_DUMP_DATE);extraction=$(DICTIONARY_EXTRACTION_DATE);wiktextract=$(DICTIONARY_WIKTEXTRACT_COMMIT)
DICTIONARY_REFRESH ?= false
DICTIONARY_SOURCE_ARGS := $(if $(strip $(KAIKKI_INPUT)),--input "$(KAIKKI_INPUT)",--download $(if $(filter 1 true yes,$(DICTIONARY_REFRESH)),--force-download,))
# Optional: point DICTIONARY_LSJ_DIR at the pinned PerseusDL/lexica grc/lsj TEI
# directory to derive the LSJ table (index format 7). The real files never enter
# the repository or CI.
DICTIONARY_LSJ_PIN ?= 56061ca127f4a2844980baffc5f2b6d1332897b3
DICTIONARY_LSJ_ARGS := $(if $(strip $(DICTIONARY_LSJ_DIR)),--lsj-dir "$(DICTIONARY_LSJ_DIR)" --lsj-pin "$(DICTIONARY_LSJ_PIN)",)
# Optional: point DICTIONARY_LS_DIR at the pinned PerseusDL/lexica lat/ls TEI
# directory to derive the Lewis & Short table beside LSJ (ADR 0132).
DICTIONARY_LS_PIN ?= $(DICTIONARY_LSJ_PIN)
DICTIONARY_LS_ARGS := $(if $(strip $(DICTIONARY_LS_DIR)),--ls-dir "$(DICTIONARY_LS_DIR)" --ls-pin "$(DICTIONARY_LS_PIN)",)
export GOTMPDIR := $(CURDIR)/.tmp/go

.PHONY: setup build test test-go test-js test-go-integration go-test-clean test-integration test-budget coverage coverage-python coverage-js coverage-new coverage-new-ci mutation-new lint lint-go python-complexity vuln gen templ templ-if-installed check-templ-fmt dev clean go-tmp browser-smoke browser-smoke-webkit container-smoke chart-check chart-check-only chart-cluster-test e2e-typecheck screenshot-my-books screenshot-my-books-clean sqlc sqlc-vet dictionary-index frontend-css check-frontend-css check-frontend-css-sources check-classical-epub check-dockerfiles check-dockerfiles-only check-go-mod-tidy check-go-mod-tidy-only check-forbidigo-exclusions check-forbidigo-exclusions-only check-template-clock check-template-clock-only check-adr check-adr-only actionlint check-tools check-shellcheck check-shellcheck-only check-codeowners check-codeowners-only check-workflow-permissions check-workflow-permissions-only check-mise-bootstrap check-mise-config check-mise-config-only check-mise-lock tools check-migrations check-migrations-only adrs calibre-plugin-check koreader-plugin-setup koreader-plugin-check deadcode deadcode-only python-test-preflight french-golden italian-golden greek-golden classical-manifest verify-classical-manifest construction-release-check study-frequency-tables verify-study-frequency-tables preflight

GOLANGCI_LINT ?= golangci-lint
# Extra flags for `make lint-go`; CI adds a checkstyle report for SonarQube Cloud.
GOLANGCI_LINT_ARGS ?=

# Every target that compiles Go refreshes the committed templ output first when
# the pinned templ is installed, and otherwise builds the committed files as-is.
go-tmp: templ-if-installed
	mkdir -p $(GOTMPDIR)

# Installs the Python environment from nlp/uv.lock: binary-only, locked, and with
# the NLP project itself never built (nlp/pyproject.toml sets package = false).
setup: tools
	$(MISE_PATH) UV_PROJECT_ENVIRONMENT=$(CURDIR)/$(VENV) $(UV) sync --project nlp --python "$$(cat .python-version)" --locked --no-build --group dev

build: go-tmp
	go build ./...
	PYTHONPATH=nlp/src:gen/python $(VENV_BIN)/python -m compileall -q nlp/src gen/python

# Fails before any Go test runs when the Python test environment is missing, so
# a fresh checkout does not spend a full Go run discovering it. Never installs.
python-test-preflight:
	@$(VENV_BIN)/python -c 'import pytest' >/dev/null 2>&1 || { \
		printf '%s\n' "Python test environment is missing pytest ($(VENV_BIN)/python)." \
			"Run 'make setup' to create .venv from nlp/uv.lock, then retry." >&2; \
		exit 1; \
	}

test: python-test-preflight go-tmp
	go test $(RACE_FLAG) ./...
	PYTHONPATH=nlp/src:gen/python $(VENV_BIN)/pytest -q nlp/tests
	$(MAKE) test-js

# First-party JavaScript unit tests (Node's built-in runner, no npm packages).
JS_TESTS := internal/webapp/static/test/study.test.js internal/webapp/static/test/book.test.js internal/webapp/static/test/ready-notice.test.js internal/webapp/static/test/devices.test.js internal/webapp/static/test/layout.test.js internal/webapp/static/test/my-books.test.js

test-js: tools
	$(MISE_PATH) node --test $(JS_TESTS)

# Opt-in French release gate. The pinned-model golden check is excluded from
# `make test` (CI saves no models); run it against a provisioned directory with
# MOUSEION_TEST_STANZA_RESOURCES_DIR set. See doc/operations.md.
french-golden: python-test-preflight
	@test -n "$${MOUSEION_TEST_STANZA_RESOURCES_DIR:-}" || { \
		printf '%s\n' "Set MOUSEION_TEST_STANZA_RESOURCES_DIR to a directory provisioned with the pinned French models (see doc/operations.md)." >&2; \
		exit 1; \
	}
	PYTHONPATH=nlp/src:gen/python $(VENV_BIN)/pytest -q nlp/tests/test_french_golden.py

# Opt-in Italian release gate, with the same contract as french-golden.
italian-golden: python-test-preflight
	@test -n "$${MOUSEION_TEST_STANZA_RESOURCES_DIR:-}" || { \
		printf '%s\n' "Set MOUSEION_TEST_STANZA_RESOURCES_DIR to a directory provisioned with the pinned Italian models (see doc/operations.md)." >&2; \
		exit 1; \
	}
	PYTHONPATH=nlp/src:gen/python $(VENV_BIN)/pytest -q nlp/tests/test_italian_golden.py

# Opt-in Greek release gate, with the same contract as french-golden. The
# Greek-BERT cache under HF_HOME must be provisioned too (doc/operations.md).
greek-golden: python-test-preflight
	@test -n "$${MOUSEION_TEST_STANZA_RESOURCES_DIR:-}" || { \
		printf '%s\n' "Set MOUSEION_TEST_STANZA_RESOURCES_DIR to a directory provisioned with the pinned Greek models (see doc/operations.md)." >&2; \
		exit 1; \
	}
	PYTHONPATH=nlp/src:gen/python $(VENV_BIN)/pytest -q nlp/tests/test_greek_golden.py

# Targeted Go tests get a per-invocation build temp directory under .tmp, so
# interrupted runs cannot leave build files in a RAM-backed system temp dir.
test-go: templ-if-installed
	$(if $(GO_COVERAGE_ON),mkdir -p $(COVERAGE_DIR))
	tools/go-test.sh unit $(RACE_FLAG) $(if $(GO_COVERAGE_ON),-coverprofile=$(COVERAGE_DIR)/go-unit.raw) $(if $(strip $(PACKAGES)),$(PACKAGES),./...)
	$(if $(GO_COVERAGE_ON),tools/coverage-filter.sh <$(COVERAGE_DIR)/go-unit.raw >$(COVERAGE_DIR)/go-unit.out && rm -f $(COVERAGE_DIR)/go-unit.raw)

test-go-integration: templ-if-installed
	tools/go-test.sh integration $(RACE_FLAG) $(if $(strip $(PACKAGES)),$(PACKAGES),./cmd/... ./internal/...)

go-test-clean:
	tools/go-test.sh clean

# internal/webapp's integration tests take close to Go's default 10-minute
# per-binary test timeout under the race detector in CI, so integration runs
# set a longer one.
INTEGRATION_TIMEOUT := 20m

# -coverpkg=./... credits integration coverage to every module package the tests
# execute (for example the PostgreSQL store), not only to the package under test.
test-integration: go-tmp
	$(if $(GO_COVERAGE_ON),mkdir -p $(COVERAGE_DIR))
	go test -count=1 -timeout=$(INTEGRATION_TIMEOUT) -tags=integration $(RACE_FLAG) $(if $(GO_COVERAGE_ON),-coverpkg=./... -coverprofile=$(COVERAGE_DIR)/go-integration.raw) ./cmd/... ./internal/...
	$(if $(GO_COVERAGE_ON),tools/coverage-filter.sh <$(COVERAGE_DIR)/go-integration.raw >$(COVERAGE_DIR)/go-integration.out && rm -f $(COVERAGE_DIR)/go-integration.raw)

# The wall-clock budget tests hold requests and queries to elapsed-time budgets,
# so concurrency and instrumentation would distort them: they run one package at
# a time, with no race detector and no coverage, against the same PostgreSQL as
# the integration tests. Their files carry both build tags, so every other Go
# target, which passes only `integration`, leaves them out. The runner derives
# the packages and test names from those files, so only the budget tests run and
# a new one cannot be left out.
test-budget: go-tmp
	tools/test-budget.sh $(INTEGRATION_TIMEOUT)

# Python, JavaScript, and Go coverage reports in .tmp/coverage. The Calibre
# plugin's tests need only the standard library and their stubs, so they run
# under the NLP environment's pytest-cov. The Python and JavaScript reports are
# written first, before the Go integration run, which needs a database. Fails
# before any test runs when the Python environment is missing; the JavaScript
# target installs the locked Node through `tools`. CI's "Build and test" job
# runs coverage-python and coverage-js as its Python and JavaScript tests, so
# their reports reach the pull-request analysis.
coverage-python: python-test-preflight
	mkdir -p $(COVERAGE_DIR)
	PYTHONPATH=nlp/src:gen/python COVERAGE_FILE=$(COVERAGE_DIR)/python.coverage $(VENV_BIN)/pytest -q nlp/tests --cov --cov-config=nlp/pyproject.toml --cov-report=xml:$(COVERAGE_DIR)/python.xml
	COVERAGE_FILE=$(COVERAGE_DIR)/calibre-plugin.coverage $(VENV_BIN)/pytest -q -c calibre-plugin/pyproject.toml calibre-plugin/tests --cov --cov-config=calibre-plugin/pyproject.toml --cov-report=xml:$(COVERAGE_DIR)/calibre-plugin.xml

coverage-js: tools
	mkdir -p $(COVERAGE_DIR)
	$(MISE_PATH) node --test --experimental-test-coverage --test-reporter=lcov --test-reporter-destination=$(COVERAGE_DIR)/js.lcov --test-reporter=spec --test-reporter-destination=stdout $(JS_TESTS)

coverage: python-test-preflight
	$(MAKE) coverage-python coverage-js
	$(MAKE) test-go GO_COVERAGE=1
	$(MAKE) test-integration GO_COVERAGE=1

# Previews SonarQube Cloud's 80% new-code coverage gate for the lines changed
# since the merge base with origin/main (COVERAGE_BASE overrides) and lists the
# uncovered ones. Run it before opening a pull request; Sonar's gate decides.
coverage-new: coverage
	tools/coverage-new_test.sh
	VENV=$(VENV) tools/coverage-new.sh

# The same preview for pull request PR, against the coverage reports its latest
# CI run uploaded, without running the suites again. Run it from a clean
# checkout of the PR's head commit once CI has passed, to list the uncovered
# lines behind a failed coverage condition.
coverage-new-ci:
	@test -n "$(PR)" || { echo "usage: make coverage-new-ci PR=<pull request number>" >&2; exit 2; }
	tools/coverage-new-ci_test.sh
	VENV=$(VENV) tools/coverage-new-ci.sh $(PR)

# Mutation tests the Go code changed since the merge base with origin/main
# (MUTATION_BASE overrides) with the unit tests and lists the surviving mutants;
# MUTANT=<id>[,<id>...] reruns those instead. Feedback for the author, not a
# gate, so neither CI nor preflight runs it (doc/agents/mutation-testing.md).
# The script reads both variables from the environment make passes down.
mutation-new: go-tmp tools
	tools/mutation-new.sh

lint-go: go-tmp tools
	$(MISE_PATH) "$(GOLANGCI_LINT)" config verify
	$(MISE_PATH) "$(GOLANGCI_LINT)" run $(GOLANGCI_LINT_ARGS) ./...

# The Calibre plugin runs in Calibre's own interpreter, so it has its own pinned
# ruff and pytest, run by uv without touching the NLP environment. CI runs the
# same target when plugin files change.
CALIBRE_PLUGIN_RUFF := 0.17.8
CALIBRE_PLUGIN_PYTEST := 9.2.0
CALIBRE_PLUGIN_UV := $(UV) run --no-project --with ruff==$(CALIBRE_PLUGIN_RUFF) --with pytest==$(CALIBRE_PLUGIN_PYTEST)

calibre-plugin-check: tools
	$(MISE_PATH) cd calibre-plugin && $(CALIBRE_PLUGIN_UV) ruff check .
	$(MISE_PATH) cd calibre-plugin && $(CALIBRE_PLUGIN_UV) ruff format --check .
	$(MISE_PATH) cd calibre-plugin && $(CALIBRE_PLUGIN_UV) pytest -q

# The KOReader plugin is plain Lua run by KOReader's LuaJIT, so it has its own
# pinned luacheck and busted (luarocks, on LuaJIT 2.1). koreader-plugin-setup
# builds that runtime with the pinned hererocks (run by uv) from Git refs, since
# LuaJIT has no 2.1 release tags and LuaRocks 3.8.0 fails on LuaJIT. It goes in
# a per-user cache keyed by the pins, so worktrees share one build (about 20s)
# and a pin change builds a fresh one; it needs a C compiler and network access
# on first use. koreader-plugin-check runs it first, so make lint needs no
# separate install step. CI runs the same check when plugin files change.
KOREADER_PLUGIN_LUAJIT := b82d612fe6d4d9901e63cb9fb9d7ddd201b03180
KOREADER_PLUGIN_LUAROCKS := v3.13.0
KOREADER_PLUGIN_HEREROCKS := 0.25.1
KOREADER_PLUGIN_BUSTED := 2.3.0-1
KOREADER_PLUGIN_LUACHECK := 1.2.0-1
# dkjson is bumped by hand: it is not hosted on GitHub and Renovate has no
# LuaRocks datasource (ADR 0189 §8).
KOREADER_PLUGIN_DKJSON := 2.8-1
KOREADER_PLUGIN_LUA_DIR ?= $(or $(XDG_CACHE_HOME),$(HOME)/.cache)/mouseion/koreader-lua-$(KOREADER_PLUGIN_LUAJIT)-$(KOREADER_PLUGIN_LUAROCKS)-$(KOREADER_PLUGIN_BUSTED)-$(KOREADER_PLUGIN_LUACHECK)-$(KOREADER_PLUGIN_DKJSON)

koreader-plugin-setup: tools
	$(MISE_PATH) test -f "$(KOREADER_PLUGIN_LUA_DIR)/.complete" || { \
		set -e; \
		rm -rf "$(KOREADER_PLUGIN_LUA_DIR)"; \
		$(UV) tool run --python "$$(cat .python-version)" hererocks==$(KOREADER_PLUGIN_HEREROCKS) "$(KOREADER_PLUGIN_LUA_DIR)" -j @$(KOREADER_PLUGIN_LUAJIT) -r @$(KOREADER_PLUGIN_LUAROCKS); \
		"$(KOREADER_PLUGIN_LUA_DIR)/bin/luarocks" install busted $(KOREADER_PLUGIN_BUSTED); \
		"$(KOREADER_PLUGIN_LUA_DIR)/bin/luarocks" install luacheck $(KOREADER_PLUGIN_LUACHECK); \
		"$(KOREADER_PLUGIN_LUA_DIR)/bin/luarocks" install dkjson $(KOREADER_PLUGIN_DKJSON); \
		touch "$(KOREADER_PLUGIN_LUA_DIR)/.complete"; \
	}

koreader-plugin-check: export PATH := $(KOREADER_PLUGIN_LUA_DIR)/bin:$(PATH)
koreader-plugin-check: koreader-plugin-setup
	@for tool in busted luacheck; do \
		command -v $$tool >/dev/null || { echo "$$tool is required: see the koreader-plugin-check comment in the Makefile" >&2; exit 1; }; \
	done
	@busted --version | grep -qx "$(word 1,$(subst -, ,$(KOREADER_PLUGIN_BUSTED)))" || { echo "busted $(KOREADER_PLUGIN_BUSTED) is required" >&2; exit 1; }
	@luacheck --version | head -1 | grep -q "Luacheck: $(word 1,$(subst -, ,$(KOREADER_PLUGIN_LUACHECK)))" || { echo "luacheck $(KOREADER_PLUGIN_LUACHECK) is required" >&2; exit 1; }
	cd koreader && luacheck .
	cd koreader && busted

# Cognitive complexity of the Python sources, at SonarQube Cloud's python:S3776
# limit of 15 (the Python counterpart of gocognit in .golangci.yml). Cognitive
# complexity charges for nesting, which a path count ignores, so this uses the
# same metric and threshold as Sonar; there is no separate path-count check.
# Tests are exempt, as gocognit exempts _test.go. complexipy is pinned and run
# by uv, outside the NLP environment.
COMPLEXIPY_VERSION := 9.0.0
COMPLEXIPY_PATHS := nlp/src nlp/scripts tools/*.py calibre-plugin/mouseion_push

python-complexity: tools
	$(MISE_PATH) $(UV) tool run --python "$$(cat .python-version)" complexipy==$(COMPLEXIPY_VERSION) $(COMPLEXIPY_PATHS) --max-complexity-allowed 15 --failed --cache-dir .tmp/complexipy

# First-party JavaScript is linted and format-checked by the Biome binary mise
# installs from mise.lock (make tools); no npm packages are involved.
# biome.jsonc limits the scope to the static sources and their tests and excludes
# vendored files.
#
# tools/*.py sit outside nlp/, where ruff finds no configuration beside them,
# so the NLP service's rule set is named explicitly. That is a separate
# invocation so nlp/src keeps its tests/** per-file-ignores.
lint: tools lint-go calibre-plugin-check koreader-plugin-check python-complexity e2e-typecheck
	$(VENV_BIN)/ruff check nlp/src nlp/tests nlp/scripts
	$(VENV_BIN)/ruff format --check nlp/src nlp/tests nlp/scripts
	$(VENV_BIN)/ruff check --config nlp/pyproject.toml tools/*.py
	$(VENV_BIN)/ruff format --check --config nlp/pyproject.toml tools/*.py
	$(VENV_BIN)/mypy --config-file nlp/pyproject.toml nlp/src nlp/scripts tools/*.py
	$(MISE_PATH) biome lint
	$(MISE_PATH) biome format

# Fails on call-reachable vulnerabilities in the module's dependencies and in
# the Go standard library or toolchain. govulncheck is pinned through the tool
# directive in go.mod, so its version and result set are reproducible; CI runs
# the same target. A finding fixed only in a newer Go release means raising the
# go directive in go.mod (doc/development.md, Dependency updates), not editing
# this target.
vuln: go-tmp
	go tool govulncheck ./...

# templ is pinned in go.mod (tool directive) and must match TEMPL_VERSION: newer
# releases require Go >= 1.25.
TEMPL ?= go tool templ
TEMPL_VERSION := v0.3.1118

templ:
	mkdir -p $(GOTMPDIR)
	@test "$$($(TEMPL) version 2>/dev/null)" = "$(TEMPL_VERSION)" || { \
		printf 'templ $(TEMPL_VERSION) is required; check the templ tool directive in go.mod.\n' >&2; \
		exit 1; \
	}
	$(TEMPL) generate

# Fresh checkouts without a working Go module cache fall back to the committed
# views; CI's generated-code check runs the strict `make templ` and fails on
# stale output.
templ-if-installed:
	@if test "$$($(TEMPL) version 2>/dev/null)" = "$(TEMPL_VERSION)"; then \
		$(TEMPL) generate; \
	else \
		printf 'templ $(TEMPL_VERSION) not found; using the committed internal/webapp/*_templ.go (run make templ to regenerate).\n' >&2; \
	fi

# templ generate never reformats the source. Fail when any web-app template
# differs from the pinned formatter's output, so template diffs show behaviour,
# not whitespace. `templ fmt -fail` rewrites the file before it reports
# failure, so format each file to a temporary copy and compare: a check must
# not modify the working tree. CI runs this on the templ (generated) class.
check-templ-fmt:
	mkdir -p $(GOTMPDIR)
	@test "$$($(TEMPL) version 2>/dev/null)" = "$(TEMPL_VERSION)" || { \
		printf 'templ $(TEMPL_VERSION) is required; check the templ tool directive in go.mod.\n' >&2; \
		exit 1; \
	}
	@set -e; \
	tmp=$$(mktemp -d); \
	trap 'rm -rf "$$tmp"' EXIT; \
	status=0; \
	for file in $$(git ls-files '*.templ'); do \
		mkdir -p "$$tmp/$$(dirname "$$file")"; \
		$(TEMPL) fmt -stdout "$$file" > "$$tmp/$$file" 2>/dev/null; \
		if ! diff -u "$$file" "$$tmp/$$file"; then \
			printf '%s is not formatted; run "%s fmt %s" and regenerate with "make templ".\n' \
				"$$file" "$(TEMPL)" "$$file" >&2; \
			status=1; \
		fi; \
	done; \
	exit $$status

# Build committed frontend stylesheets with mise-pinned Tailwind and the
# checksum-verified daisyUI plugin; Go serves the generated assets and never
# invokes the compiler at runtime.
frontend-css: tools
	$(MISE_PATH) tools/build-frontend-css.sh

check-frontend-css-sources: tools
	$(MISE_PATH) tools/verify-frontend-css-sources.py

check-frontend-css: tools
	$(MISE_PATH) $(MAKE) check-frontend-css-sources
	$(MISE_PATH) tools/build-frontend-css.sh
	git diff --exit-code -- internal/webapp/static/app.css

# Validate the classical generator's golden EPUB fixtures with the pinned
# EPUBCheck release, failing on any error or warning. Needs Java;
# tools/epubcheck.sh downloads and verifies the release into the per-user tool
# cache and checks every .epub under internal/classicalepub.
check-classical-epub:
	tools/epubcheck.sh

# The root Dockerfile's golang image must satisfy go.mod's go directive; CI's
# Go jobs read go.mod and would not notice an image left behind. nlp/Dockerfile's
# python image must match .python-version's major.minor and its uv== pin must
# match mise.toml's uv (ADR 0189 §9). The -only target is the same check without
# the script's test, which `make check-tools` runs.
check-dockerfiles:
	tools/check-dockerfiles_test.sh
	tools/check-dockerfiles.sh

check-dockerfiles-only:
	tools/check-dockerfiles.sh

# Container smoke test: builds the web and NLP images from the checkout unless
# CONTAINER_SMOKE_BUILD=0 uses the supplied tags, then runs them with a
# read-only root filesystem, all capabilities dropped and no privilege
# escalation, checks web against disposable PostgreSQL and Garage (including
# an upload over the in-memory EPUB limit), provisions and serves Italian NLP,
# checks writes outside the allowed directories fail, and stops both cleanly.
# The web image is tagged CONTAINER_SMOKE_WEB_IMAGE and the NLP image
# CONTAINER_SMOKE_NLP_IMAGE. The release workflow reuses this interface.
CONTAINER_SMOKE_WEB_IMAGE ?= mouseion-web:container-smoke
CONTAINER_SMOKE_NLP_IMAGE ?= mouseion-nlp:container-smoke
CONTAINER_SMOKE_BUILD ?= 1

container-smoke:
	env CONTAINER_SMOKE_WEB_IMAGE="$(CONTAINER_SMOKE_WEB_IMAGE)" CONTAINER_SMOKE_NLP_IMAGE="$(CONTAINER_SMOKE_NLP_IMAGE)" CONTAINER_SMOKE_BUILD="$(CONTAINER_SMOKE_BUILD)" tools/container-smoke.sh

# Chart checks: Helm lint and render, Kubernetes 1.36 schema validation with
# kubeconform, and the chart rules over parsed objects (Deployment and Service
# only, image digests, restricted Pod security, no ServiceAccount token, one
# replica with Recreate). Uses helm, kubeconform, kubectl and python3. The -only
# target is the same check without the script's test, which `make check-tools`
# runs.
chart-check: tools
	$(MISE_PATH) tools/chart-check_test.sh
	$(MISE_PATH) tools/chart-check.sh

chart-check-only: tools
	$(MISE_PATH) tools/chart-check.sh

# Builds the NLP and web images, pushes them to a local registry, installs the
# chart into a disposable kind cluster whose namespace enforces Kubernetes'
# restricted Pod Security level, waits for the NLP Pod to serve Italian, then
# runs the web Pod against TLS PostgreSQL and a TLS object store reached by host
# aliases, checks /readyz and /healthz through its Service and restarts the web
# Pod to check migrations. Provisions real models, so it is heavy and not part
# of plain preflight; PREFLIGHT_CHART_CLUSTER=1 adds it.
chart-cluster-test: tools
	$(MISE_PATH) tools/chart-cluster-test.sh

# go.mod and go.sum change only on purpose: fail when `go mod tidy` would
# rewrite either, printing the diff. tools/go-mod-tidy-check.sh keeps the
# working tree as it was (`go mod tidy -diff` never writes). The -only target
# is the same check without the script's test, which `make check-tools` runs.
check-go-mod-tidy: go-tmp
	tools/go-mod-tidy-check_test.sh
	tools/go-mod-tidy-check.sh

check-go-mod-tidy-only: go-tmp
	tools/go-mod-tidy-check.sh

# Every forbidigo exclusion in .golangci.yml names the rule it relaxes with a
# text: matcher, so an exclusion cannot silence a rule added later. The -only
# target is the same check without the script's test, which `make check-tools`
# runs.
check-forbidigo-exclusions:
	tools/forbidigo-exclusions-check_test.sh
	tools/forbidigo-exclusions-check.sh

check-forbidigo-exclusions-only:
	tools/forbidigo-exclusions-check.sh

# golangci-lint skips generated files, so a time.Now written inside a .templ
# template would reach the generated Go with no forbidigo finding. Reject it
# in the templates themselves, naming the same clock seam as the forbidigo
# rule. The -only target is the same check without the script's test, which
# `make check-tools` runs.
check-template-clock:
	tools/template-clock-check_test.sh
	tools/template-clock-check.sh

check-template-clock-only:
	tools/template-clock-check.sh

# Every ADR needs a unique number, a matching '# ADR NNNN:' title and a bold
# Status: line; CI runs the file check on every pull request, documentation-only
# ones included. The -only target is the check without tools/adr_test.sh, which
# `make check-tools` runs.
check-adr:
	tools/adr_test.sh
	tools/adr.sh check doc/adr

check-adr-only:
	tools/adr.sh check doc/adr

# Lint every GitHub Actions workflow with actionlint, pinned by the tool
# directive in go.mod so the version is the same locally and in CI. ShellCheck
# integration is off (-shellcheck=): actionlint would otherwise lint run:
# scripts with whichever shellcheck the machine happens to have on PATH, so a
# developer and CI could disagree. ShellCheck covers the tools/ scripts
# separately; linting workflow run: scripts is a follow-up.
actionlint: go-tmp
	go tool actionlint -shellcheck= .github/workflows/*.yml

# Every tools/*_test.sh must pass, so a gate script with a broken test cannot
# merge and a new test file runs without a workflow edit. CI's changes job runs
# this when tools/ changes (every other class also runs, since build tooling
# marks them). Every test runs; the target fails after all have reported so one
# failure cannot hide another.
check-tools:
	@status=0; \
	for test in tools/*_test.sh; do \
		printf '== %s\n' "$$test"; \
		"$$test" || status=1; \
	done; \
	exit $$status

# Every tools/*.sh passes the ShellCheck that mise installs from the lock, so a
# gate script with a syntax or portability bug cannot merge. CI runs this target
# when the build class runs, which includes every tools change. Both targets run
# the same check: preflight calls check-shellcheck-only and CI calls
# check-shellcheck.
check-shellcheck: tools
	$(MISE_PATH) shellcheck tools/*.sh

check-shellcheck-only: tools
	$(MISE_PATH) shellcheck tools/*.sh

# Every tracked file that defines a quality gate needs a CODEOWNERS rule, so a
# change to one cannot merge without human review; CI runs the file check on
# every pull request, documentation-only ones included. The -only target is the
# check without tools/codeowners-check_test.sh, which `make check-tools` runs.
check-codeowners:
	tools/codeowners-check_test.sh
	tools/codeowners-check.sh

check-codeowners-only:
	tools/codeowners-check.sh

# Only the release publishing job (and the dictionary workflow's publishing
# job) may grant packages: write, and only the release publishing job may
# grant contents: write; workflow-level write grants always fail. The -only
# target is the check without tools/workflow-permissions_test.sh, which `make
# check-tools` runs.
check-workflow-permissions:
	tools/workflow-permissions_test.sh
	tools/workflow-permissions.sh

check-workflow-permissions-only:
	tools/workflow-permissions.sh

# mise.toml holds only min_version and a [tools] table of plain version strings,
# so the narrow-adoption rule cannot erode and the config never needs `mise
# trust` (ADR 0189 §2). CI's changes job runs this on every pull request,
# documentation-only ones included. The -only target is the check without
# tools/mise-config-check_test.sh, which `make check-tools` runs.
check-mise-config:
	tools/mise-config-check_test.sh
	tools/mise-config-check.sh

check-mise-config-only:
	tools/mise-config-check.sh

# mise.lock records, for linux-x64, linux-arm64, macos-x64 and macos-arm64,
# every tool's version, URL and checksum (ADR 0189 §3). CI installs only
# linux-x64, so a lock that lost a macOS entry would never fail a job: this
# check reads the lock itself and names the tool and platform that are missing.
check-mise-lock:
	bin/mise lock --check

# The committed bin/mise is the only mise the Makefile and CI run: it pins mise
# 2026.12.6 and checks the download against the checksums it embeds. A
# version-only edit would leave those checksums behind, so this check fails when
# the committed script differs from the one its own pin generates, and when the
# Makefile or a workflow assigns MISE_VERSION, which would override the pin and
# verify against the release's published SHASUMS256.txt instead. Regenerate
# with `mise generate install-script --version <pinned> --write ./bin/mise`.
check-mise-bootstrap:
	@set -eu; \
	status=0; \
	for file in Makefile .github/workflows/*.yml .github/workflows/*.yaml; do \
		[ -f "$$file" ] || continue; \
		hits=$$(grep -nE '^[[:space:]]*MISE_VERSION[[:space:]]*(:=|\?=|\+=|=)|(^|[[:space:]])MISE_VERSION[[:space:]]*=|^[[:space:]]*"?MISE_VERSION"?[[:space:]]*:' "$$file" | grep -vE '^[0-9]+:[[:space:]]*#' || true); \
		if [ -n "$$hits" ]; then \
			printf '%s\n' "$$hits" >&2; \
			printf 'check-mise-bootstrap: %s assigns MISE_VERSION; bin/mise supplies its own pin, so nothing may override it\n' "$$file" >&2; \
			status=1; \
		fi; \
	done; \
	if [ "$$status" -ne 0 ]; then exit 1; fi; \
	pin=$$(sed -nE 's/^[[:space:]]*local[[:space:]]+mise_version=".*MISE_VERSION:-([0-9][0-9A-Za-z._-]*).*$$/\1/p' bin/mise); \
	if [ "$$(printf '%s\n' "$$pin" | grep -c .)" -ne 1 ]; then \
		printf 'check-mise-bootstrap: expected exactly one pinned mise version in bin/mise; found "%s"\n' "$$pin" >&2; \
		exit 1; \
	fi; \
	versions=$$(sed -nE 's/^[[:space:]]*checksum_[A-Za-z0-9_]+="[0-9a-f]+[[:space:]]+\.\/mise-v([^-]+)-.*/\1/p' bin/mise | sort -u); \
	if [ "$$(printf '%s\n' "$$versions" | grep -c .)" -ne 1 ] || [ "$$versions" != "$$pin" ]; then \
		printf 'check-mise-bootstrap: bin/mise pins mise %s but its embedded checksums are for %s; regenerate with:\n  mise generate install-script --version %s --write ./bin/mise\n' "$$pin" "$$versions" "$$pin" >&2; \
		exit 1; \
	fi; \
	tmp=$$(mktemp -d); trap 'rm -rf "$$tmp"' EXIT; \
	if ! env -u MISE_VERSION -u MISE_INSTALL_PATH ./bin/mise generate install-script --version "$$pin" --write "$$tmp/mise" 1>&2; then \
		printf 'check-mise-bootstrap: ./bin/mise could not generate the script at mise %s; regenerate with:\n  mise generate install-script --version %s --write ./bin/mise\n' "$$pin" "$$pin" >&2; \
		exit 1; \
	fi; \
	if ! cmp -s "$$tmp/mise" bin/mise; then \
		printf 'check-mise-bootstrap: bin/mise differs from the script mise %s generates; regenerate with:\n  mise generate install-script --version %s --write ./bin/mise\n' "$$pin" "$$pin" >&2; \
		exit 1; \
	fi; \
	printf 'check-mise-bootstrap: bin/mise is the script mise %s generates\n' "$$pin"

# Installs the standalone tools mise pins (ADR 0189): uv, Node, protoc, sqlc,
# golangci-lint, Biome, ShellCheck, Tailwind, Helm, kubeconform, kind and
# kubectl, from the committed mise.lock.
# A no-op once installed. Targets that run a mise tool depend on it and use
# the recipe-local PATH below.
#
# MISE_LOCKED_SCOPES=project keeps the completeness proof to this project's
# tools. mise otherwise installs the contributor's global config too, whose
# pins are not in mise.lock and would make --locked fail (ADR 0189 §3, §5).
# CI has no global config, so it behaves the same either way.
# MISE_LOCKED_VERIFY_PROVENANCE=1 makes the install re-verify the GitHub
# attestations, cosign signatures and SLSA provenance mise.lock records, rather
# than trusting which check the lock names; mise defaults it to false (ADR 0189
# §3). The check fails the install instead of trusting the checksum alone.
tools:
	MISE_LOCKED_SCOPES=project MISE_LOCKED_VERIFY_PROVENANCE=1 bin/mise install --locked

# Bin directories of the tools mise installs, colon-separated with one trailing
# colon, ready to prepend to PATH. A target that needs mise tools depends on
# `tools` and prefixes its recipe lines with $(MISE_PATH), e.g.:
#   target: tools
#   target:
#   	$(MISE_PATH) command
# The PATH is recipe-local rather than target-specific: `private export PATH`
# is unsupported by Apple's GNU Make 3.81, and a non-private target-specific
# PATH leaks to prerequisites. Deferred (`=`), so the shell call runs only
# when a recipe that needs it runs — after `tools` has installed the tools,
# never at parse time — and `make adrs` and every mise-free target work with
# mise absent from PATH.
MISE_BIN_PATHS = $(shell bin/mise bin-paths | tr '\n' ':')

# The environment's PATH captured once, so a recipe-local PATH can prepend
# mise's tool directories without referring to itself.
ORIGINAL_PATH := $(PATH)
# Prepends mise's tool directories for one recipe shell line (exported so
# scripts and sub-makes on that line inherit it); @ hides the long prefix. An
# empty bin-paths result fails the recipe rather than silently falling back to
# the host PATH.
MISE_PATH = @mise_paths="$(MISE_BIN_PATHS)"; test -n "$$mise_paths" || { printf '%s\n' "bin/mise bin-paths produced no tool paths" >&2; exit 1; }; export PATH="$$mise_paths$(ORIGINAL_PATH)";

# Shipped migrations are immutable, the baseline included: editing, deleting or
# renaming one fails and names the file. Compares with main locally; CI passes
# the pull request's base commit, because migrations change the Go class. The
# -only target is the check without tools/migration-guard_test.sh, which
# `make check-tools` runs.
check-migrations:
	tools/migration-guard_test.sh
	tools/migration-guard.sh

check-migrations-only:
	tools/migration-guard.sh

# Lists every ADR's number, title and status from the files themselves, current
# decisions first and superseded ones after. `tools/adr.sh list --current`
# lists only current decisions.
adrs:
	@tools/adr.sh list doc/adr

# Fails on any function that no main package reaches (tests do not count) unless
# tools/deadcode-allowlist.txt names it with a reason. -generated includes templ
# output, whose source is hand-written; the checker ignores gen/. deadcode runs
# through `go tool`, pinned by go.mod. deadcode-only is the check without the
# checker's test, which `make check-tools` runs.
deadcode: deadcode-only
	tools/deadcode-check_test.sh

deadcode-only: go-tmp
	mains=$$(go list -f '{{if eq .Name "main"}}{{.ImportPath}}{{end}}' ./...) && test -n "$$mains" && \
	report=$$(mktemp) && trap 'rm -f "$$report"' EXIT && \
	go tool deadcode -generated -test=false -f '{{range .Funcs}}{{$$.Path}}.{{.Name}} {{.Position.File}}{{"\n"}}{{end}}' $$mains > "$$report" && \
	tools/deadcode-check.sh tools/deadcode-allowlist.txt < "$$report"

# `make preflight` runs what CI runs for a full-change pull request, so an agent
# can get CI's verdict locally before handoff. Add every new CI check to the
# prerequisite list. A target whose script has a `*_test.sh` runs its test once
# through `check-tools`, so preflight uses that check's `-only` variant and no
# test runs twice. The integration, browser, container and chart-cluster suites
# are separate CI jobs that need a database, browsers, or a Docker build with a
# real model download or kind cluster, so they are opt-in:
# PREFLIGHT_INTEGRATION=1 adds `test-integration` and `sqlc-vet` (which needs a
# database; plain `make preflight` does not run it), PREFLIGHT_BROWSER=1 adds
# `browser-smoke`, PREFLIGHT_CONTAINERS=1 adds `container-smoke`, and
# PREFLIGHT_CHART_CLUSTER=1 adds `chart-cluster-test`. The final
# `git diff --exit-code` reproduces CI's regeneration check, so run it on a
# clean checkout (commit first); it fails on any diff, as CI does. The Commit
# authors job is CI-only: it needs the pull request title, so run
# tools/pr-title.sh "<title>" by hand when the title is not a Conventional
# Commit.
PREFLIGHT_INTEGRATION ?= 0
PREFLIGHT_BROWSER ?= 0
PREFLIGHT_CONTAINERS ?= 0
PREFLIGHT_CHART_CLUSTER ?= 0
PREFLIGHT_OPT_IN := $(if $(filter 1 true yes,$(PREFLIGHT_INTEGRATION)),test-integration sqlc-vet) \
	$(if $(filter 1 true yes,$(PREFLIGHT_BROWSER)),browser-smoke) \
	$(if $(filter 1 true yes,$(PREFLIGHT_CONTAINERS)),container-smoke) \
	$(if $(filter 1 true yes,$(PREFLIGHT_CHART_CLUSTER)),chart-cluster-test)

preflight: tools check-adr-only actionlint check-codeowners-only check-workflow-permissions-only check-mise-bootstrap check-mise-config-only check-mise-lock check-migrations-only check-tools check-shellcheck-only check-frontend-css check-templ-fmt chart-check-only coverage-js build deadcode-only check-dockerfiles-only check-go-mod-tidy-only check-forbidigo-exclusions-only check-template-clock-only test-go verify-classical-manifest check-classical-epub coverage-python lint templ gen sqlc verify-study-frequency-tables vuln $(PREFLIGHT_OPT_IN)
	$(MISE_PATH) uv lock --project nlp --check
	git diff --exit-code

# Regenerate the committed sqlc query layer (gen/sqlc) from sqlc/queries and
# the current-state baseline/successor migrations. sqlc is pinned in
# mise.toml and installed from mise.lock; CI asserts `git diff --exit-code`
# after regeneration.
sqlc: go-tmp tools
	$(MISE_PATH) $(SQLC) generate

# Vet every committed query against a migrated PostgreSQL using the integration
# tests' database (Docker or MOUSEION_TEST_DATABASE_URL). The tests carry both
# the integration and sqlcvet build tags, so no other Go target builds them.
# The list check fails before running when either test is missing, because
# `go test -run` exits 0 when its pattern matches nothing.
sqlc-vet: go-tmp tools
	$(MISE_PATH) selector='^TestSQL(QueriesPassVet|VetRejectsBrokenQueries)$$'; \
	listed="$$(go test -list "$$selector" -tags='integration sqlcvet' ./internal/persistence)" || exit 1; \
	printf '%s\n' "$$listed" | grep -qx 'TestSQLQueriesPassVet' || { printf '%s\n' "sqlc-vet: TestSQLQueriesPassVet was not listed" >&2; exit 1; }; \
	printf '%s\n' "$$listed" | grep -qx 'TestSQLVetRejectsBrokenQueries' || { printf '%s\n' "sqlc-vet: TestSQLVetRejectsBrokenQueries was not listed" >&2; exit 1; }; \
	go test -count=1 -tags='integration sqlcvet' -run "$$selector" ./internal/persistence

# Regenerate the embedded Classical catalog manifest from overrides.jsonl,
# layers.json and the pinned upstream files. Set CLASSICAL_MANIFEST_UPSTREAM to
# the directory that holds the reviewed files (the real files never enter the
# repository).
CLASSICAL_MANIFEST_UPSTREAM ?=
classical-manifest: go-tmp
	go run ./cmd/classicalmanifest generate $(if $(CLASSICAL_MANIFEST_UPSTREAM),-upstream "$(CLASSICAL_MANIFEST_UPSTREAM)",) $(if $(CLASSICAL_MANIFEST_NOTES),-notes "$(CLASSICAL_MANIFEST_NOTES)",) $(if $(CLASSICAL_MANIFEST_LS_INDEX),-ls-index "$(CLASSICAL_MANIFEST_LS_INDEX)",)

# CI gate: reproduce the committed manifest byte-for-byte. Without an upstream
# directory it retains the committed byte pins and word counts; with one it
# re-verifies every pinned file.
verify-classical-manifest: go-tmp
	go run ./cmd/classicalmanifest verify $(if $(CLASSICAL_MANIFEST_UPSTREAM),-upstream "$(CLASSICAL_MANIFEST_UPSTREAM)" -require-upstream,)

# The Study frequency tables are generated from the pinned wordfreq release in a
# throwaway environment, never from nlp/uv.lock (ADR 0160 decision 7). The data
# is frozen, so a rerun needs no network after the first cached install.
STUDY_FREQUENCY_WORDFREQ := 3.1.1
STUDY_FREQUENCY_UV := $(UV) run --no-project --with wordfreq==$(STUDY_FREQUENCY_WORDFREQ)

study-frequency-tables: tools
	$(MISE_PATH) $(STUDY_FREQUENCY_UV) python tools/generate-study-frequency.py

# Fails when the committed tables differ from the generator's output for the
# pinned version. Run it after changing the script or its cutoff.
verify-study-frequency-tables: tools
	$(MISE_PATH) $(STUDY_FREQUENCY_UV) python tools/generate-study-frequency.py --check

# Construction release check (ADR 0123): fetches and verifies the pinned OGA
# files into a cache outside the repository, runs the ungated detectors over
# them and prints precision against the shipping bar. Manual, never CI: paste
# its output into the PR of any construction detector version bump.
CONSTRUCTION_CHECK_CACHE ?=
construction-release-check: go-tmp
	go run ./cmd/constructioncheck $(if $(CONSTRUCTION_CHECK_CACHE),-cache "$(CONSTRUCTION_CHECK_CACHE)",)

dictionary-index:
	test -n "$(DICTIONARY_DUMP_DATE)" || (printf '%s\n' 'DICTIONARY_DUMP_DATE is required (for example, 2026-09-14)' >&2; exit 1)
	test -z "$(strip $(KAIKKI_INPUT))" || test -z "$(filter 1 true yes,$(DICTIONARY_REFRESH))" || (printf '%s\n' 'DICTIONARY_REFRESH cannot be used with KAIKKI_INPUT' >&2; exit 1)
	test -x $(VENV_BIN)/python
	mkdir -p "$(dir $(DICTIONARY_OUTPUT))"
	test -w "$(dir $(DICTIONARY_OUTPUT))" && test -x "$(dir $(DICTIONARY_OUTPUT))" || (printf '%s\n' "dictionary output directory '$(dir $(DICTIONARY_OUTPUT))' is not writable." "If Docker created it as root, run: sudo chown \"$$(id -u):$$(id -g)\" '$(dir $(DICTIONARY_OUTPUT))'" >&2; exit 1)
	$(VENV_BIN)/python nlp/scripts/derive_dictionary_index.py $(DICTIONARY_SOURCE_ARGS) --output "$(DICTIONARY_OUTPUT)" --provider-version "$(DICTIONARY_VERSION)" --dump-date "$(DICTIONARY_DUMP_DATE)" --extraction-date "$(DICTIONARY_EXTRACTION_DATE)" --wiktextract-commit "$(DICTIONARY_WIKTEXTRACT_COMMIT)" $(DICTIONARY_LSJ_ARGS) $(DICTIONARY_LS_ARGS)

# go-tmp runs first: make expands every recipe line before running any of them,
# and the go tool plugin paths below need $(GOTMPDIR) to exist on a fresh checkout.
gen: go-tmp tools
	mkdir -p gen/go gen/python $(GOTMPDIR)
	test -x $(VENV_BIN)/python || $(MAKE) setup
	@$(VENV_BIN)/python -c 'import importlib.metadata, pathlib, re, sys, tomllib; deps = tomllib.loads(pathlib.Path("nlp/pyproject.toml").read_text(encoding="utf-8"))["dependency-groups"]["dev"]; pin = next(d.replace(" ", "") for d in deps if d.replace(" ", "").startswith("grpcio-tools==")); expected = pin.split("==", 1)[1]; installed = next((d.version for d in importlib.metadata.distributions() if re.sub(r"[-_.]+", "-", d.metadata["Name"] or "").lower() == "grpcio-tools"), "not installed"); sys.exit(f"grpcio-tools in $(VENV) is {installed}, but nlp/pyproject.toml pins {expected}; run '\''make setup'\''.") if installed != expected else None'
	# --pyi_out emits typed stubs next to the generated Python messages so a
	# static type checker understands the NLP request and response types.
	$(MISE_PATH) protoc -I proto --plugin=protoc-gen-go=$(PROTOC_GEN_GO) --go_out=gen/go --go_opt=paths=source_relative --plugin=protoc-gen-go-grpc=$(PROTOC_GEN_GO_GRPC) --go-grpc_out=gen/go --go-grpc_opt=paths=source_relative --python_out=gen/python --pyi_out=gen/python $(PROTO_FILE)
	$(VENV_BIN)/python -m grpc_tools.protoc -I proto --grpc_python_out=gen/python $(PROTO_FILE)
	touch gen/python/mouseion/__init__.py gen/python/mouseion/v1/__init__.py

browser-smoke: tools
	$(MISE_PATH) cd e2e && npm ci --ignore-scripts && npx playwright install chromium webkit && npx playwright test

# Documentation screenshots of My Books and Reading on an isolated stack (not
# part of browser-smoke or CI). See e2e/screenshot/run.mjs. `screenshot-my-books-clean`
# removes the screenshot project's containers and volumes.
# The Docker checks run before any Playwright install or download so a missing
# prerequisite fails fast.
SCREENSHOT_PREFLIGHT = docker info >/dev/null 2>&1 || { printf '%s\n' 'Docker is unavailable. Start the Docker daemon and make sure this user can run docker, then rerun.' >&2; exit 1; }; \
	docker compose version >/dev/null 2>&1 || { printf '%s\n' 'Docker Compose v2 is unavailable. Install the Docker Compose plugin (v2.24.4 or newer) and rerun.' >&2; exit 1; }

screenshot-my-books: tools
	$(MISE_PATH) $(SCREENSHOT_PREFLIGHT)
	$(MISE_PATH) cd e2e && npm ci --ignore-scripts && npx playwright install chromium && node screenshot/run.mjs

screenshot-my-books-clean: tools
	$(MISE_PATH) $(SCREENSHOT_PREFLIGHT)
	$(MISE_PATH) cd e2e && npm ci --ignore-scripts && node screenshot/run.mjs --clean

browser-smoke-webkit: tools
	$(MISE_PATH) cd e2e && npm ci --ignore-scripts && npx playwright install webkit && npx playwright test --project='webkit-*'

# Type-checks the Playwright specs, support code and configuration without
# launching a browser.
e2e-typecheck: tools
	$(MISE_PATH) cd e2e && npm ci --ignore-scripts && ./node_modules/.bin/tsc --noEmit

dev: go-tmp
	go run ./cmd/server

clean:
	rm -rf .pytest_cache .ruff_cache
