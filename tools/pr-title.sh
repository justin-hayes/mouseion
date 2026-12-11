#!/usr/bin/env bash
# Fails when a pull request title is not a Conventional Commit
# (`type(scope)!: summary`). A squash merge uses the pull request title as the
# commit message on main, so the title is the only place this convention can be
# enforced before the commit exists.
#
# A pull request title is attacker-controlled text: pass it as a quoted
# argument, never interpolate it into a shell command. CI passes it through an
# environment variable.
#
# Usage: tools/pr-title.sh "<pull request title>"
set -euo pipefail

readonly allowed_types='feat, fix, refactor, perf, test, docs, build, ci, chore, revert'
readonly shape='type(scope)!: summary'
# scope and ! are optional; a colon and one space separate the type from a
# non-empty summary.
readonly pattern='^(feat|fix|refactor|perf|test|docs|build|ci|chore|revert)(\([A-Za-z0-9._-]+\))?!?: [^[:space:]].*$'

if (($# != 1)); then
  echo "usage: tools/pr-title.sh \"<pull request title>\"" >&2
  exit 2
fi

title=$1
if [[ $title =~ $pattern ]]; then
  echo "The pull request title is a Conventional Commit."
  exit 0
fi

cat >&2 <<EOF
error: the pull request title is not a Conventional Commit:
  $title

Expected: $shape
  - type is one of: $allowed_types
  - scope is optional; the breaking-change ! is optional
  - a colon and a space separate the type from the summary
  - the summary must not be empty

A squash merge uses the pull request title as the commit message on main.
Edit the title to follow the convention.
EOF
exit 1
