#!/usr/bin/env bash
# Builds the body of the nightly wall-clock budget report that
# .github/workflows/wall-clock-budget.yml posts to the tracking issue.
#
# Usage:
#   tools/budget-report.sh failure <go-test-json> <commit> <run-url>
#   tools/budget-report.sh success <commit> <run-url>
#
# The failure body names every failing test with the fastest run and budget its
# verdict line logged (internal/testutil.BudgetVerdictLog). A run that failed
# before any test reported gets a body that says so. The script only reads the
# JSON log; the workflow owns the gh calls.
set -euo pipefail

usage() {
  echo "usage: $0 failure <go-test-json> <commit> <run-url> | $0 success <commit> <run-url>" >&2
  exit 2
}

[[ $# -ge 1 ]] || usage
mode=$1
shift

# verdicts_in prints "test<TAB>verdict" for every logged verdict line.
verdicts_in() {
  jq -Rr 'fromjson? | select(.Action == "output" and ((.Test // "") != "")) | "\(.Test)\t\(.Output)"' "$1" |
    grep -E ' fastest run [^ ]+ of [0-9]+, budget [^ ]+$' || true
}

# duration_ns prints a Go duration in nanoseconds, or "invalid" when the value
# is not one. It is only used to mark the operation whose fastest run exceeded
# its budget in a test that logs several operations.
duration_ns() {
  awk -v d="$1" 'BEGIN {
    total = 0
    while (length(d) > 0) {
      if (!match(d, /^[0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h)/)) { print "invalid"; exit }
      frag = substr(d, 1, RLENGTH)
      d = substr(d, RLENGTH + 1)
      match(frag, /(ns|us|µs|ms|s|m|h)$/)
      unit = substr(frag, RSTART, RLENGTH)
      value = substr(frag, 1, RSTART - 1)
      if (unit == "ns") factor = 1
      else if (unit == "us" || unit == "µs") factor = 1000
      else if (unit == "ms") factor = 1000000
      else if (unit == "s") factor = 1000000000
      else if (unit == "m") factor = 60000000000
      else factor = 3600000000000
      total += value * factor
    }
    printf "%.0f", total
  }'
}

# format_verdict prints one operation's verdict, marking it when its fastest
# run did not meet its budget.
format_verdict() {
  local what=$1 fastest=$2 budget=$3 verdict fast_ns budget_ns
  verdict="$what: fastest run $fastest, budget $budget"
  fast_ns=$(duration_ns "$fastest")
  budget_ns=$(duration_ns "$budget")
  if [[ "$fast_ns" =~ ^[0-9]+$ && "$budget_ns" =~ ^[0-9]+$ ]] && ((fast_ns >= budget_ns)); then
    verdict+=" (exceeded)"
  fi
  printf '%s' "$verdict"
}

# print_verdict prints a stored "what|fastest|budget" entry.
print_verdict() {
  local what fastest budget
  IFS='|' read -r what fastest budget <<<"$1"
  format_verdict "$what" "$fastest" "$budget"
}

failure_body() {
  local json=$1 commit=$2 url=$3
  local failing=() verdicts=() packages=()
  if [[ -f "$json" ]]; then
    mapfile -t failing < <(
      jq -Rr 'fromjson? | select(.Action == "fail" and ((.Test // "") != "")) | .Test' "$json" |
        awk '!seen[$0]++'
    )
    mapfile -t verdicts < <(verdicts_in "$json")
    mapfile -t packages < <(
      jq -Rr 'fromjson? | select(.Action == "fail" and (.FailedBuild // "") != "" and ((.Test // "") == "")) | .Package' "$json" |
        awk '!seen[$0]++'
    )
  fi

  # A failing subtest also fails every ancestor test; report only the most
  # specific failure so one budget miss is not listed twice.
  local specific=() test other ancestor
  for test in "${failing[@]}"; do
    ancestor=0
    for other in "${failing[@]}"; do
      if [[ "$other" == "$test"/* ]]; then
        ancestor=1
        break
      fi
    done
    if [[ "$ancestor" -eq 0 ]]; then
      specific+=("$test")
    fi
  done

  printf 'The nightly wall-clock budget tests failed on commit %s.\n\nRun: %s\n' "$commit" "$url"

  if [[ ${#specific[@]} -eq 0 ]]; then
    printf '\nThe run failed before the budget tests reported a failing test.\n'
  else
    printf '\nFailing tests:\n'
    local entry verdict_test output what fastest budget matched matches
    for test in "${specific[@]}"; do
      matched=""
      matches=()
      local exact="" exact_count=0
      for entry in "${verdicts[@]}"; do
        verdict_test=${entry%%$'\t'*}
        output=${entry#*$'\t'}
        if [[ "$test" != "$verdict_test" && "$test" != "$verdict_test"/* ]]; then
          continue
        fi
        # go test -json frames a t.Log line as "    file_test.go:70: <message>".
        if [[ ! "$output" =~ ^[[:space:]]*([^[:space:]]+\.go:[0-9]+:\ )?(.*)\ fastest\ run\ ([^ ]+)\ of\ [0-9]+,\ budget\ ([^ ]+)$ ]]; then
          continue
        fi
        what=${BASH_REMATCH[2]}
        fastest=${BASH_REMATCH[3]}
        budget=${BASH_REMATCH[4]}
        matches+=("$what|$fastest|$budget")
        if [[ "$test" == "$verdict_test" ]]; then
          exact="$what|$fastest|$budget"
          exact_count=$((exact_count + 1))
        elif [[ "$test" == */* && "$test" == *"${what// /_}"* ]]; then
          # The webapp helper logs one verdict per operation on the parent
          # test; the failing subtest names the operation, so prefer that one.
          matched="$what|$fastest|$budget"
        fi
      done
      # A subtest that logs exactly one verdict is the failing operation.
      if [[ -z "$matched" && "$exact_count" -eq 1 ]]; then
        matched=$exact
      fi
      # A top-level test with one operation is unambiguous too.
      if [[ -z "$matched" && ${#matches[@]} -eq 1 ]]; then
        matched=${matches[0]}
      fi
      if [[ -n "$matched" ]]; then
        printf -- '- `%s` — %s\n' "$test" "$(print_verdict "$matched")"
      elif [[ ${#matches[@]} -gt 0 ]]; then
        local joined="" entry_text
        for entry_text in "${matches[@]}"; do
          joined+="${joined:+; }$(print_verdict "$entry_text")"
        done
        printf -- '- `%s` — %s\n' "$test" "$joined"
      else
        printf -- '- `%s` — failed before reporting a timing line\n' "$test"
      fi
    done
  fi

  if [[ ${#packages[@]} -gt 0 ]]; then
    printf '\nPackages that failed to build or start:\n'
    for test in "${packages[@]}"; do
      printf -- '- `%s`\n' "$test"
    done
  fi
}

success_body() {
  local commit=$1 url=$2
  printf 'The nightly wall-clock budget tests passed on commit %s.\n\nRun: %s\n' "$commit" "$url"
}

case "$mode" in
failure)
  [[ $# -eq 3 ]] || usage
  failure_body "$1" "$2" "$3"
  ;;
success)
  [[ $# -eq 2 ]] || usage
  success_body "$1" "$2"
  ;;
*)
  usage
  ;;
esac
