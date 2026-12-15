#!/usr/bin/env bash
# Validate the classical generator's golden EPUB fixtures with pinned EPUBCheck.
# It fails on any error or warning, so the committed bytes stay clean. Pass
# fixture paths as arguments to check others; by default it checks every .epub
# under internal/classicalepub, so a new golden fixture needs no change here.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cache="$root/.tmp/epubcheck"
mkdir -p "$cache"

# Renovate proposes the EPUBCheck version; update epubcheck_sha256 from the
# release asset before merging (ADR 0189 §8).
epubcheck_version=5.4.0
epubcheck_sha256=33350c61038e71dfb3d45a76aed04bf5481e6d5500cb780f6e98db8bbd15a28c
epubcheck_zip="$cache/epubcheck-$epubcheck_version.zip"

command -v java >/dev/null 2>&1 || {
  echo "EPUBCheck requires Java; install a JRE 8 or newer and put java on PATH." >&2
  exit 1
}
command -v unzip >/dev/null 2>&1 || {
  echo "EPUBCheck requires unzip to extract the pinned release." >&2
  exit 1
}

download_verified() {
  local path="$1" checksum="$2"
  if [[ ! -f "$path" ]]; then
    # GitHub's HTML release-download redirect has intermittently returned 504
    # from the Actions runners, while the API asset download stays healthy.
    # Prefer gh when it is available and fall back to curl for local builds.
    if command -v gh >/dev/null 2>&1 && \
      gh release download "v$epubcheck_version" --repo w3c/epubcheck \
        --pattern "epubcheck-$epubcheck_version.zip" --dir "$cache" --clobber; then
      :
    else
      curl --fail --location --proto '=https' --proto-redir '=https' \
        --retry 5 --retry-delay 2 --retry-all-errors \
        --silent --show-error \
        "https://github.com/w3c/epubcheck/releases/download/v$epubcheck_version/epubcheck-$epubcheck_version.zip" \
        --output "$path"
    fi
  fi
  local actual
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$path" | cut -d ' ' -f 1)"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$path" | cut -d ' ' -f 1)"
  else
    echo "EPUBCheck requires sha256sum or shasum -a 256" >&2
    exit 1
  fi
  [[ "$actual" == "$checksum" ]] || {
    rm -f "$path"
    echo "Checksum verification failed: $path" >&2
    exit 1
  }
}

download_verified "$epubcheck_zip" "$epubcheck_sha256"
# Extract into a private directory so a partial or concurrent extraction can
# never be reused; the verified zip is the only cached artifact.
work_dir="$(mktemp -d "$cache/run.XXXXXX")"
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
