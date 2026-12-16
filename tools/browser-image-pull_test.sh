#!/usr/bin/env bash
# Tests tools/browser-image-pull.sh with fake timeout and docker commands.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/browser-image-pull.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
mkdir -p "$work/bin"

cat > "$work/bin/docker" <<'EOF'
#!/usr/bin/env bash
printf '%s\n' "$*" > "$DOCKER_LOG"
exit "${DOCKER_EXIT:-0}"
EOF
cat > "$work/bin/timeout" <<'EOF'
#!/usr/bin/env bash
# Records the invocation, simulates a timeout when TIMEOUT_EXIT is nonzero,
# and otherwise runs the wrapped command.
printf '%s\n' "$*" > "$TIMEOUT_LOG"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --kill-after=*) shift ;;
    *) break ;;
  esac
done
[[ "$#" -ge 3 ]] || exit 2
shift # timeout duration
if [[ "${TIMEOUT_EXIT:-0}" -ne 0 ]]; then
  exit "$TIMEOUT_EXIT"
fi
exec "$@"
EOF
chmod +x "$work/bin/docker" "$work/bin/timeout"

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

run_case() {
  local name=$1 expected_status=$2
  shift 2
  local status
  rm -f "$work/docker.log" "$work/timeout.log"
  set +e
  PATH="$work/bin:$PATH" \
    DOCKER_LOG="$work/docker.log" \
    TIMEOUT_LOG="$work/timeout.log" \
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

image="example.test/playwright:v1.2.3@sha256:abc"

run_case success 0 "$script" "$image"
if [[ "$(cat "$work/docker.log")" != "pull $image" ]]; then
  fail "success: docker pull did not receive the image"
fi
if [[ "$(cat "$work/timeout.log")" != "--kill-after=30s 300 docker pull $image" ]]; then
  fail "success: unexpected timeout invocation: $(cat "$work/timeout.log")"
fi
if [[ -s "$work/stderr" ]]; then
  fail "success: unexpected stderr: $(cat "$work/stderr")"
fi

for exit_status in 124 137; do
  run_case "timeout $exit_status" 1 env TIMEOUT_EXIT="$exit_status" "$script" "$image"
  expect_stderr "timeout $exit_status" \
    "Playwright browser image did not become ready" \
    "timed out after 300s" \
    "$image"
done

run_case "pull failure" 1 env DOCKER_EXIT=7 "$script" "$image"
expect_stderr "pull failure" \
  "Playwright browser image did not become ready" \
  "docker pull exited with status 7" \
  "$image"

run_case "custom timeout" 0 env IMAGE_READY_TIMEOUT_SECONDS=42 "$script" "image"
if [[ "$(cat "$work/timeout.log")" != "--kill-after=30s 42 docker pull image" ]]; then
  fail "custom timeout: unexpected timeout invocation: $(cat "$work/timeout.log")"
fi

run_case "usage" 2 "$script"
if [[ -s "$work/timeout.log" || -s "$work/docker.log" ]]; then
  fail "usage: ran a command before rejecting the missing image"
fi

if ((failures > 0)); then
  exit 1
fi
echo "browser-image-pull: all cases pass"
