#!/usr/bin/env bash
# Behavior tests for tools/mutation-new.sh.
#
# Seam: the script's command line. Each case runs a copy of the script in a
# scratch directory under .tmp against a fake Gremlins, which records its
# arguments, writes a canned report where -o says, and exits with a chosen code.
# The checks are the arguments passed, the output and the exit status. The real
# Gremlins never runs.
set -euo pipefail

cd "$(dirname "$0")/.."

mkdir -p .tmp
scratch=$(mktemp -d "$PWD/.tmp/mutation-new-test.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
failures=0

mkdir -p "$scratch/repo/tools"
cp tools/mutation-new.sh "$scratch/repo/tools/"

fake=$scratch/gremlins
cat >"$fake" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" >"$FAKE_DIR/args"
printf '%s\n' "${GOTMPDIR-}" >"$FAKE_DIR/gotmpdir"
out=
while (($#)); do
  if [[ $1 == -o ]]; then out=$2; fi
  shift
done
if [[ -n ${FAKE_REPORT-} ]]; then printf '%s\n' "$FAKE_REPORT" >"$out"; fi
exit "${FAKE_EXIT:-0}"
EOF
chmod +x "$fake"

# report <tested> [mutation-json...] prints a Gremlins report.
report() {
  local tested=$1 mutations
  shift
  mutations=$(
    IFS=,
    echo "$*"
  )
  jq -cn --argjson tested "$tested" --argjson mutations "[$mutations]" '{
    go_module: "example.com/m",
    mutants_killed: ([$mutations[] | select(.status == "KILLED")] | length),
    mutants_lived: ([$mutations[] | select(.status == "LIVED")] | length),
    mutants_not_covered: ([$mutations[] | select(.status == "NOT COVERED")] | length),
    mutants_timed_out: ([$mutations[] | select(.status == "TIMED OUT")] | length),
    verdict: {tested: $tested},
    files: [{file_name: "internal/a/a.go", mutations: $mutations}]
  }'
}

killed='{"id":"a.go:f:KILLED#1","type":"ARITHMETIC_BASE","status":"KILLED","line":3,"original":"x + 1","mutated":"x - 1","killed_by":["example.com/m/internal/a.TestKill"]}'
lived='{"id":"a.go:f:LIVED#1","type":"CONDITIONALS_BOUNDARY","status":"LIVED","line":7,"original":"a > b","mutated":"a >= b","tests_run":["example.com/m/internal/a.TestOne","example.com/m/internal/a.TestTwo"]}'
uncovered='{"id":"a.go:g:NC#1","type":"INVERT_LOGICAL","status":"NOT COVERED","line":12}'
timedout='{"id":"a.go:g:TO#1","type":"INCREMENT_DECREMENT","status":"TIMED OUT","line":15}'

# run [VAR=value...] runs the script copy and sets out, status, args, gotmpdir.
# shellcheck disable=SC2034 # gotmpdir is read by the eval'd check snippets
run() {
  rm -f "$scratch/args" "$scratch/gotmpdir"
  status=0
  out=$(cd "$scratch/repo" && env -u MUTANT -u MUTATION_BASE \
    FAKE_DIR="$scratch" MUTATION_GREMLINS="$fake" XDG_CACHE_HOME="$scratch/cache" \
    "$@" tools/mutation-new.sh 2>&1) || status=$?
  args=$(cat "$scratch/args" 2>/dev/null || true)
  gotmpdir=$(cat "$scratch/gotmpdir" 2>/dev/null || true)
}

# check <name> <condition>
check() {
  if eval "$2"; then
    echo "ok   $1"
  else
    echo "FAIL $1"
    printf '  exit=%s args=%s\n%s\n' "$status" "$args" "$out"
    failures=$((failures + 1))
  fi
}

# The check snippets are eval'd, so their variables expand then.
# shellcheck disable=SC2016
{
  echo "== arguments"

  run FAKE_REPORT="$(report 1 "$killed")"
  check "the default base is origin/main" \
    '[[ "$args" == "unleash --silent --diff origin/main -o "*"/.tmp/mutation/report.json --test-map-dir "*"/.tmp/mutation" ]]'
  check "GOTMPDIR is outside the module, and removed afterwards" \
    '[[ "$gotmpdir" == "$scratch/cache/mouseion/"* && ! -e "$gotmpdir" ]]'

  run FAKE_REPORT="$(report 1 "$killed")" MUTATION_BASE=integration
  check "MUTATION_BASE overrides the base" '[[ "$args" == "unleash --silent --diff integration -o "* ]]'

  run FAKE_REPORT="$(report 2 "$killed" "$killed")" MUTANT='a.go:f:KILLED#1,a.go:f:KILLED#2'
  check "MUTANT reruns those mutants, without --diff or --schemata" \
    '[[ "$args" == "unleash --silent --mutant a.go:f:KILLED#1,a.go:f:KILLED#2 --schemata=false -o "*"/.tmp/mutation/mutant.json --test-map-dir "* && "$args" != *--diff* ]]'

  echo "== survivor listing"

  run FAKE_REPORT="$(report 3 "$killed" "$lived" "$uncovered" "$timedout")"
  check "a run with survivors exits 0" '((status == 0))'
  check "the counts come first" \
    '[[ "$out" == "Tested 3, killed 1, survived 1, not covered 1, in "*"s."* ]]'
  check "each survivor has its ID, place, type and the tests that reached it" \
    '[[ "$out" == *"LIVED a.go:f:LIVED#1 internal/a/a.go:7 CONDITIONALS_BOUNDARY tests: internal/a.TestOne, internal/a.TestTwo"* ]]'
  check "not covered mutants are listed after the survivors" \
    '[[ "$out" == *"LIVED a.go:f:LIVED#1"*"NOT COVERED a.go:g:NC#1 internal/a/a.go:12 INVERT_LOGICAL"* ]]'
  check "a mutant with another verdict is listed too" \
    '[[ "$out" == *"TIMED OUT a.go:g:TO#1 internal/a/a.go:15 INCREMENT_DECREMENT"* ]]'
  check "killed mutants are not listed" '[[ "$out" != *KILLED#1* ]]'

  run FAKE_REPORT="$(report 1 '{"id":"a.go:f:ALL#1","type":"CONDITIONALS_BOUNDARY","status":"LIVED","line":9}')"
  check "a survivor with no test list ran the whole package" \
    '[[ "$out" == *"LIVED a.go:f:ALL#1 internal/a/a.go:9 CONDITIONALS_BOUNDARY tests: the whole package"* ]]'

  echo "== exit status"

  run FAKE_REPORT="$(report 0)"
  check "no mutant tested: exit 0, and says so" '((status == 0)) && [[ "$out" == *"nothing was tested"* ]]'

  run FAKE_REPORT="$(report 0 "$uncovered")"
  check "only uncovered mutants: says so and lists them" \
    '((status == 0)) && [[ "$out" == *"nothing was tested"*"NOT COVERED a.go:g:NC#1"* ]]'

  run FAKE_EXIT=20
  check "Gremlins exit 20: exit 0, and says nothing was tested" \
    '((status == 0)) && [[ "$out" == *"nothing was tested"* ]]'

  run FAKE_REPORT="$(report 1 "$lived")" MUTANT='a.go:f:LIVED#1' FAKE_EXIT=13
  check "a surviving MUTANT keeps Gremlins' code" '((status == 13))'
  check "a rerun shows status, original and mutated" \
    '[[ "$out" == *"LIVED a.go:f:LIVED#1 internal/a/a.go:7"*"original: a > b"*"mutated:  a >= b"* ]]'

  run FAKE_REPORT="$(report 1 "$killed")" MUTANT='a.go:f:KILLED#1'
  check "a killed MUTANT exits 0 and names the killing test" \
    '((status == 0)) && [[ "$out" == *"KILLED a.go:f:KILLED#1"*"original: x + 1"*"mutated:  x - 1"*"killed by: internal/a.TestKill"* ]]'

  run FAKE_EXIT=1 MUTANT=nope
  check "an unknown MUTANT keeps Gremlins' code" '((status == 1))'

  run FAKE_EXIT=1
  check "Gremlins could not run: its code" '((status == 1)) && [[ "$out" != *"nothing was tested"* ]]'

  run FAKE_REPORT="$(report 0 "$timedout")" FAKE_EXIT=19
  check "no mutant judged: Gremlins' code" '((status == 19))'

  run
  check "no report: exit 1" '((status == 1)) && [[ "$out" == *"no report"* ]]'

  run FAKE_REPORT='{"files": [' FAKE_EXIT=130
  check "a truncated report keeps Gremlins' code" '((status == 130)) && [[ "$out" == *"no report"* ]]'

  # A report left by an earlier run must not be read as this run's.
  run FAKE_REPORT="$(report 1 "$killed")"
  run
  check "a stale report is not reused" '((status == 1)) && [[ "$out" == *"no report"* ]]'

  echo "== lock"

  if command -v flock >/dev/null; then
    mkdir -p "$scratch/cache/mouseion"
    exec 8>"$scratch/cache/mouseion/mutation.lock"
    flock 8
    (
      sleep 1
      flock -u 8
    ) &
    run FAKE_REPORT="$(report 1 "$killed")"
    wait
    exec 8>&-
    check "a held lock is announced, then taken" \
      '((status == 0)) && [[ "$out" == *"waiting for another mutation run"*"Tested 1"* ]]'
  fi
}

if ((failures > 0)); then
  echo "$failures failure(s)"
  exit 1
fi
