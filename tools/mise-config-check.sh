#!/usr/bin/env bash
# mise.toml holds only min_version and a [tools] table of exact version strings
# (ADR 0189 §2), and no tool in that table is pinned again outside mise (ADR
# 0189 §10). Each offending key or duplicate pin is named on stderr: exit 1 for
# a shape or duplicate violation, 2 for a config that cannot be parsed, 0 when
# the file is absent (a fixture repository without one) or both rules pass. The
# check is pure shell and awk, so CI's Changes job runs it without mise
# installed.
#
# Duplicate matchers (ADR 0189 §10), name-based and never version-equality
# (node 20 vs 20.20.2, sqlc v1.31.1 vs 1.31.1):
#   Makefile              <TOOL>_VERSION assignment lines (=, :=, ?=, +=, ::=).
#   .github/workflows     the version input of the tool's setup action
#                         (astral-sh/setup-uv version, actions/setup-node
#                         node-version, sqlc-dev/setup-sqlc sqlc-version,
#                         golangci/golangci-lint-action version), and a release
#                         download naming the tool (`gh release download`, or a
#                         curl/wget of a /releases/download/ URL).
#   tools/*.sh            <tool>_version= and <tool>_sha256= checksum-table
#                         lines; a script's own `gh release download` line is
#                         not counted again.
# The exact-version rule allows MAJOR.MINOR because some tools' exact releases
# use two segments (protoc 29.3); a two-segment prefix such as uv = "0.13" is
# caught by `make check-mise-lock`, not here: the lock records the exact
# patch, so the check fails with `uv@0.13 is not in the lockfile`.
# The [tools] key is the match token, except "github:tailwindlabs/tailwindcss"
# matches `tailwind` in build-frontend-css.sh. Dockerfiles, Markdown, mise.toml
# itself, bin/mise, doc/, e2e/, koreader/, calibre-plugin/, this check and its
# fixture tests are never read. Only [tools] keys match, so daisyUI, EPUBCheck,
# templ and the other non-mise tools stay outside this check.
#
# Duplicates are allowed only through tools/mise-config-allowlist.txt, with one
# <path> <tool> <reason> entry per occurrence. An unlisted duplicate and a
# stale entry both fail, so each cutover deletes its entries with its pins.
#
# Usage: tools/mise-config-check.sh [REPO-ROOT]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
tmp=""

usage() {
  cat <<'EOF' >&2
Usage: tools/mise-config-check.sh [REPO-ROOT]

Fails when REPO-ROOT/mise.toml holds anything beyond min_version and a [tools]
table of plain version strings (ADR 0189 §2). REPO-ROOT defaults to this
script's repository root.
EOF
}

# check_shape <config> reports every key outside the allowed shape, and exits 2
# when the file is not key = value lines and [table] headers. It parses the text
# rather than the TOML grammar, so it deliberately accepts the config's block
# style and rejects anything it does not recognise.
check_shape() {
  local config=$1
  awk -v file="$config" '
    function trim(s) {
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", s)
      return s
    }
    function report(lineno, msg) {
      printf "%s:%d: %s\n", file, lineno, msg > "/dev/stderr"
      bad++
    }
    function report_whole(msg) {
      printf "%s: %s\n", file, msg > "/dev/stderr"
      bad++
    }
    # plain_string is true for a single quoted TOML string and false for a
    # table, an array, a bare number or boolean.
    function plain_string(v,   q, inner) {
      q = substr(v, 1, 1)
      if (q != "\"" && q != "'"'"'") return 0
      if (length(v) < 2 || substr(v, length(v), 1) != q) return 0
      inner = substr(v, 2, length(v) - 2)
      if (q == "\"") return index(inner, "\"") == 0
      return index(inner, "'"'"'") == 0
    }
    # exact_version is true for a plain string holding a complete version and
    # nothing else: it rejects latest, lts, a range or a template such as
    # {{ env.UV_VERSION }} (ADR 0189 §2).
    function exact_version(v,   inner) {
      inner = substr(v, 2, length(v) - 2)
      return inner ~ /^[0-9]+(\.[0-9]+)+([-+][0-9A-Za-z][0-9A-Za-z.-]*)?$/
    }
    # uncomment drops a trailing # comment, ignoring # inside a quoted value.
    function uncomment(line,   i, n, q, c) {
      n = length(line); q = ""
      for (i = 1; i <= n; i++) {
        c = substr(line, i, 1)
        if (q == "") {
          if (c == "\"" || c == "'"'"'") q = c
          else if (c == "#") return substr(line, 1, i - 1)
        } else if (q == "\"" && c == "\\") {
          i++
        } else if (c == q) {
          q = ""
        }
      }
      return line
    }
    # depth_delta counts the {, [ that open and the }, ] that close a value, so
    # a multi-line inline table or array is skipped after its first line.
    function depth_delta(s,   d, t) {
      t = s; d = gsub(/\{/, "{", t) + gsub(/\[/, "[", t)
      t = s; d -= gsub(/\}/, "}", t) + gsub(/\]/, "]", t)
      return d
    }
    # bare_key is true for an unquoted TOML key, dotted or not. Backend names
    # such as "github:owner/repo" are quoted (mise rejects the unquoted form),
    # but accepting the characters here keeps a typo a shape violation rather
    # than a parse error.
    function bare_key(k) {
      return k ~ /^[A-Za-z0-9_:/-]+(\.[A-Za-z0-9_:/-]+)*$/
    }
    function quoted_key(k) {
      return k ~ /^"[^"]*"$/ || k ~ /^'"'"'[^'"'"']*'"'"'$/
    }

    BEGIN {
      section = ""; skip = 0; bad = 0; parse_error = 0; content = 0
      tools_seen = 0; min_seen = 0
    }

    {
      line = $0
      sub(/\r$/, "", line)

      if (skip > 0) {
        skip += depth_delta(line)
        if (skip < 0) skip = 0
        next
      }
      if (line ~ /^[[:space:]]*(#.*)?$/) next

      if (line ~ /^[[:space:]]*\[\[/) {
        content = 1
        h = line
        sub(/^[[:space:]]*\[+/, "", h)
        sub(/\].*$/, "", h)
        h = trim(h)
        report(NR, "[[" h "]] is not allowed; mise.toml may hold only min_version and a [tools] table of plain version strings (ADR 0189 §2)")
        section = "skip"
        next
      }

      if (line ~ /^[[:space:]]*\[/) {
        content = 1
        h = line
        sub(/^[[:space:]]*\[+/, "", h)
        sub(/\].*$/, "", h)
        h = trim(h)
        if (h == "tools") {
          section = "tools"; tools_seen = 1
        } else if (h ~ /^tools\./) {
          report(NR, "[" h "] is not allowed; a tool is one plain version string in [tools], not a sub-table (ADR 0189 §2)")
          section = "skip"
        } else if (h == "") {
          parse_error = 1
          printf "%s:%d: malformed mise.toml: empty table header\n", file, NR > "/dev/stderr"
          section = "skip"
        } else {
          report(NR, "[" h "] is not allowed; mise.toml may hold only min_version and [tools] with plain version strings (ADR 0189 §2)")
          section = "skip"
        }
        next
      }

      eq = index(line, "=")
      if (eq == 0) {
        parse_error = 1
        printf "%s:%d: malformed mise.toml: expected a key = value line or a [table] header\n", file, NR > "/dev/stderr"
        next
      }
      content = 1
      key = trim(substr(line, 1, eq - 1))
      value = trim(uncomment(substr(line, eq + 1)))

      if (section == "skip") next

      if (!bare_key(key) && !quoted_key(key)) {
        parse_error = 1
        printf "%s:%d: malformed mise.toml: unsupported key %s\n", file, NR, key > "/dev/stderr"
        next
      }

      if (section == "tools") {
        # A quoted key is one tool, dots included; only a bare dotted key is
        # the [tools.<name>] sub-table form.
        if (!quoted_key(key) && key ~ /\./) {
          report(NR, "[tools] " key " is a sub-table key; a tool is one plain version string (ADR 0189 §2)")
          next
        }
        if (!plain_string(value)) {
          why = "not a plain string"
          if (substr(value, 1, 1) == "{") why = "an inline table"
          else if (substr(value, 1, 1) == "[") why = "an array"
          report(NR, "[tools] " key " is " why "; tools must be plain version strings (ADR 0189 §2)")
          skip = depth_delta(value)
          if (skip < 0) skip = 0
          next
        }
        if (!exact_version(value)) {
          report(NR, "[tools] " key " is not an exact version; use a complete version such as 0.13.0, not latest, a range or a template (ADR 0189 §2)")
          next
        }
        next
      }

      if (key == "min_version") {
        min_seen = 1
        if (!plain_string(value)) {
          report(NR, "min_version must be a plain string, not " (substr(value, 1, 1) == "{" ? "a table" : substr(value, 1, 1) == "[" ? "an array" : "another value") " (ADR 0189 §2)")
          skip = depth_delta(value)
          if (skip < 0) skip = 0
        }
        next
      }

      report(NR, key " is not allowed; mise.toml may hold only min_version and [tools] with plain version strings (ADR 0189 §2)")
      skip = depth_delta(value)
      if (skip < 0) skip = 0
    }

    END {
      if (!content) {
        printf "%s: empty mise.toml; no min_version or [tools] to check\n", file > "/dev/stderr"
        exit 2
      }
      if (parse_error) exit 2
      if (skip > 0) {
        printf "%s: malformed mise.toml: unterminated table or array\n", file > "/dev/stderr"
        exit 2
      }
      if (!min_seen) report_whole("has no min_version; add min_version = \"<mise version>\"")
      if (!tools_seen) report_whole("has no [tools] table; list every tool pin in [tools]")
      exit (bad > 0 ? 1 : 0)
    }
  ' "$config"
}

# scan_makefile <Makefile> <repo-relative path> records a duplicate for every
# <TOOL>_VERSION assignment whose variable names a [tools] key, in any
# assignment form a pin can use (=, :=, ?=, +=, ::=). Recipes that use
# $(TOOL_VERSION) are not assignments and never match.
scan_makefile() {
  local file=$1 rel=$2
  awk -v file="$rel" -v tools_file="$tmp/tools" '
    BEGIN {
      while ((getline entry < tools_file) > 0) {
        split(entry, fields, "\t")
        token = toupper(fields[2])
        gsub(/-/, "_", token)
        match_token[fields[1]] = token
      }
      close(tools_file)
    }
    /^[[:space:]]*#/ { next }
    {
      line = $0
      if (!match(line, /^[[:space:]]*[A-Za-z0-9_]+[[:space:]]*[?+:]*=/)) next
      name = line
      sub(/^[[:space:]]*/, "", name)
      sub(/[[:space:]]*[?+:]*=.*$/, "", name)
      if (name !~ /_VERSION$/) next
      prefix = name
      sub(/_VERSION$/, "", prefix)
      prefix = toupper(prefix)
      for (key in match_token) {
        if (prefix == match_token[key]) {
          printf "%s\t%s\t%d\tMakefile version variable %s\n", file, key, NR, name
        }
      }
    }
  ' "$file" >>"$tmp/duplicates"
}

# scan_workflow <workflow> <repo-relative path> records a duplicate for the
# version input of a known setup action and for a release download naming a
# [tools] key: a `gh release download` line, or a curl/wget line fetching a
# /releases/download/ URL. Only those action inputs count: a `version:` key
# under any other step is not a pin this check knows how to own.
scan_workflow() {
  local file=$1 rel=$2
  awk -v file="$rel" -v tools_file="$tmp/tools" '
    function indent(s) {
      match(s, /^[[:space:]]*/)
      return RLENGTH
    }
    function trim(s) {
      sub(/^[[:space:]]+/, "", s)
      sub(/[[:space:]]+$/, "", s)
      return s
    }
    # wordmatch treats - and _ alike and requires a non-name character on both
    # sides, so "uv" does not match "uvicorn". A hyphen or underscore after the
    # name only matches a versioned asset (protoc-29.3), not another tool name
    # (protoc-gen-go).
    function wordmatch(line, token,   pattern) {
      pattern = token
      gsub(/-/, "[-_]", pattern)
      pattern = "(^|[^a-z0-9])" pattern "($|[^a-z0-9_-])|" \
                "(^|[^a-z0-9])" pattern "[-_][0-9]"
      return line ~ pattern
    }
    BEGIN {
      while ((getline entry < tools_file) > 0) {
        split(entry, fields, "\t")
        key[++count] = fields[1]
        token[fields[1]] = fields[2]
      }
      close(tools_file)
      action = ""
      action_indent = 0
      in_with = 0
      step_indent = -1
    }
    {
      line = $0
      sub(/\r$/, "", line)
      if (line ~ /^[[:space:]]*(#.*)?$/) next
      ind = indent(line)

      # Another list item, including the next step, ends the action context.
      if (line ~ /^[[:space:]]*-[[:space:]]/) {
        action = ""
        action_indent = 0
        in_with = 0
        step_indent = ind
      }

      if (match(line, /^[[:space:]]*(-[[:space:]]+)?uses:/)) {
        uses_col = index(line, "uses:")
        uses_indent = uses_col - 1
        uses = substr(line, uses_col + 5)
        sub(/[[:space:]]*#.*$/, "", uses)
        sub(/@.*$/, "", uses)
        gsub(/["\047]/, "", uses)
        uses = trim(uses)
        if (uses != "") {
          action = uses
          action_indent = uses_indent
          in_with = 0
        }
        next
      }

      if (action != "") {
        # Leaving the step indentation ends the action context.
        if (step_indent >= 0 && ind <= step_indent) {
          action = ""
          in_with = 0
        } else if (ind == action_indent) {
          keyname = trim(line)
          if (keyname ~ /^with:/) in_with = 1
          else if (in_with) {
            # The with: block ended at a sibling key such as env:.
            action = ""
            in_with = 0
          }
          # Other siblings before with: (if:, env:, continue-on-error:)
          # belong to the step and keep the action context.
        } else if (ind > action_indent && in_with && match(keyname = trim(line), /^[A-Za-z0-9_-]+:/)) {
          input = substr(keyname, 1, RLENGTH - 1)
          tool = ""
          if (action == "astral-sh/setup-uv" && input == "version") tool = "uv"
          else if (action == "actions/setup-node" && input == "node-version") tool = "node"
          else if (action == "sqlc-dev/setup-sqlc" && input == "sqlc-version") tool = "sqlc"
          else if (action == "golangci/golangci-lint-action" && input == "version") tool = "golangci-lint"
          if (tool != "" && (tool in token)) {
            printf "%s\t%s\t%d\t%s input for %s\n", file, tool, NR, input, action
          }
        }
      }

      if (line ~ /gh[[:space:]]+release[[:space:]]+download/ || \
          (line ~ /(^|[^A-Za-z0-9])(curl|wget)([^A-Za-z0-9]|$)/ && index(line, "/releases/download/") > 0)) {
        gh_download = (line ~ /gh[[:space:]]+release[[:space:]]+download/)
        lower = tolower(line)
        for (i = 1; i <= count; i++) {
          name = key[i]
          t = tolower(token[name])
          # Repo slugs that name the tool without spelling its match token.
          alias = ""
          if (name == "uv") alias = "astral-sh/uv"
          else if (name == "node") alias = "nodejs/node"
          else if (name == "protoc") alias = "protocolbuffers/protobuf"
          else if (name == "sqlc") alias = "sqlc-dev/sqlc"
          else if (name == "golangci-lint") alias = "golangci/golangci-lint"
          else if (name == "biome") alias = "biomejs/biome"
          else if (name == "shellcheck") alias = "koalaman/shellcheck"
          else if (name == "github:tailwindlabs/tailwindcss") alias = "tailwindlabs/tailwindcss"
          if ((alias != "" && index(lower, alias) > 0) || wordmatch(lower, t)) {
            kind = gh_download ? "gh release download" : "release download URL"
            printf "%s\t%s\t%d\t%s names %s\n", file, name, NR, kind, token[name]
          }
        }
      }
    }
  ' "$file" >>"$tmp/duplicates"
}

# scan_script <script> <repo-relative path> records one duplicate per [tools]
# key whose <tool>_version= or <tool>_sha256= table lines appear. The checksum
# table is the duplicate kind, so the script's own `gh release download` line is
# deliberately not counted again.
scan_script() {
  local file=$1 rel=$2
  awk -v file="$rel" -v tools_file="$tmp/tools" '
    BEGIN {
      while ((getline entry < tools_file) > 0) {
        split(entry, fields, "\t")
        key[++count] = fields[1]
        token[fields[1]] = fields[2]
        pattern = tolower(fields[2])
        gsub(/-/, "[-_]", pattern)
        pat[fields[1]] = "^" pattern "_(version|sha256)="
      }
      close(tools_file)
    }
    /^[[:space:]]*#/ { next }
    {
      line = $0
      sub(/^[[:space:]]+/, "", line)
      for (i = 1; i <= count; i++) {
        name = key[i]
        if (!(name in seen) && line ~ pat[name]) {
          seen[name] = 1
          printf "%s\t%s\t%d\t%s version/checksum table\n", file, name, NR, token[name]
        }
      }
    }
  ' "$file" >>"$tmp/duplicates"
}

# compare_duplicates <allowlist> matches duplicate records (path, tool, line)
# against the committed allowlist, counted per (path, tool). A duplicate beyond
# the number of entries is unlisted; an entry beyond the number of duplicates
# is stale, so a deleted pin without its entry keeps failing.
compare_duplicates() {
  local allowlist=$1
  awk -v allowlist="$allowlist" -v dupfile="$tmp/duplicates" '
    function trim(s) {
      sub(/^[[:space:]]+/, "", s)
      sub(/[[:space:]]+$/, "", s)
      return s
    }
    BEGIN {
      count = 0
      while ((getline line < dupfile) > 0) {
        split(line, fields, "\t")
        k = fields[1] " " fields[2]
        if (!(k in dcount)) order[++count] = k
        dcount[k]++
        dline[k, dcount[k]] = fields[3]
        ddesc[k, dcount[k]] = fields[4]
      }
      close(dupfile)
      while ((getline line < allowlist) > 0) {
        if (line ~ /^[[:space:]]*(#|$)/) continue
        line = trim(line)
        path = line
        sub(/[[:space:]].*$/, "", path)
        rest = line
        sub(/^[^[:space:]]+[[:space:]]*/, "", rest)
        tool = rest
        sub(/[[:space:]].*$/, "", tool)
        reason = rest
        sub(/^[^[:space:]]+[[:space:]]*/, "", reason)
        if (rest == "" || tool == "" || reason == "") {
          printf "tools/mise-config-allowlist.txt: entry needs <path> <tool> <reason>: %s\n", line > "/dev/stderr"
          bad = 1
          continue
        }
        k = path " " tool
        if (!(k in acount) && !(k in dcount)) order[++count] = k
        acount[k]++
      }
      close(allowlist)
    }
    END {
      for (i = 1; i <= count; i++) {
        k = order[i]
        split(k, parts, " ")
        path = parts[1]
        tool = parts[2]
        dc = dcount[k] + 0
        ac = acount[k] + 0
        if (dc > ac) {
          for (j = ac + 1; j <= dc; j++) {
            printf "%s:%s: %s is pinned outside mise.toml (%s); delete the pin or add \"%s %s <reason>\" to tools/mise-config-allowlist.txt\n", path, dline[k, j], tool, ddesc[k, j], path, tool > "/dev/stderr"
          }
          bad = 1
        } else if (ac > dc) {
          for (j = dc + 1; j <= ac; j++) {
            printf "%s: stale allowlist entry for %s (no matching duplicate pin); delete it from tools/mise-config-allowlist.txt\n", path, tool > "/dev/stderr"
          }
          bad = 1
        }
      }
      exit bad
    }
  '
}

# check_duplicates <config> applies the duplicate-pin ratchet (ADR 0189 §10).
# It reads the same [tools] keys as check_shape, then scans only the files that
# can pin a tool again: the Makefile, .github/workflows/*.yml|*.yaml, and
# tools/*.sh. Dockerfiles, Markdown, mise.toml itself, bin/mise, doc/, e2e/,
# koreader/, calibre-plugin/, the check and its fixture tests are not read.
check_duplicates() {
  local config=$1 repo
  repo=$(cd "$(dirname "$config")" && pwd)

  awk '
    function trim(s) {
      sub(/^[[:space:]]+/, "", s)
      sub(/[[:space:]]+$/, "", s)
      return s
    }
    {
      line = $0
      sub(/\r$/, "", line)
      if (line ~ /^[[:space:]]*\[/) {
        in_tools = (line ~ /^[[:space:]]*\[tools\][[:space:]]*(#.*)?$/)
        next
      }
      if (!in_tools) next
      if (line ~ /^[[:space:]]*(#.*)?$/) next
      eq = index(line, "=")
      if (eq == 0) next
      key = trim(substr(line, 1, eq - 1))
      q = substr(key, 1, 1)
      if ((q == "\"" || q == "\047") && substr(key, length(key), 1) == q) {
        key = substr(key, 2, length(key) - 2)
      }
      if (key == "min_version") next
      print key
    }
  ' "$config" >"$tmp/tools.raw"

  : >"$tmp/tools"
  local key token
  while IFS= read -r key; do
    token=$key
    case $key in
      "github:tailwindlabs/tailwindcss") token=tailwind ;;
    esac
    printf '%s\t%s\n' "$key" "$token" >>"$tmp/tools"
  done <"$tmp/tools.raw"

  : >"$tmp/duplicates"
  if [[ -f $repo/Makefile ]]; then
    scan_makefile "$repo/Makefile" Makefile
  fi

  local file base rel
  shopt -s nullglob
  for file in "$repo"/.github/workflows/*.yml "$repo"/.github/workflows/*.yaml; do
    [[ -f $file ]] || continue
    rel=${file#"$repo"/}
    scan_workflow "$file" "$rel"
  done
  for file in "$repo"/tools/*.sh; do
    [[ -f $file ]] || continue
    base=${file##*/}
    if [[ $base == mise-config-check.sh || $base == *_test.sh ]]; then
      continue
    fi
    scan_script "$file" "tools/$base"
  done
  shopt -u nullglob

  compare_duplicates "$repo/tools/mise-config-allowlist.txt"
}

if (($# > 1)); then
  usage
  exit 2
fi

root=${1:-$root}
config=$root/mise.toml

# A repository without mise.toml has nothing to check, so docs-only work and
# fixture repositories pass without a config.
[[ -f $config ]] || exit 0
if [[ ! -r $config ]]; then
  echo "$config: cannot read mise.toml" >&2
  exit 2
fi

status=0
check_shape "$config" || status=$?
if ((status == 0)); then
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  check_duplicates "$config" || status=$?
fi
exit "$status"
