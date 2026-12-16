#!/usr/bin/env bash
# Fails when a .templ template under internal/ references time.Now.
# golangci-lint runs with generated: strict, so a time.Now written in a
# template reaches the generated Go without a forbidigo finding. This check
# covers the template source instead, naming the same clock seam as the
# forbidigo rule. Each offending file and line is printed on stderr.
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
  if matches=$(grep -nE '(^|[^[:alnum:]_])time\.Now([^[:alnum:]_]|$)' "$file"); then
    while IFS= read -r match; do
      line=${match%%:*}
      printf '%s:%s: time.Now reference: %s\n' "$rel" "$line" "$message" >&2
      status=1
    done <<<"$matches"
  fi
done < <(find "$internal" -type f -name '*.templ' -print0 | LC_ALL=C sort -z)

exit "$status"
