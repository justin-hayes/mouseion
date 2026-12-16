#!/usr/bin/env bash
# Fails when a .templ template under internal/ references the wall clock through
# time.Now, whether written as time.Now, under an import alias of time, or under
# a dot import of time. golangci-lint runs with generated: strict, so a time.Now
# written in a template reaches the generated Go without a forbidigo finding.
# This check covers the template source instead, naming the same clock seam as
# the forbidigo rule. Each offending file and line is printed on stderr.
#
# Only Go code is scanned: template prose, markup and comments may mention
# time.Now without failing.
#
# Usage: tools/template-clock-check.sh [ROOT]
#   ROOT defaults to this script's repository root.
set -euo pipefail

root=${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}
internal=$root/internal

if [[ ! -d $internal ]]; then
  echo "$internal: no such directory" >&2
  exit 2
fi

message="read time through the owning service's injected clock: the web app's Services.Clock via h.now(), or the clock the service or worker carries (#3723)"
status=0

while IFS= read -r -d '' file; do
  rel=${file#"$root"/}
  if lines=$(awk '
    function trim(s) {
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", s)
      return s
    }

    # strip_comments removes Go line and block comments outside quotes, across
    # physical lines through block_comment.
    function strip_comments(s,   i, n, c, q, out) {
      out = ""
      n = length(s)
      q = ""
      for (i = 1; i <= n; i++) {
        c = substr(s, i, 1)
        if (block_comment) {
          if (c == "*" && substr(s, i + 1, 1) == "/") {
            block_comment = 0
            i++
          }
          continue
        }
        if (q != "") {
          out = out c
          if (q != "`" && c == "\\") {
            i++
            out = out substr(s, i, 1)
            continue
          }
          if (c == q) q = ""
          continue
        }
        if (c == "\"" || c == "'"'"'" || c == "`") {
          q = c
          out = out c
          continue
        }
        if (c == "/" && substr(s, i + 1, 1) == "/") break
        if (c == "/" && substr(s, i + 1, 1) == "*") {
          block_comment = 1
          i++
          continue
        }
        out = out c
      }
      return out
    }

    # strip_html_comments removes complete HTML comments from s and sets
    # html_comment when the comment continues on following lines.
    function strip_html_comments(s,   start, tail, endpos) {
      while ((start = index(s, "<!--")) > 0) {
        tail = substr(s, start + 4)
        endpos = index(tail, "-->")
        if (endpos > 0) {
          s = substr(s, 1, start - 1) substr(tail, endpos + 3)
        } else {
          s = substr(s, 1, start - 1)
          html_comment = 1
          break
        }
      }
      return s
    }

    # parse_import records the identifier an import of "time" binds, or sets
    # dot_import for a dot import. time itself stays registered even without
    # an import so an incomplete template is still rejected.
    function parse_import(s,   binding) {
      s = strip_comments(s)
      if (s !~ /"time"/) return
      sub(/^[[:space:]]*import[[:space:]]+/, "", s)
      sub(/[[:space:]]*"time".*$/, "", s)
      binding = trim(s)
      if (binding == "" || binding == "time") {
        aliases["time"] = 1
      } else if (binding == ".") {
        dot_import = 1
      } else if (binding != "_") {
        aliases[binding] = 1
      }
    }

    # code_segments returns the contents of brace expressions on a markup line,
    # leaving out template text and attributes that are not Go expressions.
    function code_segments(s,   i, n, c, depth, out) {
      out = ""
      depth = 0
      n = length(s)
      for (i = 1; i <= n; i++) {
        c = substr(s, i, 1)
        if (c == "{") {
          depth++
          if (depth == 1) out = out " "
          continue
        }
        if (c == "}") {
          if (depth > 0) depth--
          continue
        }
        if (depth > 0) out = out c
      }
      return out
    }

    # balance counts Go block delimiters outside quoted strings.
    function balance(s,   i, n, c, q, depth) {
      depth = 0
      n = length(s)
      q = ""
      for (i = 1; i <= n; i++) {
        c = substr(s, i, 1)
        if (q != "") {
          if (q != "`" && c == "\\") {
            i++
            continue
          }
          if (c == q) q = ""
          continue
        }
        if (c == "\"" || c == "'"'"'" || c == "`") {
          q = c
          continue
        }
        if (c == "{" || c == "(") depth++
        else if (c == "}" || c == ")") depth--
      }
      return depth
    }

    # has_reference is true when text references Now on a package bound to
    # time, whether by the time name, an import alias or a dot import.
    function has_reference(text,   alias, pat) {
      if (dot_import && text ~ /(^|[^[:alnum:]_.])Now([^[:alnum:]_]|$)/) return 1
      for (alias in aliases) {
        pat = "(^|[^[:alnum:]_])" alias "\\.Now([^[:alnum:]_]|$)"
        if (text ~ pat) return 1
      }
      return 0
    }

    BEGIN {
      aliases["time"] = 1
      block_comment = 0
      html_comment = 0
      in_import = 0
      raw_depth = 0
      code_block = 0
      dot_import = 0
    }

    {
      line = $0
      if (html_comment) {
        endpos = index(line, "-->")
        if (endpos == 0) next
        line = substr(line, endpos + 3)
        html_comment = 0
      }
      if (index(line, "<!--") > 0) line = strip_html_comments(line)

      if (in_import) {
        if (line ~ /^[[:space:]]*\)/) {
          in_import = 0
          next
        }
        parse_import(line)
        next
      }
      if (line ~ /^[[:space:]]*import[[:space:]]*\(/) {
        in_import = 1
        next
      }
      if (line ~ /^[[:space:]]*import[[:space:]]+/) {
        parse_import(line)
        next
      }

      clean = strip_comments(line)
      if (clean ~ /^[[:space:]]*$/) next

      if (code_block) {
        if (has_reference(clean)) print NR
        if (index(clean, "}}") > 0) code_block = 0
        next
      }

      if (raw_depth > 0 || clean ~ /^(func|type|var|const)[[:space:]]/) {
        if (has_reference(clean)) print NR
        raw_depth += balance(clean)
        if (raw_depth < 0) raw_depth = 0
        next
      }

      if (clean ~ /^[[:space:]]*(templ|if|for|switch|case|default|else|return)[[:space:]]/ ||
          clean ~ /^[[:space:]]*@/ || clean ~ /^[[:space:]]*\{\{/) {
        if (has_reference(clean)) print NR
        if (clean ~ /\{\{/ && clean !~ /\}\}/) code_block = 1
        next
      }

      segments = code_segments(clean)
      if (segments != "" && has_reference(segments)) print NR
    }
  ' "$file"); then
    while IFS= read -r line; do
      [[ -n $line ]] || continue
      printf '%s:%s: time.Now reference: %s\n' "$rel" "$line" "$message" >&2
      status=1
    done <<<"$lines"
  fi
done < <(find "$internal" -type f -name '*.templ' -print0 | LC_ALL=C sort -z)

exit "$status"
