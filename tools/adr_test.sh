#!/usr/bin/env bash
# Tests tools/adr.sh check against fixture ADR directories. Drives the script
# only through its arguments, stdout/stderr and exit status.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/adr.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

say_ok() { echo "ok   $1"; }

say_fail() {
  local name=$1 detail=$2
  echo "FAIL $name: $detail"
  failures=$((failures + 1))
}

# run_check <dir>: sets status, out and err.
run_check() {
  out=$("$script" check "$1" 2>"$work/stderr") && status=0 || status=$?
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

# adr <path> <first line> [status line]: writes a minimal ADR fixture.
adr() {
  local path=$1 first=$2 status=${3-}
  mkdir -p "$(dirname "$path")"
  {
    printf '%s\n\n' "$first"
    if [[ -n $status ]]; then
      printf '%s\n' "$status"
    fi
  } >"$path"
}

echo "== well-formed directory"
dir=$work/well-formed
adr "$dir/0001-first.md" "# ADR 0001: First" "Status: **Accepted** · Date: 2026-01-01"
adr "$dir/0002-second.md" "# ADR 0002: Second" "Status: **Superseded by ADR 0003** · Date: 2026-01-02"
adr "$dir/0003-third.md" "# ADR 0003: Third" "Status: **Accepted** · Date: 2026-01-03 · Author: A"
run_check "$dir"
expect_pass "well-formed directory passes silently"

echo "== status spanning several lines"
dir=$work/multiline
adr "$dir/0001-multi.md" "# ADR 0001: Multi" "Status: **Accepted; implemented (#1); amended by ADR 0002"
printf '  (§5, §6)** · Date: 2026-01-01\n' >>"$dir/0001-multi.md"
run_check "$dir"
expect_pass "a bold status closing on a later line is still bold"

echo "== duplicate numbers"
dir=$work/duplicate
adr "$dir/0001-one.md" "# ADR 0001: One" "Status: **Accepted**"
adr "$dir/0001-two.md" "# ADR 0001: Two" "Status: **Accepted**"
run_check "$dir"
expect_fail "duplicate number names both files" "0001-one.md" "0001-two.md" "duplicate" "0001"

echo "== title number differs from the file name"
dir=$work/title-mismatch
adr "$dir/0002-mismatch.md" "# ADR 0003: Mismatch" "Status: **Accepted**"
run_check "$dir"
expect_fail "title number mismatch is reported" "0002-mismatch.md" "title" "0003"

echo "== missing title line"
dir=$work/no-title
adr "$dir/0001-plain.md" "Not a title" "Status: **Accepted**"
run_check "$dir"
expect_fail "missing title line is reported" "0001-plain.md" "title"

echo "== missing Status: line"
dir=$work/no-status
adr "$dir/0001-nostatus.md" "# ADR 0001: No status"
run_check "$dir"
expect_fail "missing Status: line is reported" "0001-nostatus.md" "Status"

echo "== status line without bold text"
dir=$work/unbolded
adr "$dir/0001-unbolded.md" "# ADR 0001: Unbolded" "Status: Accepted · Date: 2026-01-01"
adr "$dir/0002-empty.md" "# ADR 0002: Empty" "Status:"
run_check "$dir"
expect_fail "unbolded status is reported" "0001-unbolded.md" "0002-empty.md" "Status" "bold"

echo "== every violation in one run"
dir=$work/many
adr "$dir/0001-good.md" "# ADR 0001: Good" "Status: **Accepted**"
adr "$dir/0002-mismatch.md" "# ADR 0009: Mismatch" "Status: **Accepted**"
adr "$dir/0003-nostatus.md" "# ADR 0003: No status"
adr "$dir/0004-unbolded.md" "# ADR 0004: Unbolded" "Status: Accepted"
adr "$dir/0005-dupe.md" "# ADR 0005: Dupe" "Status: **Accepted**"
adr "$dir/0005-again.md" "# ADR 0005: Again" "Status: **Accepted**"
run_check "$dir"
expect_fail "all violations are reported together" \
  "0002-mismatch.md" "0003-nostatus.md" "0004-unbolded.md" "0005-dupe.md" "0005-again.md"
if [[ $err == *"0001-good.md"* ]]; then
  say_fail "well-formed file is not named" "stderr names 0001-good.md"
else
  say_ok "well-formed file is not named"
fi

echo "== non-ADR files and subdirectories are ignored"
dir=$work/ignored
adr "$dir/0001-good.md" "# ADR 0001: Good" "Status: **Accepted**"
printf 'Not an ADR\n' >"$dir/README.md"
printf 'Not an ADR\n' >"$dir/notes.txt"
adr "$dir/subdir/0001-hidden.md" "Not a title" "Status: Accepted"
adr "$dir/subdir/0002-hidden.md" "# ADR 0002: Hidden" "Status: Accepted"
run_check "$dir"
expect_pass "non-ADR files and subdirectories are ignored"

echo "== default directory"
# The default is doc/adr beside the script's repository root, not the caller's
# working directory. A copied tool under a fixture repository pins that.
repo=$work/repo
mkdir -p "$repo/tools"
cp "$script" "$repo/tools/adr.sh"
adr "$repo/doc/adr/0001-good.md" "# ADR 0001: Good" "Status: **Accepted**"
out=$(cd / && bash "$repo/tools/adr.sh" check 2>"$work/stderr") && status=0 || status=$?
err=$(<"$work/stderr")
expect_pass "no argument checks doc/adr at the script's repository root"

echo "== missing directory"
run_check "$work/does-not-exist"
if [[ $status -eq 1 && -n $err ]]; then
  say_ok "a missing ADR directory fails with a message"
else
  say_fail "a missing ADR directory fails with a message" "exit $status, stderr [$err]"
fi

if ((failures > 0)); then
  exit 1
fi
echo "adr: all cases pass"
