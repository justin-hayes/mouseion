#!/usr/bin/env bash
# Tests tools/build-frontend-css.sh's shared cache without the network.
#
# Seams: `tailwindcss`, `gh` and `curl` stubs on PATH; the script copies are
# rewritten with the SHA-256 of a prepared daisyUI payload, so checksum
# verification is real. Each repository copy is a separate worktree sharing one
# MOUSEION_TOOL_CACHE.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/build-frontend-css.sh"
helper="$(cd "$(dirname "$0")" && pwd)/tool-cache.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

mkdir -p "$work/bin"
cat >"$work/bin/tailwindcss" <<'EOF'
#!/usr/bin/env bash
printf 'tailwindcss %s\n' "$*" >>"$STUB_TAILWIND_LOG"
EOF
cat >"$work/bin/gh" <<'EOF'
#!/usr/bin/env bash
printf 'gh %s\n' "$*" >>"$STUB_DOWNLOAD_LOG"
while (($#)); do
  case "$1" in
    --pattern) name=$2; shift 2 ;;
    --dir) dir=$2; shift 2 ;;
    *) shift ;;
  esac
done
cp "$STUB_PAYLOAD" "$dir/$name"
EOF
cat >"$work/bin/curl" <<'EOF'
#!/usr/bin/env bash
printf 'curl %s\n' "$*" >>"$STUB_DOWNLOAD_LOG"
exit 1
EOF
chmod +x "$work/bin/"*

sha() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d ' ' -f 1
  else
    shasum -a 256 "$1" | cut -d ' ' -f 1
  fi
}

fail() {
  echo "FAIL $1" >&2
  failures=$((failures + 1))
}

pass() {
  echo "ok   $1"
}

make_repo() {
  local dir=$1 version=$2 checksum=$3
  mkdir -p "$dir/tools" "$dir/internal/webapp/styles" "$dir/internal/webapp/static"
  : >"$dir/internal/webapp/styles/app.css"
  cp "$helper" "$dir/tools/tool-cache.sh"
  sed -e "s/^daisyui_version=.*/daisyui_version=$version/" \
    -e "s/^daisyui_sha256=.*/daisyui_sha256=$checksum/" \
    "$script" >"$dir/tools/build-frontend-css.sh"
  chmod +x "$dir/tools/build-frontend-css.sh"
}

payload_a="$work/daisyui-a.mjs"
payload_b="$work/daisyui-b.mjs"
printf '// daisyui payload a\n' >"$payload_a"
printf '// daisyui payload b\n' >"$payload_b"
sha_a=$(sha "$payload_a")
sha_b=$(sha "$payload_b")

shared="$work/shared-cache"
log="$work/downloads"
tailwind_log="$work/tailwind"

make_repo "$work/repo-a" 5.8.3 "$sha_a"
make_repo "$work/repo-b" 5.8.3 "$sha_a"
make_repo "$work/repo-bump" 6.0.0 "$sha_b"

run_css() {
  local repo=$1 payload=$2
  (cd "$repo" && MOUSEION_TOOL_CACHE="$shared" STUB_PAYLOAD="$payload" \
    STUB_DOWNLOAD_LOG="$log" STUB_TAILWIND_LOG="$tailwind_log" \
    PATH="$work/bin:$PATH" tools/build-frontend-css.sh)
}

cached_a="$shared/daisyui/5.8.3/daisyui.mjs"
if run_css "$work/repo-a" "$payload_a" && \
  [[ -f $cached_a && -f $work/repo-a/.tmp/frontend-css/daisyui.mjs ]] && \
  cmp -s "$cached_a" "$payload_a" && \
  cmp -s "$work/repo-a/.tmp/frontend-css/daisyui.mjs" "$payload_a" && \
  grep -q 'v5.8.3' "$log" && grep -q 'tailwindcss ' "$tailwind_log"; then
  pass "first worktree downloads into the shared cache and stages the plugin"
else
  fail "first worktree download or staging"
fi

rm -f "$log"
if run_css "$work/repo-b" "$payload_a" && [[ ! -e $log ]] && \
  cmp -s "$work/repo-b/.tmp/frontend-css/daisyui.mjs" "$payload_a"; then
  pass "second worktree reuses the shared cache without downloading"
else
  fail "second worktree downloaded or failed to stage"
fi

rm -f "$log"
cached_b="$shared/daisyui/6.0.0/daisyui.mjs"
if run_css "$work/repo-bump" "$payload_b" && \
  [[ -f $cached_a && -f $cached_b ]] && \
  cmp -s "$cached_a" "$payload_a" && cmp -s "$cached_b" "$payload_b" && \
  grep -q 'v6.0.0' "$log"; then
  pass "a version bump downloads beside the old cached version"
else
  fail "version bump did not keep both cached versions"
fi

printf 'corrupt\n' >"$cached_a"
rm -f "$log"
out=$(run_css "$work/repo-a" "$payload_a" 2>&1) && status=0 || status=$?
if [[ $status -ne 0 && $out == *"Checksum verification failed"* && ! -e $cached_a && ! -e $log ]]; then
  pass "a corrupted cached plugin is rejected and removed"
else
  fail "corrupted cache: status=$status output=[$out] exists=$([[ -e "$cached_a" ]] && echo yes || echo no)"
fi

if ((failures > 0)); then
  exit 1
fi
echo "build-frontend-css: all cases pass"
