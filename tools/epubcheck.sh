#!/usr/bin/env bash
# Validate the classical generator's golden EPUB fixtures with pinned EPUBCheck.
# It fails on any error or warning, so the committed bytes stay clean. Pass
# fixture paths as arguments to check others; by default it checks every .epub
# under internal/classicalepub, so a new golden fixture needs no change here.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=tools/tool-cache.sh
source "$root/tools/tool-cache.sh"

# Renovate proposes the EPUBCheck version; update epubcheck_sha256 from the
# release asset before merging (ADR 0189 §8).
epubcheck_version=5.4.0
epubcheck_sha256=33350c61038e71dfb3d45a76aed04bf5481e6d5500cb780f6e98db8bbd15a28c
epubcheck_asset="epubcheck-$epubcheck_version.zip"
epubcheck_zip="$(tool_cache_file epubcheck "$epubcheck_version" "$epubcheck_asset")"

command -v java >/dev/null 2>&1 || {
  echo "EPUBCheck requires Java; install a JRE 8 or newer and put java on PATH." >&2
  exit 1
}
command -v unzip >/dev/null 2>&1 || {
  echo "EPUBCheck requires unzip to extract the pinned release." >&2
  exit 1
}

download_verified \
  w3c/epubcheck "v$epubcheck_version" "$epubcheck_asset" \
  "$epubcheck_zip" "$epubcheck_sha256"
# Extract into a private per-run directory so a partial or concurrent
# extraction can never be reused; the verified zip is the only cached artifact.
work_root="$root/.tmp/epubcheck"
mkdir -p "$work_root"
work_dir="$(mktemp -d "$work_root/run.XXXXXX")"
trap 'rm -rf "$work_dir"' EXIT
unzip -q -o "$epubcheck_zip" -d "$work_dir"
epubcheck_jar="$work_dir/epubcheck-$epubcheck_version/epubcheck.jar"

invocation_dir="$(pwd -P)"
cd "$root"
fixtures=()
if [[ $# -gt 0 ]]; then
  for fixture in "$@"; do
    case "$fixture" in
      /*) fixtures+=("$fixture") ;;
      *) fixtures+=("$invocation_dir/$fixture") ;;
    esac
  done
else
  while IFS= read -r fixture; do
    fixtures+=("$fixture")
  done < <(find internal/classicalepub -type f -name '*.epub' | sort)
fi
if [[ ${#fixtures[@]} -eq 0 ]]; then
  echo "No classical EPUB golden fixtures found under internal/classicalepub." >&2
  exit 1
fi

for fixture in "${fixtures[@]}"; do
  echo "EPUBCheck: $fixture"
  java -jar "$epubcheck_jar" --failonwarnings "$fixture"
done
