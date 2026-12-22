#!/usr/bin/env bash
# Every tracked file that defines a quality gate must be owned in CODEOWNERS,
# so a change to a gate cannot be auto-merged without human review. The gate
# patterns below are the declared list; CODEOWNERS is the authority on who
# reviews them.
#
# The check follows CODEOWNERS pattern semantics: a leading '/' anchors a
# pattern to the repository root, a pattern without a slash matches that name
# at any depth, a pattern naming a directory covers everything under it, a
# trailing '/' matches only a directory, '*' stays within one path segment and
# '**' crosses segments. The last matching rule wins, as on GitHub: a matching
# rule with no owner removes coverage, so only a last match that names an owner
# covers a file.
#
# Usage: tools/codeowners-check.sh [CODEOWNERS-file] [tracked-file-list]
#   Both default to this script's repository root: .github/CODEOWNERS and the
#   output of `git ls-files`. The second argument reads newline-delimited paths,
#   which lets tests drive the check with fixture inputs.
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

# Gate-defining paths. Add a new gate file to both this list and
# .github/CODEOWNERS; the human-review boundary documents in AGENTS.md and
# doc/autonomous-change-policy.md name the same set.
gate_patterns=(
  '/.golangci.yml'
  '/.gremlins.yaml'
  '/Makefile'
  '/renovate.json5'
  '/sonar-project.properties'
  '/sqlc.yaml'
  '/tools/**'
  '/e2e/playwright.config.ts'
  '/e2e/package.json'
  '/e2e/package-lock.json'
  '/koreader/.busted'
  '/koreader/.luacheckrc'
  '/calibre-plugin/pyproject.toml'
  '/doc/development.md'
  '/doc/autonomous-change-policy.md'
  '**/Dockerfile*'
)

usage() {
  cat <<'EOF' >&2
Usage: tools/codeowners-check.sh [CODEOWNERS-file] [tracked-file-list]

Fails when a tracked file matching a declared gate-defining pattern has no
CODEOWNERS rule. The CODEOWNERS file defaults to .github/CODEOWNERS and the
file list to `git ls-files`, both at the repository root.
EOF
}

# glob_to_regex <pattern> appends the pattern's regular expression to the
# pattern_regex_result out-parameter. '*' matches within a path segment, '**'
# crosses them, and '?' matches one non-slash character.
glob_to_regex() {
  local pattern=$1 i=0 char
  while ((i < ${#pattern})); do
    char=${pattern:i:1}
    case $char in
      '*')
        if [[ ${pattern:i:2} == '**' ]]; then
          if [[ ${pattern:i:3} == '**/' ]]; then
            pattern_regex_result+='(.*/)?'
            i=$((i + 3))
          else
            pattern_regex_result+='.*'
            i=$((i + 2))
          fi
        else
          pattern_regex_result+='[^/]*'
          i=$((i + 1))
        fi
        ;;
      '?')
        pattern_regex_result+='[^/]'
        i=$((i + 1))
        ;;
      '.' | '+' | '(' | ')' | '[' | ']' | '{' | '}' | '^' | '$' | '|' | \\)
        pattern_regex_result+="\\$char"
        i=$((i + 1))
        ;;
      *)
        pattern_regex_result+=$char
        i=$((i + 1))
        ;;
    esac
  done
}

# pattern_regex <pattern> sets the pattern_regex_result out-parameter to the
# anchored expression a repository-relative path must match. A trailing slash
# requires a directory; a pattern without one also matches a directory of that
# name and everything under it, as on GitHub.
pattern_regex() {
  local pattern=$1 directory=0
  pattern_regex_result=''
  if [[ $pattern == */ ]]; then
    directory=1
    pattern=${pattern%/}
  fi
  if [[ $pattern == /* ]]; then
    pattern_regex_result+='^'
    pattern=${pattern#/}
  elif [[ $pattern != */* ]]; then
    pattern_regex_result+='(^|.*/)'
  else
    pattern_regex_result+='^'
  fi
  glob_to_regex "$pattern"
  if ((directory)); then
    pattern_regex_result+='/'
  else
    pattern_regex_result+='(/.*)?$'
  fi
}

# matches_rule <file> <rule>: a repository-relative path matches the
# CODEOWNERS pattern.
matches_rule() {
  local file=$1 rule=$2
  pattern_regex "$rule"
  [[ $file =~ $pattern_regex_result ]]
}

# read_codeowners <file> fills codeowners_patterns with the pattern of every
# rule and codeowners_owned with 1 when that rule names an owner, 0 when it
# does not, ignoring blank lines and comments.
read_codeowners() {
  codeowners_patterns=()
  codeowners_owned=()
  local line pattern owners
  while IFS= read -r line || [[ -n $line ]]; do
    line=${line%$'\r'}
    line=${line#"${line%%[![:space:]]*}"}
    [[ -z $line || $line == '#'* ]] && continue
    pattern=${line%%[[:space:]]*}
    owners=${line#"$pattern"}
    owners=${owners#"${owners%%[![:space:]]*}"}
    codeowners_patterns+=("$pattern")
    # A line with no owner is a real rule: on GitHub it removes coverage.
    if [[ -n $owners ]]; then
      codeowners_owned+=(1)
    else
      codeowners_owned+=(0)
    fi
  done <"$1"
}

check() {
  local codeowners=$1 files=$2
  if [[ ! -f $codeowners ]]; then
    echo "CODEOWNERS file not found: $codeowners" >&2
    return 1
  fi
  if [[ -n $files && ! -f $files ]]; then
    echo "tracked-file list not found: $files" >&2
    return 1
  fi

  local -a tracked=()
  if [[ -n $files ]]; then
    mapfile -t tracked <"$files"
  else
    local listed
    if ! listed=$(git -C "$root" ls-files); then
      echo "could not list tracked files in $root" >&2
      return 1
    fi
    mapfile -t tracked <<<"$listed"
  fi

  local -a codeowners_patterns=() codeowners_owned=()
  read_codeowners "$codeowners"

  local -a uncovered=()
  local file gate rule i last_rule last_owned
  for file in "${tracked[@]}"; do
    [[ -n $file ]] || continue
    gate=''
    for rule in "${gate_patterns[@]}"; do
      if matches_rule "$file" "$rule"; then
        gate=$rule
        break
      fi
    done
    [[ -n $gate ]] || continue
    # The last matching rule wins, so an ownerless later rule removes coverage.
    last_rule=''
    last_owned=0
    for ((i = 0; i < ${#codeowners_patterns[@]}; i++)); do
      rule=${codeowners_patterns[i]}
      if matches_rule "$file" "$rule"; then
        last_rule=$rule
        last_owned=${codeowners_owned[i]}
      fi
    done
    if [[ -z $last_rule ]]; then
      uncovered+=("$file matches gate pattern $gate but no CODEOWNERS rule covers it")
    elif ((!last_owned)); then
      uncovered+=("$file matches gate pattern $gate but its last matching CODEOWNERS rule ($last_rule) has no owner")
    fi
  done

  if ((${#uncovered[@]} > 0)); then
    printf '%s\n' "${uncovered[@]}" >&2
    echo "Add new gate-defining files to the list in tools/codeowners-check.sh and to .github/CODEOWNERS." >&2
    return 1
  fi
}

if (($# > 2)); then
  usage
  exit 2
fi

check "${1:-$root/.github/CODEOWNERS}" "${2:-}"
