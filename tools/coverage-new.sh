#!/usr/bin/env bash
# Previews the SonarQube Cloud quality-gate condition on coverage (80% on new
# code) for the lines a change adds, so an author sees uncovered lines before
# opening a pull request. SonarQube Cloud's gate stays the authority; this is a
# local preview and does not run in CI.
#
# Reads the reports `make coverage` writes to COVERAGE_DIR (default
# .tmp/coverage). The Go profiles are converted to Cobertura XML with
# gocover-cobertura (a go.mod tool) and the JavaScript LCOV report with
# tools/lcov-to-cobertura.sh, because diff-cover does not mix LCOV and XML
# reports in one run. diff-cover (the dev group in nlp/pyproject.toml, run from
# VENV, default .venv) checks them together with the NLP and Calibre plugin
# Python reports. A line counts as covered when any report covers it, as in
# SonarQube Cloud.
#
# Every report is required unless COVERAGE_ALLOW_MISSING=1. CI uploads only the
# reports of the checks a change needed, so tools/coverage-new-ci.sh sets it;
# a missing report then belongs to code the change did not touch, as in
# SonarQube Cloud.
#
# The change is the working tree, staged and unstaged, compared with its merge
# base on COVERAGE_BASE (default origin/main). Untracked files are not part of
# it; stage new files first. Like SonarQube Cloud, the check passes whenever the
# change adds fewer than 20 new lines of code (tools/new-code-lines.sh).
#
# Known differences from SonarQube Cloud: Sonar decides which lines are new
# with its own diff, so the line counts can differ by a few lines; and files
# outside the coverage reports (tools, and other Python and JavaScript) count
# as uncovered in Sonar but are not checked here.
set -euo pipefail

cd "$(dirname "$0")/.."

base=${COVERAGE_BASE:-origin/main}
report_dir=${COVERAGE_DIR:-.tmp/coverage}
venv=${VENV:-.venv}
allow_missing=${COVERAGE_ALLOW_MISSING:-0}
min_coverage=80
min_new_lines=20

present=()
for report in go-unit.out go-integration.out python.xml calibre-plugin.xml js.lcov; do
  if [[ -f "$report_dir/$report" ]]; then
    present+=("$report")
  elif [[ "$allow_missing" != 1 ]]; then
    echo "coverage-new: $report_dir/$report is missing; run make coverage first." >&2
    exit 2
  fi
done
if ((${#present[@]} == 0)); then
  echo "coverage-new: no coverage reports in $report_dir." >&2
  exit 2
fi

merge_base=$(git merge-base "$base" HEAD)

# gocover-cobertura loads the profile's packages, so the integration profile
# needs the integration build tag to resolve the files behind it.
reports=()
for report in "${present[@]}"; do
  case "$report" in
    go-unit.out)
      go tool gocover-cobertura <"$report_dir/$report" >"$report_dir/go-unit.xml"
      reports+=("$report_dir/go-unit.xml")
      ;;
    go-integration.out)
      GOFLAGS="${GOFLAGS:+$GOFLAGS }-tags=integration" \
        go tool gocover-cobertura <"$report_dir/$report" >"$report_dir/go-integration.xml"
      reports+=("$report_dir/go-integration.xml")
      ;;
    js.lcov)
      tools/lcov-to-cobertura.sh <"$report_dir/$report" >"$report_dir/js.xml"
      reports+=("$report_dir/js.xml")
      ;;
    *)
      reports+=("$report_dir/$report")
      ;;
  esac
done

new_lines=$(tools/new-code-lines.sh "$merge_base")

args=("${reports[@]}" --compare-branch="$merge_base")

printf 'New code since %s: %d lines\n' "$(git rev-parse --short "$merge_base")" "$new_lines"
printf 'Coverage reports: %s\n' "${present[*]}"
if ((new_lines < min_new_lines)); then
  "$venv/bin/diff-cover" "${args[@]}"
  printf 'Fewer than %d new lines: SonarQube Cloud does not apply the coverage condition.\n' "$min_new_lines"
else
  "$venv/bin/diff-cover" "${args[@]}" --fail-under="$min_coverage"
fi
