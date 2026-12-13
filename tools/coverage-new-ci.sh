#!/usr/bin/env bash
# Runs the new-code coverage preview (tools/coverage-new.sh) for a pull request
# against the coverage reports its CI run uploaded, so the whole branch is
# checked without running the suites again. Use it to list the uncovered lines
# behind a failed coverage condition in the SonarQube Cloud gate.
#
# Usage: tools/coverage-new-ci.sh <pull request number>
#
# Run it from a checkout of the pull request's head commit with no tracked
# changes: the reports describe that commit, and diff-cover reads the working
# tree. It needs the PR's latest CI run for that commit to have succeeded, and
# downloads the reports CI's "Build and test" and "Integration tests" jobs
# upload for SonarQube Cloud (sonar-coverage-build, sonar-coverage-integration).
# A report CI did not write belongs to a check the change did not need, so it
# is skipped (COVERAGE_ALLOW_MISSING=1). The artifacts are kept for one day;
# after that, re-run CI.
#
# Exit status: that of tools/coverage-new.sh; 2 for a usage or setup error,
# a failed CI run, or expired reports; 3 while CI is still running.
# The behavior is tested by tools/coverage-new-ci_test.sh.
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ $# -ne 1 || ! "$1" =~ ^[0-9]+$ ]]; then
  echo "usage: $0 <pull request number>" >&2
  exit 2
fi
pr=$1
report_dir=.tmp/coverage-ci
artifacts=(sonar-coverage-build sonar-coverage-integration)

read -r head base_ref < <(gh pr view "$pr" --json headRefOid,baseRefName --jq '"\(.headRefOid) \(.baseRefName)"')

if [[ "$(git rev-parse HEAD)" != "$head" ]]; then
  echo "coverage-new-ci: HEAD is not pull request #$pr's head commit ${head:0:9}; check it out first." >&2
  exit 2
fi
if ! git diff --quiet HEAD; then
  echo "coverage-new-ci: the working tree has tracked changes that CI did not test; commit or stash them first." >&2
  exit 2
fi

run=$(gh run list --workflow ci.yml --event pull_request --commit "$head" --limit 1 \
  --json databaseId,status,conclusion --jq '.[0] // empty | "\(.databaseId) \(.status) \(.conclusion)"')
if [[ -z "$run" ]]; then
  echo "coverage-new-ci: no CI run for ${head:0:9} yet." >&2
  exit 3
fi
read -r run_id status conclusion <<<"$run"
if [[ "$status" != completed ]]; then
  echo "coverage-new-ci: CI run $run_id for ${head:0:9} is $status; wait for it to finish." >&2
  exit 3
fi
if [[ "$conclusion" != success ]]; then
  echo "coverage-new-ci: CI run $run_id for ${head:0:9} ended $conclusion; its reports may be partial. Fix CI first." >&2
  exit 2
fi

rm -rf "$report_dir"
mkdir -p "$report_dir"
uploaded=$(gh api "repos/{owner}/{repo}/actions/runs/$run_id/artifacts" \
  --jq '.artifacts[] | "\(.name) \(.expired)"')
found=0
for name in "${artifacts[@]}"; do
  expired=$(awk -v n="$name" '$1 == n { print $2; exit }' <<<"$uploaded")
  case "$expired" in
    "") continue ;;
    true)
      echo "coverage-new-ci: CI run $run_id's $name artifact has expired; re-run CI." >&2
      exit 2
      ;;
  esac
  gh run download "$run_id" --name "$name" --dir "$report_dir"
  found=$((found + 1))
done
if ((found == 0)); then
  echo "coverage-new-ci: CI run $run_id uploaded no coverage reports; the change needed no tests that write one." >&2
  exit 0
fi

if [[ -z "${COVERAGE_BASE:-}" ]]; then
  git fetch -q origin "$base_ref"
  COVERAGE_BASE=origin/$base_ref
fi
COVERAGE_DIR=$report_dir COVERAGE_ALLOW_MISSING=1 COVERAGE_BASE=$COVERAGE_BASE \
  "${COVERAGE_NEW:-tools/coverage-new.sh}"
