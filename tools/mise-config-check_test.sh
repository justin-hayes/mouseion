#!/usr/bin/env bash
# Tests tools/mise-config-check.sh against fixture repositories. Drives the
# check only through its REPO-ROOT argument, stdout, stderr and exit status.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/mise-config-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
cases=0

# expect <status> <description> <stderr substring or ""> <mise.toml lines>...
# writes a fixture repository, runs the check and compares its exit status,
# stderr and (empty) stdout.
expect() {
  local want=$1 name=$2 needle=$3
  shift 3
  cases=$((cases + 1))
  local dir="$work/case$cases"
  mkdir -p "$dir"
  printf '%s\n' "$@" >"$dir/mise.toml"
  local got=0
  "$script" "$dir" >"$work/stdout" 2>"$work/stderr" || got=$?
  local err out
  err=$(<"$work/stderr")
  out=$(<"$work/stdout")
  if [[ $got != "$want" ]]; then
    echo "FAIL $name: exit $got, want $want; stderr [$err]" >&2
    failures=$((failures + 1))
  elif [[ -n $needle ]] && ! grep -qF -- "$needle" "$work/stderr"; then
    echo "FAIL $name: stderr [$err] lacks [$needle]" >&2
    failures=$((failures + 1))
  elif [[ -n $out ]]; then
    echo "FAIL $name: stdout [$out] is not empty" >&2
    failures=$((failures + 1))
  else
    echo "ok   $name"
  fi
}

expect 0 "clean config" "" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'uv = "0.13.0"' \
  'node = "20.20.2"'

expect 0 "quoted tool key, single quotes, comments and trailing comments" "" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  '# tailwind needs the backend-in-key form' \
  '"github:tailwindlabs/tailwindcss" = "4.1.11"' \
  "shellcheck = '0.11.0'" \
  'uv = "0.13.0" # pinned'

expect 1 "[env] is named" "mise.toml:3: [env] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[env]' \
  'PYTHONPATH = "nlp/src"'

expect 1 "[settings] is named" "mise.toml:3: [settings] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[settings]' \
  'experimental = true'

expect 1 "[tasks] is named" "mise.toml:3: [tasks] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[tasks]' \
  'build = "make build"'

expect 1 "[hooks] is named" "mise.toml:3: [hooks] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[hooks]' \
  'preinstall = "echo hi"'

expect 1 "[templates] is named" "mise.toml:3: [templates] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[templates]' \
  'uv = "{{env.UV_VERSION}}"'

expect 1 "array-of-tables header is named" "mise.toml:3: [[tools]] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[[tools]]' \
  'uv = "0.13.0"'

expect 1 "dotted top-level key is named" "mise.toml:1: env.PYTHONPATH is not allowed" \
  'env.PYTHONPATH = "nlp/src"' \
  'min_version = "2026.12.6"' \
  '[tools]' \
  'uv = "0.13.0"'

expect 1 "unknown top-level key is named" "mise.toml:2: foo is not allowed" \
  'min_version = "2026.12.6"' \
  'foo = "bar"' \
  '[tools]' \
  'uv = "0.13.0"'

expect 1 "inline table tool value" "mise.toml:4: [tools] node is an inline table" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'node = { version = "20" }'

expect 1 "multi-line inline table tool value" "mise.toml:3: [tools] uv is an inline table" \
  'min_version = "2026.12.6"' \
  '[tools]' \
  'uv = {' \
  '  version = "0.13.0",' \
  '  os = ["linux"],' \
  '}'

expect 1 "[tools.node] section is named" "mise.toml:4: [tools.node] is not allowed" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  '[tools.node]' \
  'version = "20"'

expect 1 "bare dotted tool key is named" "mise.toml:3: [tools] uv.version is a sub-table key" \
  'min_version = "2026.12.6"' \
  '[tools]' \
  'uv.version = "0.13.0"'

expect 1 "array tool value" "mise.toml:3: [tools] uv is an array" \
  'min_version = "2026.12.6"' \
  '[tools]' \
  'uv = ["0.13.0"]'

expect 1 "multi-line array tool value" "mise.toml:3: [tools] uv is an array" \
  'min_version = "2026.12.6"' \
  '[tools]' \
  'uv = [' \
  '  "0.13.0",' \
  ']'

expect 1 "non-string min_version" "mise.toml:1: min_version must be a plain string" \
  'min_version = 2026.12.6' \
  '[tools]' \
  'uv = "0.13.0"'

expect 1 "missing min_version" "mise.toml: has no min_version" \
  '[tools]' \
  'uv = "0.13.0"'

expect 1 "missing [tools]" "mise.toml: has no [tools] table" \
  'min_version = "2026.12.6"'

expect 1 "every offending key is reported" "mise.toml:6: [tools] node is an inline table" \
  'min_version = "2026.12.6"' \
  '' \
  '[env]' \
  'FOO = "x"' \
  '[tools]' \
  'node = { version = "20" }'

expect 2 "a line that is not TOML is malformed" "malformed mise.toml" \
  'min_version = "2026.12.6"' \
  'this is not toml'

cases=$((cases + 1))
dir="$work/case$cases"
mkdir -p "$dir"
: >"$dir/mise.toml"
got=0
"$script" "$dir" >"$work/stdout" 2>"$work/stderr" || got=$?
if [[ $got -eq 2 && -s "$work/stderr" && ! -s "$work/stdout" ]]; then
  echo "ok   empty config exits 2"
else
  echo "FAIL empty config exits 2: exit $got, stderr [$(<"$work/stderr")]" >&2
  failures=$((failures + 1))
fi

dir="$work/no-config"
mkdir -p "$dir"
got=0
"$script" "$dir" >"$work/stdout" 2>"$work/stderr" || got=$?
if [[ $got -eq 0 && ! -s "$work/stdout" && ! -s "$work/stderr" ]]; then
  echo "ok   missing mise.toml passes silently"
else
  echo "FAIL missing mise.toml passes silently: exit $got, stdout [$(<"$work/stdout")], stderr [$(<"$work/stderr")]" >&2
  failures=$((failures + 1))
fi

# With no argument the check reads mise.toml at the script's repository root,
# so the caller's working directory does not matter. A copied tool under a
# fixture repository pins that.
repo="$work/default"
mkdir -p "$repo/tools"
cp "$script" "$repo/tools/mise-config-check.sh"
printf 'min_version = "2026.12.6"\n\n[env]\nFOO = "x"\n' >"$repo/mise.toml"
got=0
(cd / && "$repo/tools/mise-config-check.sh" >"$work/stdout" 2>"$work/stderr") || got=$?
if [[ $got -eq 1 ]] && grep -qF -- "[env] is not allowed" "$work/stderr"; then
  echo "ok   no argument uses the repository root"
else
  echo "FAIL no argument uses the repository root: exit $got, stderr [$(<"$work/stderr")]" >&2
  failures=$((failures + 1))
fi

printf 'min_version = "2026.12.6"\n\n[tools]\nuv = "0.13.0"\n' >"$repo/mise.toml"
got=0
(cd / && "$repo/tools/mise-config-check.sh" >"$work/stdout" 2>"$work/stderr") || got=$?
if [[ $got -eq 0 ]]; then
  echo "ok   no argument passes a clean fixture repository"
else
  echo "FAIL no argument passes a clean fixture repository: exit $got, stderr [$(<"$work/stderr")]" >&2
  failures=$((failures + 1))
fi

repo=$(cd "$(dirname "$script")/.." && pwd)
got=0
"$script" "$repo" >"$work/stdout" 2>"$work/stderr" || got=$?
if [[ $got -eq 0 ]]; then
  echo "ok   repository config"
else
  echo "FAIL repository config: exit $got, stderr [$(<"$work/stderr")]" >&2
  failures=$((failures + 1))
fi

if ((failures > 0)); then
  exit 1
fi
echo "mise-config-check: all cases pass"
