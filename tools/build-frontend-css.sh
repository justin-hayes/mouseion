#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=tools/tool-cache.sh
source "$root/tools/tool-cache.sh"
# Tailwind and the CSS boundary verifier read an unversioned per-worktree path;
# the downloaded release asset itself lives in the shared per-user cache.
staging="$root/.tmp/frontend-css"
mkdir -p "$staging"

if ! tailwind="$(command -v tailwindcss)"; then
  echo "CSS builds require the mise-installed tailwindcss binary on PATH; run 'make tools' or prefix with bin/mise exec --." >&2
  exit 1
fi

# Renovate proposes the daisyUI version; update daisyui_sha256 from the release
# asset before merging (ADR 0189 §8).
daisyui_version=5.8.3
daisyui_sha256=b1e758e7a719ca213ec51b2ebcc58678dd5b79a845b2853cb8a7426b53680762
daisyui="$(tool_cache_file daisyui "$daisyui_version" "daisyui.mjs")"
daisyui_plugin="$staging/daisyui.mjs"

download_verified \
  saadeghi/daisyui "v$daisyui_version" "daisyui.mjs" \
  "$daisyui" "$daisyui_sha256"
ln -sfn "$daisyui" "$daisyui_plugin.tmp.$$"
mv -f "$daisyui_plugin.tmp.$$" "$daisyui_plugin"

if [[ "${1:-}" == "--print-tailwind-path" ]]; then
  printf '%s\n' "$tailwind"
  exit 0
fi

cd "$root/internal/webapp/styles"
"$tailwind" \
  --input app.css \
  --output ../static/app.css
