#!/usr/bin/env bash
# Compares the dependencies Renovate extracted with the committed expected list.
#
# Usage: tools/renovate-extract-check.sh EXPECTED ALLOWLIST < extracted
#
# The extracted report and both lists hold one "<manager>\t<file>\t<dependency>"
# triple per line; blank lines and lines starting with # are ignored. The
# expected list is the complete end state. The allowlist names the expected
# dependencies Renovate does not extract yet, so a later ticket can delete its
# entry. Fails when an expected dependency is missing and not allowlisted, when
# an extracted dependency is unexpected, when an allowlisted dependency is now
# extracted (stale), and when an allowlist entry is not in the expected list.
# The custom-manager name in a triple is "regex", not "custom.regex".
set -euo pipefail

expected=${1:?usage: renovate-extract-check.sh EXPECTED ALLOWLIST < extracted}
allowlist=${2:?usage: renovate-extract-check.sh EXPECTED ALLOWLIST < extracted}

for list in "$expected" "$allowlist"; do
  if [[ ! -r "$list" ]]; then
    printf 'cannot read %s\n' "$list" >&2
    exit 2
  fi
done

awk -F '\t' -v expected="$expected" -v allowlist="$allowlist" '
  # load reads one list into wanted[], in file order for stable diagnostics.
  function load(file, into, order,    line, parts, count, key, i) {
    while ((getline line < file) > 0) {
      sub(/\r$/, "", line)
      if (line ~ /^[[:space:]]*(#|$)/) continue
      count = split(line, parts, "\t")
      if (count != 3) {
        printf "list entry is not manager<TAB>file<TAB>dependency: %s\n", line > "/dev/stderr"
        bad = 1
        continue
      }
      key = parts[1] "\t" parts[2] "\t" parts[3]
      if (!(key in into)) {
        into[key] = 1
        order[++loaded] = key
      }
    }
    close(file)
    return loaded
  }
  function show(key,    parts) {
    split(key, parts, "\t")
    return parts[1] " " parts[2] " " parts[3]
  }
  BEGIN {
    expected_count = load(expected, wanted, expected_order)
    loaded = 0
    allowlist_count = load(allowlist, allowed, allowlist_order)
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
    for (i = 1; i <= allowlist_count; i++) {
      key = allowlist_order[i]
      if (!(key in wanted)) {
        printf "allowlist entry is not in the expected list: %s — add it to tools/renovate-expected.txt, or delete it from tools/renovate-extract-allowlist.txt\n", show(key) > "/dev/stderr"
        bad = 1
      }
    }
    for (i = 1; i <= extracted_count; i++) {
      key = extracted_order[i]
      if (!(key in wanted)) {
        printf "unexpected dependency extracted: %s — add \"%s\" to tools/renovate-expected.txt (reviewed pin) or change the Renovate config so it is not extracted\n", show(key), key > "/dev/stderr"
        bad = 1
      }
    }
    for (i = 1; i <= expected_count; i++) {
      key = expected_order[i]
      if (!(key in extracted) && !(key in allowed)) {
        printf "missing expected dependency: %s — add it to the Renovate config (a custom manager for its file), or fix its depName in tools/renovate-expected.txt\n", show(key) > "/dev/stderr"
        bad = 1
      }
    }
    for (i = 1; i <= allowlist_count; i++) {
      key = allowlist_order[i]
      if (key in extracted) {
        printf "stale allowlist entry (now extracted): %s — delete it from tools/renovate-extract-allowlist.txt\n", show(key) > "/dev/stderr"
        bad = 1
      }
    }
    if (!bad) {
      printf "renovate-extract-check: ok (%d expected, %d extracted, %d allowlisted)\n", expected_count, extracted_count, allowlist_count
    }
    exit bad
  }
'
