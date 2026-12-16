#!/usr/bin/env bash
# Tests tools/browser-smoke-run.sh with a fake timeout command.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/browser-smoke-run.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
mkdir -p "$work/bin"

cat > "$work/bin/timeout" <<'EOF'
#!/usr/bin/env bash
while [[ $# -gt 0 ]]; do
  case "$1" in
    --kill-after=*) shift ;;
    *) break ;;
  esac
done
[[ "$#" -ge 2 ]] || exit 2
shift # timeout duration
if [[ -n "${TIMEOUT_OUTPUT:-}" ]]; then
  cat "$TIMEOUT_OUTPUT"
fi
if [[ "${TIMEOUT_EXIT:-0}" -ne 0 ]]; then
  exit "$TIMEOUT_EXIT"
fi
exec "$@"
EOF
chmod +x "$work/bin/timeout"

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

run_case() {
  local name=$1 expected_status=$2
  shift 2
  local status
  set +e
  PATH="$work/bin:$PATH" \
    TIMEOUT_OUTPUT="${TIMEOUT_OUTPUT:-}" \
    TIMEOUT_EXIT="${TIMEOUT_EXIT:-0}" \
    "$@" > "$work/stdout" 2> "$work/stderr"
  status=$?
  set -e
  if [[ "$status" -ne "$expected_status" ]]; then
    fail "$name: exit status $status, want $expected_status"
  fi
}

expect_stderr() {
  local name=$1 needle
  shift
  for needle in "$@"; do
    if ! grep -Fq -- "$needle" "$work/stderr"; then
      fail "$name: stderr does not name '$needle': $(cat "$work/stderr")"
    fi
  done
}

run_case success 0 "$script" 660 -- printf '%s\n' "streamed output"
if [[ "$(cat "$work/stdout")" != "streamed output" ]]; then
  fail "success: output was not streamed through"
fi

run_case "command failure" 2 "$script" 660 -- sh -c 'exit 2'
if [[ -s "$work/stderr" ]]; then
  fail "command failure: unexpected stderr: $(cat "$work/stderr")"
fi

printf '%s\n' "container starting" > "$work/pre-test.log"
run_case "timeout before tests" 1 env \
  TIMEOUT_OUTPUT="$work/pre-test.log" TIMEOUT_EXIT=124 \
  "$script" 660 -- true
expect_stderr "timeout before tests" \
  "Playwright browser smoke container did not become ready to run tests within 660s"
if [[ "$(cat "$work/stdout")" != "container starting" ]]; then
  fail "timeout before tests: early output was not streamed through"
fi

printf '%s\n' "Running 406 tests using 4 workers, shard 4 of 4" > "$work/tests-started.log"
run_case "timeout after tests started" 1 env \
  TIMEOUT_OUTPUT="$work/tests-started.log" TIMEOUT_EXIT=137 \
  "$script" 660 -- true
expect_stderr "timeout after tests started" \
  "Browser smoke tests did not finish within 660s"
if grep -Fq "did not become ready" "$work/stderr"; then
  fail "timeout after tests started: wrongly reported a start-up stall"
fi

run_case usage 2 "$script"
if [[ -s "$work/stdout" ]]; then
  fail "usage: unexpected stdout"
fi

if ((failures > 0)); then
  exit 1
fi
echo "browser-smoke-run: all cases pass"
