#!/usr/bin/env bash
# Pulls a published chart anonymously and verifies it renders exactly the
# release version and image digests.
#
# Usage:
#   tools/verify-published-chart.sh VERSION WEB-DIGEST NLP-DIGEST
#
# The chart is pulled from oci://ghcr.io/justin-hayes/mouseion/chart with an
# empty Docker configuration, so the package must be public. Nothing is
# modified; the pull and rendered check live in a temporary directory.
set -euo pipefail

usage() {
  cat <<'EOF' >&2
Usage:
  tools/verify-published-chart.sh VERSION WEB-DIGEST NLP-DIGEST
EOF
}

if (($# != 3)); then
  usage
  exit 2
fi

version=$1
web_digest=$2
nlp_digest=$3

semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
digest_re='^sha256:[0-9a-f]{64}$'
if [[ ! "$version" =~ $semver_re ]]; then
  printf "verify-published-chart: expected release version output '%s' is not registry-safe SemVer.\n" "$version" >&2
  exit 1
fi
for pair in "web:${web_digest}" "nlp:${nlp_digest}"; do
  name=${pair%%:*}
  digest=${pair#*:}
  if [[ ! "$digest" =~ $digest_re ]]; then
    printf "verify-published-chart: missing or malformed %s digest '%s'.\n" "$name" "$digest" >&2
    exit 1
  fi
done

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
cleanup() {
  rm -rf -- "$work" || true
}
trap cleanup EXIT

pull_dir="$work/pulled-chart"
mkdir -p "$pull_dir"
DOCKER_CONFIG="$work/empty-docker-config"
export DOCKER_CONFIG
mkdir -p "$DOCKER_CONFIG"
helm pull oci://ghcr.io/justin-hayes/mouseion/chart \
  --version "$version" --destination "$pull_dir"
"$repo_root/tools/chart-release.sh" check "$pull_dir/chart-${version}.tgz" \
  "$version" "$web_digest" "$nlp_digest"
