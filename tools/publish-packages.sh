#!/usr/bin/env bash
# Builds, smoke-tests and publishes the web and NLP images and the Helm chart
# for one version, and writes their digests to GITHUB_OUTPUT.
#
# Usage:
#   tools/publish-packages.sh VERSION
#
# Requires GHCR_USERNAME, GHCR_TOKEN and GITHUB_OUTPUT. The caller logs Docker in
# to ghcr.io and installs the tools pinned in mise.toml before calling this
# script; this script logs Helm in and out itself with the same credentials.
#
# Optional environment:
#   WEB_DIGEST  Existing sha256 digest for the web image. When set, the web
#               image is not built or pushed; it is pulled by digest for the
#               container smoke test and written to the chart.
#   NLP_DIGEST  The same for the NLP image.
#   COMMIT      Full 40-hex commit of a main build. Each image this script
#               builds gets the label org.opencontainers.image.revision, and
#               the chart carries the io.github.justin-hayes.mouseion commit,
#               app-migrations and river-version annotations. Unset for a
#               tagged release, which publishes without either.
#
# Sequence:
#   1. Refuse VERSION if it already exists in the web, nlp or chart package
#      before building or pushing anything.
#   2. Build each image that was not supplied as an existing digest for
#      linux/amd64, pull each supplied digest, and run the container smoke test
#      on both images.
#   3. Push each built image and read its digest from Docker's RepoDigests; a
#      supplied digest is reused.
#   4. Write VERSION and both digests into the chart defaults, add the
#      main-build annotations when COMMIT is set, run make chart-check and
#      check the rendered chart digests.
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

web_digest="${WEB_DIGEST:-}"
nlp_digest="${NLP_DIGEST:-}"
commit="${COMMIT:-}"
web_kept=0
nlp_kept=0
if [[ -n "$web_digest" ]]; then
  if [[ ! "$web_digest" =~ $digest_re ]]; then
    printf "publish-packages: WEB_DIGEST '%s' is not sha256:<64 lower-case hex>\n" "$web_digest" >&2
    exit 1
  fi
  web_kept=1
fi
if [[ -n "$nlp_digest" ]]; then
  if [[ ! "$nlp_digest" =~ $digest_re ]]; then
    printf "publish-packages: NLP_DIGEST '%s' is not sha256:<64 lower-case hex>\n" "$nlp_digest" >&2
    exit 1
  fi
  nlp_kept=1
fi
if [[ -n "$commit" ]]; then
  if [[ ! "$commit" =~ ^[0-9a-fA-F]{40}$ ]]; then
    printf "publish-packages: COMMIT '%s' is not a full 40-hex commit\n" "$commit" >&2
    exit 1
  fi
  commit="${commit,,}"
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
work="$(mktemp -d)"

refuse_existing_version() {
  local package
  for package in web nlp chart; do
    "$repo_root/tools/ghcr-tag-absent.sh" \
      "$registry" "justin-hayes/mouseion/${package}" "$version"
  done
}

build_image() {
  local image=$1
  shift
  if [[ -n "$commit" ]]; then
    docker build --platform linux/amd64 \
      --label "org.opencontainers.image.revision=${commit}" \
      --tag "$image" "$@"
  else
    docker build --platform linux/amd64 --tag "$image" "$@"
  fi
}

build_images() {
  if ((web_kept == 0)); then
    build_image "$web_image" .
  fi
  if ((nlp_kept == 0)); then
    build_image "$nlp_image" --file nlp/Dockerfile .
  fi
}

pull_kept_images() {
  if ((web_kept == 1)); then
    docker pull "${web_repo}@${web_digest}"
  fi
  if ((nlp_kept == 1)); then
    docker pull "${nlp_repo}@${nlp_digest}"
  fi
}

smoke_images() {
  local web_smoke_image=$web_image nlp_smoke_image=$nlp_image
  if ((web_kept == 1)); then
    web_smoke_image="${web_repo}@${web_digest}"
  fi
  if ((nlp_kept == 1)); then
    nlp_smoke_image="${nlp_repo}@${nlp_digest}"
  fi
  make container-smoke \
    CONTAINER_SMOKE_WEB_IMAGE="$web_smoke_image" \
    CONTAINER_SMOKE_NLP_IMAGE="$nlp_smoke_image" \
    CONTAINER_SMOKE_BUILD=0
}

digest_of() {
  local ref=$1 repo=$2 repo_digest
  repo_digest=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$ref" \
    | grep -F "${repo}@" | head -n 1 || true)
  printf '%s' "${repo_digest##*@}"
}

push_images() {
  if ((web_kept == 0)); then
    docker push "$web_image"
  fi
  if ((nlp_kept == 0)); then
    docker push "$nlp_image"
  fi

  if ((web_kept == 0)); then
    web_digest=$(digest_of "$web_image" "$web_repo")
  fi
  if ((nlp_kept == 0)); then
    nlp_digest=$(digest_of "$nlp_image" "$nlp_repo")
  fi
  local digest
  for digest in "$web_digest" "$nlp_digest"; do
    if [[ ! "$digest" =~ $digest_re ]]; then
      printf "publish-packages: could not read a pushed image digest; got '%s'.\n" "$digest" >&2
      exit 1
    fi
  done
}

annotate_chart() {
  local chart=deploy/chart
  local -a migration_files
  shopt -s nullglob
  migration_files=("$repo_root"/migrations/*.up.sql)
  shopt -u nullglob
  local migration_count
  migration_count=${#migration_files[@]}
  if ((migration_count == 0)); then
    printf 'publish-packages: no migrations/*.up.sql files found for the chart annotations.\n' >&2
    exit 1
  fi

  local river_version
  if ! river_version=$(awk '
    {
      line = $0
      sub(/\/\/.*/, "", line)
      n = split(line, fields, /[ \t]+/)
      for (i = 1; i <= n; i++) {
        if (fields[i] == "github.com/riverqueue/river") {
          if (i == n) { bad = 1; next }
          version = fields[i + 1]
          count++
        }
      }
    }
    END {
      if (bad || count != 1 || version !~ /^v[0-9]/) exit 1
      print version
    }
  ' "$repo_root/go.mod"); then
    printf 'publish-packages: could not read the github.com/riverqueue/river version from go.mod.\n' >&2
    exit 1
  fi

  if ! awk -v commit="$commit" -v migrations="$migration_count" -v river="$river_version" '
    BEGIN {
      commit_key = "io.github.justin-hayes.mouseion/commit"
      migrations_key = "io.github.justin-hayes.mouseion/app-migrations"
      river_key = "io.github.justin-hayes.mouseion/river-version"
      in_annotations = 0; saw_annotations = 0; bad = 0
      saw_commit = 0; saw_migrations = 0; saw_river = 0
    }
    function emit_missing() {
      if (!saw_commit) {
        print "  " commit_key ": \"" commit "\""
        saw_commit = 1
      }
      if (!saw_migrations) {
        print "  " migrations_key ": \"" migrations "\""
        saw_migrations = 1
      }
      if (!saw_river) {
        print "  " river_key ": \"" river "\""
        saw_river = 1
      }
    }
    {
      if (in_annotations) {
        if ($0 ~ /^[ \t]+/ && $0 !~ /^[ \t]*#/) {
          key = $0
          sub(/^[ \t]+/, "", key)
          sub(/[ \t]*:.*/, "", key)
          if (key == commit_key) {
            print "  " commit_key ": \"" commit "\""
            saw_commit = 1
            next
          }
          if (key == migrations_key) {
            print "  " migrations_key ": \"" migrations "\""
            saw_migrations = 1
            next
          }
          if (key == river_key) {
            print "  " river_key ": \"" river "\""
            saw_river = 1
            next
          }
          print
          next
        }
        emit_missing()
        in_annotations = 0
      }
      if ($0 ~ /^annotations:[ \t]*$/) {
        saw_annotations = 1
        in_annotations = 1
        print
        next
      }
      if ($0 ~ /^annotations:[ \t]*[^ \t]/) {
        bad = 1
        next
      }
      print
    }
    END {
      if (bad) exit 1
      if (in_annotations) {
        emit_missing()
      } else if (!saw_annotations) {
        print "annotations:"
        emit_missing()
      }
    }
  ' "$chart/Chart.yaml" > "$work/Chart.yaml"; then
    printf 'publish-packages: could not add main-build annotations to %s/Chart.yaml.\n' "$chart" >&2
    exit 1
  fi
  cat "$work/Chart.yaml" > "$chart/Chart.yaml"
}

prepare_chart() {
  "$repo_root/tools/chart-release.sh" set deploy/chart "$version" "$web_digest" "$nlp_digest"
  if [[ -n "$commit" ]]; then
    annotate_chart
  fi
  make chart-check
  "$repo_root/tools/chart-release.sh" check deploy/chart "$version" "$web_digest" "$nlp_digest"
}

push_chart() {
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
pull_kept_images
smoke_images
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
