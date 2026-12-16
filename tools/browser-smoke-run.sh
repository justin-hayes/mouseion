#!/usr/bin/env bash
# Runs the browser-smoke container within a total time limit.
#
# Usage: tools/browser-smoke-run.sh <timeout-seconds> -- <command...>
#
# Playwright's CI globalTimeout bounds a stalled test run and reports the tests
# still in progress. This outer limit catches a container that never gets far
# enough to start Playwright's timer, such as a stall while creating or starting
# the container, and names the start-up step instead of leaving the job timeout
# to cancel it. Output stays on stdout and is also kept in a temporary log so
# the timeout can tell whether Playwright printed its "Running N tests" line.
set -euo pipefail

if [[ "$#" -lt 3 || "$2" != "--" ]]; then
  echo "usage: $0 <timeout-seconds> -- <command...>" >&2
  exit 2
fi

timeout_seconds=$1
shift 2

log=$(mktemp)
trap 'rm -f "$log"' EXIT

set +e
timeout --kill-after=15s "$timeout_seconds" "$@" 2>&1 | tee "$log"
status=${PIPESTATUS[0]}
set -e

if [[ "$status" -eq 124 || "$status" -eq 137 ]]; then
  if grep -Eq 'Running [0-9]+ tests' "$log"; then
    echo "::error::Browser smoke tests did not finish within ${timeout_seconds}s" >&2
  else
    echo "::error::Playwright browser smoke container did not become ready to run tests within ${timeout_seconds}s" >&2
  fi
  exit 1
fi

exit "$status"
