#!/usr/bin/env bash
# Compares the dependencies Renovate extracted with the committed expected list.
#
# Usage: tools/renovate-extract-check.sh EXPECTED < extracted
#
# The extracted report and the expected list hold one "<manager>\t<file>\t<dependency>"
# triple per line; blank lines and lines starting with # are ignored. Fails when
# an expected dependency is missing and when an extracted dependency is
# unexpected. The custom-manager name in a triple is "regex", not "custom.regex".
set -euo pipefail

expected=${1:?usage: renovate-extract-check.sh EXPECTED < extracted}

if [[ ! -r "$expected" ]]; then
  printf 'cannot read %s\n' "$expected" >&2
  exit 2
fi

awk -F '\t' -v expected="$expected" '
  function show(key,    parts) {
    split(key, parts, "\t")
    return parts[1] " " parts[2] " " parts[3]
  }
  # The expected list is read in file order for stable diagnostics.
  BEGIN {
    while ((getline line < expected) > 0) {
      sub(/\r$/, "", line)
      if (line ~ /^[[:space:]]*(#|$)/) continue
      count = split(line, parts, "\t")
      if (count != 3) {
        printf "list entry is not manager<TAB>file<TAB>dependency: %s\n", line > "/dev/stderr"
        bad = 1
        continue
      }
      key = parts[1] "\t" parts[2] "\t" parts[3]
      if (!(key in wanted)) {
        wanted[key] = 1
        expected_order[++expected_count] = key
      }
    }
    close(expected)
  }
  {
    line = $0
    sub(/\r$/, "", line)
    if (line ~ /^[[:space:]]*(#|$)/) next
    count = split(line, parts, "\t")
    if (count != 3) {
      printf "extracted entry is not manager<TAB>file<TAB>dependency: %s\n", line > "/dev/stderr"
      bad = 1
      next
    }
    key = parts[1] "\t" parts[2] "\t" parts[3]
    if (!(key in extracted)) {
      extracted[key] = 1
      extracted_order[++extracted_count] = key
    }
  }
  END {
    for (i = 1; i <= extracted_count; i++) {
      key = extracted_order[i]
      if (!(key in wanted)) {
        printf "unexpected dependency extracted: %s — add \"%s\" to tools/renovate-expected.txt (reviewed pin) or change the Renovate config so it is not extracted\n", show(key), key > "/dev/stderr"
        bad = 1
      }
    }
    for (i = 1; i <= expected_count; i++) {
      key = expected_order[i]
      if (!(key in extracted)) {
        printf "missing expected dependency: %s — add it to the Renovate config (a custom manager for its file), or fix its depName in tools/renovate-expected.txt\n", show(key) > "/dev/stderr"
        bad = 1
      }
    }
    if (!bad) {
      printf "renovate-extract-check: ok (%d expected, %d extracted)\n", expected_count, extracted_count
    }
    exit bad
  }
'
