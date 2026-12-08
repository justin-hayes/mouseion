#!/usr/bin/env bash
# Behavior tests for tools/coverage-new-ci.sh.
#
# Seam: the gh CLI and the coverage preview it hands over to. Each case runs a
# copy of the script in a scratch Git repository, with a stub gh on PATH that
# answers from STUB_* variables and a stub preview (COVERAGE_NEW) that records
# what it was given, and checks the exit status and output.
set -euo pipefail

cd "$(dirname "$0")/.."

SCRIPT=$PWD/tools/coverage-new-ci.sh
mkdir -p .tmp
scratch=$(mktemp -d "$PWD/.tmp/coverage-new-ci-test.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
failures=0

mkdir -p "$scratch/bin"
cat >"$scratch/bin/gh" <<'EOF'
#!/usr/bin/env bash
# Stub gh: answers the calls coverage-new-ci.sh makes from STUB_* variables.
case "$1 $2" in
  "pr view") printf '%s main\n' "$STUB_HEAD" ;;
  "run list") if [[ -n "$STUB_RUN" ]]; then printf '%s\n' "$STUB_RUN"; fi ;;
  "api "*) printf '%b' "$STUB_ARTIFACTS" ;;
  "run download")
    shift 2
    while (($#)); do
      case "$1" in
        --name) name=$2; shift 2 ;;
        --dir) dir=$2; shift 2 ;;
        *) shift ;;
      esac
    done
    touch "$dir/$name.report"
    ;;
  *) echo "stub gh: unexpected call: $*" >&2; exit 1 ;;
esac
EOF
cat >"$scratch/bin/preview" <<'EOF'
#!/usr/bin/env bash
# Stub preview: records the reports and settings it was handed.
printf 'preview dir=%s allow=%s base=%s reports=%s\n' "$COVERAGE_DIR" \
  "$COVERAGE_ALLOW_MISSING" "$COVERAGE_BASE" "$(ls "$COVERAGE_DIR" | tr '\n' ' ')"
EOF
chmod +x "$scratch/bin/gh" "$scratch/bin/preview"

# repo <name> creates a repository with the script and one commit, and prints
# its path.
repo() {
  local dir=$scratch/$1
  mkdir -p "$dir/tools"
  git -C "$dir" init -q
  cp "$SCRIPT" "$dir/tools/"
  printf 'notes\n' >"$dir/notes.txt"
  git -C "$dir" add -A
  git -C "$dir" -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false commit -q -m base
  printf '%s\n' "$dir"
}

# expect <name> <want status> <want output substring> <dir> [VAR=value...]
expect() {
  local name=$1 want_status=$2 want_output=$3 dir=$4 status=0 output
  shift 4
  output=$(cd "$dir" && env PATH="$scratch/bin:$PATH" COVERAGE_NEW="$scratch/bin/preview" \
    COVERAGE_BASE=HEAD STUB_HEAD="$(git -C "$dir" rev-parse HEAD)" \
    STUB_RUN="7 completed success" \
    STUB_ARTIFACTS='sonar-coverage-build false\nsonar-coverage-integration false\n' \
    "$@" tools/coverage-new-ci.sh 42 2>&1) || status=$?
  if [[ "$status" == "$want_status" && "$output" == *"$want_output"* ]]; then
    echo "ok   $name"
    return
  fi
  echo "FAIL $name: want status $want_status and output containing '$want_output'; got $status: $output"
  failures=$((failures + 1))
}

echo "== coverage-new-ci"

dir=$(repo green)
expect "a green run hands both reports to the preview" 0 \
  "allow=1 base=HEAD reports=sonar-coverage-build.report sonar-coverage-integration.report" "$dir"
expect "a report CI did not upload is skipped" 0 \
  "reports=sonar-coverage-integration.report" "$dir" \
  STUB_ARTIFACTS='sonar-lint-go false\nsonar-coverage-integration false\n'
expect "no coverage reports at all is not a failure" 0 "uploaded no coverage reports" "$dir" \
  STUB_ARTIFACTS='sonar-lint-go false\n'
expect "an expired report fails" 2 "has expired" "$dir" \
  STUB_ARTIFACTS='sonar-coverage-build true\n'
expect "a running CI run asks to wait" 3 "is in_progress" "$dir" STUB_RUN="7 in_progress "
expect "a missing CI run asks to wait" 3 "no CI run" "$dir" STUB_RUN=
expect "a failed CI run fails" 2 "ended failure" "$dir" STUB_RUN="7 completed failure"
expect "another commit checked out fails" 2 "is not pull request #42's head" "$dir" \
  STUB_HEAD=0123456789abcdef0123456789abcdef01234567

printf 'change\n' >>"$dir/notes.txt"
expect "tracked changes fail" 2 "tracked changes" "$dir"

if ((failures > 0)); then
  echo "$failures failure(s)"
  exit 1
fi
echo "all passed"
