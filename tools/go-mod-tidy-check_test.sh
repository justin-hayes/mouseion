#!/usr/bin/env bash
# Tests tools/go-mod-tidy-check.sh.
#
# Seam: `go` on PATH. Each case copies the script into a scratch module with a
# stub go that prints STUB_OUTPUT and exits STUB_STATUS, so the test needs no
# module cache or network. It also checks that go.mod and go.sum come back
# unchanged, which is the point of `go mod tidy -diff`.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/go-mod-tidy-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

mkdir -p "$work/bin"
cat >"$work/bin/go" <<'EOF'
#!/usr/bin/env bash
# Stub go: answers the one call the check makes and records its arguments.
printf '%s' "$STUB_OUTPUT"
printf '%s\n' "$*" >"$STUB_ARGS"
exit "$STUB_STATUS"
EOF
chmod +x "$work/bin/go"

# checksum prints the hash of its arguments.
checksum() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  else
    shasum -a 256 "$@"
  fi
}

# expect <name> <pass|fail> <status> <output> <want output substring>...
expect() {
  local name=$1 want=$2 status_arg=$3 output=$4 dir got=pass got_status=0 out
  shift 4
  dir=$(mktemp -d "$work/case.XXXXXX")
  mkdir -p "$dir/tools"
  cp "$script" "$dir/tools/"
  printf 'module example\n\ngo 1.27.5\n' >"$dir/go.mod"
  printf 'example\n' >"$dir/go.sum"
  local before after
  before=$(cd "$dir" && checksum go.mod go.sum)
  out=$(cd "$dir" && PATH="$work/bin:$PATH" STUB_ARGS="$dir/args" \
    STUB_STATUS="$status_arg" STUB_OUTPUT="$output" \
    tools/go-mod-tidy-check.sh 2>&1) || got_status=$?
  after=$(cd "$dir" && checksum go.mod go.sum)
  [[ $got_status -eq 0 ]] || got=fail

  if [[ $got != "$want" ]]; then
    echo "FAIL $name: got $got (exit $got_status), want $want: [$out]"
    failures=$((failures + 1))
    return
  fi
  if [[ $before != "$after" ]]; then
    echo "FAIL $name: go.mod or go.sum changed; the check must not write"
    failures=$((failures + 1))
    return
  fi
  if [[ "$(cat "$dir/args")" != "mod tidy -diff" ]]; then
    echo "FAIL $name: ran [$(cat "$dir/args")], want [mod tidy -diff]"
    failures=$((failures + 1))
    return
  fi
  local want_output
  for want_output in "$@"; do
    if [[ $out != *"$want_output"* ]]; then
      echo "FAIL $name: output does not contain [$want_output]: [$out]"
      failures=$((failures + 1))
      return
    fi
  done
  echo "ok   $name"
}

expect "a tidy module passes" pass 0 "" ""
expect "an untidy module fails and prints the diff" fail 1 \
  'diff --git a/go.mod b/go.mod
--- a/go.mod
+++ b/go.mod
 require example v1.0.0' \
  "diff --git a/go.mod" "go.mod or go.sum is not tidy"
# go mod tidy -diff exits non-zero for an error too; the guard still fails and
# shows what go said.
expect "a go error fails and prints go's message" fail 2 \
  "go: example.com/x@v1.0.0: reading https://proxy.example/: 404" \
  "reading https://proxy.example/" "go.mod or go.sum is not tidy"

if ((failures > 0)); then
  exit 1
fi
echo "go-mod-tidy-check: all cases pass"
