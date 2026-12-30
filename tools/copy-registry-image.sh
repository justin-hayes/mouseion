#!/usr/bin/env bash
# Copies one image between registries by digest, byte for byte.
#
# Usage:
#   tools/copy-registry-image.sh SOURCE-REPOSITORY TARGET-REPOSITORY DIGEST
#
# Both repositories are SCHEME://REGISTRY/NAME. The source is read anonymously
# through its token endpoint; the target must accept anonymous pushes. The
# manifest, or an index and every manifest it lists, and all referenced blobs
# are sent through the registry HTTP API exactly as received, so the target
# serves the same digest. `docker pull`, `docker tag` and `docker push` cannot
# promise that: a Docker daemon without the containerd image store writes a new
# manifest on push and may recompress layers or reuse other blobs for them.
#
# Every blob and manifest is checked against its digest before it is sent, and
# the target's copy of DIGEST is read back and checked at the end. Any registry
# error or digest mismatch fails non-zero.
set -euo pipefail

die() {
  printf 'copy-registry-image: %s\n' "$*" >&2
  exit 1
}

if (($# != 3)); then
  echo "usage: tools/copy-registry-image.sh SOURCE-REPOSITORY TARGET-REPOSITORY DIGEST" >&2
  exit 2
fi
root_digest=$3

for tool in curl python3 sha256sum; do
  command -v "$tool" >/dev/null 2>&1 || die "$tool is required"
done

repository_pattern='^(https?://[^/]+)/([^/].*[^/])$'
[[ $1 =~ $repository_pattern ]] || die "source must be SCHEME://REGISTRY/NAME, got $1"
source_registry=${BASH_REMATCH[1]}
source_name=${BASH_REMATCH[2]}
[[ $2 =~ $repository_pattern ]] || die "target must be SCHEME://REGISTRY/NAME, got $2"
target_registry=${BASH_REMATCH[1]}
target_name=${BASH_REMATCH[2]}
digest_pattern='^sha256:[a-f0-9]{64}$'
[[ $root_digest =~ $digest_pattern ]] || die "digest must be sha256:<64 lower-case hex>, got $root_digest"

accept='Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json'

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

check_digest() {
  local file=$1 digest=$2 what=$3 actual
  actual="sha256:$(sha256sum <"$file" | cut -d ' ' -f 1)"
  [[ $actual == "$digest" ]] || die "$what has digest $actual, want $digest"
}

# Sets http_status and http_type for a request that must reach the server.
request() {
  local what=$1 result
  shift
  result=$(curl -sS -w '%{http_code} %{content_type}' "$@") || die "$what failed"
  http_status=${result%% *}
  http_type=${result#* }
}

request "source token request" --retry 3 -o "$work/token.json" \
  "${source_registry}/token?service=${source_registry#*://}&scope=repository:${source_name}:pull"
[[ $http_status == 200 ]] || die "source token request failed with HTTP $http_status"
token=$(python3 -c '
import json
import sys

with open(sys.argv[1], encoding="utf-8") as source:
    data = json.load(source)
print(data.get("token") or data["access_token"])
' "$work/token.json") || die "source token response has no token"

copy_blob() {
  local digest=$1 blob="$work/blob" location separator='?'
  request "target query for blob $digest" -o /dev/null --head \
    "${target_registry}/v2/${target_name}/blobs/${digest}"
  case "$http_status" in
    200) return 0 ;;
    404) ;;
    *) die "target answered HTTP $http_status for blob $digest" ;;
  esac

  # curl drops the Authorization header when the registry redirects the
  # download to another host.
  request "download of blob $digest" --retry 3 -L -o "$blob" \
    -H "Authorization: Bearer ${token}" \
    "${source_registry}/v2/${source_name}/blobs/${digest}"
  [[ $http_status == 200 ]] || die "source answered HTTP $http_status for blob $digest"
  check_digest "$blob" "$digest" "downloaded blob"

  request "upload start for blob $digest" -o /dev/null -D "$work/headers" \
    -X POST -H 'Content-Length: 0' \
    "${target_registry}/v2/${target_name}/blobs/uploads/"
  [[ $http_status == 202 ]] || die "target answered HTTP $http_status starting the upload of blob $digest"
  location=$(tr -d '\r' <"$work/headers" | sed -n 's/^[Ll]ocation: *//p' | tail -n 1)
  [[ -n $location ]] || die "target sent no upload location for blob $digest"
  if [[ $location == /* ]]; then
    location="${target_registry}${location}"
  fi
  if [[ $location == *\?* ]]; then
    separator='&'
  fi
  # -T streams the file; --data-binary would hold a whole layer in memory.
  request "upload of blob $digest" -o /dev/null -T "$blob" \
    -H 'Content-Type: application/octet-stream' \
    "${location}${separator}digest=${digest}"
  [[ $http_status == 201 ]] || die "target answered HTTP $http_status uploading blob $digest"
  rm -f "$blob"
}

copy_manifest() {
  local digest=$1
  local manifest="$work/manifest-${digest#sha256:}" media_type references kind reference
  request "download of manifest $digest" --retry 3 -L -o "$manifest" \
    -H "Authorization: Bearer ${token}" -H "$accept" \
    "${source_registry}/v2/${source_name}/manifests/${digest}"
  [[ $http_status == 200 ]] || die "source answered HTTP $http_status for manifest $digest"
  media_type=$http_type
  check_digest "$manifest" "$digest" "downloaded manifest"

  references=$(python3 -c '
import json
import sys

with open(sys.argv[1], encoding="utf-8") as source:
    data = json.load(source)
if "manifests" in data:
    items = [("manifest", item) for item in data["manifests"]]
else:
    items = [("blob", item) for item in [data["config"], *data["layers"]]]
for kind, item in items:
    print(kind, item["digest"])
' "$manifest") || die "cannot read the references of manifest $digest"
  # A registry refuses a manifest whose references it does not hold yet.
  while read -r kind reference; do
    [[ -n $kind ]] || continue
    [[ $reference =~ $digest_pattern ]] || die "manifest $digest has an unsupported reference $reference"
    "copy_$kind" "$reference"
  done <<<"$references"

  request "upload of manifest $digest" -o /dev/null -T "$manifest" \
    -H "Content-Type: ${media_type}" \
    "${target_registry}/v2/${target_name}/manifests/${digest}"
  [[ $http_status == 201 ]] || die "target answered HTTP $http_status uploading manifest $digest"
}

copy_manifest "$root_digest"

request "target query for manifest $root_digest" -o "$work/served" -H "$accept" \
  "${target_registry}/v2/${target_name}/manifests/${root_digest}"
[[ $http_status == 200 ]] || die "target answered HTTP $http_status for the copied manifest $root_digest"
check_digest "$work/served" "$root_digest" "digest changed while copying: target manifest"
