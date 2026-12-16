#!/usr/bin/env bash
# Pulls the browser-smoke Playwright image within a bounded wait.
#
# Usage: tools/browser-image-pull.sh <image>
#
# Each browser-smoke shard runs on a fresh runner and pulls the Playwright image
# itself. A stalled pull used to consume the shard job's 20-minute timeout with
# no diagnosis, looking the same as a stalled test run. Bound the image start-up
# below the job timeout and name the step that did not become ready.
#
# IMAGE_READY_TIMEOUT_SECONDS overrides the five-minute readiness deadline.
set -euo pipefail

if [[ "$#" -ne 1 ]]; then
  echo "usage: $0 <image>" >&2
  exit 2
fi

image=$1
timeout_seconds=${IMAGE_READY_TIMEOUT_SECONDS:-300}

set +e
timeout --kill-after=30s "$timeout_seconds" docker pull "$image"
status=$?
set -e

if [[ "$status" -eq 0 ]]; then
  exit 0
fi

if [[ "$status" -eq 124 || "$status" -eq 137 ]]; then
  reason="timed out after ${timeout_seconds}s"
else
  reason="docker pull exited with status $status"
fi
echo "::error::Playwright browser image did not become ready ($reason): $image" >&2
exit 1
