#!/usr/bin/env bash
# Fails when a pull request edits, deletes or renames a migration that already
# exists at its merge base. Shipped migrations are immutable, including
# migrations/000001_initialize.{up,down}.sql: a schema change goes into a new
# migration. Renames count as deletions because the diff runs with --no-renames,
# so the old path is named.
#
# Only *.sql files count; the Go helpers in migrations/ are ignored by
# extension, and a new migration file is always fine.
#
# Usage: tools/migration-guard.sh [base]
#   base is a ref or commit, defaulting to main. The guard compares the merge
#   base of base and HEAD with HEAD, so a base branch that moved on after the
#   fork still shows only this branch's changes. CI passes the pull request's
#   base commit.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

base=${1:-main}

usage() {
  echo "Usage: tools/migration-guard.sh [base]" >&2
  echo "The base defaults to main; CI passes the pull request's base commit." >&2
}

if (($# > 1)) || [[ $base == -* ]]; then
  usage
  exit 2
fi

# Every violation is collected and reported together, so one run names every
# offending file.
violations=()

if ! diff=$(git diff --no-renames --name-status "$base...HEAD" -- migrations 2>&1); then
  printf '%s\n' "$diff" >&2
  echo "migration-guard: cannot compare migrations/ with '$base'; pass a commit or branch that exists." >&2
  exit 2
fi

while IFS=$'\t' read -r status path; do
  [[ $path == *.sql ]] || continue
  case $status in
    A) ;;
    D) violations+=("$path: deleted; a shipped migration is immutable") ;;
    M | T) violations+=("$path: modified; a shipped migration is immutable") ;;
    *) violations+=("$path: changed ($status); a shipped migration is immutable") ;;
  esac
done <<<"$diff"

if ((${#violations[@]} > 0)); then
  printf '%s\n' "${violations[@]}" >&2
  echo "Add a new migration instead of editing, deleting or renaming a shipped one." >&2
  exit 1
fi
