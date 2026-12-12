#!/usr/bin/env bash
# Fails when a pull request edits, deletes or renames a migration that already
# exists at its merge base. Shipped migrations are immutable, including
# migrations/000001_initialize.{up,down}.sql: a schema change goes into a new
# migration. Renames count as deletions because the diff runs with --no-renames,
# so the old path is named.
#
# It also checks every migration in the working tree against the naming and
# pairing rules, because golang-migrate silently ignores a misnamed file while
# sqlc's schema input and the embed directive still read it: each file is
# <six-digit version>_<snake_case name>.up.sql or .down.sql, each version
# appears once, and every version has both directions.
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
# offending file. Each violation also marks the advice that applies to its rule,
# so the footer never tells a naming error to avoid editing a shipped migration.
violations=()
declare -A hints=()

# add_violation <message> <hint class>: records one violation.
add_violation() {
  violations+=("$1")
  hints[$2]=1
}

# advice prints one line for each rule class that was violated, in a fixed
# order.
advice() {
  local class
  for class in immutable name duplicate pairing; do
    [[ -n ${hints[$class]:-} ]] || continue
    case $class in
      immutable) echo "Add a new migration instead of editing, deleting or renaming a shipped one." ;;
      name) echo "Name each migration <six-digit version>_<snake_case name>.<up|down>.sql." ;;
      duplicate) echo "Give each version its own six-digit number; a version appears once." ;;
      pairing) echo "Add the missing .up.sql or .down.sql file for every version." ;;
    esac
  done
}

if ! diff=$(git diff --no-renames --name-status "$base...HEAD" -- migrations 2>&1); then
  printf '%s\n' "$diff" >&2
  echo "migration-guard: cannot compare migrations/ with '$base'; pass a commit or branch that exists." >&2
  exit 2
fi

while IFS=$'\t' read -r status path; do
  [[ $path == *.sql ]] || continue
  case $status in
    A) ;;
    D) add_violation "$path: deleted; a shipped migration is immutable" immutable ;;
    M | T) add_violation "$path: modified; a shipped migration is immutable" immutable ;;
    *) add_violation "$path: changed ($status); a shipped migration is immutable" immutable ;;
  esac
done <<<"$diff"

# Naming and pairing are properties of the whole tree, not of the diff: a
# misnamed file golang-migrate would ignore still reaches sqlc and the embed
# directive. Only *.sql files count; the Go helpers are ignored by extension.
shopt -s nullglob
migration_files=(migrations/*.sql)
shopt -u nullglob

declare -A first_file=() first_name=() has_up=() has_down=() duplicate=()

for path in "${migration_files[@]}"; do
  name=${path#migrations/}
  if [[ ! $name =~ ^([0-9]{6})_([a-z0-9_]+)\.(up|down)\.sql$ ]]; then
    add_violation "$path: name must be <six-digit version>_<snake_case name>.<up|down>.sql" name
    continue
  fi
  version=${BASH_REMATCH[1]}
  direction=${BASH_REMATCH[3]}
  stem=${name%%.*}
  if [[ -z ${first_name[$version]+set} ]]; then
    first_name[$version]=$stem
    first_file[$version]=$path
  elif [[ ${first_name[$version]} != "$stem" && -z ${duplicate[$version]+set} ]]; then
    add_violation "version $version: used by both ${first_name[$version]} and $stem; each version appears once" duplicate
    duplicate[$version]=1
  fi
  if [[ $direction == up ]]; then
    has_up[$version]=1
  else
    has_down[$version]=1
  fi
done

for version in "${!first_file[@]}"; do
  if [[ -z ${has_up[$version]+set} ]]; then
    add_violation "${first_file[$version]}: version $version has no .up.sql file" pairing
  fi
  if [[ -z ${has_down[$version]+set} ]]; then
    add_violation "${first_file[$version]}: version $version has no .down.sql file" pairing
  fi
done

if ((${#violations[@]} > 0)); then
  printf '%s\n' "${violations[@]}" >&2
  advice >&2
  exit 1
fi
