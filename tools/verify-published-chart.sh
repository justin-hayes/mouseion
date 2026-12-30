#!/usr/bin/env bash
# Pulls a published chart anonymously and verifies it renders exactly the
# release version and image digests.
#
# Usage:
#   tools/verify-published-chart.sh VERSION WEB-DIGEST NLP-DIGEST
#
# The chart is pulled from oci://ghcr.io/justin-hayes/mouseion/chart with empty
# Docker and Helm credential, config and cache locations, so the package must
# be public and no existing login can satisfy the request. Nothing is modified;
# the pull and rendered check live in a temporary directory.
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
docker_config="$work/empty-docker-config"
helm_config="$work/helm-config"
helm_cache="$work/helm-cache"
helm_data="$work/helm-data"
helm_content_cache="$work/helm-content-cache"
xdg_config="$work/xdg-config"
xdg_cache="$work/xdg-cache"
xdg_data="$work/xdg-data"
mkdir -p "$pull_dir" "$docker_config" "$helm_config" "$helm_cache" \
  "$helm_data" "$helm_content_cache" "$xdg_config" "$xdg_cache" "$xdg_data"

# Pull anonymously: give Docker and Helm empty temporary credential, config
# and cache locations so no existing login can satisfy the request.
DOCKER_CONFIG="$docker_config"
HELM_CONFIG_HOME="$helm_config"
HELM_CACHE_HOME="$helm_cache"
HELM_DATA_HOME="$helm_data"
HELM_CONTENT_CACHE="$helm_content_cache"
HELM_REGISTRY_CONFIG="$helm_config/registry/config.json"
HELM_REPOSITORY_CONFIG="$helm_config/repositories.yaml"
HELM_REPOSITORY_CACHE="$helm_cache/repository"
HELM_PLUGINS="$helm_data/plugins"
XDG_CONFIG_HOME="$xdg_config"
XDG_CACHE_HOME="$xdg_cache"
XDG_DATA_HOME="$xdg_data"
export DOCKER_CONFIG HELM_CONFIG_HOME HELM_CACHE_HOME HELM_DATA_HOME \
  HELM_CONTENT_CACHE HELM_REGISTRY_CONFIG HELM_REPOSITORY_CONFIG \
  HELM_REPOSITORY_CACHE HELM_PLUGINS XDG_CONFIG_HOME XDG_CACHE_HOME \
  XDG_DATA_HOME
helm pull oci://ghcr.io/justin-hayes/mouseion/chart \
  --version "$version" --destination "$pull_dir"
"$repo_root/tools/chart-release.sh" check "$pull_dir/chart-${version}.tgz" \
  "$version" "$web_digest" "$nlp_digest"
