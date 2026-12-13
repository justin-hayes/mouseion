#!/usr/bin/env bash
# Tests tools/forbidigo-exclusions-check.sh against fixture .golangci.yml files.
# Drives the script only through its argument, stderr and exit status.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/forbidigo-exclusions-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# expect <status> <description> <stderr substring or ""> <fixture lines>...
# writes the fixture, runs the check and compares its exit status and stderr.
expect() {
  local want=$1 name=$2 needle=$3
  shift 3
  printf '%s\n' "$@" >"$work/golangci.yml"
  local got=0
  "$script" "$work/golangci.yml" 2>"$work/stderr" >/dev/null || got=$?
  if [[ "$got" != "$want" ]]; then
    echo "FAIL $name: exit $got, want $want; stderr [$(<"$work/stderr")]" >&2
    failures=$((failures + 1))
  elif [[ -n "$needle" ]] && ! grep -qF -- "$needle" "$work/stderr"; then
    echo "FAIL $name: stderr [$(<"$work/stderr")] lacks [$needle]" >&2
    failures=$((failures + 1))
  else
    echo "ok   $name"
  fi
}

header=('version: "2"' 'linters:' '  enable:' '    - forbidigo' '  exclusions:' '    rules:')

expect 0 "forbidigo exclusion with text" "" "${header[@]}" \
  '      - path: _test\.go$' \
  '        linters:' \
  '          - forbidigo' \
  "        text: 'because \"read time'"

expect 0 "text on the item line" "" "${header[@]}" \
  "      - text: 'because \"read time'" \
  '        linters:' \
  '          - forbidigo'

expect 0 "another linter without text" "" "${header[@]}" \
  '      - path: _test\.go' \
  '        linters:' \
  '          - funlen' \
  '          # forbidigo is not listed here'

expect 1 "forbidigo exclusion without text" "golangci.yml:7: forbidigo exclusion has no text: matcher" "${header[@]}" \
  '      - path-except: ^internal/' \
  '        linters:' \
  '          - forbidigo'

expect 1 "forbidigo among other linters" "golangci.yml:7:" "${header[@]}" \
  '      - path: _test\.go' \
  '        linters:' \
  '          - funlen' \
  '          - forbidigo'

expect 1 "inline linters list" "golangci.yml:7:" "${header[@]}" \
  '      - path: _test\.go' \
  '        linters: [funlen, forbidigo]'

expect 1 "text on a neighbouring rule does not count" "golangci.yml:11:" "${header[@]}" \
  '      - path: a' \
  '        linters:' \
  '          - forbidigo' \
  "        text: 'x'" \
  '      - path: b' \
  '        linters:' \
  '          - forbidigo' \
  '      - path: c' \
  "        text: 'y'"

expect 1 "every offending rule is reported" "golangci.yml:10:" "${header[@]}" \
  '      - path: a' \
  '        linters:' \
  '          - forbidigo' \
  '      - path: b' \
  '        linters:' \
  '          - forbidigo'

expect 0 "formatter exclusions are out of scope" "" "${header[@]}" \
  '      - path: a' \
  '        linters:' \
  '          - forbidigo' \
  "        text: 'x'" \
  'formatters:' \
  '  exclusions:' \
  '    rules:' \
  '      - path: b' \
  '        linters:' \
  '          - forbidigo'

expect 2 "no rules list" "no linters.exclusions.rules list found" \
  'version: "2"' 'linters:' '  enable:' '    - forbidigo'

if "$script" "$work/missing.yml" 2>/dev/null; then
  echo "FAIL missing file: exit 0" >&2
  failures=$((failures + 1))
else
  echo "ok   missing file"
fi

if ((failures > 0)); then
  exit 1
fi
echo "forbidigo-exclusions-check: all cases pass"
