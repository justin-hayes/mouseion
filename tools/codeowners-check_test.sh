#!/usr/bin/env bash
# Tests tools/codeowners-check.sh against fixture CODEOWNERS files and tracked
# file lists. Drives the script only through its arguments, stdout/stderr and
# exit status.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/codeowners-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

say_ok() { echo "ok   $1"; }

say_fail() {
  local name=$1 detail=$2
  echo "FAIL $name: $detail"
  failures=$((failures + 1))
}

# write_fixture <path> <line>...: writes one line per argument.
write_fixture() {
  local path=$1
  shift
  mkdir -p "$(dirname "$path")"
  printf '%s\n' "$@" >"$path"
}

# codeowners <path> <line>...: writes a CODEOWNERS fixture.
codeowners() {
  write_fixture "$@"
}

# tracked <path> <file>...: writes a tracked-file fixture, one path per line.
tracked() {
  write_fixture "$@"
}

# run_check <codeowners> <tracked>: sets status, out and err.
run_check() {
  out=$("$script" "$1" "$2" 2>"$work/stderr") && status=0 || status=$?
  err=$(<"$work/stderr")
}

# expect_pass <name>: the check succeeds with no output on either stream.
expect_pass() {
  local name=$1
  if [[ $status -eq 0 && -z $out && -z $err ]]; then
    say_ok "$name"
  else
    say_fail "$name" "exit $status, stdout [$out], stderr [$err]"
  fi
}

# expect_fail <name> <substring>...: the check fails with a violation exit and
# stderr contains each substring.
expect_fail() {
  local name=$1 want
  shift
  if [[ $status -eq 0 ]]; then
    say_fail "$name" "expected failure, got exit 0"
    return
  fi
  if [[ $status -ne 1 ]]; then
    say_fail "$name" "expected a violation exit (1), got $status"
    return
  fi
  for want in "$@"; do
    if [[ $err != *"$want"* ]]; then
      say_fail "$name" "stderr does not contain [$want]: [$err]"
      return
    fi
  done
  say_ok "$name"
}

echo "== every gate pattern covered"
dir=$work/covered
codeowners "$dir/CODEOWNERS" \
  '/.golangci.yml @owner' \
  '/tools/ @owner' \
  '**/Dockerfile* @owner' \
  '/Makefile @owner'
tracked "$dir/tracked" \
  '.golangci.yml' \
  'Makefile' \
  'tools/ci-changes.sh' \
  'tools/nested/deeper.sh' \
  'Dockerfile' \
  'nlp/Dockerfile' \
  'README.md' \
  'internal/webapp/page.go'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_pass "covered gate files pass silently"

echo "== a gate file with no matching rule"
dir=$work/uncovered
codeowners "$dir/CODEOWNERS" \
  '# /.golangci.yml @owner' \
  '**/Dockerfile* @owner'
tracked "$dir/tracked" \
  'Dockerfile' \
  'nlp/Dockerfile' \
  '.golangci.yml' \
  'tools/ci-changes.sh' \
  'README.md'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_fail "a gate file with no rule fails" ".golangci.yml" "tools/ci-changes.sh"
if [[ $err == *"README.md"* ]]; then
  say_fail "non-gate files are not reported" "stderr names README.md"
else
  say_ok "non-gate files are not reported"
fi

echo "== an ownerless rule does not cover a file"
dir=$work/ownerless
codeowners "$dir/CODEOWNERS" '/tools/'
tracked "$dir/tracked" 'tools/check.sh'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_fail "an ownerless rule leaves the file uncovered" "tools/check.sh" "no owner"

echo "== a later ownerless rule removes coverage"
dir=$work/removed-owner
codeowners "$dir/CODEOWNERS" \
  '/tools/ @owner' \
  '/tools/ci-changes.sh'
tracked "$dir/tracked" 'tools/ci-changes.sh'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_fail "a later ownerless rule leaves the file uncovered" "tools/ci-changes.sh" "no owner"

echo "== a later owned rule restores coverage"
dir=$work/restored-owner
codeowners "$dir/CODEOWNERS" \
  '/tools/ci-changes.sh' \
  '/tools/ @owner'
tracked "$dir/tracked" 'tools/ci-changes.sh'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_pass "a later owned rule covers the file again"

echo "== a nested Dockerfile matched by an any-depth rule"
dir=$work/nested-dockerfile
codeowners "$dir/CODEOWNERS" '**/Dockerfile* @owner'
tracked "$dir/tracked" \
  'Dockerfile' \
  'nlp/Dockerfile' \
  'build/images/Dockerfile.dev'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_pass "an any-depth Dockerfile rule covers every depth"

echo "== a root-anchored rule misses a nested Dockerfile"
dir=$work/root-anchored
codeowners "$dir/CODEOWNERS" '/Dockerfile* @owner'
tracked "$dir/tracked" \
  'Dockerfile' \
  'nlp/Dockerfile'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_fail "a root-anchored rule misses the nested file" "nlp/Dockerfile"

echo "== a slash-less rule matches at any depth"
dir=$work/slashless
codeowners "$dir/CODEOWNERS" 'Dockerfile* @owner'
tracked "$dir/tracked" \
  'Dockerfile' \
  'nlp/Dockerfile'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_pass "a slash-less pattern matches a nested file"

echo "== a rule without a trailing slash covers a directory"
dir=$work/directory-rule
codeowners "$dir/CODEOWNERS" '/tools @owner'
tracked "$dir/tracked" \
  'tools/check.sh' \
  'tools/nested/deep.sh'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_pass "a rule naming a directory covers everything under it"

echo "== a rule that matches a later path is enough"
dir=$work/blocks
codeowners "$dir/CODEOWNERS" \
  '/tools/ @owner' \
  '*.md @owner'
tracked "$dir/tracked" 'tools/check.sh' 'doc/development.md'
run_check "$dir/CODEOWNERS" "$dir/tracked"
if [[ $err == *"doc/development.md"* ]]; then
  say_fail "a later rule does not undo an earlier match" "stderr names doc/development.md"
else
  say_ok "a later rule does not undo an earlier match"
fi

echo "== every uncovered gate file is named"
dir=$work/many
codeowners "$dir/CODEOWNERS" '/Makefile @owner'
tracked "$dir/tracked" \
  'Makefile' \
  '.golangci.yml' \
  'tools/check.sh'
run_check "$dir/CODEOWNERS" "$dir/tracked"
expect_fail "all uncovered files are reported" ".golangci.yml" "tools/check.sh" "CODEOWNERS"

echo "== missing inputs"
run_check "$work/does-not-exist" "$work/also-missing"
if [[ $status -eq 1 && $err == *"CODEOWNERS"* ]]; then
  say_ok "a missing CODEOWNERS file fails with a message"
else
  say_fail "a missing CODEOWNERS file fails with a message" "exit $status, stderr [$err]"
fi
dir=$work/no-list
codeowners "$dir/CODEOWNERS" '/Makefile @owner'
run_check "$dir/CODEOWNERS" "$dir/does-not-exist"
if [[ $status -eq 1 && $err == *"tracked-file"* ]]; then
  say_ok "a missing tracked-file list fails with a message"
else
  say_fail "a missing tracked-file list fails with a message" "exit $status, stderr [$err]"
fi

echo "== defaults"
# With no arguments the check reads .github/CODEOWNERS and `git ls-files` at
# the script's repository root, so the caller's working directory does not
# matter. A copied tool under a fixture repository pins that.
repo=$work/repo
mkdir -p "$repo/tools" "$repo/.github" "$repo/nlp"
cp "$script" "$repo/tools/codeowners-check.sh"
codeowners "$repo/.github/CODEOWNERS" '**/Dockerfile* @owner'
printf 'FROM scratch\n' >"$repo/Dockerfile"
printf 'FROM scratch\n' >"$repo/nlp/Dockerfile"
printf 'not a gate\n' >"$repo/README.md"
git -C "$repo" init -q
git -C "$repo" add .github/CODEOWNERS Dockerfile nlp/Dockerfile README.md
out=$(cd / && "$repo/tools/codeowners-check.sh" 2>"$work/stderr") && status=0 || status=$?
err=$(<"$work/stderr")
expect_pass "no arguments uses the repository root defaults"

if ((failures > 0)); then
  exit 1
fi
echo "codeowners-check: all cases pass"
