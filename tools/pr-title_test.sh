#!/usr/bin/env bash
# Tests tools/pr-title.sh against valid and invalid pull request titles.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/pr-title.sh"
shape='type(scope)!: summary'
types='feat fix refactor perf test docs build ci chore revert'
failures=0

# expect <pass|fail> <name> <title>: a failing title must also explain the
# shape and list every allowed type.
expect() {
  local want=$1 name=$2 title=$3 got=pass err
  err=$("$script" "$title" 2>&1 >/dev/null) || got=fail
  if [[ $got != "$want" ]]; then
    echo "FAIL: $name: got $got, want $want" >&2
    failures=$((failures + 1))
    return
  fi
  if [[ $want == fail ]]; then
    local missing=""
    local needle
    for needle in "$shape" $types; do
      if [[ $err != *"$needle"* ]]; then
        missing+=" $needle"
      fi
    done
    if [[ -n $missing ]]; then
      echo "FAIL: $name: failure message is missing:$missing" >&2
      failures=$((failures + 1))
    fi
  fi
}

expect pass "valid title with a scope" "feat(study): explain every word"
expect pass "valid title without a scope" "fix: stop the crash"
expect pass "breaking change with a scope" "feat(ui)!: replace the deck"
expect pass "breaking change without a scope" "feat!: replace the deck"
expect pass "dependabot github-actions title" "ci(deps): bump actions/checkout from 6 to 7"
expect pass "dependabot grouped title" "build(deps): bump the go-minor group with 3 updates"
expect pass "renovate single update title" "build(deps): update module golang.org/x/net to v0.40.0"
expect pass "renovate group title" "build(deps): update go-modules"
expect pass "renovate digest pin title" "ci(deps): pin actions/checkout action to 3d3c42e"
expect pass "renovate lock file maintenance title" "build(deps): lock file maintenance"
expect pass "revert title" "revert: undo the screening order"
expect pass "docs title" "docs(development): state CodeQL is advisory"

expect fail "unknown type" "feature: add a thing"
expect fail "missing colon" "feat add a thing"
expect fail "missing space after colon" "feat:add a thing"
expect fail "empty summary" "feat: "
expect fail "empty scope" "feat(): add a thing"
expect fail "uppercase type" "Feat: add a thing"
expect fail "no type" ": add a thing"

# The usage error is distinct from a title rejection.
status=0
"$script" >/dev/null 2>&1 || status=$?
if [[ $status -ne 2 ]]; then
  echo "FAIL: no argument: exit status $status, want 2" >&2
  failures=$((failures + 1))
fi

if ((failures > 0)); then
  exit 1
fi
echo "pr-title: all cases pass"
