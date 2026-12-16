#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cache="$root/.tmp/frontend-css"
mkdir -p "$cache"

if ! tailwind="$(command -v tailwindcss)"; then
  echo "CSS builds require the mise-installed tailwindcss binary on PATH; run 'make tools' or prefix with bin/mise exec --." >&2
  exit 1
fi

# Renovate proposes the daisyUI version; update daisyui_sha256 from the release
# asset before merging (ADR 0189 §8).
daisyui_version=5.8.3
daisyui_sha256=b1e758e7a719ca213ec51b2ebcc58678dd5b79a845b2853cb8a7426b53680762
daisyui="$cache/daisyui-$daisyui_version.mjs"
# The stylesheet and verifier load this unversioned path, so a version bump only
# changes the two lines above.
daisyui_plugin="$cache/daisyui.mjs"

download_verified() {
  local repo="$1" tag="$2" asset="$3" path="$4" checksum="$5"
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
        "https://github.com/$repo/releases/download/$tag/$asset" --output "$path"
    fi
  fi
  local actual
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$path" | cut -d ' ' -f 1)"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$path" | cut -d ' ' -f 1)"
  else
    echo "CSS builds require sha256sum or shasum -a 256" >&2
    exit 1
  fi
  [[ "$actual" == "$checksum" ]] || {
    rm -f "$path"
    echo "Checksum verification failed: $path" >&2
    exit 1
  }
}

download_verified \
  saadeghi/daisyui "v$daisyui_version" "daisyui.mjs" \
  "$daisyui" "$daisyui_sha256"
cp "$daisyui" "$daisyui_plugin.tmp.$$"
mv -f "$daisyui_plugin.tmp.$$" "$daisyui_plugin"

if [[ "${1:-}" == "--print-tailwind-path" ]]; then
  printf '%s\n' "$tailwind"
  exit 0
fi

cd "$root/internal/webapp/styles"
"$tailwind" \
  --input app.css \
  --output ../static/app.css
