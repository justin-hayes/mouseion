#!/usr/bin/env bash
# Decides a required check that stands for split jobs ("Browser smoke" for the
# browser shards, "Integration tests" for the integration parts) from upstream
# job results.
#
# Usage: tools/ci-gate.sh <changes-result> <required> <parts-result>
#
# The check passes only when change detection succeeded and the parts ended in
# the state the classification asked for: success when the check is required,
# skipped when it is not. A failed, cancelled, or unexpectedly skipped part
# therefore never reports success.
set -euo pipefail

if [[ "$#" -ne 3 ]]; then
  echo "usage: $0 <changes-result> <required> <parts-result>" >&2
  exit 2
fi

changes_result=$1
required=$2
parts_result=$3

if [[ "$changes_result" != success ]]; then
  echo "change detection ended with '$changes_result'; the check cannot be decided" >&2
  exit 1
fi

if [[ "$required" == true ]]; then
  expected=success
else
  expected=skipped
fi

if [[ "$parts_result" != "$expected" ]]; then
  echo "parts ended with '$parts_result'; expected '$expected'" >&2
  exit 1
fi

echo "parts '$parts_result' as expected (required: $required)"
