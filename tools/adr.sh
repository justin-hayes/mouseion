#!/usr/bin/env bash
# Reads the ADR directory. An ADR is a top-level file whose name starts with a
# four-digit number and a hyphen; its number comes from the file name, its
# title from line 1 ('# ADR NNNN: <title>') and its status from the bold text
# of the first line starting 'Status:'.
#
# `check` reports every violation at once on stderr and exits 1: two files
# sharing a number (naming both), a missing title line, a title whose number
# differs from the file name, and a missing Status: line or one with no bold
# status. A well-formed directory exits 0 silently.
#
# Usage: tools/adr.sh check [adr-directory]
#   The directory defaults to doc/adr at this script's repository root, so the
#   caller's working directory does not matter.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

usage() {
  cat <<'EOF' >&2
Usage: tools/adr.sh check [adr-directory]

Checks every ADR for a unique number, a matching '# ADR NNNN:' title line and
a bold Status: line, reporting every violation at once. The directory defaults
to doc/adr at the repository root.
EOF
}

# parse_adr <file> sets adr_number, adr_title and adr_status, and appends each
# broken rule to adr_errors. It never exits non-zero: a caller collecting
# violations must see all of them.
parse_adr() {
  local file=$1 base first status_line after
  base=$(basename "$file")
  adr_number=${base:0:4}
  adr_title=""
  adr_status=""
  adr_errors=()

  first=""
  IFS= read -r first <"$file" || true
  if [[ $first =~ ^#\ ADR\ ([0-9]{4}):\ (.*)$ ]]; then
    adr_title=${BASH_REMATCH[2]}
    if [[ ${BASH_REMATCH[1]} != "$adr_number" ]]; then
      adr_errors+=("title says ADR ${BASH_REMATCH[1]} but the file name says $adr_number")
    fi
  else
    adr_errors+=("missing title line: expected '# ADR $adr_number: <title>' on line 1")
  fi

  status_line=$(grep -m1 '^Status:' "$file" || true)
  if [[ -z $status_line ]]; then
    adr_errors+=("missing Status: line")
    return
  fi
  after=${status_line#Status:}
  if [[ $after != *'**'* ]]; then
    adr_errors+=("Status: line has no bold status")
    return
  fi
  after=${after#*\*\*}
  if [[ $after == *'**'* ]]; then
    # The bold run closes on this line; the status ends at its first '**'.
    adr_status=${after%%\*\**}
  else
    # The bold run opens here and closes on a later line; keep what this line
    # carries.
    adr_status=$after
  fi
  adr_status=${adr_status#"${adr_status%%[![:space:]]*}"}
  adr_status=${adr_status%"${adr_status##*[![:space:]]}"}
  if [[ -z $adr_status ]]; then
    adr_errors+=("Status: line has no bold status")
  fi
}

check() {
  local adir=${1:-$root/doc/adr}
  if [[ ! -d $adir ]]; then
    echo "ADR directory not found: $adir" >&2
    return 1
  fi

  local -a files=() violations=()
  local -A files_by_number=()
  local file number error

  mapfile -d '' -t files < <(
    find "$adir" -mindepth 1 -maxdepth 1 -type f -name '[0-9][0-9][0-9][0-9]-*' -print0 |
      LC_ALL=C sort -z
  )

  for file in "${files[@]}"; do
    parse_adr "$file"
    for error in "${adr_errors[@]}"; do
      violations+=("$file: $error")
    done
    files_by_number[$adr_number]="${files_by_number[$adr_number]:-}$file"$'\n'
  done

  for number in $(printf '%s\n' "${!files_by_number[@]}" | LC_ALL=C sort); do
    local -a group=()
    mapfile -t group < <(printf '%s' "${files_by_number[$number]}")
    if ((${#group[@]} > 1)); then
      local listed="" entry
      for entry in "${group[@]}"; do
        listed+=$'\n  '"$entry"
      done
      violations+=("duplicate ADR number $number:$listed")
    fi
  done

  if ((${#violations[@]} > 0)); then
    printf '%s\n' "${violations[@]}" >&2
    return 1
  fi
}

case ${1:-} in
  check)
    shift
    if (($# > 1)); then
      usage
      exit 2
    fi
    check "${1:-}"
    ;;
  *)
    usage
    exit 2
    ;;
esac
