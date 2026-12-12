#!/usr/bin/env bash
# Runs the pinned ShellCheck release over every shell script under tools/.
#
# ShellCheck is not a Go tool or a locked Python dependency, so pin its release
# and verify the archive checksum the way tools/build-frontend-css.sh pins
# Tailwind. The archive and extracted binary are cached under .tmp/shellcheck,
# so repeated local runs and CI reruns do not download it again.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cache="$root/.tmp/shellcheck"
mkdir -p "$cache"

shellcheck_version=0.11.0

case "$(uname -s):$(uname -m)" in
  Linux:x86_64)
    platform=linux.x86_64
    sha256=b7af85e41cc99489dcc21d66c6d5f3685138f06d34651e6d34b42ec6d54fe6f6
    ;;
  Linux:aarch64 | Linux:arm64)
    platform=linux.aarch64
    sha256=68a8133197a50beb8803f8d42f9908d1af1c5540d4bb05fdfca8c1fa47decefc
    ;;
  Darwin:x86_64)
    platform=darwin.x86_64
    sha256=c2c15e08df0e8fbc374c335b230a7ee958c313fa5714817a59aa59f1aa594f51
    ;;
  Darwin:arm64)
    platform=darwin.aarch64
    sha256=339b930feb1ea764467013cc1f72d09cd6b869ebf1013296ba9055ab2ffbd26f
    ;;
  *)
    echo "Unsupported ShellCheck platform: $(uname -s) $(uname -m)" >&2
    exit 1
    ;;
esac

asset="shellcheck-v$shellcheck_version.$platform.tar.gz"
archive="$cache/$asset"
release="shellcheck-v$shellcheck_version"
binary="$cache/$release/shellcheck"

if [[ ! -f "$archive" ]]; then
  # GitHub's HTML release-download redirect has intermittently returned 504
  # from the Actions runners, while the API asset download stays healthy.
  # Prefer gh when it is available and fall back to curl for local builds.
  if command -v gh >/dev/null 2>&1 && \
    gh release download "v$shellcheck_version" --repo koalaman/shellcheck \
      --pattern "$asset" --dir "$cache" --clobber; then
    :
  else
    curl --fail --location --proto '=https' --proto-redir '=https' \
      --retry 5 --retry-delay 2 --retry-all-errors \
      --silent --show-error \
      "https://github.com/koalaman/shellcheck/releases/download/v$shellcheck_version/$asset" \
      --output "$archive"
  fi
fi

if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$archive" | cut -d ' ' -f 1)"
elif command -v shasum >/dev/null 2>&1; then
  actual="$(shasum -a 256 "$archive" | cut -d ' ' -f 1)"
else
  echo "ShellCheck requires sha256sum or shasum -a 256" >&2
  exit 1
fi
[[ "$actual" == "$sha256" ]] || {
  rm -f "$archive"
  echo "Checksum verification failed: $archive" >&2
  exit 1
}

if [[ ! -x "$binary" ]]; then
  # Extract into a clean directory so a partial or stale extraction cannot
  # leave a binary the checksum above did not cover.
  rm -rf "${cache:?}/${release:?}"
  tar -xzf "$archive" -C "$cache"
fi

cd "$root"
"$binary" --version
"$binary" tools/*.sh
