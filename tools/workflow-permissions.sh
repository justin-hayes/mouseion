#!/usr/bin/env bash
# Fails when a GitHub Actions workflow grants write permissions beyond the
# publishing jobs:
#  - packages: write may appear only in a job-level permissions block of the
#    publish job in .github/workflows/release.yml,
#    .github/workflows/dictionary.yml or .github/workflows/main-build.yml; a
#    workflow-level packages: write always fails;
#  - contents: write may appear only in the job-level permissions block of the
#    publish job in .github/workflows/release.yml (for GitHub Release notes).
# All other write scopes and read-only permissions are allowed. Unsupported
# YAML permission syntax (quoted mapping keys, multiline flow mappings,
# anchors/tags and other unexpected forms) is rejected rather than ignored.
# Pure bash and awk, so CI's changes job can run it without mise.
#
# Usage: tools/workflow-permissions.sh [WORKFLOWS_DIR]
# WORKFLOWS_DIR defaults to this script's repository .github/workflows.
set -euo pipefail

if [[ $# -gt 1 ]]; then
  printf 'Usage: %s [WORKFLOWS_DIR]\n' "$0" >&2
  exit 2
fi

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
dir=${1:-"$script_dir/../.github/workflows"}

if [[ ! -d "$dir" ]]; then
  printf 'workflow-permissions: %s is not a directory\n' "$dir" >&2
  exit 1
fi

shopt -s nullglob
workflows=("$dir"/*.yml "$dir"/*.yaml)
if ((${#workflows[@]} == 0)); then
  printf 'workflow-permissions: no workflow files found in %s\n' "$dir" >&2
  exit 1
fi

status=0
for workflow in "${workflows[@]}"; do
  [[ -f "$workflow" ]] || continue
  if ! awk -v file="$workflow" -v base="$(basename "$workflow")" '
    function trim(s) {
      sub(/^[ \t]+/, "", s)
      sub(/[ \t]+$/, "", s)
      return s
    }
    function unquote(s,   c) {
      s = trim(s)
      if (length(s) >= 2) {
        c = substr(s, 1, 1)
        if ((c == "\"" || c == "\047") && substr(s, length(s), 1) == c) {
          return substr(s, 2, length(s) - 2)
        }
      }
      return s
    }
    # strip_comment removes a YAML comment outside quotes: # at start or after
    # whitespace. A # inside a value or quoted string is preserved.
    function strip_comment(s,   i, n, c, q, prev) {
      n = length(s); q = ""
      for (i = 1; i <= n; i++) {
        c = substr(s, i, 1)
        if (q != "") {
          if (q == "\"" && c == "\\") { i++; continue }
          if (c == q) q = ""
        } else if (c == "\"" || c == "\047") {
          q = c
        } else if (c == "#") {
          prev = (i == 1) ? " " : substr(s, i - 1, 1)
          if (prev == " " || prev == "\t") return substr(s, 1, i - 1)
        }
      }
      return s
    }
    function violation(kind, job, message,   where) {
      if (kind == "workflow") where = "workflow-level permissions"
      else where = "job " job " permissions"
      printf "workflow-permissions: %s: %s: %s\n", file, where, message > "/dev/stderr"
      bad = 1
    }
    function check_permission(kind, job, key, value,   normalized) {
      normalized = unquote(value)
      if (normalized == "write-all") {
        violation(kind, job, "uses write-all; list only the needed permissions")
        return
      }
      if (normalized != "read" && normalized != "write" && normalized != "none") {
        violation(kind, job, "uses unsupported permission value \"" normalized "\" for " key)
        return
      }
      if (normalized != "write") return
      if (key == "packages") {
        if (kind == "job" && job == "publish" && (base == "release.yml" || base == "dictionary.yml" || base == "main-build.yml")) return
        violation(kind, job, "grants packages: write; only job publish in release.yml, dictionary.yml and main-build.yml may")
      } else if (key == "contents") {
        if (kind == "job" && job == "publish" && base == "release.yml") return
        violation(kind, job, "grants contents: write; only job publish in release.yml may")
      }
    }
    function has_mapping_syntax(value) {
      return index(value, "{") || index(value, "}") || index(value, "[") || index(value, "]") ||
        index(value, "&") || index(value, "*") || index(value, "!") ||
        index(value, "|") || index(value, ">")
    }
    function parse_flow_permissions(kind, job, value,   body, n, parts, i, part, colon, key, val) {
      value = trim(value)
      if (value == "{}" || value == "read-all") return
      if (value == "write-all") {
        violation(kind, job, "uses permissions: write-all; list only the needed permissions")
        return
      }
      if (substr(value, 1, 1) != "{" || substr(value, length(value), 1) != "}") {
        if (substr(value, 1, 1) == "{" || substr(value, length(value), 1) == "}") {
          violation(kind, job, "uses an unsupported multiline or malformed permissions flow mapping")
        } else {
          violation(kind, job, "uses an unsupported permissions value")
        }
        return
      }
      body = substr(value, 2, length(value) - 2)
      if (has_mapping_syntax(body)) {
        violation(kind, job, "uses an unsupported nested permissions flow mapping")
        return
      }
      n = split(body, parts, ",")
      for (i = 1; i <= n; i++) {
        part = trim(parts[i])
        if (part == "") continue
        colon = index(part, ":")
        if (colon == 0) {
          violation(kind, job, "uses an unsupported permissions flow mapping entry")
          continue
        }
        key = trim(substr(part, 1, colon - 1))
        val = trim(substr(part, colon + 1))
        if (key !~ /^[A-Za-z0-9_-]+$/) {
          violation(kind, job, "uses an unsupported or quoted permissions key in a flow mapping")
          continue
        }
        if (val == "" || has_mapping_syntax(val)) {
          violation(kind, job, "uses an unsupported permission value for " key)
          continue
        }
        check_permission(kind, job, key, val)
      }
    }
    function parse_block_entry(kind, job, content,   colon, key, val) {
      if (content !~ /^[A-Za-z0-9_-]+[ \t]*:/) {
        violation(kind, job, "uses unsupported permissions mapping syntax")
        return
      }
      colon = index(content, ":")
      key = trim(substr(content, 1, colon - 1))
      val = trim(substr(content, colon + 1))
      if (val == "" || has_mapping_syntax(val)) {
        violation(kind, job, "uses an unsupported permission value for " key)
        return
      }
      check_permission(kind, job, key, val)
    }
    BEGIN {
      in_jobs = 0; job_indent = -1; current_job = ""
      perm_indent = -1; perm_kind = ""; perm_job = ""
      block_indent = -1
      bad = 0
    }
    {
      line = $0
      sub(/\r$/, "", line)
      match(line, /^ */)
      ind = RLENGTH
      content = strip_comment(substr(line, ind + 1))
      sub(/[ \t]+$/, "", content)

      # Skip contents of block scalars (`run: |`, descriptions, etc.).
      if (block_indent >= 0) {
        if (content == "" || ind > block_indent) next
        block_indent = -1
      }
      if (content == "" || content ~ /^#/) next

      # Quoted mapping keys are valid YAML but not supported by this audit;
      # rejecting them prevents `"permissions":` or `"packages":` bypasses.
      if (content ~ /^"[^"]*"[ \t]*:/ || content ~ /^\047[^\047]*\047[ \t]*:/) {
        if (in_jobs && current_job != "") violation("job", current_job, "uses an unsupported quoted mapping key")
        else violation("workflow", "", "uses an unsupported quoted mapping key")
        next
      }

      # Track top-level sections; only keys inside jobs are job definitions.
      if (ind == 0) {
        if (content ~ /^[A-Za-z0-9_-]+[ \t]*:/) {
          section = content
          sub(/[ \t]*:.*/, "", section)
          if (section == "jobs") {
            value = content
            sub(/^jobs[ \t]*:/, "", value)
            if (trim(value) != "") {
              violation("workflow", "", "uses an unsupported inline or flow jobs mapping")
            }
            in_jobs = 1; job_indent = -1; current_job = ""
          } else {
            in_jobs = 0; job_indent = -1; current_job = ""
          }
          perm_indent = -1
        }
      }

      # The first mapping key under jobs sets the job indentation; later keys
      # at that indentation start a new job. Flow/inline job definitions are
      # rejected because their nested permissions are not audited.
      if (in_jobs) {
        if (job_indent == -1 && ind > 0) {
          if (content !~ /^[A-Za-z0-9_.-]+[ \t]*:/) {
            violation("job", "", "uses unsupported jobs mapping syntax")
            next
          }
          job_indent = ind
        }
        if (job_indent >= 0 && ind == job_indent) {
          if (content !~ /^[A-Za-z0-9_.-]+[ \t]*:/) {
            violation("job", "", "uses unsupported job mapping syntax")
            next
          }
          colon = index(content, ":")
          current_job = trim(substr(content, 1, colon - 1))
          if (trim(substr(content, colon + 1)) != "") {
            violation("job", current_job, "uses an unsupported inline job mapping")
          }
          perm_indent = -1
          next
        }
      }

      # Entries of an open permissions mapping are indented under its key.
      if (perm_indent >= 0) {
        if (ind > perm_indent) {
          parse_block_entry(perm_kind, perm_job, content)
          next
        }
        perm_indent = -1
      }

      if (content ~ /^permissions[ \t]*:/) {
        if (ind == 0 || !in_jobs) {
          kind = "workflow"; job = ""
        } else {
          kind = "job"; job = current_job
        }
        value = content
        sub(/^permissions[ \t]*:[ \t]*/, "", value)
        value = trim(value)
        if (value == "") {
          perm_indent = ind; perm_kind = kind; perm_job = job
        } else {
          parse_flow_permissions(kind, job, value)
        }
        next
      }

      if (content ~ /:[ \t]*[|>][0-9+-]*$/) {
        block_indent = ind
      }
    }
    END { exit bad ? 1 : 0 }
  ' "$workflow"; then
    status=1
  fi
done

exit "$status"
