#!/usr/bin/env bash
# Fails when a forbidigo exclusion under linters.exclusions.rules in
# .golangci.yml has no text: matcher. forbidigo reports every forbidden pattern
# under one linter name, so an exclusion without text: silences every rule,
# including ones added later; with text: it relaxes only the rule whose message
# it names. Prints each offending rule's file and line on stderr.
#
# Usage: tools/forbidigo-exclusions-check.sh [.golangci.yml]
set -euo pipefail

config=${1:-.golangci.yml}

if [[ ! -f "$config" ]]; then
  echo "$config: no such file" >&2
  exit 2
fi

# The parser reads the block style .golangci.yml uses: two-space indentation,
# rules as "      - " items, their keys at eight spaces and the linters list
# at ten. It stops with status 2 when it finds no rules list, so a reformatted
# file fails instead of passing unchecked.
awk -v file="$config" '
  function flush() {
    if (start && forbidigo && !text) {
      printf "%s:%d: forbidigo exclusion has no text: matcher; name the rule it relaxes by its message\n", file, start > "/dev/stderr"
      bad++
    }
    start = 0; forbidigo = 0; text = 0; inlinters = 0
  }
  # key handles one rule key with its value, from an item line or a key line.
  function key(line) {
    inlinters = 0
    if (line ~ /^text:/) text = 1
    if (line ~ /^linters:[[:space:]]*$/) inlinters = 1
    if (line ~ /^linters:[[:space:]]*\[.*forbidigo/) forbidigo = 1
  }
  /^[[:space:]]*(#.*)?$/ { next }
  /^[^[:space:]]/ { flush(); top = $0; section = ""; next }
  top !~ /^linters:/ { next }
  /^  [^[:space:]]/ { flush(); section = ($0 ~ /^  exclusions:/) ? "exclusions" : ""; rules = 0; next }
  section != "exclusions" { next }
  /^    [^[:space:]]/ { flush(); rules = ($0 ~ /^    rules:/); if (rules) found = 1; next }
  !rules { next }
  /^      - / { flush(); start = NR; line = $0; sub(/^      - /, "", line); key(line); next }
  /^        [^[:space:]-]/ { line = $0; sub(/^        /, "", line); key(line); next }
  inlinters && /^          - forbidigo[[:space:]]*(#.*)?$/ { forbidigo = 1; next }
  END {
    flush()
    if (!found) {
      printf "%s: no linters.exclusions.rules list found\n", file > "/dev/stderr"
      exit 2
    }
    exit (bad > 0 ? 1 : 0)
  }
' "$config"
