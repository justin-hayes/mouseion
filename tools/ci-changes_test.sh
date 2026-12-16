#!/usr/bin/env bash
# Behavior tests for the CI change classifier and the Browser smoke gate.
#
# Seams: tools/ci-changes.sh (changed paths on stdin -> GitHub outputs) and
# tools/ci-gate.sh (job results -> exit status). The expected job selection for
# each representative change class is documented in doc/development.md.
set -euo pipefail

cd "$(dirname "$0")/.."

CLASSIFIER=tools/ci-changes.sh
GATE=tools/ci-gate.sh
ALL="browser build frontend generated go lua python"
failures=0

# normalize prints the words of its argument sorted and space-separated, so
# expectations can be written in any order.
normalize() {
  printf '%s\n' "$1" | tr ' ' '\n' | sed '/^$/d' | sort | tr '\n' ' ' | sed 's/ $//'
}

# expect <name> <expected true outputs> <changed paths...>
expect() {
  local name=$1 want got
  want=$(normalize "$2")
  shift 2
  got=$(printf '%s\n' "$@" | "$CLASSIFIER" 2>/dev/null | grep '=true$' | sed 's/=true$//' || true)
  got=$(normalize "$got")
  if [[ "$got" == "$want" ]]; then
    echo "ok   $name"
  else
    echo "FAIL $name: want [$want] got [$got]"
    failures=$((failures + 1))
  fi
}

# gate <name> <pass|fail> <changes result> <browser required> <shards result>
gate() {
  local name=$1 want=$2 got
  shift 2
  if "$GATE" "$@" >/dev/null 2>&1; then got=pass; else got=fail; fi
  if [[ "$got" == "$want" ]]; then
    echo "ok   $name"
  else
    echo "FAIL $name: want $want got $got"
    failures=$((failures + 1))
  fi
}

echo "== classification"
expect "docs-only change runs no check" "" \
  doc/features/reading-workflow.md README.md
expect "nlp-only change runs python only" "build python" \
  nlp/src/mouseion_nlp/server.py nlp/tests/test_server.py
expect "calibre plugin tests run python only" "build python" \
  calibre-plugin/tests/test_connection.py calibre-plugin/pyproject.toml
expect "calibre plugin source is embedded, so it runs python, Go, and browser" "build python go browser" \
  calibre-plugin/mouseion_push/connection.py calibre-plugin/embed.go
expect "calibre plugin contract fixtures run python and Go" "build python go" \
  calibre-plugin/contract/added.json
expect "calibre plugin Go test runs Go only" "build go" \
  calibre-plugin/embed_test.go
expect "koreader plugin specs run lua only" "lua" \
  koreader/spec/client_spec.lua koreader/.busted koreader/.luacheckrc
expect "koreader plugin source is embedded, so it runs lua, Go, and browser" "build lua go browser" \
  koreader/mouseion.koplugin/main.lua koreader/embed.go
expect "koreader plugin contract fixtures run lua and Go" "build lua go" \
  koreader/contract/lookup.json
expect "koreader plugin Go test runs Go only" "build go" \
  koreader/embed_test.go
expect "screenshot-only change runs no check" "" \
  e2e/screenshot/run.mjs e2e/screenshot/manifest.json e2e/screenshot/known-vocabulary.ts
expect "screenshot compose manifest runs browser" "browser" \
  e2e/screenshot/compose.screenshot.yaml
expect "shared npm dependency runs browser" "browser" \
  e2e/package-lock.json
expect "shared Playwright config runs browser" "browser" \
  e2e/playwright.config.ts
expect "TypeScript config runs browser" "browser" \
  e2e/tsconfig.json
expect "browser test runs browser" "browser" \
  e2e/tests/smoke.spec.ts
expect "browser support code runs browser" "browser" \
  e2e/support/test.ts
expect "frontend template runs browser, Go, frontend, and generated checks" "browser build frontend generated go" \
  internal/webapp/layout.templ
expect "generated templ output runs generated, Go, and browser checks" "browser build generated go" \
  internal/webapp/layout_templ.go
expect "frontend stylesheet source runs frontend checks only" "build frontend" \
  internal/webapp/styles/app.css
expect "embedded static asset runs browser, Go, and frontend checks" "browser build frontend go" \
  internal/webapp/static/my-books.js
expect "JavaScript lint configuration runs frontend checks only" "build frontend" \
  biome.jsonc
expect "fixture server source runs browser and Go" "browser build go" \
  cmd/fixtureserver/main.go
expect "shared Go package used by fixture server runs browser and Go" "browser build go" \
  internal/domain/books.go
expect "embedded German policy runs browser, Go, and python" "browser build go python" \
  internal/canonicalization/german_post1996.json
expect "embedded French policy runs browser, Go, and python" "browser build go python" \
  internal/canonicalization/french_spelling_variants.json
expect "embedded Greek doublet table runs browser, Go, and python" "browser build go python" \
  internal/canonicalization/greek_doublets.json
expect "embedded Study frequency data runs browser, Go, and regeneration" "browser build generated go" \
  internal/domain/studyfrequency/de.txt
expect "the Study frequency notice runs browser, Go, and regeneration" "browser build generated go" \
  internal/domain/studyfrequency/NOTICE.txt
expect "Go-only test runs Go only" "build go" \
  internal/domain/books_test.go
expect "Go-only testdata runs Go only" "build go" \
  internal/epub/testdata/OEBPS/content.opf
expect "test helper runs Go only" "build go" \
  internal/testutil/postgres.go
expect "server command runs Go only" "build go" \
  cmd/server/main.go
expect "Go lint configuration runs Go only" "build go" \
  .golangci.yml
expect "NLP expectation read by Go tests runs Go and python" "build go python" \
  nlp/tests/testdata/italian_stanza_expected.json
expect "French NLP expectation read by Go tests runs Go and python" "build go python" \
  nlp/tests/testdata/french_stanza_expected.json
expect "NLP data read by Go canonicalization tests runs Go and python" "build go python" \
  nlp/testdata/german_normalization_parity.jsonl
expect "migration runs generated, Go, and browser checks" "browser build generated go" \
  migrations/000002_example.up.sql
expect "stylesheet class source runs frontend, Go, and browser checks" "browser build frontend go" \
  internal/webapp/components.go
expect "protobuf source runs generated, Go, and python checks" "build generated go python" \
  proto/mouseion/v1/normalized_corpus.proto
expect "sqlc query runs generated and Go checks" "build generated go" \
  sqlc/queries/books.sql
expect "generated Go output runs generated, Go, and browser checks" "browser build generated go" \
  gen/go/mouseion/v1/normalized_corpus.pb.go
expect "generated Python output runs generated and python checks" "build generated python" \
  gen/python/mouseion/v1/normalized_corpus_pb2.py
expect "Python dependency lock runs generated and python checks" "build generated python" \
  nlp/uv.lock
expect "Python dependency declaration runs generated and python checks" "build generated python" \
  nlp/pyproject.toml
expect "mise tool pins run every check" "$ALL" \
  mise.toml
expect "mise lockfile runs every check" "$ALL" \
  mise.lock
expect "build tooling runs every check, but neither gated job check" "$ALL" \
  Makefile
expect "renovate config runs every check" "$ALL" \
  renovate.json5
expect "tools change runs every check and the tools tests" "$ALL tools" \
  tools/ci-changes.sh
expect "a tools test change runs every check and the tools tests" "$ALL tools" \
  tools/budget-report_test.sh
expect "workflow change runs every check and the workflow lint" "$ALL workflows" \
  .github/workflows/ci.yml
expect "unclassified path runs every check" "$ALL" \
  Dockerfile
expect "docs mixed with fixture source still runs browser and Go" "browser build go" \
  doc/features/reading-workflow.md cmd/fixtureserver/main.go
expect "empty change set runs no check" "" \
  ""

echo "== manual dispatch"
dispatch=$("$CLASSIFIER" --all 2>/dev/null | grep '=true$' | sed 's/=true$//' || true)
if [[ "$(normalize "$dispatch")" == "$(normalize "$ALL tools workflows")" ]]; then
  echo "ok   manual dispatch runs every check"
else
  echo "FAIL manual dispatch runs every check: got [$dispatch]"
  failures=$((failures + 1))
fi

echo "== workflow wiring"
workflow=.github/workflows/ci.yml
classes="build go python lua generated frontend browser"

for class in $classes; do
  if grep -q "^      $class: \${{ steps.classify.outputs.$class }}\$" "$workflow"; then
    echo "ok   changes job exposes $class"
  else
    echo "FAIL changes job does not expose $class"
    failures=$((failures + 1))
  fi
done

while IFS= read -r referenced; do
  case " $classes " in
    *" $referenced "*) ;;
    *)
      echo "FAIL workflow reads change output '$referenced', which the changes job does not expose"
      failures=$((failures + 1))
      ;;
  esac
done < <(grep -o 'needs\.changes\.outputs\.[a-z]*' "$workflow" | sed 's/.*\.//' | sort -u)

# The changes job gates its own checks on the classification it just computed.
changes_job=$(awk '
  $0 == "  changes:" { inside = 1; next }
  inside && /^  [a-z-]+:/ { exit }
  inside { print }
' "$workflow")

# step_in <job text> <step name>: prints one step of the job.
step_in() {
  printf '%s\n' "$1" | awk -v name="- name: $2" '
    index($0, name) { inside = 1 }
    inside && /^      - name:/ && !index($0, name) { exit }
    inside { print }
  '
}

# The classifier is the gate every other job reads, so its own test runs on
# every pull request. On a tools change make check-tools runs it once instead,
# so the two steps never run it twice in one job.
classifier_step=$(step_in "$changes_job" "Test change classification")
if [[ $classifier_step == *"run: tools/ci-changes_test.sh"* && \
  $classifier_step == *"steps.classify.outputs.tools != 'true'"* && \
  $classifier_step == *"CI_WORKFLOW_CHANGED"* ]]; then
  echo "ok   changes job tests the classifier on every pull request"
else
  echo "FAIL changes job does not test the classifier on every pull request"
  failures=$((failures + 1))
fi

# One target globs every tools/*_test.sh, so a new test file runs with no
# workflow edit. Only a tools change runs it: an unrelated pull request does
# not pay for the tool suite.
tools_step=$(step_in "$changes_job" "Test tools")
if [[ $tools_step == *"run: make check-tools"* && \
  $tools_step == *"steps.classify.outputs.tools == 'true'"* ]]; then
  echo "ok   changes job runs make check-tools on tools changes"
else
  echo "FAIL changes job does not run make check-tools on tools changes"
  failures=$((failures + 1))
fi

# actionlint needs the go.mod-pinned tool, so Go is set up only for a workflow
# change, together with the lint step.
lint_step=$(step_in "$changes_job" "Lint workflows")
go_setup_step=$(step_in "$changes_job" "Set up Go")
if [[ $lint_step == *"run: make actionlint"* && \
  $lint_step == *"steps.classify.outputs.workflows == 'true'"* && \
  $go_setup_step == *"actions/setup-go@"* && \
  $go_setup_step == *"steps.classify.outputs.workflows == 'true'"* ]]; then
  echo "ok   changes job lints workflows, with Go, on workflow changes"
else
  echo "FAIL changes job does not lint workflows, with Go, on workflow changes"
  failures=$((failures + 1))
fi

# A test make check-tools runs must not also run as its own step.
if grep -q "run: tools/budget-report_test.sh" "$workflow"; then
  echo "FAIL changes job still runs tools/budget-report_test.sh directly, so it runs twice"
  failures=$((failures + 1))
fi

if grep -A5 '^check-tools:' Makefile | grep 'tools/\*_test.sh' >/dev/null; then
  echo "ok   make check-tools discovers tools/*_test.sh"
else
  echo "FAIL make check-tools does not glob tools/*_test.sh"
  failures=$((failures + 1))
fi

# The migration guard compares committed history with the merge base, so it
# runs in the changes job, which alone has the full history. Migrations change
# the Go class, so it is gated on that classification.
guard_step=$(awk '
  /name: Check shipped migrations are immutable/ { inside = 1 }
  inside { print }
  inside && /run: / { exit }
' "$workflow")
if [[ $guard_step == *"steps.classify.outputs.go == 'true'"* ]] &&
  [[ $guard_step == *"run: tools/migration-guard.sh \"\$BASE_SHA\""* ]]; then
  echo "ok   changes job runs the migration guard against the base commit for Go changes"
else
  echo "FAIL changes job does not run the migration guard against the base commit for Go changes"
  failures=$((failures + 1))
fi

# The ci job shellchecks every tools script; build tooling classifies as build,
# so a change to a gate script cannot merge unchecked.
shellcheck_step=$(awk '
  /^      - name: Shellcheck tools$/ { inside = 1 }
  inside && /^      - name:/ && !/Shellcheck tools/ { exit }
  inside { print }
' "$workflow")
if [[ $shellcheck_step == *"run: make check-shellcheck"* ]] && \
  [[ $shellcheck_step == *"if: needs.changes.outputs.build == 'true'"* ]]; then
  echo "ok   ci job runs make check-shellcheck on build changes"
else
  echo "FAIL ci job does not run make check-shellcheck on build changes"
  failures=$((failures + 1))
fi

# templ generate never reformats the source, so the ci job must run the
# formatter check on the generated change class, beside the generation step.
templ_fmt_step=$(awk '
  /^      - name: Check templ formatting$/ { inside = 1 }
  inside && /^      - name:/ && !/Check templ formatting/ { exit }
  inside { print }
' "$workflow")
if [[ $templ_fmt_step == *"needs.changes.outputs.generated == 'true'"* && $templ_fmt_step == *'run: make check-templ-fmt'* ]]; then
  echo "ok   ci checks templ formatting on generated changes"
else
  echo "FAIL ci does not check templ formatting on generated changes"
  failures=$((failures + 1))
fi

# job_if prints the job-level if: line of one job.
job_if() {
  awk -v job="$1" '
    $0 == "  " job ":" { inside = 1; next }
    inside && /^  [a-z-]+:/ { exit }
    inside && /^    if:/ { print; exit }
  ' "$workflow"
}

# gated <job> <class> <guarded: yes|no>: the job runs for its class; a guarded
# job also runs, and fails at its guard step, when change detection failed.
gated() {
  local job=$1 class=$2 line
  line=$(job_if "$job")
  if [[ $line != *"needs.changes.outputs.$class == 'true'"* ]]; then
    echo "FAIL $job is not gated on $class"
    failures=$((failures + 1))
  elif [[ "$3" == yes ]] && [[ $line != *"!cancelled()"* || $line != *"needs.changes.result != 'success'"* ]]; then
    echo "FAIL $job does not run and fail when change detection failed"
    failures=$((failures + 1))
  else
    echo "ok   $job is gated on $class"
  fi
}

gated ci build yes
gated golangci go yes
gated koreader-plugin lua yes
gated integration go yes
gated govulncheck go yes
gated browser-fixture browser yes
gated browser-smoke-shard browser no
gated renovate-config build yes
gated renovate-config browser yes
gated renovate-extract build yes
gated renovate-extract browser yes

guards=$(grep -c 'Fail when change detection failed' "$workflow" || true)
if [[ "$guards" -eq 8 ]]; then
  echo "ok   eight guarded jobs fail when change detection failed"
else
  echo "FAIL expected 8 change-detection guard steps, found $guards"
  failures=$((failures + 1))
fi

# step_if prints the condition of the workflow step that runs a command.
step_if() {
  awk -v run="$1" '
    /^      - name:/ { if (found) exit; found = 0; line = "" }
    /^        if: / { line = substr($0, 13) }
    $0 == "        run: " run { found = 1 }
    found { print line; exit }
  ' "$workflow"
}

# go.mod and go.sum change only on purpose: the Go job runs the tidy gate.
if [[ "$(step_if 'make check-go-mod-tidy')" == "needs.changes.outputs.go == 'true'" ]]; then
  echo "ok   Go job checks go.mod and go.sum are tidy on Go changes"
else
  echo "FAIL Go job does not run make check-go-mod-tidy on Go changes"
  failures=$((failures + 1))
fi

# The Commit authors job validates the pull request title, which becomes the
# squash commit message on main. It needs a checkout to reach tools/.
authors_job=$(awk '
  $0 == "  commit-authors:" { inside = 1; next }
  inside && /^  [a-z-]+:/ { exit }
  inside { print }
' "$workflow")
if [[ $authors_job == *'actions/checkout@'* && $authors_job == *'tools/pr-title.sh'* && $authors_job == *'github.event.pull_request.title'* ]]; then
  echo "ok   Commit authors checks the pull request title"
else
  echo "FAIL Commit authors does not check the pull request title"
  failures=$((failures + 1))
fi

# The CODEOWNERS coverage guard runs on every pull request, like the ADR
# check, so documentation-only ones included get the verdict. It must be a step
# of the changes job itself, and it uses the script-only target because
# make check-tools already ran the script's test on a tools change.
if [[ $changes_job == *"run: make check-codeowners-only"* && \
  $changes_job != *"run: make check-codeowners"$'\n'* ]]; then
  echo "ok   changes job runs the CODEOWNERS coverage guard once"
else
  echo "FAIL changes job does not run the CODEOWNERS coverage guard once"
  failures=$((failures + 1))
fi

if [[ $changes_job == *"run: make check-adr-only"* ]]; then
  echo "ok   changes job checks the ADR files without rerunning their test"
else
  echo "FAIL changes job does not check the ADR files"
  failures=$((failures + 1))
fi

# Assert that actionlint accepts ci.yml. A local run uses an installed actionlint
# or resolves it through go.mod. CI sets up Go only for a workflow change; on
# other pull requests CI_WORKFLOW_CHANGED is false, so this does not download
# actionlint's module and toolchain, and `make check-tools` runs the test too.
actionlint_cmd=()
if command -v actionlint >/dev/null 2>&1; then
  actionlint_cmd=(actionlint)
elif [[ ${CI_WORKFLOW_CHANGED:-true} != false ]] &&
  command -v go >/dev/null 2>&1 && go tool actionlint -version >/dev/null 2>&1; then
  actionlint_cmd=(go tool actionlint)
fi
if ((${#actionlint_cmd[@]} > 0)); then
  if "${actionlint_cmd[@]}" -shellcheck= "$workflow"; then
    echo "ok   actionlint accepts $workflow"
  else
    echo "FAIL actionlint rejects $workflow"
    failures=$((failures + 1))
  fi
else
  echo "skip actionlint not installed (run make actionlint)"
fi

echo "== browser smoke gate"
gate "shards pass when browser changed" pass success true success
gate "shard failure fails the gate" fail success true failure
gate "shard cancellation fails the gate" fail success true cancelled
gate "skipped shards fail when browser changed" fail success true skipped
gate "skipped shards pass when browser unchanged" pass success false skipped
gate "shards that ran fail when browser unchanged" fail success false success
gate "failed change detection fails the gate" fail failure true failure
gate "failed change detection fails even when shards skipped" fail failure false skipped
gate "cancelled change detection fails the gate" fail cancelled false skipped

if [[ "$failures" -ne 0 ]]; then
  echo "$failures check(s) failed"
  exit 1
fi
echo "all CI change checks passed"
