#!/usr/bin/env bash
# mise.toml holds only min_version and a [tools] table of plain version strings
# (ADR 0189 §2), so the narrow-adoption rule cannot erode and the config never
# needs `mise trust`. Each offending key is named on stderr: exit 1 for a shape
# violation, 2 for a config that cannot be parsed, 0 when the file is absent
# (a fixture repository without one) or has the allowed shape. The check is
# pure shell and awk, so CI's Changes job runs it without mise installed.
#
# Usage: tools/mise-config-check.sh [REPO-ROOT]
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)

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

# check_duplicates <config> is the duplicate-pin rule, which lands separately
# and reads the same file: each rule is one function over one parse.
check_duplicates() {
  return 0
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
  check_duplicates "$config" || status=$?
fi
exit "$status"
