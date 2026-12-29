#!/usr/bin/env bash
# Builds, smoke-tests and publishes the web and NLP images and the Helm chart
# for one release version, and writes their digests to GITHUB_OUTPUT.
#
# Usage:
#   tools/publish-packages.sh VERSION
#
# Requires GHCR_USERNAME, GHCR_TOKEN and GITHUB_OUTPUT. The caller logs Docker in
# to ghcr.io and installs the tools pinned in mise.toml before calling this
# script; this script logs Helm in and out itself with the same credentials.
#
# Sequence:
#   1. Refuse VERSION if it already exists in the web, nlp or chart package
#      before building or pushing anything.
#   2. Build both images for linux/amd64 and run the container smoke test on
#      those images.
#   3. Push both images and read their digests from Docker's RepoDigests.
#   4. Write VERSION and both digests into the chart defaults, run make
#      chart-check and check the rendered chart digests.
#   5. Package the chart, push it to ghcr.io/justin-hayes/mouseion, read the
#      chart digest from the push output, log Helm out, and append web_digest,
#      nlp_digest and chart_digest to GITHUB_OUTPUT.
#
# Any failure before the image pushes leaves the registry untouched, a missing
# image digest stops before the chart is pushed, and a missing chart digest
# fails after the push. The stages are separate functions so a second workflow
# can extend them (for example reused image digests or commit labels) without
# changing the release path.
set -euo pipefail

usage() {
  cat <<'EOF' >&2
Usage:
  tools/publish-packages.sh VERSION
EOF
}

if (($# != 1)); then
  usage
  exit 2
fi

version=$1
: "${GHCR_USERNAME:?GHCR_USERNAME is required}"
: "${GHCR_TOKEN:?GHCR_TOKEN is required}"
: "${GITHUB_OUTPUT:?GITHUB_OUTPUT is required}"

semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
digest_re='^sha256:[0-9a-f]{64}$'
if [[ ! "$version" =~ $semver_re ]]; then
  printf "publish-packages: version '%s' is not registry-safe SemVer without a leading v (no build metadata or leading zeros)\n" "$version" >&2
  exit 1
fi

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

registry=ghcr.io
web_repo="${registry}/justin-hayes/mouseion/web"
nlp_repo="${registry}/justin-hayes/mouseion/nlp"
chart_push_target="oci://${registry}/justin-hayes/mouseion"
chart_oci="oci://${registry}/justin-hayes/mouseion/chart"

web_image="${web_repo}:${version}"
nlp_image="${nlp_repo}:${version}"
web_digest=""
nlp_digest=""
chart_digest=""

work=""
helm_logged_in=0
cleanup() {
  if ((helm_logged_in)); then
    helm registry logout "$registry" >/dev/null 2>&1 || true
  fi
  if [[ -n "$work" && -d "$work" ]]; then
    rm -rf -- "$work" || true
  fi
}
trap cleanup EXIT

refuse_existing_version() {
  local package
  for package in web nlp chart; do
    "$repo_root/tools/ghcr-tag-absent.sh" \
      "$registry" "justin-hayes/mouseion/${package}" "$version"
  done
}

build_images() {
  docker build --platform linux/amd64 --tag "$web_image" .
  docker build --platform linux/amd64 \
    --file nlp/Dockerfile \
    --tag "$nlp_image" \
    .
}

smoke_built_images() {
  make container-smoke \
    CONTAINER_SMOKE_WEB_IMAGE="$web_image" \
    CONTAINER_SMOKE_NLP_IMAGE="$nlp_image" \
    CONTAINER_SMOKE_BUILD=0
}

digest_of() {
  local ref=$1 repo=$2 repo_digest
  repo_digest=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$ref" \
    | grep -F "${repo}@" | head -n 1 || true)
  printf '%s' "${repo_digest##*@}"
}

push_images() {
  docker push "$web_image"
  docker push "$nlp_image"

  web_digest=$(digest_of "$web_image" "$web_repo")
  nlp_digest=$(digest_of "$nlp_image" "$nlp_repo")
  local digest
  for digest in "$web_digest" "$nlp_digest"; do
    if [[ ! "$digest" =~ $digest_re ]]; then
      printf "publish-packages: could not read a pushed image digest; got '%s'.\n" "$digest" >&2
      exit 1
    fi
  done
}

prepare_chart() {
  "$repo_root/tools/chart-release.sh" set deploy/chart "$version" "$web_digest" "$nlp_digest"
  make chart-check
  "$repo_root/tools/chart-release.sh" check deploy/chart "$version" "$web_digest" "$nlp_digest"
}

push_chart() {
  work="$(mktemp -d)"
  local packages="$work/chart-package"
  mkdir -p "$packages"
  helm package deploy/chart --destination "$packages"
  local package="${packages}/chart-${version}.tgz"
  if [[ ! -f "$package" ]]; then
    printf 'publish-packages: helm package did not produce %s.\n' "$package" >&2
    exit 1
  fi
  printf '%s\n' "$GHCR_TOKEN" \
    | helm registry login "$registry" --username "$GHCR_USERNAME" --password-stdin
  helm_logged_in=1

  local push_output
  if ! push_output=$(helm push "$package" "$chart_push_target" 2>&1); then
    printf '%s\n' "$push_output" >&2
    exit 1
  fi
  printf '%s\n' "$push_output"
  chart_digest=$(printf '%s\n' "$push_output" | awk '/^Digest:[[:space:]]*/ { print $2; exit }')
  if [[ -z "$chart_digest" ]]; then
    chart_digest=$(printf '%s\n' "$push_output" | grep -oE 'sha256:[0-9a-f]{64}' | head -n 1 || true)
  fi
  if [[ ! "$chart_digest" =~ $digest_re ]]; then
    printf "publish-packages: could not read the pushed chart digest from helm push output (got '%s').\n" "$chart_digest" >&2
    exit 1
  fi
  helm registry logout "$registry" >/dev/null 2>&1 || true
  helm_logged_in=0
}

refuse_existing_version
build_images
smoke_built_images
push_images
prepare_chart
push_chart

{
  echo "web_digest=${web_digest}"
  echo "nlp_digest=${nlp_digest}"
  echo "chart_digest=${chart_digest}"
} >> "$GITHUB_OUTPUT"
printf 'publish-packages: published %s with web %s, nlp %s and chart %s (%s)\n' \
  "$version" "$web_digest" "$nlp_digest" "$chart_digest" "$chart_oci"
