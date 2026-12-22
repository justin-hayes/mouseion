#!/usr/bin/env bash
# Behavior tests for the nightly wall-clock budget report body.
#
# Seam: tools/budget-report.sh (Go test JSONL -> issue body). The workflow
# .github/workflows/wall-clock-budget.yml pipes the body to gh; these tests
# pin the text it produces for a budget failure, an infrastructure failure,
# a pass, and the timing line each failure is matched to.
set -euo pipefail

cd "$(dirname "$0")/.."

REPORT=tools/budget-report.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failures=0

# expect <name> <substring> <body>
expect_contains() {
  local name=$1 want=$2 got=$3
  if [[ "$got" == *"$want"* ]]; then
    echo "ok   $name"
  else
    echo "FAIL $name: body does not contain [$want]"
    printf -- '--- body ---\n%s\n------------\n' "$got"
    failures=$((failures + 1))
  fi
}

# expect_before <name> <first> <second> <body>: first must appear before second.
expect_before() {
  local name=$1 first=$2 second=$3 got=$4 first_at second_at
  first_at=$(grep -bo -- "$first" <<<"$got" | head -1 | cut -d: -f1 || true)
  second_at=$(grep -bo -- "$second" <<<"$got" | head -1 | cut -d: -f1 || true)
  if [[ -n "$first_at" && -n "$second_at" && "$first_at" -lt "$second_at" ]]; then
    echo "ok   $name"
  else
    echo "FAIL $name: [$first] must appear before [$second]"
    printf -- '--- body ---\n%s\n------------\n' "$got"
    failures=$((failures + 1))
  fi
}

# refute <name> <substring> <body>
refute_contains() {
  local name=$1 unwanted=$2 got=$3
  if [[ "$got" != *"$unwanted"* ]]; then
    echo "ok   $name"
  else
    echo "FAIL $name: body contains [$unwanted]"
    printf -- '--- body ---\n%s\n------------\n' "$got"
    failures=$((failures + 1))
  fi
}

SHA=0123456789abcdef0123456789abcdef01234567
RUN=https://github.com/justin-hayes/mouseion/actions/runs/123

echo "== budget failure"
# The webapp helper logs the timing line on the parent test while the budget
# assertion fails in the child subtest, and one parent can carry several
# operations; the matching operation must be reported, not its neighbours.
cat >"$tmp/webapp.json" <<'EOF'
{"Action":"output","Package":"example/webapp","Test":"TestStudyPage","Output":"    study_scale_budget_test.go:65: the Study page run 1 of 5 took 1.5ms\n"}
{"Action":"output","Package":"example/webapp","Test":"TestStudyPage","Output":"    study_scale_budget_test.go:70: the Study page fastest run 500ms of 5, budget 300ms\n"}
{"Action":"output","Package":"example/webapp","Test":"TestStudyPage","Output":"    study_scale_budget_test.go:65: the Fluency page run 1 of 5 took 2ms\n"}
{"Action":"output","Package":"example/webapp","Test":"TestStudyPage","Output":"    study_scale_budget_test.go:70: the Fluency page fastest run 2ms of 5, budget 300ms\n"}
{"Action":"fail","Package":"example/webapp","Test":"TestStudyPage/the_Study_page_stays_within_the_deadline"}
{"Action":"fail","Package":"example/webapp","Test":"TestStudyPage"}
{"Action":"fail","Package":"example/webapp"}
EOF
body=$("$REPORT" failure "$tmp/webapp.json" "$SHA" "$RUN")
expect_contains "webapp failure names the commit" "$SHA" "$body"
expect_contains "webapp failure links the run" "$RUN" "$body"
expect_contains "webapp failure names the failing subtest" \
  'TestStudyPage/the_Study_page_stays_within_the_deadline' "$body"
expect_contains "webapp failure pairs the subtest with its operation" \
  'the Study page: fastest run 500ms, budget 300ms (exceeded)' "$body"
expect_contains "webapp failure is reported as a budget failure" 'Failing budget tests' "$body"
refute_contains "webapp failure does not report the passing sibling" \
  'the Fluency page' "$body"
# shellcheck disable=SC2016 # literal backticks are expected Markdown
refute_contains "webapp failure does not repeat the parent test" \
  '`TestStudyPage`' "$body"

echo "== subtest that logs its own verdict"
cat >"$tmp/persistence.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary/no_match","Output":"    concordance_scale_budget_test.go:66: no match run 1 of 5 took 13ms\n"}
{"Action":"output","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary/no_match","Output":"    concordance_scale_budget_test.go:75: no match fastest run 3s of 5, budget 2s\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary/no_match"}
{"Action":"fail","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary"}
EOF
body=$("$REPORT" failure "$tmp/persistence.json" "$SHA" "$RUN")
expect_contains "subtest verdict is paired with the failing subtest" \
  'no match: fastest run 3s, budget 2s (exceeded)' "$body"
# shellcheck disable=SC2016 # literal backticks are expected Markdown
refute_contains "subtest failure does not list the parent" \
  '`TestConcordanceLookupStaysInteractiveOnALargeLibrary`' "$body"

echo "== median verdict"
cat >"$tmp/median.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestVocabularyStaysInteractiveOnALargeLibrary","Output":"    vocabulary_browse_budget_test.go:163: all-Books vocabulary list median run 3s of 3, budget 2s\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestVocabularyStaysInteractiveOnALargeLibrary"}
EOF
body=$("$REPORT" failure "$tmp/median.json" "$SHA" "$RUN")
expect_contains "a median budget miss is reported as a budget failure" 'Failing budget tests' "$body"
expect_contains "a median budget miss names the operation and median verdict" \
  'all-Books vocabulary list: median run 3s, budget 2s (exceeded)' "$body"
refute_contains "a median budget miss is not called an infrastructure failure" \
  'infrastructure failure, not a budget failure' "$body"

cat >"$tmp/median-within.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestVocabularyStaysInteractiveOnALargeLibrary","Output":"    vocabulary_browse_budget_test.go:163: all-Books vocabulary list median run 1s of 3, budget 2s\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestVocabularyStaysInteractiveOnALargeLibrary"}
EOF
body=$("$REPORT" failure "$tmp/median-within.json" "$SHA" "$RUN")
expect_contains "a within-budget median failure reports its timing verdict" \
  'all-Books vocabulary list: median run 1s, budget 2s, within budget; not a budget failure' "$body"
refute_contains "a within-budget median failure is not called a budget failure" \
  'Failing budget tests' "$body"

echo "== failing test without a timing line"
cat >"$tmp/untimed.json" <<'EOF'
{"Action":"fail","Package":"example/webapp","Test":"TestSetup/prepares_the_library"}
{"Action":"fail","Package":"example/webapp","Test":"TestSetup"}
EOF
body=$("$REPORT" failure "$tmp/untimed.json" "$SHA" "$RUN")
expect_contains "untimed failure still names the test" 'TestSetup/prepares_the_library' "$body"
expect_contains "untimed failure says it failed before reporting" 'failed before reporting a timing line' "$body"
expect_contains "untimed failure is called an infrastructure failure" 'infrastructure failure, not a budget failure' "$body"
expect_contains "untimed failure is labelled not a budget failure" 'not budget failures' "$body"
refute_contains "untimed failure does not report a budget failure" 'Failing budget tests' "$body"

echo "== container failure without a verdict"
# testutil.Postgres starts the database inside each test, so a container that
# will not start fails a test with no timing line at all.
cat >"$tmp/container.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary/no_match","Output":"    postgres_integration.go:108: get PostgreSQL container connection string: cannot start container\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary/no_match"}
{"Action":"fail","Package":"example/persistence","Test":"TestConcordanceLookupStaysInteractiveOnALargeLibrary"}
{"Action":"fail","Package":"example/persistence"}
EOF
body=$("$REPORT" failure "$tmp/container.json" "$SHA" "$RUN")
expect_contains "a container failure says the budget tests never reported" \
  'before the budget tests reported' "$body"
expect_contains "a container failure is not called a budget failure" \
  'not a budget failure' "$body"
expect_contains "a container failure names the test that failed to start" \
  'TestConcordanceLookupStaysInteractiveOnALargeLibrary/no_match' "$body"
refute_contains "a container failure does not list a budget failure" \
  'Failing budget tests' "$body"

echo "== a failure outside the budget assertion"
cat >"$tmp/within.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestFast","Output":"    fast_test.go:10: the lookup fastest run 10ms of 5, budget 300ms\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestFast"}
EOF
body=$("$REPORT" failure "$tmp/within.json" "$SHA" "$RUN")
expect_contains "a within-budget failure is not called a budget failure" \
  'reason other than a budget assertion' "$body"
expect_contains "a within-budget failure names its verdict" \
  'within budget; not a budget failure' "$body"
refute_contains "a within-budget failure does not list a budget failure" \
  'Failing budget tests' "$body"

echo "== one parent test that logs several operations"
cat >"$tmp/multi.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks","Output":"    reading_test.go:111: StudyReadingSignals fastest run 12ms of 5, budget 20ms\n"}
{"Action":"output","Package":"example/persistence","Test":"TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks","Output":"    reading_test.go:135: StudyTierBook fastest run 30ms of 5, budget 20ms\n"}
{"Action":"output","Package":"example/persistence","Test":"TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks","Output":"    reading_test.go:151: OrderStudyStream fastest run 1.2s of 5, budget 1s\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks"}
EOF
body=$("$REPORT" failure "$tmp/multi.json" "$SHA" "$RUN")
expect_contains "a multi-operation test is reported as a budget failure" 'Failing budget tests' "$body"
expect_contains "a multi-operation test lists the operation within budget" \
  'StudyReadingSignals: fastest run 12ms, budget 20ms;' "$body"
expect_contains "a multi-operation test marks the operation that missed" \
  'StudyTierBook: fastest run 30ms, budget 20ms (exceeded)' "$body"
expect_contains "a multi-operation test marks a seconds-budget miss" \
  'OrderStudyStream: fastest run 1.2s, budget 1s (exceeded)' "$body"

echo "== infrastructure failure"
cat >"$tmp/build.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Output":"# example/persistence\n"}
{"Action":"fail","Package":"example/persistence","FailedBuild":"Build failed"}
{"Action":"fail","Package":"example/webapp","FailedBuild":"Build failed"}
EOF
body=$("$REPORT" failure "$tmp/build.json" "$SHA" "$RUN")
expect_contains "build failure says the budget tests never reported" 'before the budget tests reported' "$body"
expect_contains "build failure names the failing package" 'example/persistence' "$body"
expect_contains "build failure still links the run" "$RUN" "$body"

: >"$tmp/empty.json"
body=$("$REPORT" failure "$tmp/empty.json" "$SHA" "$RUN")
expect_contains "an empty JSON log says the tests never reported" 'before the budget tests reported' "$body"

body=$("$REPORT" failure "$tmp/does-not-exist.json" "$SHA" "$RUN")
expect_contains "a missing JSON log says the tests never reported" 'before the budget tests reported' "$body"

echo "== mixed run: budget failure, unrelated failure, and a build failure"
cat >"$tmp/mixed.json" <<'EOF'
{"Action":"output","Package":"example/persistence","Test":"TestSlow/stays_within_the_deadline","Output":"    slow_test.go:12: the query fastest run 4s of 5, budget 2s\n"}
{"Action":"fail","Package":"example/persistence","Test":"TestSlow/stays_within_the_deadline"}
{"Action":"fail","Package":"example/persistence","Test":"TestBroken/prepares_the_library"}
{"Action":"fail","Package":"example/webapp","FailedBuild":"Build failed"}
EOF
body=$("$REPORT" failure "$tmp/mixed.json" "$SHA" "$RUN")
expect_contains "a mixed run lists the budget failure" 'TestSlow/stays_within_the_deadline' "$body"
expect_contains "a mixed run pairs it with its exceeded verdict" \
  'the query: fastest run 4s, budget 2s (exceeded)' "$body"
expect_contains "a mixed run labels the unrelated failure as not a budget failure" \
  'Failures outside a budget assertion (not budget failures)' "$body"
expect_contains "a mixed run names the test without a verdict" 'TestBroken/prepares_the_library' "$body"
expect_contains "a mixed run says that test reported no timing" 'failed before reporting a timing line' "$body"
expect_before "a mixed run lists budget failures before the other failures" \
  'Failing budget tests' 'Failures outside a budget assertion' "$body"
expect_contains "a mixed run also names the package that did not build" 'failed to build or start' "$body"
# shellcheck disable=SC2016 # literal backticks are expected Markdown
expect_contains "a mixed run names the broken package" '`example/webapp`' "$body"

printf 'not json\n{"Action":"fail","Test":"TestX"}\n' >"$tmp/junk.json"
body=$("$REPORT" failure "$tmp/junk.json" "$SHA" "$RUN")
expect_contains "a junk line does not hide a real failure" 'TestX' "$body"

echo "== setup failure"
# checkout, setup-go, or the skip check failed, so the budget step never ran.
body=$("$REPORT" infrastructure "$SHA" "$RUN")
expect_contains "a setup failure names the commit" "$SHA" "$body"
expect_contains "a setup failure links the run" "$RUN" "$body"
expect_contains "a setup failure says the budget tests did not run" 'did not run' "$body"
expect_contains "a setup failure is called an infrastructure failure" \
  'infrastructure failure, not a budget failure' "$body"
refute_contains "a setup failure does not report a passed run" 'passed' "$body"

echo "== recovery"
body=$("$REPORT" success "$SHA" "$RUN")
expect_contains "recovery names the commit" "$SHA" "$body"
expect_contains "recovery links the run" "$RUN" "$body"
expect_contains "recovery says the run passed" 'passed' "$body"

if [[ "$failures" -ne 0 ]]; then
  echo "$failures check(s) failed"
  exit 1
fi
echo "all budget report checks passed"
