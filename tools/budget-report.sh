#!/usr/bin/env bash
# Builds the body of the nightly wall-clock budget report that
# .github/workflows/wall-clock-budget.yml posts to the tracking issue.
#
# Usage:
#   tools/budget-report.sh failure <go-test-json> <commit> <run-url>
#   tools/budget-report.sh infrastructure <commit> <run-url>
#   tools/budget-report.sh success <commit> <run-url>
#
# The failure body names every failing test whose logging verdict exceeded its
# budget (internal/testutil.BudgetVerdictLog or BudgetMedianVerdictLog). A test
# that failed without such a verdict did not fail its budget assertion; it is
# listed separately and the run is called an infrastructure failure when no
# test failed its budget. The infrastructure mode is for a job that failed
# before the budget step ran. The script only reads the JSON log; the workflow
# owns the gh calls.
set -euo pipefail

usage() {
  echo "usage: $0 failure <go-test-json> <commit> <run-url> | $0 infrastructure <commit> <run-url> | $0 success <commit> <run-url>" >&2
  exit 2
}

[[ $# -ge 1 ]] || usage
mode=$1
shift

# verdicts_in prints "test<TAB>verdict" for every logged verdict line.
verdicts_in() {
  jq -Rr 'fromjson? | select(.Action == "output" and ((.Test // "") != "")) | "\(.Test)\t\(.Output)"' "$1" |
    grep -E ' (fastest|median) run [^ ]+ of [0-9]+, budget [^ ]+$' || true
}

# duration_ns prints a Go duration in nanoseconds, or "invalid" when the value
# is not one. It is only used to mark the operation whose judged run exceeded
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

# format_verdict prints one operation's verdict, marking it when its judged
# run (fastest or median) did not meet its budget.
format_verdict() {
  local what=$1 kind=$2 elapsed=$3 budget=$4 verdict elapsed_ns budget_ns
  verdict="$what: $kind run $elapsed, budget $budget"
  elapsed_ns=$(duration_ns "$elapsed")
  budget_ns=$(duration_ns "$budget")
  if [[ "$elapsed_ns" =~ ^[0-9]+$ && "$budget_ns" =~ ^[0-9]+$ ]] && ((elapsed_ns >= budget_ns)); then
    verdict+=" (exceeded)"
  fi
  printf '%s' "$verdict"
}

# print_verdict prints a stored "what|kind|elapsed|budget" entry.
print_verdict() {
  local what kind elapsed budget
  IFS='|' read -r what kind elapsed budget <<<"$1"
  format_verdict "$what" "$kind" "$elapsed" "$budget"
}

# verdict_exceeded reports whether a stored "what|kind|elapsed|budget" entry's
# judged run met or exceeded its budget, so the report can tell a budget
# assertion from an unrelated failure in the same run.
verdict_exceeded() {
  local what kind elapsed budget elapsed_ns budget_ns
  IFS='|' read -r what kind elapsed budget <<<"$1"
  elapsed_ns=$(duration_ns "$elapsed")
  budget_ns=$(duration_ns "$budget")
  [[ "$elapsed_ns" =~ ^[0-9]+$ && "$budget_ns" =~ ^[0-9]+$ ]] && ((elapsed_ns >= budget_ns))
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

  local entry verdict_test output what kind elapsed budget matched matches
  local budget_failures=() other_failures=() other_with_verdict=0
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
      if [[ ! "$output" =~ ^[[:space:]]*([^[:space:]]+\.go:[0-9]+:\ )?(.*)\ (fastest|median)\ run\ ([^ ]+)\ of\ [0-9]+,\ budget\ ([^ ]+)$ ]]; then
        continue
      fi
      what=${BASH_REMATCH[2]}
      kind=${BASH_REMATCH[3]}
      elapsed=${BASH_REMATCH[4]}
      budget=${BASH_REMATCH[5]}
      matches+=("$what|$kind|$elapsed|$budget")
      if [[ "$test" == "$verdict_test" ]]; then
        exact="$what|$kind|$elapsed|$budget"
        exact_count=$((exact_count + 1))
      elif [[ "$test" == */* && "$test" == *"${what// /_}"* ]]; then
        # The webapp helper logs one verdict per operation on the parent
        # test; the failing subtest names the operation, so prefer that one.
        matched="$what|$kind|$elapsed|$budget"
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

    local budget_hit=0 summary=""
    if [[ -n "$matched" ]]; then
      summary=$(print_verdict "$matched")
      if verdict_exceeded "$matched"; then
        budget_hit=1
      fi
    elif [[ ${#matches[@]} -gt 0 ]]; then
      local entry_text
      for entry_text in "${matches[@]}"; do
        summary+="${summary:+; }$(print_verdict "$entry_text")"
        if verdict_exceeded "$entry_text"; then
          budget_hit=1
        fi
      done
    fi

    if [[ "$budget_hit" -eq 1 ]]; then
      budget_failures+=("- \`$test\` — $summary")
    elif [[ -n "$summary" ]]; then
      other_failures+=("- \`$test\` — $summary, within budget; not a budget failure")
      other_with_verdict=1
    else
      other_failures+=("- \`$test\` — failed before reporting a timing line")
    fi
  done

  if [[ ${#budget_failures[@]} -gt 0 ]]; then
    printf '\nFailing budget tests:\n'
    local line
    for line in "${budget_failures[@]}"; do
      printf '%s\n' "$line"
    done
  elif [[ "$other_with_verdict" -eq 0 ]]; then
    # No test logged an exceeded budget: a build, setup, or other failure.
    printf '\nThe run failed before the budget tests reported a failing test (an infrastructure failure, not a budget failure).\n'
  else
    printf '\nThe run failed for a reason other than a budget assertion (an infrastructure failure, not a budget failure).\n'
  fi

  if [[ ${#other_failures[@]} -gt 0 ]]; then
    printf '\nFailures outside a budget assertion (not budget failures):\n'
    local line
    for line in "${other_failures[@]}"; do
      printf '%s\n' "$line"
    done
  fi

  if [[ ${#packages[@]} -gt 0 ]]; then
    printf '\nPackages that failed to build or start:\n'
    for test in "${packages[@]}"; do
      # shellcheck disable=SC2016 # backticks are literal Markdown, not a substitution
      printf -- '- `%s`\n' "$test"
    done
  fi
}

infrastructure_body() {
  local commit=$1 url=$2
  printf 'The nightly wall-clock budget tests did not run on commit %s.\n\nRun: %s\n\nThe job failed before the budget tests could start (an infrastructure failure, not a budget failure).\n' "$commit" "$url"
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
infrastructure)
  [[ $# -eq 2 ]] || usage
  infrastructure_body "$1" "$2"
  ;;
success)
  [[ $# -eq 2 ]] || usage
  success_body "$1" "$2"
  ;;
*)
  usage
  ;;
esac
