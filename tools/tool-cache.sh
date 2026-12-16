#!/usr/bin/env bash
# Shared per-user cache for pinned tools the repository downloads itself.
# Source this file from a tools script; it defines functions and has no side
# effects.
#
# The cache root is MOUSEION_TOOL_CACHE when set and non-empty, otherwise
# ${XDG_CACHE_HOME:-$HOME/.cache}/mouseion/tools. Entries are keyed by tool,
# version and asset name, so a version bump downloads beside the old one. Every
# call to download_verified checks the SHA-256 of the cached file, whether it
# was just downloaded or already present.

# tool_cache_root prints the absolute cache root.
tool_cache_root() {
  local root=${MOUSEION_TOOL_CACHE:-}
  if [[ -z "$root" ]]; then
    root="${XDG_CACHE_HOME:-${HOME:?HOME is not set}/.cache}/mouseion/tools"
  fi
  case "$root" in
    /*) ;;
    *) root="$PWD/$root" ;;
  esac
  printf '%s\n' "$root"
}

# tool_cache_file <tool> <version> <asset> prints the cached path for one
# pinned asset. The caller or download_verified creates the parent directory.
tool_cache_file() {
  local tool=$1 version=$2 asset=$3 root
  if [[ -z "$tool" || -z "$version" || -z "$asset" ]]; then
    echo "tool_cache_file requires a tool, version and asset name" >&2
    return 1
  fi
  root="$(tool_cache_root)"
  printf '%s/%s/%s/%s\n' "$root" "$tool" "$version" "$asset"
}

# download_verified <repo> <tag> <asset> <path> <sha256> [url_tag]
# Ensures <path> holds the release asset from <repo> at <tag> and passes the
# SHA-256 check. A missing file is downloaded into a private temporary
# directory under the same cache directory and renamed into place, so a partial
# download is never treated as cached. A checksum mismatch removes the file and
# fails. The optional url_tag is the URL-encoded tag for the release-download
# URL when it differs from the tag passed to gh.
download_verified() {
  local repo=$1 tag=$2 asset=$3 path=$4 checksum=$5 url_tag=${6:-$2}
  local dir tmp actual

  dir="$(dirname "$path")"
  mkdir -p "$dir"

  if [[ ! -f "$path" ]]; then
    tmp="$(mktemp -d "$dir/.download.XXXXXX")"
    # GitHub's HTML release-download redirect has intermittently returned 504
    # from the Actions runners, while the API asset download stays healthy.
    # Prefer gh when it is available and fall back to curl for local builds.
    if command -v gh >/dev/null 2>&1 && \
      gh release download "$tag" --repo "$repo" --pattern "$asset" --dir "$tmp" --clobber; then
      if [[ ! -f "$tmp/$asset" ]]; then
        rm -rf "$tmp"
        echo "Download did not produce $asset from $repo $tag" >&2
        return 1
      fi
      mv -f "$tmp/$asset" "$path"
    else
      if ! curl --fail --location --proto '=https' --proto-redir '=https' \
        --retry 5 --retry-delay 2 --retry-all-errors \
        --silent --show-error \
        "https://github.com/$repo/releases/download/$url_tag/$asset" --output "$tmp/$asset"; then
        rm -rf "$tmp"
        return 1
      fi
      if ! mv -f "$tmp/$asset" "$path"; then
        rm -rf "$tmp"
        return 1
      fi
    fi
    rm -rf "$tmp"
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$path" | cut -d ' ' -f 1)"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$path" | cut -d ' ' -f 1)"
  else
    echo "Verifying $path requires sha256sum or shasum -a 256" >&2
    return 1
  fi
  if [[ "$actual" != "$checksum" ]]; then
    rm -f "$path"
    echo "Checksum verification failed: $path" >&2
    return 1
  fi
}
