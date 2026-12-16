#!/usr/bin/env bash
# Tests tools/epubcheck.sh's shared cache without the network.
#
# Seams: `gh`, `curl`, `unzip` and `java` stubs on PATH; the script copies are
# rewritten with the SHA-256 of a prepared EPUBCheck payload, so checksum
# verification is real. Each repository copy is a separate worktree sharing one
# MOUSEION_TOOL_CACHE.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/epubcheck.sh"
helper="$(cd "$(dirname "$0")" && pwd)/tool-cache.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

mkdir -p "$work/bin"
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
cat >"$work/bin/unzip" <<'EOF'
#!/usr/bin/env bash
printf 'unzip %s\n' "$*" >>"$STUB_UNZIP_LOG"
zip=
dir=
while (($#)); do
  case "$1" in
    -d) dir=$2; shift 2 ;;
    -q | -o) shift ;;
    *) zip=$1; shift ;;
  esac
done
name=${zip##*/}
version=${name#epubcheck-}
version=${version%.zip}
mkdir -p "$dir/epubcheck-$version"
: >"$dir/epubcheck-$version/epubcheck.jar"
EOF
cat >"$work/bin/java" <<'EOF'
#!/usr/bin/env bash
printf 'java %s\n' "$*" >>"$STUB_JAVA_LOG"
if [[ ${1:-} == -jar && ! -f ${2:-} ]]; then
  echo "missing jar: ${2:-}" >&2
  exit 1
fi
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
  mkdir -p "$dir/tools" "$dir/internal/classicalepub"
  : >"$dir/internal/classicalepub/fixture.epub"
  cp "$helper" "$dir/tools/tool-cache.sh"
  sed -e "s/^epubcheck_version=.*/epubcheck_version=$version/" \
    -e "s/^epubcheck_sha256=.*/epubcheck_sha256=$checksum/" \
    "$script" >"$dir/tools/epubcheck.sh"
  chmod +x "$dir/tools/epubcheck.sh"
}

payload_a="$work/epubcheck-a.zip"
payload_b="$work/epubcheck-b.zip"
printf 'epubcheck payload a\n' >"$payload_a"
printf 'epubcheck payload b\n' >"$payload_b"
sha_a=$(sha "$payload_a")
sha_b=$(sha "$payload_b")

shared="$work/shared-cache"
log="$work/downloads"
unzip_log="$work/unzip"
java_log="$work/java"

make_repo "$work/repo-a" 5.4.0 "$sha_a"
make_repo "$work/repo-b" 5.4.0 "$sha_a"
make_repo "$work/repo-bump" 5.5.0 "$sha_b"

run_epubcheck() {
  local repo=$1 payload=$2
  (cd "$repo" && MOUSEION_TOOL_CACHE="$shared" STUB_PAYLOAD="$payload" \
    STUB_DOWNLOAD_LOG="$log" STUB_UNZIP_LOG="$unzip_log" STUB_JAVA_LOG="$java_log" \
    PATH="$work/bin:$PATH" tools/epubcheck.sh)
}

cached_a="$shared/epubcheck/5.4.0/epubcheck-5.4.0.zip"
if run_epubcheck "$work/repo-a" "$payload_a" && \
  [[ -f $cached_a ]] && cmp -s "$cached_a" "$payload_a" && \
  grep -q 'v5.4.0' "$log" && grep -q 'epubcheck.jar' "$java_log"; then
  pass "first worktree downloads into the shared cache and runs EPUBCheck"
else
  fail "first worktree download or verification run"
fi

rm -f "$log" "$unzip_log" "$java_log"
if run_epubcheck "$work/repo-b" "$payload_a" && [[ ! -e $log ]] && \
  grep -q 'epubcheck.jar' "$java_log"; then
  pass "second worktree reuses the shared cache without downloading"
else
  fail "second worktree downloaded or failed to run"
fi

rm -f "$log"
cached_b="$shared/epubcheck/5.5.0/epubcheck-5.5.0.zip"
if run_epubcheck "$work/repo-bump" "$payload_b" && \
  [[ -f $cached_a && -f $cached_b ]] && \
  cmp -s "$cached_a" "$payload_a" && cmp -s "$cached_b" "$payload_b" && \
  grep -q 'v5.5.0' "$log"; then
  pass "a version bump downloads beside the old cached version"
else
  fail "version bump did not keep both cached versions"
fi

printf 'corrupt\n' >"$cached_a"
rm -f "$log"
out=$(run_epubcheck "$work/repo-a" "$payload_a" 2>&1) && status=0 || status=$?
if [[ $status -ne 0 && $out == *"Checksum verification failed"* && ! -e $cached_a && ! -e $log ]]; then
  pass "a corrupted cached archive is rejected and removed"
else
  fail "corrupted cache: status=$status output=[$out] exists=$([[ -e "$cached_a" ]] && echo yes || echo no)"
fi

if ((failures > 0)); then
  exit 1
fi
echo "epubcheck: all cases pass"
