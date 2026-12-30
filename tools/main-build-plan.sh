#!/usr/bin/env bash
# Decides what a commit on main must publish.
#
# Usage:
#   tools/main-build-plan.sh [COMMIT]
#
# Runs in the current Git repository. COMMIT defaults to HEAD.
#
# Reads the published chart version with tools/published-chart.sh, pulls that
# chart anonymously, and compares COMMIT with the base commit recorded there:
# for a main build, the chart's io.github.justin-hayes.mouseion/commit
# annotation; for a release, the commit of tag v<base_version>. Changed paths
# come from `git diff -z --name-only --no-renames <base> <commit>`, read as
# NUL-separated paths so Git quoting cannot hide a changed input.
#
# Outputs, one key=value line on stdout (GitHub Actions output format):
#   publish            true when web, nlp or chart is true
#   web, nlp, chart    true when an input of that package changed
#   base_version       the published chart version compared against
#   web_digest         the base chart's default web image digest
#   nlp_digest         the base chart's default NLP image digest
# A reason for each changed path is written to stderr.
#
# When COMMIT equals the base commit or is an ancestor of it, publish, web,
# nlp and chart are false and the base version and digests are still printed.
# When the base commit is neither an ancestor nor a descendant of COMMIT, the
# script fails. A missing published chart, commit annotation, release tag, or
# malformed chart digest fails non-zero.
#
# Input lists:
#   WEB_INPUTS  Dockerfile, .dockerignore, and every COPY source without
#               --from in Dockerfile.
#   NLP_INPUTS  nlp/Dockerfile, .dockerignore, and every COPY source without
#               --from in nlp/Dockerfile.
#   A source ending in / matches a path with that prefix; another source
#   matches only that exact path. Chart changes are paths under deploy/chart/.
#   tools/main-build-plan_test.sh checks both lists against the Dockerfiles.
#
# Environment:
#   PUBLISHED_CHART_REPOSITORY  registry repository to query and pull as
#                               REGISTRY/OWNER/NAME or
#                               SCHEME://REGISTRY/OWNER/NAME (the scheme
#                               defaults to https); defaults to
#                               ghcr.io/justin-hayes/mouseion/chart. An http
#                               scheme uses Helm's --plain-http.
set -euo pipefail

usage() {
  printf 'Usage: %s [COMMIT]\n' "$0" >&2
}

if (($# > 1)); then
  usage
  exit 2
fi
commit_arg=${1:-HEAD}

for tool in git python3 helm; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'main-build-plan: %s is required\n' "$tool" >&2
    exit 1
  fi
done

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# The Dockerfile COPY sources without --from, plus the Dockerfile itself and
# .dockerignore. tools/main-build-plan_test.sh verifies these lists against the
# Dockerfiles so a new copied input cannot be missed.
WEB_INPUTS=(
  Dockerfile
  .dockerignore
  go.mod
  go.sum
  cmd/
  internal/
  calibre-plugin/
  koreader/
  proto/
  gen/
  migrations/
)
NLP_INPUTS=(
  nlp/Dockerfile
  .dockerignore
  nlp/pyproject.toml
  nlp/uv.lock
  nlp/
  internal/canonicalization/german_post1996.json
  internal/canonicalization/french_spelling_variants.json
  internal/canonicalization/greek_doublets.json
  internal/domain/studyfrequency/it.txt
  internal/domain/studyfrequency/fr.txt
  proto/
  gen/python/
)

repo_spec="${PUBLISHED_CHART_REPOSITORY:-ghcr.io/justin-hayes/mouseion/chart}"
scheme=https
if [[ $repo_spec == *://* ]]; then
  scheme="${repo_spec%%://*}"
  rest="${repo_spec#*://}"
else
  rest="$repo_spec"
fi
case "$scheme" in
  http | https) ;;
  *)
    printf 'main-build-plan: unsupported repository scheme %s\n' "$scheme" >&2
    exit 1
    ;;
esac
registry="${rest%%/*}"
repository="${rest#*/}"
if [[ -z $registry || $rest == "$registry" || -z $repository || $repository != */* ]]; then
  printf 'main-build-plan: PUBLISHED_CHART_REPOSITORY must be REGISTRY/OWNER/NAME, got %s\n' "$repo_spec" >&2
  exit 1
fi
oci_repo="oci://${registry}/${repository}"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

if ! base_version=$("$script_dir/published-chart.sh"); then
  printf 'main-build-plan: could not determine the published chart version\n' >&2
  exit 1
fi
if [[ -z $base_version ]]; then
  printf 'main-build-plan: published-chart.sh printed no version\n' >&2
  exit 1
fi

pull_dir="$work/chart"
docker_config="$work/docker-config"
helm_config="$work/helm-config"
helm_cache="$work/helm-cache"
helm_data="$work/helm-data"
xdg_config="$work/xdg-config"
xdg_cache="$work/xdg-cache"
xdg_data="$work/xdg-data"
mkdir -p "$pull_dir" "$docker_config" "$helm_config" "$helm_cache" "$helm_data" \
  "$xdg_config" "$xdg_cache" "$xdg_data"
helm_args=(pull "$oci_repo" --version "$base_version" --destination "$pull_dir")
if [[ $scheme == http ]]; then
  helm_args+=(--plain-http)
fi
# Pull anonymously: give Helm and Docker empty temporary credential, config
# and cache locations so no existing login can satisfy the request.
if ! env \
  DOCKER_CONFIG="$docker_config" \
  HELM_CONFIG_HOME="$helm_config" \
  HELM_CACHE_HOME="$helm_cache" \
  HELM_DATA_HOME="$helm_data" \
  HELM_REGISTRY_CONFIG="$helm_config/registry/config.json" \
  HELM_REPOSITORY_CONFIG="$helm_config/repositories.yaml" \
  HELM_REPOSITORY_CACHE="$helm_cache/repository" \
  HELM_PLUGINS="$helm_data/plugins" \
  XDG_CONFIG_HOME="$xdg_config" \
  XDG_CACHE_HOME="$xdg_cache" \
  XDG_DATA_HOME="$xdg_data" \
  helm "${helm_args[@]}" >/dev/null; then
  printf 'main-build-plan: could not pull published chart %s from %s\n' "$base_version" "$oci_repo" >&2
  exit 1
fi
shopt -s nullglob
chart_archives=("$pull_dir"/*.tgz)
shopt -u nullglob
if ((${#chart_archives[@]} != 1)); then
  printf 'main-build-plan: expected one pulled chart archive for %s, found %d\n' \
    "$base_version" "${#chart_archives[@]}" >&2
  exit 1
fi
chart_tgz=${chart_archives[0]}

metadata_file="$work/chart-metadata.yaml"
values_file="$work/chart-values.yaml"
if ! helm show chart "$chart_tgz" >"$metadata_file"; then
  printf 'main-build-plan: could not read metadata of chart %s\n' "$base_version" >&2
  exit 1
fi
if ! helm show values "$chart_tgz" >"$values_file"; then
  printf 'main-build-plan: could not read values of chart %s\n' "$base_version" >&2
  exit 1
fi

main_version_re='^0\.0\.0-main\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
if [[ $base_version =~ $main_version_re ]]; then
  if ! annotation_commit=$(python3 - "$metadata_file" <<'PY'
import re
import sys

try:
    lines = open(sys.argv[1], encoding="utf-8").read().splitlines()
except OSError as error:
    sys.exit(f"main-build-plan: cannot read chart metadata: {error}")

annotations = {}
in_annotations = False
for raw in lines:
    if not raw.strip() or raw.lstrip().startswith("#"):
        continue
    if not raw[0].isspace():
        in_annotations = raw.rstrip() == "annotations:"
        continue
    if not in_annotations or ":" not in raw:
        continue
    key, _, value = raw.strip().partition(":")
    key = key.strip().strip("\"'")
    value = value.strip()
    if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
        value = value[1:-1]
    annotations[key] = value

value = annotations.get("io.github.justin-hayes.mouseion/commit", "")
if not re.fullmatch(r"[0-9a-fA-F]{40}", value):
    sys.exit(
        "main-build-plan: published chart annotation "
        "io.github.justin-hayes.mouseion/commit is missing or not a 40-hex commit"
    )
print(value.lower())
PY
  ); then
    exit 1
  fi
  if ! base_commit=$(git rev-parse --verify --quiet "${annotation_commit}^{commit}"); then
    printf 'main-build-plan: base commit %s from chart annotation is not in this repository\n' \
      "$annotation_commit" >&2
    exit 1
  fi
else
  if ! base_commit=$(git rev-parse --verify --quiet "refs/tags/v${base_version}^{commit}"); then
    printf 'main-build-plan: release tag v%s not found for base chart %s\n' \
      "$base_version" "$base_version" >&2
    exit 1
  fi
fi

if ! digests=$(python3 - "$values_file" <<'PY'
import re
import sys

try:
    lines = open(sys.argv[1], encoding="utf-8").read().splitlines()
except OSError as error:
    sys.exit(f"main-build-plan: cannot read chart values: {error}")

stack = []
found = {}
for raw in lines:
    if not raw.strip() or raw.lstrip().startswith("#"):
        continue
    indent = len(raw) - len(raw.lstrip(" "))
    content = raw.strip()
    if ":" not in content:
        continue
    key, _, value = content.partition(":")
    key = key.strip().strip("\"'")
    value = value.strip()
    while stack and stack[-1][0] >= indent:
        stack.pop()
    path = [name for _, name in stack] + [key]
    if value == "":
        stack.append((indent, key))
        continue
    if value.startswith("#"):
        continue
    if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
        value = value[1:-1]
    if path == ["web", "image", "digest"]:
        found["web"] = value
    elif path == ["nlp", "image", "digest"]:
        found["nlp"] = value

digest_re = re.compile(r"^sha256:[0-9a-f]{64}$")
for component in ("web", "nlp"):
    digest = found.get(component, "")
    if not digest_re.fullmatch(digest):
        sys.exit(
            f"main-build-plan: chart default {component} image digest "
            f"{digest!r} is missing or not sha256:<64 lower-case hex>"
        )
print(found["web"])
print(found["nlp"])
PY
); then
  exit 1
fi
web_digest=${digests%%$'\n'*}
nlp_digest=${digests#*$'\n'}

if ! commit_sha=$(git rev-parse --verify --quiet "${commit_arg}^{commit}"); then
  printf 'main-build-plan: commit %s not found in this repository\n' "$commit_arg" >&2
  exit 1
fi

if [[ $commit_sha == "$base_commit" ]]; then
  not_newer=1
elif git merge-base --is-ancestor "$commit_sha" "$base_commit"; then
  not_newer=1
else
  not_newer=0
fi

if ((not_newer)); then
  printf 'main-build-plan: commit %s is the base commit or an ancestor of it; nothing to publish\n' \
    "$commit_sha" >&2
  publish=false
  web=false
  nlp=false
  chart=false
  printf 'publish=%s\nweb=%s\nnlp=%s\nchart=%s\nbase_version=%s\nweb_digest=%s\nnlp_digest=%s\n' \
    "$publish" "$web" "$nlp" "$chart" "$base_version" "$web_digest" "$nlp_digest"
  exit 0
fi
if ! git merge-base --is-ancestor "$base_commit" "$commit_sha"; then
  printf 'main-build-plan: base commit %s and commit %s have unrelated histories\n' \
    "$base_commit" "$commit_sha" >&2
  exit 1
fi

changed_paths="$work/changed-paths"
if ! git diff -z --name-only --no-renames "$base_commit" "$commit_sha" >"$changed_paths"; then
  printf 'main-build-plan: could not diff %s and %s\n' "$base_commit" "$commit_sha" >&2
  exit 1
fi

matches_input() {
  local path=$1 input=$2
  if [[ $input == */ ]]; then
    [[ $path == "$input"* ]]
  else
    [[ $path == "$input" ]]
  fi
}

publish=false
web=false
nlp=false
chart=false

while IFS= read -r -d '' path || [[ -n $path ]]; do
  if [[ -z $path ]]; then
    continue
  fi
  classes=()
  for input in "${WEB_INPUTS[@]}"; do
    if matches_input "$path" "$input"; then
      web=true
      classes+=("web input $input")
      break
    fi
  done
  for input in "${NLP_INPUTS[@]}"; do
    if matches_input "$path" "$input"; then
      nlp=true
      classes+=("nlp input $input")
      break
    fi
  done
  if [[ $path == deploy/chart/* ]]; then
    chart=true
    classes+=("chart")
  fi
  if ((${#classes[@]} == 0)); then
    printf 'main-build-plan: not an input: %s\n' "$path" >&2
  else
    printf 'main-build-plan: %s: %s\n' "${classes[*]}" "$path" >&2
  fi
done <"$changed_paths"

if [[ $web == true || $nlp == true || $chart == true ]]; then
  publish=true
fi

printf 'publish=%s\nweb=%s\nnlp=%s\nchart=%s\nbase_version=%s\nweb_digest=%s\nnlp_digest=%s\n' \
  "$publish" "$web" "$nlp" "$chart" "$base_version" "$web_digest" "$nlp_digest"
