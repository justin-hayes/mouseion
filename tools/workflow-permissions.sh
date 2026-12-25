#!/usr/bin/env bash
# Fails when a GitHub Actions workflow grants write permissions beyond the
# publishing jobs:
#  - packages: write may appear only in a job-level permissions block of the
#    publish job in .github/workflows/release.yml or
#    .github/workflows/dictionary.yml; a workflow-level packages: write always
#    fails;
#  - contents: write may appear only in the job-level permissions block of the
#    publish job in .github/workflows/release.yml (for GitHub Release notes).
# All other write scopes and read-only permissions are allowed. Pure bash and
# awk, so CI's changes job can run it without mise.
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
    function unquote(s) {
      s = trim(s)
      gsub(/^["\047]+|["\047]+$/, "", s)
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
    function check_permission(kind, job, key, value) {
      value = unquote(value)
      if (value == "write-all") {
        violation(kind, job, "uses write-all; list only the needed permissions")
        return
      }
      if (value != "write") return
      if (key == "packages") {
        if (kind == "job" && job == "publish" && (base == "release.yml" || base == "dictionary.yml")) return
        violation(kind, job, "grants packages: write; only job publish in release.yml and dictionary.yml may")
      } else if (key == "contents") {
        if (kind == "job" && job == "publish" && base == "release.yml") return
        violation(kind, job, "grants contents: write; only job publish in release.yml may")
      }
    }
    function parse_permissions_value(kind, job, value,   body, n, parts, i, part, colon, key, val) {
      value = trim(value)
      if (value == "" || value == "{}" || value == "read-all") return
      if (value == "write-all") {
        violation(kind, job, "uses permissions: write-all; list only the needed permissions")
        return
      }
      if (substr(value, 1, 1) == "{" && substr(value, length(value), 1) == "}") {
        body = substr(value, 2, length(value) - 2)
        n = split(body, parts, ",")
        for (i = 1; i <= n; i++) {
          part = trim(parts[i])
          if (part == "") continue
          colon = index(part, ":")
          if (colon == 0) continue
          key = unquote(substr(part, 1, colon - 1))
          val = unquote(substr(part, colon + 1))
          check_permission(kind, job, key, val)
        }
      }
    }
    BEGIN {
      in_jobs = 0; job_indent = -1; current_job = ""
      perm_indent = -1; perm_kind = ""; perm_job = ""
      bad = 0
    }
    {
      line = $0
      sub(/\r$/, "", line)
      match(line, /^ */)
      ind = RLENGTH
      content = strip_comment(substr(line, ind + 1))
      sub(/[ \t]+$/, "", content)
      if (content == "" || content ~ /^#/) next

      # Track top-level sections; only keys inside jobs are job definitions.
      if (ind == 0 && content ~ /^[A-Za-z0-9_-]+:/) {
        section = content
        sub(/:.*/, "", section)
        section = unquote(trim(section))
        if (section == "jobs") {
          in_jobs = 1; job_indent = -1; current_job = ""
        } else {
          in_jobs = 0; job_indent = -1; current_job = ""
        }
        perm_indent = -1
      }

      # The first mapping key under jobs sets the job indentation; later keys at
      # that indentation start a new job.
      if (in_jobs) {
        if (job_indent == -1 && ind > 0 && content ~ /^[^:]+:/) {
          job_indent = ind
        }
        if (job_indent >= 0 && ind == job_indent && content ~ /^[^:]+:/) {
          job = content
          sub(/:.*/, "", job)
          current_job = unquote(trim(job))
          perm_indent = -1
          next
        }
      }

      # Entries of an open permissions mapping are indented under its key.
      if (perm_indent >= 0) {
        if (ind > perm_indent) {
          if (content ~ /^[A-Za-z0-9_-]+:/) {
            key = content
            sub(/:.*/, "", key)
            val = content
            sub(/^[^:]*:/, "", val)
            check_permission(perm_kind, perm_job, unquote(trim(key)), val)
          }
          next
        }
        perm_indent = -1
      }

      if (content ~ /^permissions:[ \t]*/) {
        if (ind == 0 || !in_jobs) {
          kind = "workflow"; job = ""
        } else {
          kind = "job"; job = current_job
        }
        val = content
        sub(/^permissions:[ \t]*/, "", val)
        if (trim(val) == "") {
          perm_indent = ind; perm_kind = kind; perm_job = job
        } else {
          parse_permissions_value(kind, job, val)
        }
      }
    }
    END { exit bad ? 1 : 0 }
  ' "$workflow"; then
    status=1
  fi
done

exit "$status"
