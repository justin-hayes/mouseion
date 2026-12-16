#!/usr/bin/env bash
# Tests tools/template-clock-check.sh against fixture repositories.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/template-clock-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# reset writes a fixture repository whose templates read time through
# parameters, not the wall clock.
reset() {
  rm -rf "$work/repo"
  mkdir -p "$work/repo/internal/webapp"
  cat >"$work/repo/internal/webapp/page.templ" <<'EOF'
package webapp

import "time"

templ Page(at time.Time) {
	<time datetime={ at.UTC().Format(time.RFC3339) }>now</time>
}
EOF
}

# expect <status> <description> <stderr substring>...
# runs the check against the fixture repository and compares its exit status
# and stderr.
expect() {
  local want=$1 name=$2 got=0 needle
  shift 2
  "$script" "$work/repo" 2>"$work/stderr" >/dev/null || got=$?
  if [[ "$got" != "$want" ]]; then
    echo "FAIL $name: exit $got, want $want; stderr [$(<"$work/stderr")]" >&2
    failures=$((failures + 1))
    return
  fi
  for needle in "$@"; do
    if ! grep -qF -- "$needle" "$work/stderr"; then
      echo "FAIL $name: stderr [$(<"$work/stderr")] lacks [$needle]" >&2
      failures=$((failures + 1))
      return
    fi
  done
  echo "ok   $name"
}

reset
expect 0 "a template formatting time without time.Now passes"

reset
printf 'package webapp\n\ntempl Stamp() {\n\t{ time.Now().Format(time.RFC3339) }\n}\n' \
  >"$work/repo/internal/webapp/probe.templ"
expect 1 "a direct time.Now call fails and names the clock seam" \
  "internal/webapp/probe.templ:4:" \
  "time.Now" \
  "read time through the owning service's injected clock: the web app's Services.Clock via h.now(), or the clock the service or worker carries"

reset
cat >"$work/repo/internal/webapp/notes.templ" <<'EOF'
package webapp

// time.Now reads the wall clock; templates must not.
templ Notes() {
	<p>Never call <code>time.Now</code> here.</p>
	<!-- time.Now in an HTML comment -->
}
EOF
expect 0 "comments and template text mentioning time.Now pass"

reset
printf 'package webapp\n\nimport wall "time"\n\ntempl Stamp() {\n\t{ wall.Now().Format(wall.RFC3339) }\n}\n' \
  >"$work/repo/internal/webapp/aliased.templ"
expect 1 "an import alias of time fails" \
  "internal/webapp/aliased.templ:6:" \
  "time.Now"

reset
printf 'package webapp\n\nimport . "time"\n\ntempl Stamp() {\n\t{ Now().Format(RFC3339) }\n}\n' \
  >"$work/repo/internal/webapp/dot.templ"
expect 1 "a dot import of time fails" \
  "internal/webapp/dot.templ:6:" \
  "time.Now"

reset
printf 'package webapp\n\nfunc probe() string {\n\treturn time.Now().String()\n}\n' \
  >"$work/repo/internal/webapp/helper.templ"
expect 1 "top-level Go code in a template is checked" \
  "internal/webapp/helper.templ:4:"

reset
printf 'package webapp\n\ntempl Stamp(stamp string) {\n\t{ stamp }\n}\n' >"$work/repo/internal/webapp/alias.templ"
printf '\n// aliased reference\n' >>"$work/repo/internal/webapp/alias.templ"
printf 'templ Now() {\n\t{ myFunc(time.Now) }\n}\n' >>"$work/repo/internal/webapp/alias.templ"
expect 1 "a time.Now reference without a call fails" \
  "internal/webapp/alias.templ:9:" \
  "time.Now"

reset
mkdir -p "$work/repo/internal/webapp/parts"
printf 'package webapp\n\ntempl Nested() {\n\t{ time.Now() }\n}\n' \
  >"$work/repo/internal/webapp/parts/nested.templ"
expect 1 "a template in a nested directory is checked" \
  "internal/webapp/parts/nested.templ:4:"

reset
printf 'package webapp\n\ntempl Other() {\n\t{ mytime.Now() }\n\t{ time.Nowhere() }\n}\n' \
  >"$work/repo/internal/webapp/other.templ"
expect 0 "a longer identifier containing time.Now is not a reference"

reset
printf 'package webapp\n\ntempl One() {\n\t{ time.Now() }\n\t{ time.Now() }\n}\n' \
  >"$work/repo/internal/webapp/one.templ"
printf 'package webapp\n\ntempl Two() {\n\t{ time.Now() }\n}\n' \
  >"$work/repo/internal/webapp/two.templ"
expect 1 "every offending template and line is reported" \
  "internal/webapp/one.templ:4:" \
  "internal/webapp/one.templ:5:" \
  "internal/webapp/two.templ:4:"

reset
rm -rf "$work/repo/internal"
if "$script" "$work/repo" 2>"$work/stderr" >/dev/null; then
  echo "FAIL missing internal directory: exit 0" >&2
  failures=$((failures + 1))
elif ! grep -qF -- "internal: no such directory" "$work/stderr"; then
  echo "FAIL missing internal directory: stderr [$(<"$work/stderr")]" >&2
  failures=$((failures + 1))
else
  echo "ok   missing internal directory"
fi

if ((failures > 0)); then
  exit 1
fi
echo "template-clock-check: all cases pass"
