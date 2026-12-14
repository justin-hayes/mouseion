#!/usr/bin/env bash
# Tests tools/renovate-extract-check.sh against fixture extracts.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/renovate-extract-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# expect <pass|fail> <description> <expected list> <allowlist> <extracted> [contains]
# When contains is given, the comparison's stderr must name it.
expect() {
  local want=$1 name=$2 got=pass err
  printf '%b' "$3" > "$work/expected"
  printf '%b' "$4" > "$work/allowlist"
  printf '%b' "$5" | "$script" "$work/expected" "$work/allowlist" > /dev/null 2> "$work/stderr" || got=fail
  err=$(<"$work/stderr")
  if [[ "$got" != "$want" ]]; then
    echo "FAIL: $name: got $got, want $want" >&2
    failures=$((failures + 1))
  fi
  if [[ -n "${6:-}" && "$err" != *"$6"* ]]; then
    echo "FAIL: $name: stderr does not name '$6': $err" >&2
    failures=$((failures + 1))
  fi
}

expect pass "exact match" \
  "npm\te2e/package.json\ttypescript\n" \
  "" \
  "npm\te2e/package.json\ttypescript\n"
expect fail "missing expected dependency" \
  "npm\te2e/package.json\ttypescript\n" \
  "" \
  "" \
  "missing expected dependency: npm e2e/package.json typescript"
expect fail "unexpected extracted dependency" \
  "npm\te2e/package.json\ttypescript\n" \
  "" \
  "npm\te2e/package.json\ttypescript\nnpm\te2e/package.json\tvitest\n" \
  "unexpected dependency extracted: npm e2e/package.json vitest"
expect fail "changed file path" \
  "npm\te2e/package.json\t@playwright/test\n" \
  "" \
  "npm\te2e/other/package.json\t@playwright/test\n" \
  "missing expected dependency: npm e2e/package.json @playwright/test"
expect pass "allowlisted missing dependency" \
  "mise\tmise.toml\tuv\nmise\tmise.toml\tnode\n" \
  "mise\tmise.toml\tuv\n" \
  "mise\tmise.toml\tnode\n"
expect fail "stale allowlist entry" \
  "mise\tmise.toml\tuv\n" \
  "mise\tmise.toml\tuv\n" \
  "mise\tmise.toml\tuv\n" \
  "stale allowlist entry (now extracted): mise mise.toml uv"

if ((failures > 0)); then
  exit 1
fi
echo "renovate-extract-check: ok"
