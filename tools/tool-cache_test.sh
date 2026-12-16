#!/usr/bin/env bash
# Tests tools/tool-cache.sh without the network.
#
# Seams: `gh` and `curl` (stubs that record download attempts and copy a
# prepared payload) and the cache environment variables. Checksums are real
# SHA-256 values of the payloads, so verification is exercised end to end.
set -euo pipefail

helper="$(cd "$(dirname "$0")" && pwd)/tool-cache.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

mkdir -p "$work/bin" "$work/home"
cat >"$work/bin/gh" <<'EOF'
#!/usr/bin/env bash
printf 'gh %s\n' "$*" >>"$STUB_DOWNLOAD_LOG"
if [[ ${STUB_GH_FAIL:-0} == 1 ]]; then
  exit 1
fi
if [[ -n ${STUB_POPULATE_PATH:-} ]]; then
  cp "$STUB_POPULATE_PAYLOAD" "$STUB_POPULATE_PATH"
  ln "$STUB_POPULATE_PATH" "$STUB_POPULATE_MARKER"
fi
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
args="$*"
printf 'curl %s\n' "$args" >>"$STUB_DOWNLOAD_LOG"
while (($#)); do
  case "$1" in
    --output) out=$2; shift 2 ;;
    *) shift ;;
  esac
done
cp "$STUB_PAYLOAD" "$out"
EOF
chmod +x "$work/bin/"*
export PATH="$work/bin:$PATH"

# shellcheck source=tools/tool-cache.sh
source "$helper"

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

# Default location: XDG_CACHE_HOME when set, then HOME/.cache.
got=$(unset MOUSEION_TOOL_CACHE XDG_CACHE_HOME; HOME="$work/home" bash -c '
  source "$1"
  tool_cache_file daisyui 5.8.3 daisyui.mjs
' _ "$helper")
want="$work/home/.cache/mouseion/tools/daisyui/5.8.3/daisyui.mjs"
if [[ $got == "$want" ]]; then pass "default cache uses HOME/.cache"; else fail "default cache: got [$got], want [$want]"; fi

got=$(MOUSEION_TOOL_CACHE="" XDG_CACHE_HOME="$work/xdg" HOME="$work/home" bash -c '
  source "$1"
  tool_cache_file epubcheck 5.4.0 epubcheck-5.4.0.zip
' _ "$helper")
want="$work/xdg/mouseion/tools/epubcheck/5.4.0/epubcheck-5.4.0.zip"
if [[ $got == "$want" ]]; then pass "default cache honours XDG_CACHE_HOME"; else fail "XDG cache: got [$got], want [$want]"; fi

# MOUSEION_TOOL_CACHE overrides the default and a relative value is absolute.
got=$(cd "$work" && MOUSEION_TOOL_CACHE=relative-cache bash -c '
  source "$1"
  tool_cache_file tool 1.0.0 asset.bin
' _ "$helper")
want="$work/relative-cache/tool/1.0.0/asset.bin"
if [[ $got == "$want" ]]; then pass "MOUSEION_TOOL_CACHE overrides the cache location"; else fail "override cache: got [$got], want [$want]"; fi

export MOUSEION_TOOL_CACHE="$work/cache"
export STUB_PAYLOAD="$work/payload-a"
export STUB_DOWNLOAD_LOG="$work/downloads"
unset STUB_GH_FAIL || true
printf 'payload a\n' >"$STUB_PAYLOAD"
sha_a=$(sha "$STUB_PAYLOAD")
path_a=$(tool_cache_file demo 1.0.0 demo.bin)

if download_verified owner/demo v1.0.0 demo.bin "$path_a" "$sha_a"; then
  if [[ -f $path_a ]] && cmp -s "$path_a" "$STUB_PAYLOAD" && grep -q '^gh ' "$STUB_DOWNLOAD_LOG" 2>/dev/null; then
    pass "a missing asset is downloaded and verified"
  else
    fail "download did not cache the payload through gh"
  fi
else
  fail "first download failed"
fi

rm -f "$STUB_DOWNLOAD_LOG"
if download_verified owner/demo v1.0.0 demo.bin "$path_a" "$sha_a"; then
  if [[ ! -e $STUB_DOWNLOAD_LOG ]]; then
    pass "a cached asset is reused without a download and still verified"
  else
    fail "cached asset was downloaded again"
  fi
else
  fail "cached asset verification failed"
fi

# A version bump gets its own entry beside the old one and downloads again.
export STUB_PAYLOAD="$work/payload-b"
printf 'payload b\n' >"$STUB_PAYLOAD"
sha_b=$(sha "$STUB_PAYLOAD")
path_b=$(tool_cache_file demo 2.0.0 demo.bin)
if download_verified owner/demo v2.0.0 demo.bin "$path_b" "$sha_b"; then
  if [[ -f $path_a && -f $path_b ]] && grep -q '^gh ' "$STUB_DOWNLOAD_LOG" 2>/dev/null; then
    pass "a version bump downloads beside the old version"
  else
    fail "version bump did not keep both cache entries and download"
  fi
else
  fail "version bump download failed"
fi

# A corrupted cached file must be rejected and removed, without downloading.
printf 'corrupt\n' >"$path_a"
rm -f "$STUB_DOWNLOAD_LOG"
out=$(download_verified owner/demo v1.0.0 demo.bin "$path_a" "$sha_a" 2>&1) && status=0 || status=$?
if [[ $status -ne 0 && $out == *"Checksum verification failed"* && ! -e $path_a && ! -e $STUB_DOWNLOAD_LOG ]]; then
  pass "a corrupted cached asset is rejected and removed"
else
  fail "corrupted cache: status=$status output=[$out] exists=$([[ -e "$path_a" ]] && echo yes || echo no)"
fi

# A downloaded file that fails its checksum is rejected and leaves no entry.
export STUB_PAYLOAD="$work/payload-corrupt"
printf 'not the expected bytes\n' >"$STUB_PAYLOAD"
path_c=$(tool_cache_file demo 3.0.0 demo.bin)
rm -f "$STUB_DOWNLOAD_LOG"
out=$(download_verified owner/demo v3.0.0 demo.bin "$path_c" "$sha_b" 2>&1) && status=0 || status=$?
if [[ $status -ne 0 && $out == *"Checksum verification failed"* && ! -e $path_c && -e $STUB_DOWNLOAD_LOG ]]; then
  pass "a downloaded asset with a bad checksum is rejected and removed"
else
  fail "bad download checksum: status=$status output=[$out] exists=$([[ -e "$path_c" ]] && echo yes || echo no)"
fi

# When gh fails, curl is the fallback.
export STUB_PAYLOAD="$work/payload-curl"
printf 'payload curl\n' >"$STUB_PAYLOAD"
sha_curl=$(sha "$STUB_PAYLOAD")
path_curl=$(tool_cache_file demo 4.0.0 demo.bin)
rm -f "$STUB_DOWNLOAD_LOG"
STUB_GH_FAIL=1 download_verified owner/demo v4.0.0 demo.bin "$path_curl" "$sha_curl" 2>/dev/null && status=0 || status=$?
if [[ $status -eq 0 && -f $path_curl ]] && grep -q '^gh ' "$STUB_DOWNLOAD_LOG" && grep -q '^curl ' "$STUB_DOWNLOAD_LOG"; then
  pass "curl is used when gh fails"
else
  fail "curl fallback: status=$status log=[$(cat "$STUB_DOWNLOAD_LOG" 2>/dev/null || true)]"
fi

# A concurrent fill that publishes while this download runs is kept as-is.
export STUB_PAYLOAD="$work/payload-concurrent"
printf 'payload concurrent\n' >"$STUB_PAYLOAD"
sha_concurrent=$(sha "$STUB_PAYLOAD")
path_concurrent=$(tool_cache_file demo 5.0.0 demo.bin)
marker="$work/concurrent-marker"
rm -f "$STUB_DOWNLOAD_LOG" "$marker" "$path_concurrent"
STUB_GH_FAIL=0 STUB_POPULATE_PATH="$path_concurrent" \
  STUB_POPULATE_PAYLOAD="$STUB_PAYLOAD" STUB_POPULATE_MARKER="$marker" \
  download_verified owner/demo v5.0.0 demo.bin "$path_concurrent" "$sha_concurrent" 2>/dev/null && status=0 || status=$?
if [[ $status -eq 0 && "$path_concurrent" -ef "$marker" ]]; then
  pass "a concurrent cache fill is not overwritten"
else
  fail "concurrent fill: status=$status path_exists=$([[ -e "$path_concurrent" ]] && echo yes || echo no)"
fi
unset STUB_POPULATE_PATH STUB_POPULATE_PAYLOAD STUB_POPULATE_MARKER || true

if ((failures > 0)); then
  exit 1
fi
echo "tool-cache: all cases pass"
