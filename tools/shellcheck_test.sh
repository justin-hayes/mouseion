#!/usr/bin/env bash
# Tests tools/shellcheck.sh without the network.
#
# Seams: `uname` (so the pinned platform and checksum are fixed), `sha256sum`
# (so the archive checksum is controlled), `gh` and `curl` (which record any
# download attempt), and a stub shellcheck binary. Each case runs a copy of the
# script in a scratch checkout whose .tmp/shellcheck cache the case prepares.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/shellcheck.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# The checksum the script pins for the stubbed Linux x86_64 platform.
expected_sha=$(sed -n '/Linux:x86_64)/,/;;/p' "$script" | sed -n 's/.*sha256=\([a-f0-9]*\).*/\1/p')
if [[ -z $expected_sha ]]; then
  echo "FAIL: tools/shellcheck.sh no longer pins a Linux x86_64 checksum" >&2
  exit 1
fi

mkdir -p "$work/bin" "$work/payload/shellcheck-v0.11.0"
cat >"$work/binary-stub" <<'EOF'
#!/usr/bin/env bash
# Stub shellcheck: records the arguments it was handed.
printf '%s\n' "$*" >>"$STUB_BINARY_LOG"
exit 0
EOF
chmod +x "$work/binary-stub"
cp "$work/binary-stub" "$work/payload/shellcheck-v0.11.0/shellcheck"
tar -czf "$work/payload.tar.gz" -C "$work/payload" shellcheck-v0.11.0

cat >"$work/bin/uname" <<'EOF'
#!/usr/bin/env bash
# Stub uname: fixes the platform the script pins a checksum for.
case "$1" in
  -s) echo Linux ;;
  -m) echo x86_64 ;;
  *) exit 1 ;;
esac
EOF
cat >"$work/bin/sha256sum" <<'EOF'
#!/usr/bin/env bash
# Stub sha256sum: prints STUB_SHA so each case controls the verdict.
printf '%s  %s\n' "$STUB_SHA" "$*"
EOF
cat >"$work/bin/gh" <<'EOF'
#!/usr/bin/env bash
# Stub gh: records the download and drops the prepared archive where asked.
printf 'gh %s\n' "$*" >>"$STUB_DOWNLOAD_LOG"
while (($#)); do
  case "$1" in
    --pattern) name=$2; shift 2 ;;
    --dir) dir=$2; shift 2 ;;
    *) shift ;;
  esac
done
cp "$STUB_ARCHIVE" "$dir/$name"
EOF
cat >"$work/bin/curl" <<'EOF'
#!/usr/bin/env bash
# Stub curl: never reached when gh is available.
printf 'curl %s\n' "$*" >>"$STUB_DOWNLOAD_LOG"
exit 1
EOF
chmod +x "$work/bin/"*

# expect <name> <pass|fail> <cached|mismatch|download> <want output substring>...
expect() {
  local name=$1 want=$2 kind=$3 dir got=pass got_status=0 out sha=$expected_sha
  shift 3
  dir=$(mktemp -d "$work/case.XXXXXX")
  mkdir -p "$dir/tools"
  cp "$script" "$dir/tools/"
  printf '#!/usr/bin/env bash\nexit 0\n' >"$dir/tools/demo.sh"
  local cache="$dir/.tmp/shellcheck"
  local archive="$cache/shellcheck-v0.11.0.linux.x86_64.tar.gz"
  local binary="$cache/shellcheck-v0.11.0/shellcheck"
  case $kind in
    cached | mismatch)
      mkdir -p "$cache/shellcheck-v0.11.0"
      printf 'archive\n' >"$archive"
      cp "$work/binary-stub" "$binary"
      chmod +x "$binary"
      ;;
    download) ;;
    *)
      echo "FAIL $name: unknown case $kind" >&2
      exit 1
      ;;
  esac
  if [[ $kind == mismatch ]]; then
    sha=0000000000000000000000000000000000000000000000000000000000000000
  fi
  out=$(cd "$dir" && PATH="$work/bin:$PATH" STUB_SHA="$sha" \
    STUB_DOWNLOAD_LOG="$dir/downloads" STUB_BINARY_LOG="$dir/binary" \
    STUB_ARCHIVE="$work/payload.tar.gz" tools/shellcheck.sh 2>&1) || got_status=$?
  if [[ $got_status -ne 0 ]]; then
    got=fail
  fi

  local problem=
  if [[ $got != "$want" ]]; then
    problem="got $got (exit $got_status), want $want"
  elif (($# > 0)) && [[ $out != *"$1"* ]]; then
    problem="output does not contain [$1]"
  elif [[ $kind == download ]]; then
    if ! grep -q '^gh ' "$dir/downloads" 2>/dev/null; then
      problem="no gh download was attempted"
    elif [[ ! -f $dir/binary ]] || ! grep -q 'tools/demo.sh' "$dir/binary"; then
      problem="the extracted shellcheck did not run over tools/*.sh"
    fi
  elif [[ -e $dir/downloads ]]; then
    problem="downloaded instead of using the cache"
  fi
  if [[ $kind == mismatch && -e $archive ]]; then
    problem="the mismatched archive was not removed"
  fi

  if [[ -n $problem ]]; then
    echo "FAIL $name: $problem: [$out]"
    failures=$((failures + 1))
    return
  fi
  echo "ok   $name"
}

expect "a cached binary runs without a download" pass cached ""
expect "a checksum mismatch fails and removes the archive" fail mismatch \
  "Checksum verification failed"
expect "a missing archive is downloaded, verified, and extracted" pass download ""

if ((failures > 0)); then
  exit 1
fi
echo "shellcheck: all cases pass"
