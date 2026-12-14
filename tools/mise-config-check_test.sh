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

# start_repo begins a fixture repository whose mise.toml pins every tool a
# duplicate-pin fixture can name.
start_repo() {
  cases=$((cases + 1))
  dir="$work/case$cases"
  mkdir -p "$dir"
  cat >"$dir/mise.toml" <<'EOF'
min_version = "2026.12.6"

[tools]
uv = "0.13.0"
node = "20.20.2"
protoc = "29.3"
sqlc = "1.31.1"
golangci-lint = "2.14.0"
biome = "2.6.10"
shellcheck = "0.11.0"
"github:tailwindlabs/tailwindcss" = "4.1.11"
EOF
}

# allowlist <entry>... writes the fixture allowlist, one entry per line.
allowlist() {
  mkdir -p "$dir/tools"
  printf '%s\n' "$@" >"$dir/tools/mise-config-allowlist.txt"
}

# workflow writes the fixture repository's ci.yml from stdin.
workflow() {
  mkdir -p "$dir/.github/workflows"
  cat >"$dir/.github/workflows/ci.yml"
}

# script_file <name> writes a fixture script under tools/ from stdin.
script_file() {
  mkdir -p "$dir/tools"
  cat >"$dir/tools/$1"
}

# expect_repo <status> <description> <stderr substring>... runs the check over
# the repository start_repo built and compares status, stderr and (empty)
# stdout.
expect_repo() {
  local want=$1 name=$2
  shift 2
  local got=0 err out needle
  "$script" "$dir" >"$work/stdout" 2>"$work/stderr" || got=$?
  err=$(<"$work/stderr")
  out=$(<"$work/stdout")
  if [[ $got != "$want" ]]; then
    echo "FAIL $name: exit $got, want $want; stderr [$err]" >&2
    failures=$((failures + 1))
    return
  fi
  if [[ -n $out ]]; then
    echo "FAIL $name: stdout [$out] is not empty" >&2
    failures=$((failures + 1))
    return
  fi
  for needle in "$@"; do
    if ! grep -qF -- "$needle" "$work/stderr"; then
      echo "FAIL $name: stderr [$err] lacks [$needle]" >&2
      failures=$((failures + 1))
      return
    fi
  done
  echo "ok   $name"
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

# A [tools] value must be an exact version, not a tag, a range, a wildcard or
# a template (ADR 0189 §2).
expect 1 "latest is not an exact version" "[tools] uv is not an exact version" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'uv = "latest"'

expect 1 "lts is not an exact version" "[tools] node is not an exact version" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'node = "lts"'

expect 1 "a version range is not an exact version" "[tools] uv is not an exact version" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'uv = ">=0.13.0"'

expect 1 "a wildcard version is not an exact version" "[tools] uv is not an exact version" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'uv = "0.13.*"'

expect 1 "a template is not an exact version" "[tools] uv is not an exact version" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'uv = "{{ env.UV_VERSION }}"'

expect 0 "two-segment, date and pre-release versions are exact" "" \
  'min_version = "2026.12.6"' \
  '' \
  '[tools]' \
  'protoc = "29.3"' \
  'node = "20.20.2"' \
  'biome = "1.0.0-rc.1"' \
  '"github:tailwindlabs/tailwindcss" = "4.1.11"'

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

# Duplicate pin kinds (ADR 0189 §10), unlisted then allowlisted.
start_repo
printf 'UV_VERSION := 0.13.0\n' >"$dir/Makefile"
expect_repo 1 "unlisted Makefile version variable fails" \
  "Makefile:1: uv is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

# Every assignment form a pin can use is a duplicate, not only :=.
start_repo
printf 'UV_VERSION = 0.13.0\nSQLC_VERSION ?= v1.31.1\nGOLANGCI_LINT_VERSION += 2.14.0\n' >"$dir/Makefile"
expect_repo 1 "every Makefile assignment form is a duplicate pin" \
  "Makefile:1: uv is pinned outside mise.toml" \
  "Makefile:2: sqlc is pinned outside mise.toml" \
  "Makefile:3: golangci-lint is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
printf 'UV_VERSION = 0.13.0\nGOLANGCI_LINT_VERSION ::= 2.14.0\n' >"$dir/Makefile"
allowlist "Makefile uv = assignment" "Makefile golangci-lint ::= assignment"
expect_repo 0 "allowlisted = and ::= Makefile assignments pass"

start_repo
printf 'SQLC_VERSION := v1.31.1\n' >"$dir/Makefile"
allowlist "Makefile sqlc existing duplicate pin; removed by the cutover spec"
expect_repo 0 "allowlisted Makefile version variable passes"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up uv
        uses: astral-sh/setup-uv@abc
        with:
          version: '0.13.0'
EOF
expect_repo 1 "unlisted setup action version input fails" \
  ".github/workflows/ci.yml:7: uv is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up uv
        uses: astral-sh/setup-uv@abc
        with:
          version: '0.13.0'
EOF
allowlist ".github/workflows/ci.yml uv existing duplicate pin; removed by the cutover spec"
expect_repo 0 "allowlisted setup action version input passes"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up protoc
        run: |
          gh release download v29.3 --repo protocolbuffers/protobuf
EOF
expect_repo 1 "unlisted workflow release download fails" \
  ".github/workflows/ci.yml:6: protoc is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up protoc
        run: |
          gh release download v29.3 --repo protocolbuffers/protobuf
EOF
allowlist ".github/workflows/ci.yml protoc existing duplicate pin; removed by the cutover spec"
expect_repo 0 "allowlisted workflow release download passes"

# A curl or wget of a /releases/download/ URL is a release download too.
start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up protoc
        run: |
          curl -fsSL https://github.com/protocolbuffers/protobuf/releases/download/v29.3/protoc-29.3-linux-x86_64.zip -o protoc.zip
EOF
expect_repo 1 "unlisted curl release download fails" \
  ".github/workflows/ci.yml:6: protoc is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up protoc
        run: |
          curl -fsSL https://github.com/protocolbuffers/protobuf/releases/download/v29.3/protoc-29.3-linux-x86_64.zip -o protoc.zip
EOF
allowlist ".github/workflows/ci.yml protoc existing curl duplicate pin; removed by the cutover spec"
expect_repo 0 "allowlisted curl release download passes"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up ShellCheck
        run: |
          wget -q https://github.com/koalaman/shellcheck/releases/download/v0.11.0/shellcheck-v0.11.0.linux.x86_64.tar.xz
EOF
expect_repo 1 "unlisted wget release download fails" \
  ".github/workflows/ci.yml:6: shellcheck is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
script_file biome.sh <<'EOF'
biome_version=2.6.10
biome_sha256=abc
EOF
expect_repo 1 "unlisted script checksum table fails" \
  "tools/biome.sh:1: biome is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
script_file biome.sh <<'EOF'
biome_version=2.6.10
biome_sha256=abc
EOF
allowlist "tools/biome.sh biome existing duplicate pin; removed by the cutover spec"
expect_repo 0 "allowlisted script checksum table passes"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up Node
        uses: actions/setup-node@abc
        with:
          node-version: 20
EOF
expect_repo 1 "unlisted setup-node input fails" \
  ".github/workflows/ci.yml:7: node is pinned outside mise.toml"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up sqlc
        uses: sqlc-dev/setup-sqlc@abc
        with:
          sqlc-version: '1.31.1'
EOF
expect_repo 1 "unlisted setup-sqlc input fails" \
  ".github/workflows/ci.yml:7: sqlc is pinned outside mise.toml"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: golangci-lint
        uses: golangci/golangci-lint-action@abc
        with:
          version: v2.14.0
EOF
expect_repo 1 "unlisted golangci-lint action input fails" \
  ".github/workflows/ci.yml:7: golangci-lint is pinned outside mise.toml"

# Blank lines do not end the action context.
start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up uv
        uses: astral-sh/setup-uv@abc

        with:

          version: '0.13.0'
EOF
expect_repo 1 "blank lines inside a step do not hide the input" \
  ".github/workflows/ci.yml:9: uv is pinned outside mise.toml"

# The tailwindcss key maps to the `tailwind` token in the CSS build script.
start_repo
script_file build-frontend-css.sh <<'EOF'
tailwind_version=4.1.11
EOF
expect_repo 1 "tailwind key maps to the script token" \
  "tools/build-frontend-css.sh:1: github:tailwindlabs/tailwindcss is pinned outside mise.toml"

start_repo
script_file build-frontend-css.sh <<'EOF'
tailwind_version=4.1.11
EOF
allowlist "tools/build-frontend-css.sh github:tailwindlabs/tailwindcss existing duplicate pin"
expect_repo 0 "allowlisted tailwind key passes"

# The allowlist ratchet: an entry with no matching duplicate is stale.
start_repo
allowlist "Makefile uv existing duplicate pin"
expect_repo 1 "stale allowlist entry fails" \
  "stale allowlist entry for uv" \
  "tools/mise-config-allowlist.txt"

start_repo
allowlist "Makefile uv"
expect_repo 1 "allowlist entry without a reason fails" \
  "entry needs <path> <tool> <reason>"

# Dockerfiles and prose are not pin sources for this check.
start_repo
printf 'FROM golang:1.27.5\nRUN uv pip install uv==0.13.0\n' >"$dir/Dockerfile"
expect_repo 0 "Dockerfile mentions are ignored"

start_repo
mkdir -p "$dir/nlp"
printf 'RUN uv pip install uv==0.13.0\n' >"$dir/nlp/Dockerfile"
expect_repo 0 "nested Dockerfile mentions are ignored"

start_repo
printf 'Pin uv 0.13.0 and Node 20 in prose.\n' >"$dir/README.md"
expect_repo 0 "Markdown mentions are ignored"

# Tools outside mise.toml never match, even with a checksum table.
start_repo
script_file build-frontend-css.sh <<'EOF'
daisyui_version=5.0.50
daisyui_sha256=dddf
EOF
expect_repo 0 "non-mise tool checksum table is ignored"

# The checksum table is the script duplicate kind; the script's own release
# download line is not counted again.
start_repo
script_file shellcheck.sh <<'EOF'
gh release download v0.11.0 --repo koalaman/shellcheck
EOF
expect_repo 0 "script release download alone is not a duplicate"

# Occurrences are counted per (path, tool): ci.yml can carry two setup-uv
# inputs, so it needs two entries.
start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up uv one
        uses: astral-sh/setup-uv@abc
        with:
          version: '0.13.0'
      - name: Set up uv two
        uses: astral-sh/setup-uv@abc
        with:
          version: '0.13.0'
EOF
allowlist ".github/workflows/ci.yml uv first setup-uv input"
expect_repo 1 "a second duplicate occurrence needs its own entry" \
  ".github/workflows/ci.yml:11: uv is pinned outside mise.toml" \
  "tools/mise-config-allowlist.txt"

start_repo
workflow <<'EOF'
jobs:
  build:
    steps:
      - name: Set up uv one
        uses: astral-sh/setup-uv@abc
        with:
          version: '0.13.0'
      - name: Set up uv two
        uses: astral-sh/setup-uv@abc
        with:
          version: '0.13.0'
EOF
allowlist \
  ".github/workflows/ci.yml uv first setup-uv input" \
  ".github/workflows/ci.yml uv second setup-uv input"
expect_repo 0 "both duplicate occurrences allowlisted pass"

# Recipe uses of a version variable are not pins, and non-mise variables never
# match.
start_repo
cat >"$dir/Makefile" <<'EOF'
TEMPL_VERSION := v0.3.1070
check-uv:
	@echo $(UV_VERSION)
EOF
expect_repo 0 "Makefile recipe uses and non-mise variables are not pins"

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
