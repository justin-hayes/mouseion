#!/usr/bin/env bash
# Tests tools/renovate-extract-check.sh against fixture extracts.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/renovate-extract-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# expect <pass|fail> <description> <expected list> <allowlist> <extracted>
expect() {
  local want=$1 name=$2 got=pass
  printf '%b' "$3" > "$work/expected"
  printf '%b' "$4" > "$work/allowlist"
  printf '%b' "$5" | "$script" "$work/expected" "$work/allowlist" > /dev/null 2>&1 || got=fail
  if [[ "$got" != "$want" ]]; then
    echo "FAIL: $name: got $got, want $want" >&2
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
  ""
expect fail "unexpected extracted dependency" \
  "npm\te2e/package.json\ttypescript\n" \
  "" \
  "npm\te2e/package.json\ttypescript\nnpm\te2e/package.json\tvitest\n"
expect fail "changed file path" \
  "npm\te2e/package.json\t@playwright/test\n" \
  "" \
  "npm\te2e/other/package.json\t@playwright/test\n"
expect pass "allowlisted missing dependency" \
  "mise\tmise.toml\tuv\nmise\tmise.toml\tnode\n" \
  "mise\tmise.toml\tuv\n" \
  "mise\tmise.toml\tnode\n"
expect fail "stale allowlist entry" \
  "mise\tmise.toml\tuv\n" \
  "mise\tmise.toml\tuv\n" \
  "mise\tmise.toml\tuv\n"

if ((failures > 0)); then
  exit 1
fi
echo "renovate-extract-check: ok"
