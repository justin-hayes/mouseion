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
# `list` prints one line per ADR: number, title and status as written. Current
# decisions come first in number order, then superseded ones; a status starting
# with 'Superseded' (case-insensitive) is superseded, while 'Partially
# superseded' stays current. `--current` lists only current decisions.
#
# Usage: tools/adr.sh check [adr-directory]
#        tools/adr.sh list [--current] [adr-directory]
#   The directory defaults to doc/adr at this script's repository root, so the
#   caller's working directory does not matter.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

usage() {
  cat <<'EOF' >&2
Usage: tools/adr.sh check [adr-directory]
       tools/adr.sh list [--current] [adr-directory]

Checks every ADR for a unique number, a matching '# ADR NNNN:' title line and
a bold Status: line, reporting every violation at once; a well-formed directory
exits 0 silently.

Lists every ADR's number, title and status as written, current decisions first
in number order and superseded ones after. An ADR is superseded when its status
starts with 'Superseded' (case-insensitive); 'Partially superseded' stays
current. --current lists only current decisions.

The directory defaults to doc/adr at the repository root.
EOF
}

# read_adr_files <dir> sets the global adr_files array to the top-level ADR
# files, ordered by file name so number order is the listing order.
read_adr_files() {
  adr_files=()
  mapfile -d '' -t adr_files < <(
    find "$1" -mindepth 1 -maxdepth 1 -type f -name '[0-9][0-9][0-9][0-9]-*' -print0 |
      LC_ALL=C sort -z
  )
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

  local -a violations=()
  local -A files_by_number=()
  local file number error

  read_adr_files "$adir"

  for file in "${adr_files[@]}"; do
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

list() {
  local current_only=0
  while [[ ${1:-} == -* ]]; do
    case $1 in
      --current) current_only=1 ;;
      *)
        echo "Unknown option: $1" >&2
        usage
        return 2
        ;;
    esac
    shift
  done
  if (($# > 1)); then
    usage
    return 2
  fi

  local adir=${1:-$root/doc/adr}
  if [[ ! -d $adir ]]; then
    echo "ADR directory not found: $adir" >&2
    return 1
  fi

  local -a current=() superseded=()
  local file line
  read_adr_files "$adir"
  for file in "${adr_files[@]}"; do
    parse_adr "$file"
    line=$(printf '%s  %s — %s' "$adr_number" "$adr_title" "$adr_status")
    if [[ ${adr_status,,} == superseded* ]]; then
      superseded+=("$line")
    else
      current+=("$line")
    fi
  done
  if ((${#current[@]} > 0)); then
    printf '%s\n' "${current[@]}"
  fi
  if ((!current_only)) && ((${#superseded[@]} > 0)); then
    printf '%s\n' "${superseded[@]}"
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
  list)
    shift
    list "$@"
    ;;
  *)
    usage
    exit 2
    ;;
esac
