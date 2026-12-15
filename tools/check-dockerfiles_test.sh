#!/usr/bin/env bash
# Tests tools/check-dockerfiles.sh against fixture repositories.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/check-dockerfiles.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# reset writes a complete fixture repository with all checks passing.
reset() {
  rm -rf "$work/repo"
  mkdir -p "$work/repo/nlp"
  printf 'module example\n\ngo 1.27.5\n' > "$work/repo/go.mod"
  printf '# syntax\nFROM golang:1.27.5 AS build\nWORKDIR /src\n' > "$work/repo/Dockerfile"
  printf '3.13.18\n' > "$work/repo/.python-version"
  write_nlp_dockerfile "python:3.13-slim" "uv==0.13.14"
  printf 'min_version = "2026.12.6"\n\n[tools]\nuv = "0.13.14"\nnode = "20.20.2"\n' > "$work/repo/mise.toml"
}

# write_nlp_dockerfile <python image> <uv pin>
write_nlp_dockerfile() {
  printf 'FROM %s\nRUN python -m pip install --no-cache-dir --only-binary :all: %s && uv sync\n' "$1" "$2" \
    > "$work/repo/nlp/Dockerfile"
}

# run_check <pass|fail> <description>
run_check() {
  local want=$1 name=$2 got=pass
  "$script" "$work/repo" > /dev/null 2> "$work/stderr" || got=fail
  if [[ "$got" != "$want" ]]; then
    echo "FAIL: $name: got $got, want $want" >&2
    sed 's/^/  /' "$work/stderr" >&2
    failures=$((failures + 1))
  fi
}

# expect_stderr <description> <needle>...
expect_stderr() {
  local name=$1 needle
  shift
  for needle in "$@"; do
    if ! grep -Fq -- "$needle" "$work/stderr"; then
      echo "FAIL: $name: stderr does not name '$needle'" >&2
      sed 's/^/  /' "$work/stderr" >&2
      failures=$((failures + 1))
    fi
  done
}

# expect_go <pass|fail> <description> <go directive line> <FROM line>
expect_go() {
  local want=$1 name=$2
  reset
  printf 'module example\n\n%s\n' "$3" > "$work/repo/go.mod"
  printf '# syntax\n%s\nWORKDIR /src\n' "$4" > "$work/repo/Dockerfile"
  run_check "$want" "$name"
}

expect_go pass "equal versions" "go 1.27.3" "FROM golang:1.27.3 AS build"
expect_go pass "newer image" "go 1.27.3" "FROM golang:1.27.4 AS build"
expect_go pass "newer minor image" "go 1.27.3" "FROM golang:1.28.0"
expect_go pass "image variant suffix" "go 1.27.3" "FROM golang:1.27.3-bookworm AS build"
expect_go pass "patch 10 sorts after patch 9" "go 1.27.9" "FROM golang:1.27.10"
expect_go fail "older image" "go 1.27.3" "FROM golang:1.27.2 AS build"
expect_stderr "older image" "golang:1.27.2" "go >= 1.27.3" "Bump the FROM golang image"
expect_go fail "older minor image" "go 1.28.0" "FROM golang:1.27.9"
expect_stderr "older minor image" "golang:1.27.9" "go >= 1.28.0" "Bump the FROM golang image"
expect_go fail "unversioned image" "go 1.27.3" "FROM golang:latest AS build"
expect_go fail "no golang image" "go 1.27.3" "FROM debian:trixie"
expect_go fail "no go directive" "toolchain go1.27.3" "FROM golang:1.27.3"

reset
run_check pass "matching Python minor"

reset
write_nlp_dockerfile "python:3.13.18-slim" "uv==0.13.14"
run_check pass "matching Python minor with patch tag"

reset
write_nlp_dockerfile "python:3.12-slim" "uv==0.13.14"
run_check fail "mismatched Python minor"
expect_stderr "mismatched Python minor" \
  "python:3.12" "3.13.18" "Set the FROM python image" "nlp/Dockerfile" ".python-version"

reset
run_check pass "matching uv"

reset
printf '# uv==0.13.13 is old\nFROM python:3.13-slim\nRUN python -m pip install uv==0.13.14\n' \
  > "$work/repo/nlp/Dockerfile"
run_check pass "uv pin ignores comments"

reset
write_nlp_dockerfile "python:3.13-slim" "uv==0.13.13"
run_check fail "mismatched uv"
expect_stderr "mismatched uv" \
  "uv==0.13.13" 'uv = "0.13.14"' "Set the uv== pin" "nlp/Dockerfile" "mise.toml"

reset
rm "$work/repo/.python-version"
run_check fail "missing .python-version"
expect_stderr "missing .python-version" "missing" ".python-version" "record"

reset
printf '3.13\n' > "$work/repo/.python-version"
run_check fail "malformed .python-version"
expect_stderr "malformed .python-version" \
  ".python-version" "not an exact Python version" "major.minor.patch"

reset
printf 'FROM python:3.13-slim\nRUN uv sync\n' > "$work/repo/nlp/Dockerfile"
run_check fail "missing uv pin"
expect_stderr "missing uv pin" \
  "no uv==<version> install found" "nlp/Dockerfile" "mise.toml"

reset
printf 'FROM python:3.13-slim\nENV UV_PIN=uv==0.13.14\nRUN uv sync\n' > "$work/repo/nlp/Dockerfile"
run_check fail "missing uv pin despite ENV decoy"
expect_stderr "missing uv pin despite ENV decoy" \
  "no uv==<version> install found" "nlp/Dockerfile" "mise.toml"

reset
printf 'FROM python:3.13-slim\nENV UV_PIN=uv==0.13.14\nRUN python -m pip install --no-cache-dir uv==0.13.13 && uv sync\n' \
  > "$work/repo/nlp/Dockerfile"
run_check fail "mismatched uv is not masked by ENV decoy"
expect_stderr "mismatched uv is not masked by ENV decoy" \
  "uv==0.13.13" 'uv = "0.13.14"' "Set the uv== pin" "nlp/Dockerfile" "mise.toml"

reset
printf 'FROM python:3.13-slim\nRUN python -m pip install \\\n    uv==0.13.14 && uv sync\n' \
  > "$work/repo/nlp/Dockerfile"
run_check pass "uv pin on continued RUN line"

if ((failures > 0)); then
  exit 1
fi
echo "check-dockerfiles: all cases pass"
