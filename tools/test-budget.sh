#!/usr/bin/env bash
# Runs only the wall-clock budget tests, one package at a time. Derive the
# packages and test names from the files carrying the budget build constraint,
# so a new budget test is always included: listing tests in the package under
# the integration-only build would omit them.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

timeout="${1:-20m}"

mapfile -t files < <(grep -rlE '^//go:build.*\bbudget\b' --include='*_test.go' cmd internal | sort)
if [[ ${#files[@]} -eq 0 ]]; then
	printf 'No files carry the budget build constraint.\n' >&2
	exit 1
fi

packages=()
tests=()
for file in "${files[@]}"; do
	packages+=("./$(dirname "$file")")
	while IFS= read -r test; do
		tests+=("$test")
	done < <(sed -nE 's/^func (Test[A-Za-z0-9_]+)\(.*$/\1/p' "$file")
done
if [[ ${#tests[@]} -eq 0 ]]; then
	printf 'No budget tests found in: %s\n' "${files[*]}" >&2
	exit 1
fi

mapfile -t packages < <(printf '%s\n' "${packages[@]}" | sort -u)
mapfile -t tests < <(printf '%s\n' "${tests[@]}" | sort -u)
pattern="^($(printf '%s\n' "${tests[@]}" | paste -sd '|' -))$"

go test -count=1 -p 1 -timeout="$timeout" -tags='integration budget' -run "$pattern" "${packages[@]}"
