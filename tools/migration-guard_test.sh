#!/usr/bin/env bash
# Tests tools/migration-guard.sh against fixture git repositories. Every case
# commits its change, because the guard compares committed history with the
# merge base, as CI does. Nothing here touches the real migrations/ directory.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/migration-guard.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

say_ok() { echo "ok   $1"; }

say_fail() {
  local name=$1 detail=$2
  echo "FAIL $name: $detail"
  failures=$((failures + 1))
}

# fixture_git <dir> <git args>...: git in a fixture repository with a fixed
# identity, so the test does not depend on the machine's git configuration.
fixture_git() {
  git -C "$1" -c user.name=test -c user.email=test@example.com -c commit.gpgsign=false "${@:2}"
}

# repo <name>: a repository whose main branch holds a two-migration baseline and
# whose checked-out feature branch starts there, plus a copy of the guard.
# Prints the repository path.
repo() {
  local dir=$work/$1
  mkdir -p "$dir/tools" "$dir/migrations"
  cp "$script" "$dir/tools/migration-guard.sh"
  printf 'package migrations\n' >"$dir/migrations/embed.go"
  printf 'CREATE TABLE t (id integer);\n' >"$dir/migrations/000001_initialize.up.sql"
  printf 'DROP TABLE t;\n' >"$dir/migrations/000001_initialize.down.sql"
  printf 'ALTER TABLE t ADD COLUMN name text;\n' >"$dir/migrations/000002_second.up.sql"
  printf 'ALTER TABLE t DROP COLUMN name;\n' >"$dir/migrations/000002_second.down.sql"
  git -C "$dir" init -q -b main
  fixture_git "$dir" add -A
  fixture_git "$dir" commit -q -m base
  git -C "$dir" switch -q -c feature
  printf '%s\n' "$dir"
}

# commit <dir>: commits everything in the fixture repository.
commit() {
  fixture_git "$1" add -A
  fixture_git "$1" commit -q -m change
}

# run_guard <dir> [args]...: sets status, out and err.
run_guard() {
  local dir=$1
  shift
  out=$(cd "$dir" && tools/migration-guard.sh "$@" 2>"$work/stderr") && status=0 || status=$?
  err=$(<"$work/stderr")
}

# expect_pass <name>: the guard succeeds silently.
expect_pass() {
  local name=$1
  if [[ $status -eq 0 && -z $out && -z $err ]]; then
    say_ok "$name"
  else
    say_fail "$name" "exit $status, stdout [$out], stderr [$err]"
  fi
}

# expect_fail <name> <substring>...: the guard fails with a violation exit and
# stderr contains each substring.
expect_fail() {
  local name=$1 want
  shift
  if [[ $status -ne 1 ]]; then
    say_fail "$name" "expected a violation exit (1), got $status: [$err]"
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

# expect_absent <name> <substring>: stderr does not contain the substring.
expect_absent() {
  local name=$1 want=$2
  if [[ $err == *"$want"* ]]; then
    say_fail "$name" "stderr unexpectedly contains [$want]: [$err]"
  else
    say_ok "$name"
  fi
}

# expect_usage <name>: the guard fails with a usage exit.
expect_usage() {
  local name=$1
  if [[ $status -eq 2 && $err == *Usage:* ]]; then
    say_ok "$name"
  else
    say_fail "$name" "expected a usage exit (2), got $status: [$err]"
  fi
}

echo "== unchanged history"
dir=$(repo unchanged)
printf 'unrelated\n' >"$dir/README.md"
commit "$dir"
run_guard "$dir" main
expect_pass "a change outside migrations/ passes"
run_guard "$dir"
expect_pass "the base defaults to main"

echo "== a base branch that moved on after the fork"
dir=$(repo advanced)
git -C "$dir" switch -q main
printf 'later\n' >"$dir/README.md"
commit "$dir"
git -C "$dir" switch -q feature
run_guard "$dir" main
expect_pass "the merge base is compared, not the base branch tip"

echo "== new migrations"
dir=$(repo added)
printf 'ALTER TABLE t ADD COLUMN added text;\n' >"$dir/migrations/000003_added.up.sql"
printf 'ALTER TABLE t DROP COLUMN added;\n' >"$dir/migrations/000003_added.down.sql"
commit "$dir"
run_guard "$dir" main
expect_pass "a new migration pair passes"

echo "== malformed migration names"
for bad in 00003_short.up.sql 000003_Upper.up.sql 000003_dash-name.up.sql 000003_missing.sql; do
  dir=$(repo "malformed-$bad")
  printf 'SELECT 1;\n' >"$dir/migrations/$bad"
  commit "$dir"
  run_guard "$dir" main
  expect_fail "a misnamed migration fails and names it: $bad" \
    "migrations/$bad" "name must be" "Name each migration"
  expect_absent "a misnamed migration gets naming advice only: $bad" "Add a new migration"
done

echo "== unpaired migrations"
dir=$(repo up-only)
printf 'ALTER TABLE t ADD COLUMN only text;\n' >"$dir/migrations/000003_only.up.sql"
commit "$dir"
run_guard "$dir" main
expect_fail "an up file without its down file fails and names it" \
  "migrations/000003_only.up.sql" "version 000003 has no .down.sql" \
  "Add the missing .up.sql or .down.sql file"
expect_absent "an unpaired migration does not get immutability advice" "Add a new migration"

dir=$(repo down-only)
printf 'ALTER TABLE t DROP COLUMN only;\n' >"$dir/migrations/000003_only.down.sql"
commit "$dir"
run_guard "$dir" main
expect_fail "a down file without its up file fails and names it" \
  "migrations/000003_only.down.sql" "version 000003 has no .up.sql" \
  "Add the missing .up.sql or .down.sql file"

echo "== duplicate version"
dir=$(repo duplicate-version)
for direction in up down; do
  printf 'SELECT 1;\n' >"$dir/migrations/000003_alpha.$direction.sql"
  printf 'SELECT 1;\n' >"$dir/migrations/000003_beta.$direction.sql"
done
commit "$dir"
run_guard "$dir" main
expect_fail "two names sharing a version fail and name the version" \
  "version 000003" "000003_alpha" "000003_beta" "each version appears once" \
  "Give each version its own six-digit number"
expect_absent "a duplicate version gets numbering advice only" "Add a new migration"

echo "== a Go file with a migration-like name is ignored"
dir=$(repo go-extension)
printf 'package migrations\n' >"$dir/migrations/000003_not_a_migration.go"
commit "$dir"
run_guard "$dir" main
expect_pass "a .go file is ignored even when its name looks like a migration"

echo "== edited migration"
dir=$(repo edited)
printf 'ALTER TABLE t ADD COLUMN other text;\n' >"$dir/migrations/000002_second.up.sql"
commit "$dir"
run_guard "$dir" main
expect_fail "editing a shipped migration fails and names it" \
  "migrations/000002_second.up.sql" "modified" "Add a new migration"

echo "== edited baseline"
dir=$(repo baseline)
printf -- '-- rewritten\n' >>"$dir/migrations/000001_initialize.up.sql"
commit "$dir"
run_guard "$dir" main
expect_fail "editing the baseline fails and names it" \
  "migrations/000001_initialize.up.sql" "modified" "Add a new migration"

echo "== deleted migration"
dir=$(repo deleted)
git -C "$dir" rm -q migrations/000002_second.down.sql
commit "$dir"
run_guard "$dir" main
expect_fail "deleting a shipped migration fails and names it" \
  "migrations/000002_second.down.sql" "deleted" "Add a new migration"

echo "== renamed migration"
dir=$(repo renamed)
git -C "$dir" mv migrations/000002_second.up.sql migrations/000003_renamed.up.sql
commit "$dir"
run_guard "$dir" main
expect_fail "renaming a shipped migration fails and names the old path" \
  "migrations/000002_second.up.sql" "deleted" "Add a new migration"

echo "== every violation in one run"
dir=$(repo several)
printf -- '-- rewritten\n' >>"$dir/migrations/000001_initialize.up.sql"
git -C "$dir" rm -q migrations/000002_second.down.sql
commit "$dir"
run_guard "$dir" main
expect_fail "every offending file is named together" \
  "migrations/000001_initialize.up.sql" "migrations/000002_second.down.sql" "Add a new migration"

echo "== non-SQL files in migrations/ are ignored"
dir=$(repo go-file)
printf 'package migrations\n\n// changed\n' >"$dir/migrations/embed.go"
commit "$dir"
run_guard "$dir" main
expect_pass "editing a Go helper in migrations/ passes by extension"

echo "== the repository's own migrations"
run_guard "$(dirname "$script")/.." HEAD
expect_pass "the repository's own migrations/ pass"

echo "== errors and usage"
dir=$(repo errors)
run_guard "$dir" does-not-exist
if [[ $status -eq 2 && $err == *does-not-exist* ]]; then
  say_ok "an unknown base fails with an error naming it"
else
  say_fail "an unknown base fails with an error naming it" "exit $status, stderr [$err]"
fi
run_guard "$dir" main extra
expect_usage "too many arguments print usage"

if ((failures > 0)); then
  exit 1
fi
echo "migration-guard: all cases pass"
