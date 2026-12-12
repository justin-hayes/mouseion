#!/usr/bin/env bash
# Fails when `go mod tidy` would rewrite go.mod or go.sum, printing the diff.
#
# `go mod tidy -diff` prints the changes tidy would make and exits non-zero
# without touching either file, so a check never dirties the working tree. The
# module root is this script's parent directory, so the target works from any
# checkout.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

if report=$(go mod tidy -diff 2>&1); then
  exit 0
fi

printf '%s\n' "$report" >&2
echo "go.mod or go.sum is not tidy; run 'go mod tidy' and commit the result." >&2
exit 1
