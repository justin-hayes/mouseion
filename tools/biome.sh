#!/usr/bin/env bash
# Run the pinned Biome binary, downloading and checksum-verifying it first.
# Biome is a single Rust binary, so first-party JavaScript needs no npm packages
# (doc/development.md). The version and checksums live here, as the CSS build
# tools' do in tools/build-frontend-css.sh.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cache="$root/.tmp/biome"
mkdir -p "$cache"

biome_version=2.6.10
biome_tag="@biomejs/biome@$biome_version"
# The release download path needs the tag percent-encoded (`@` and `/`); gh
# takes the raw tag.
biome_url_tag="%40biomejs%2Fbiome%40$biome_version"

case "$(uname -s):$(uname -m)" in
  Linux:x86_64)
    biome_platform=linux-x64
    biome_sha256=9a81ccc455f1705939cd3220f8b5bc77cd726e2ab81cb7e9e60ecf1b1421bfc6
    ;;
  Linux:aarch64|Linux:arm64)
    biome_platform=linux-arm64
    biome_sha256=3ffda97c1aaaf5bb7a5feb769a5ecd33abacc6bba2fd0ee78eefc97f73fdb823
    ;;
  Darwin:x86_64)
    biome_platform=darwin-x64
    biome_sha256=9c30ff311ce77153e89357f8149fcdaf8241290269f727250a08a334e94d4fdc
    ;;
  Darwin:arm64)
    biome_platform=darwin-arm64
    biome_sha256=2021b7210f3c6325b815ad53b2dbc6a51cad3938780968b938e992039abe24a4
    ;;
  *)
    echo "Unsupported Biome platform: $(uname -s) $(uname -m)" >&2
    exit 1
    ;;
esac

biome="$cache/biome-$biome_version-$biome_platform"

download_verified() {
  local repo="$1" tag="$2" asset="$3" path="$4" checksum="$5" url_tag="${6:-$2}"
  if [[ ! -f "$path" ]]; then
    # GitHub's HTML release-download redirect has intermittently returned 504
    # from the Actions runners, while the API asset download stays healthy.
    # Prefer gh when it is available and fall back to curl for local builds.
    if command -v gh >/dev/null 2>&1 && \
      gh release download "$tag" --repo "$repo" --pattern "$asset" --dir "$cache" --clobber; then
      mv "$cache/$asset" "$path"
    else
      curl --fail --location --proto '=https' --proto-redir '=https' \
        --retry 5 --retry-delay 2 --retry-all-errors \
        --silent --show-error \
        "https://github.com/$repo/releases/download/$url_tag/$asset" --output "$path"
    fi
  fi
  local actual
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$path" | cut -d ' ' -f 1)"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$path" | cut -d ' ' -f 1)"
  else
    echo "Biome requires sha256sum or shasum -a 256" >&2
    exit 1
  fi
  [[ "$actual" == "$checksum" ]] || {
    rm -f "$path"
    echo "Checksum verification failed: $path" >&2
    exit 1
  }
}

download_verified \
  biomejs/biome "$biome_tag" "biome-$biome_platform" \
  "$biome" "$biome_sha256" "$biome_url_tag"
chmod +x "$biome"

exec "$biome" "$@"
