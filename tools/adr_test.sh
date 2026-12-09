#!/usr/bin/env bash
# Tests tools/adr.sh check and list against fixture ADR directories. Drives the
# script only through its arguments, stdout/stderr and exit status.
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

# run_list <args>...: sets status, out and err from the list subcommand.
run_list() {
  out=$("$script" list "$@" 2>"$work/stderr") && status=0 || status=$?
  err=$(<"$work/stderr")
}

# expect_list_ok <name>: the last list run exited 0 with nothing on stderr.
expect_list_ok() {
  local name=$1
  if [[ $status -eq 0 && -z $err ]]; then
    say_ok "$name"
  else
    say_fail "$name" "exit $status, stderr [$err]"
  fi
}

# expect_output <name> <substring>: stdout contains the substring.
expect_output() {
  local name=$1 want=$2
  if [[ $out == *"$want"* ]]; then
    say_ok "$name"
  else
    say_fail "$name" "stdout does not contain [$want]: [$out]"
  fi
}

# refute_output <name> <substring>: stdout does not contain the substring.
refute_output() {
  local name=$1 unwanted=$2
  if [[ $out != *"$unwanted"* ]]; then
    say_ok "$name"
  else
    say_fail "$name" "stdout contains [$unwanted]: [$out]"
  fi
}

# expect_line_count <name> <n>: stdout has exactly n non-empty lines.
expect_line_count() {
  local name=$1 want=$2 got
  got=$(printf '%s\n' "$out" | grep -c . || true)
  if [[ $got -eq $want ]]; then
    say_ok "$name"
  else
    say_fail "$name" "expected $want lines, got $got: [$out]"
  fi
}

# expect_line_before <name> <first-prefix> <second-prefix>: the line starting
# with first-prefix appears before the one starting with second-prefix.
expect_line_before() {
  local name=$1 first=$2 second=$3 first_at second_at
  first_at=$(grep -n -m1 -- "^$first" <<<"$out" | cut -d: -f1 || true)
  second_at=$(grep -n -m1 -- "^$second" <<<"$out" | cut -d: -f1 || true)
  if [[ -n $first_at && -n $second_at ]] && ((first_at < second_at)); then
    say_ok "$name"
  else
    say_fail "$name" "line [$first*] must precede [$second*]: [$out]"
  fi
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

echo "== status bold opening never closed"
dir=$work/unclosed
adr "$dir/0001-unclosed.md" "# ADR 0001: Unclosed" "Status: **Accepted; implemented (#1); amended by ADR 0002"
printf '  (§5, §6) · Date: 2026-01-01\n' >>"$dir/0001-unclosed.md"
run_check "$dir"
expect_fail "a bold status never closed is reported" "0001-unclosed.md" "Status" "bold"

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

echo "== list: current decisions before superseded ones"
dir=$work/list-order
adr "$dir/0001-old.md" "# ADR 0001: Old" "Status: **Superseded by ADR 0004** · Date: 2026-01-01"
adr "$dir/0002-tracer.md" "# ADR 0002: Tracer" "Status: **Accepted** · Date: 2026-01-02"
adr "$dir/0003-uppercase.md" "# ADR 0003: Uppercase" "Status: **SUPERSEDED by ADR 0004** · Date: 2026-01-03"
adr "$dir/0004-new.md" "# ADR 0004: New" "Status: **Accepted** · Date: 2026-01-04"
adr "$dir/0005-lowercase.md" "# ADR 0005: Lowercase" "Status: **superseded by ADR 0004** · Date: 2026-01-05"
adr "$dir/0006-partial.md" "# ADR 0006: Partial" "Status: **Partially superseded by ADR 0004** · Date: 2026-01-06"
run_list "$dir"
expect_list_ok "a well-formed directory lists with exit 0"
expect_line_count "one line per ADR" 6
expect_line_before "current ADRs keep number order" "0002  Tracer" "0004  New"
expect_line_before "current ADRs keep number order to the end" "0004  New" "0006  Partial"
expect_line_before "current ADR 0002 precedes superseded ADR 0001" "0002  Tracer" "0001  Old"
expect_line_before "partially superseded ADR 0006 stays current" "0006  Partial" "0001  Old"
expect_line_before "upper-case SUPERSEDED is superseded" "0004  New" "0003  Uppercase"
expect_line_before "lower-case superseded is superseded" "0006  Partial" "0005  Lowercase"
expect_line_before "superseded ADRs keep number order" "0001  Old" "0003  Uppercase"
expect_line_before "superseded ADRs keep number order to the end" "0003  Uppercase" "0005  Lowercase"

echo "== list: title and status print as written"
dir=$work/list-text
adr "$dir/0001-renamed.md" "# ADR 0001: A title unlike the file name" "Status: **Accepted (implemented #12, #34)** · Date: 2026-01-01"
run_list "$dir"
expect_list_ok "a well-formed directory lists with exit 0"
expect_output "the title prints as written, not the file name" "A title unlike the file name"
expect_output "the bold status prints as written" "Accepted (implemented #12, #34)"
refute_output "the file name is not printed as the title" "0001-renamed"

echo "== list: a status closing on a later line"
dir=$work/list-multiline
adr "$dir/0001-multi.md" "# ADR 0001: Multi" "Status: **Accepted; implemented (#1); amended by ADR 0002"
printf '  (§5, §6)** · Date: 2026-01-01\n' >>"$dir/0001-multi.md"
run_list "$dir"
expect_list_ok "a multiline status lists with exit 0"
expect_output "the status begins with the text on the Status: line" "Accepted; implemented (#1); amended by ADR 0002"
expect_output "the wrapped status line joins the listing with a single space" "ADR 0002 (§5, §6)"

echo "== list: --current omits superseded decisions"
run_list --current "$work/list-order"
expect_list_ok "limiting to current decisions exits 0"
expect_line_count "--current lists only the current decisions" 3
expect_output "--current keeps current ADR 0002" "0002  Tracer"
expect_output "--current keeps current ADR 0004" "0004  New"
expect_output "--current keeps partially superseded ADR 0006" "0006  Partial"
refute_output "--current omits superseded ADR 0001" "0001  Old"
refute_output "--current omits superseded ADR 0003" "0003  Uppercase"
refute_output "--current omits superseded ADR 0005" "0005  Lowercase"

echo "== list: default directory"
repo=$work/list-repo
mkdir -p "$repo/tools"
cp "$script" "$repo/tools/adr.sh"
adr "$repo/doc/adr/0001-good.md" "# ADR 0001: Good" "Status: **Accepted**"
out=$(cd / && bash "$repo/tools/adr.sh" list 2>"$work/stderr") && status=0 || status=$?
err=$(<"$work/stderr")
expect_list_ok "no argument lists doc/adr at the script's repository root"
expect_output "the default directory yields the ADR" "0001  Good"

if ((failures > 0)); then
  exit 1
fi
echo "adr: all cases pass"
