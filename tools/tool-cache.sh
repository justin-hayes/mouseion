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

# verify_checksum <file> <sha256> <label> checks a file's SHA-256, removing it
# and failing on mismatch. <label> is the path named in the error message.
verify_checksum() {
  local file=$1 checksum=$2 label=$3 actual
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | cut -d ' ' -f 1)"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | cut -d ' ' -f 1)"
  else
    echo "Verifying $label requires sha256sum or shasum -a 256" >&2
    return 1
  fi
  if [[ "$actual" != "$checksum" ]]; then
    rm -f "$file"
    echo "Checksum verification failed: $label" >&2
    return 1
  fi
}

# download_verified <repo> <tag> <asset> <path> <sha256>
# Ensures <path> holds the release asset from <repo> at <tag> and passes the
# SHA-256 check. A missing file is downloaded into a private temporary
# directory under the same cache directory and verified before it is published,
# so a partial, corrupt or concurrently written download is never trusted. The
# final file is verified again on every call, including cache hits. A checksum
# mismatch removes the file and fails.
download_verified() {
  local repo=$1 tag=$2 asset=$3 path=$4 checksum=$5
  local dir tmp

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
    else
      if ! curl --fail --location --proto '=https' --proto-redir '=https' \
        --retry 5 --retry-delay 2 --retry-all-errors \
        --silent --show-error \
        "https://github.com/$repo/releases/download/$tag/$asset" --output "$tmp/$asset"; then
        rm -rf "$tmp"
        return 1
      fi
    fi
    if ! verify_checksum "$tmp/$asset" "$checksum" "$path"; then
      rm -rf "$tmp"
      return 1
    fi
    # Publish with a hard link so an entry another process created while this
    # download ran is kept, and neither process can replace the other's file.
    if ! ln "$tmp/$asset" "$path" 2>/dev/null; then
      if [[ ! -f "$path" ]]; then
        rm -rf "$tmp"
        echo "Could not publish $path" >&2
        return 1
      fi
    fi
    rm -rf "$tmp"
  fi

  verify_checksum "$path" "$checksum" "$path"
}
