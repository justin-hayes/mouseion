#!/usr/bin/env bash
# Mutation tests the Go code a change touches, with the unit tests, and lists
# the mutants no test killed (doc/agents/mutation-testing.md). It is feedback for
# the author, not a gate: a finished run exits 0 whether or not mutants survived,
# and neither CI nor make preflight runs it. .gremlins.yaml holds the scope.
#
# The change is what Gremlins' --diff takes: the lines that differ from the merge
# base on MUTATION_BASE (default origin/main), uncommitted and untracked files
# included.
#
# MUTANT=<id>[,<id>...] reruns only those mutants and prints each one's original
# and mutated line, which a run under --schemata does not report, so the rerun
# turns it off. Its exit status is Gremlins' own: 0 only if every one is killed.
#
# MUTATION_GREMLINS names an executable to run instead of Gremlins, so
# tools/mutation-new_test.sh can use a fake.
#
# Runs on one machine take turns through a per-user lock, because each one uses
# every CPU. GOTMPDIR is moved out of the module: Gremlins runs one mutant at a
# time when the tests write inside it.
set -euo pipefail

cd "$(dirname "$0")/.."

base=${MUTATION_BASE:-origin/main}
mutant=${MUTANT:-}
gremlins=(bin/mise exec -- gremlins)
if [[ -n ${MUTATION_GREMLINS-} ]]; then gremlins=("$MUTATION_GREMLINS"); fi
out_dir=$PWD/.tmp/mutation
cache=${XDG_CACHE_HOME:-$HOME/.cache}/mouseion
mkdir -p "$out_dir" "$cache"

if command -v flock >/dev/null; then
  exec 9>"$cache/mutation.lock"
  if ! flock -n 9; then
    echo "mutation-new: waiting for another mutation run to finish..." >&2
    flock 9
  fi
fi

gotmp=$(mktemp -d "$cache/gotmp.XXXXXX")
trap 'rm -rf "$gotmp"' EXIT

if [[ -n $mutant ]]; then
  report=$out_dir/mutant.json
  selection=(--mutant "$mutant" --schemata=false)
else
  report=$out_dir/report.json
  selection=(--diff "$base")
fi
rm -f "$report"

status=0
SECONDS=0
# 9>&- keeps the lock out of test processes that outlive Gremlins.
GOTMPDIR=$gotmp "${gremlins[@]}" unleash --silent "${selection[@]}" \
  -o "$report" --test-map-dir "$out_dir" >&2 9>&- || status=$?
elapsed=$SECONDS

# Exit 20: the diff changed Go files, but none that the run walked.
if [[ -z $mutant ]] && ((status == 20)); then
  echo "mutation-new: no mutant in scope; nothing was tested."
  exit 0
fi
# A run cut short can leave half a report.
if [[ ! -s $report ]] || ! jq empty "$report" 2>/dev/null; then
  echo "mutation-new: Gremlins left no report (exit $status)." >&2
  exit $((status == 0 ? 1 : status))
fi

# shellcheck disable=SC2016 # jq expands its own variables
prelude='
  .go_module as $module
  | def short: ltrimstr($module + "/");
    def mutants: [.files[]? | .file_name as $file | .mutations[] | . + {file: $file}];
    def line: "\(.status) \(.id) \(.file):\(.line) \(.type)";
'

if [[ -n $mutant ]]; then
  jq -r "$prelude"'
    mutants[]
    | line,
      "  original: \(.original // "" | sub("^\\s+"; ""))",
      "  mutated:  \(.mutated // "" | sub("^\\s+"; ""))",
      (select(.killed_by) | "  killed by: \(.killed_by | map(short) | join(", "))")
  ' "$report"
  exit "$status"
fi

if ((status != 0)); then
  echo "mutation-new: Gremlins failed (exit $status)." >&2
elif [[ $(jq -r '.verdict.tested' "$report") == 0 ]]; then
  echo "mutation-new: no mutant in scope; nothing was tested."
else
  jq -r --arg elapsed "$elapsed" '
    "Tested \(.verdict.tested), killed \(.mutants_killed), survived \(.mutants_lived), not covered \(.mutants_not_covered), in \($elapsed)s."
  ' "$report"
fi

jq -r "$prelude"'
  mutants
  | (.[] | select(.status == "LIVED")
      | "\(line) tests: \(if .tests_run then .tests_run | map(short) | join(", ") else "the whole package" end)"),
    (.[] | select(.status == "NOT COVERED") | line),
    (.[] | select(.status | IN("KILLED", "LIVED", "NOT COVERED", "SKIPPED") | not) | line)
' "$report"
exit "$status"
