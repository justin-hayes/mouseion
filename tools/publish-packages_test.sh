#!/usr/bin/env bash
# Tests tools/publish-packages.sh with fake docker, helm, make and registry
# responses on PATH: a normal release publication in order, refusal of an
# existing version before anything is built or pushed, a failed smoke test
# that pushes nothing, a missing image digest that stops before the chart
# push, a missing chart digest, kept web and NLP digests, main-build revision
# labels and chart annotations, a main-build chart check failure that leaves
# GHCR untouched, a main-build preflight order with a disposable local
# registry, a GHCR digest that differs from the local one, and a release
# without either labels or annotations.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
script_src="$repo_root/tools/publish-packages.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

version="2.1.2"
web_digest="sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
nlp_digest="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
chart_digest="sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
kept_web_digest="sha256:1111111111111111111111111111111111111111111111111111111111111111"
kept_nlp_digest="sha256:2222222222222222222222222222222222222222222222222222222222222222"
other_digest="sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
commit="0123456789abcdef0123456789abcdef01234567"

pass() {
  echo "ok   $*"
}

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

fakebin="$work/bin"
mkdir -p "$fakebin"
log="$work/calls"
github_output="$work/github-output"

cat >"$fakebin/curl" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

args=("$@")
url=""
output=""
headers=""
write_code=0
skip=0
for ((i = 0; i < ${#args[@]}; i++)); do
  if ((skip == 1)); then
    skip=0
    continue
  fi
  case "${args[i]}" in
    -sS) ;;
    -u | -H)
      skip=1
      ;;
    -o)
      output=${args[i + 1]}
      skip=1
      ;;
    -D)
      headers=${args[i + 1]}
      skip=1
      ;;
    -w)
      write_code=1
      skip=1
      ;;
    -*)
      echo "fake curl: unsupported flag ${args[i]}" >&2
      exit 64
      ;;
    *)
      url=${args[i]}
      ;;
  esac
done

printf 'curl %s\n' "$url" >>"${FAKE_LOG:?}"
status=200
body='{"tags":[]}'
if [[ $url == *"/token?"* ]]; then
  body='{"token":"registry-token"}'
else
  existing=${FAKE_EXISTING_REPO:-}
  if [[ -n $existing && $url == *"/v2/${existing}/tags/list"* ]]; then
    body=$(printf '{"tags":["%s"]}' "${FAKE_EXISTING_TAG:-}")
  fi
fi

if [[ -n $headers ]]; then
  printf 'HTTP/1.1 %s OK\r\n' "$status" >"$headers"
fi
if [[ -n $output ]]; then
  printf '%s' "$body" >"$output"
  if ((write_code == 1)); then printf '%s' "$status"; fi
else
  if ((write_code == 1)); then
    printf '%s\n%s' "$body" "$status"
  else
    printf '%s\n' "$body"
  fi
fi
SH

cat >"$fakebin/docker" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

log=${FAKE_LOG:?}
case ${1:-} in
  build)
    tag=""
    labels=""
    previous=""
    for arg in "$@"; do
      if [[ $previous == "--tag" ]]; then
        tag=$arg
      fi
      if [[ $previous == "--label" ]]; then
        labels+=" label=$arg"
      fi
      previous=$arg
    done
    printf 'docker build %s%s\n' "$tag" "$labels" >>"$log"
    ;;
  pull)
    printf 'docker pull %s\n' "${2:-}" >>"$log"
    ;;
  push)
    printf 'docker push %s\n' "${2:-}" >>"$log"
    ;;
  tag)
    printf 'docker tag %s %s\n' "${2:-}" "${3:-}" >>"$log"
    ;;
  run)
    printf 'docker run registry:2\n' >>"$log"
    ;;
  port)
    printf 'docker port %s %s\n' "${2:-}" "${3:-}" >>"$log"
    printf '127.0.0.1:5000\n'
    ;;
  rm)
    printf 'docker rm %s\n' "$*" >>"$log"
    ;;
  image)
    if [[ ${2:-} != "inspect" ]]; then
      echo "fake docker: unsupported image command $*" >&2
      exit 64
    fi
    ref=${*: -1}
    printf 'docker image inspect %s\n' "$ref" >>"$log"
    case $ref in
      *@*) repo=${ref%@*} ;;
      *) repo=${ref%:*} ;;
    esac
    local_registry=0
    case $repo in
      localhost:* | 127.0.0.1:*) local_registry=1 ;;
    esac
    case $repo in
      */justin-hayes/mouseion/web)
        if ((local_registry)); then
          digest=${FAKE_LOCAL_WEB_DIGEST:-${FAKE_WEB_DIGEST:-}}
        else
          digest=${FAKE_GHCR_WEB_DIGEST:-${FAKE_WEB_DIGEST:-}}
        fi
        ;;
      */justin-hayes/mouseion/nlp)
        if ((local_registry)); then
          digest=${FAKE_LOCAL_NLP_DIGEST:-${FAKE_NLP_DIGEST:-}}
        else
          digest=${FAKE_GHCR_NLP_DIGEST:-${FAKE_NLP_DIGEST:-}}
        fi
        ;;
      *)
        echo "fake docker: unsupported image reference $ref" >&2
        exit 64
        ;;
    esac
    if [[ ${FAKE_MISSING_REPO:-} == "${repo#*/}" ]]; then
      digest=""
    fi
    if [[ -n $digest ]]; then
      printf '%s@%s\n' "$repo" "$digest"
    fi
    ;;
  *)
    echo "fake docker: unsupported command $*" >&2
    exit 64
    ;;
esac
SH

cat >"$fakebin/make" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

printf 'make %s\n' "$*" >>"${FAKE_LOG:?}"
case ${1:-} in
  container-smoke)
    if [[ ${FAKE_SMOKE_FAIL:-0} == 1 ]]; then
      echo "fake make: container smoke failed" >&2
      exit 1
    fi
    ;;
  chart-check)
    if [[ ${FAKE_CHART_CHECK_FAIL:-0} == 1 ]]; then
      echo "fake make: chart check failed" >&2
      exit 1
    fi
    ;;
  *)
    echo "fake make: unexpected target $*" >&2
    exit 64
    ;;
esac
SH

cat >"$fakebin/helm" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

log=${FAKE_LOG:?}
case ${1:-} in
  package)
    chart=$2
    shift 2
    destination=""
    while (($# > 0)); do
      case $1 in
        --destination)
          destination=$2
          shift 2
          ;;
        *)
          echo "fake helm package: unexpected argument $1" >&2
          exit 64
          ;;
      esac
    done
    chart_version=$(awk '/^version:/ { print $2; exit }' "$chart/Chart.yaml")
    printf 'helm package %s\n' "$chart" >>"$log"
    mkdir -p "$destination"
    : >"$destination/chart-${chart_version}.tgz"
    ;;
  registry)
    action=${2:-}
    registry=${3:-}
    case $action in
      login)
        cat >/dev/null
        printf 'helm registry login %s\n' "$registry" >>"$log"
        ;;
      logout)
        printf 'helm registry logout %s\n' "$registry" >>"$log"
        ;;
      *)
        echo "fake helm registry: unsupported action $*" >&2
        exit 64
        ;;
    esac
    ;;
  push)
    package=$2
    printf 'helm push %s %s\n' "$(basename "$package")" "$3" >>"$log"
    if [[ ${FAKE_CHART_DIGEST_MISSING:-0} == 1 ]]; then
      printf 'Pushed: ghcr.io/justin-hayes/mouseion/chart\n'
    else
      printf 'Pushed: ghcr.io/justin-hayes/mouseion/chart\n'
      printf 'Digest: %s\n' "${FAKE_CHART_DIGEST:?}"
    fi
    ;;
  show)
    if [[ ${2:-} != "chart" ]]; then
      echo "fake helm show: unsupported subcommand $*" >&2
      exit 64
    fi
    chart=$3
    printf 'helm show chart %s\n' "$chart" >>"$log"
    if [[ -d $chart ]]; then
      cat "$chart/Chart.yaml"
    else
      printf 'apiVersion: v2\nname: chart\nversion: %s\nappVersion: "%s"\n' \
        "${FAKE_CHART_VERSION:?}" "${FAKE_CHART_VERSION:?}"
    fi
    ;;
  template)
    if [[ ${2:-} != "mouseion" ]]; then
      echo "fake helm template: unexpected release name $*" >&2
      exit 64
    fi
    chart=$3
    printf 'helm template %s %s\n' "$2" "$chart" >>"$log"
    rendered_web=${FAKE_RENDER_WEB_DIGEST:-}
    rendered_nlp=${FAKE_RENDER_NLP_DIGEST:-}
    if [[ -z $rendered_web || -z $rendered_nlp ]]; then
      top=""
      subkey=""
      while IFS= read -r line || [[ -n $line ]]; do
        if [[ $line =~ ^([A-Za-z_][A-Za-z0-9_]*): ]]; then
          top=${BASH_REMATCH[1]}
          subkey=""
        elif [[ $line =~ ^\ \ ([A-Za-z_][A-Za-z0-9_]*): ]]; then
          subkey=${BASH_REMATCH[1]}
        elif [[ $line =~ ^\ \ \ \ digest:[[:space:]]*(.*)$ ]]; then
          image_digest=${BASH_REMATCH[1]}
          image_digest=${image_digest#\"}
          image_digest=${image_digest%\"}
          if [[ $top == "web" && $subkey == "image" ]]; then
            rendered_web=$image_digest
          fi
          if [[ $top == "nlp" && $subkey == "image" ]]; then
            rendered_nlp=$image_digest
          fi
        fi
      done <"$chart/values.yaml"
    fi
    printf 'kind: Deployment\n'
    printf 'image: ghcr.io/justin-hayes/mouseion/web@%s\n' "$rendered_web"
    printf 'image: ghcr.io/justin-hayes/mouseion/nlp@%s\n' "$rendered_nlp"
    ;;
  *)
    echo "fake helm: unsupported command $*" >&2
    exit 64
    ;;
esac
SH

chmod +x "$fakebin/curl" "$fakebin/docker" "$fakebin/make" "$fakebin/helm"

make_repo() {
  rm -rf "$work/repo"
  mkdir -p "$work/repo/tools" "$work/repo/deploy" "$work/repo/migrations"
  cp "$script_src" "$work/repo/tools/publish-packages.sh"
  cp "$repo_root/tools/ghcr-tag-absent.sh" "$work/repo/tools/ghcr-tag-absent.sh"
  cp "$repo_root/tools/chart-release.sh" "$work/repo/tools/chart-release.sh"
  cp -R "$repo_root/tools/chart-fixtures" "$work/repo/tools/chart-fixtures"
  cp -R "$repo_root/deploy/chart" "$work/repo/deploy/chart"
  : > "$work/repo/migrations/000001_initialize.up.sql"
  : > "$work/repo/migrations/000002_add_table.up.sql"
  : > "$work/repo/migrations/000002_add_table.down.sql"
  cat > "$work/repo/go.mod" <<'GOMOD'
module example.com/mouseion

go 1.25

require (
	github.com/riverqueue/river v0.51.3
)
GOMOD
  chmod +x "$work/repo/tools/publish-packages.sh" \
    "$work/repo/tools/ghcr-tag-absent.sh" \
    "$work/repo/tools/chart-release.sh"
}

reset_case() {
  : >"$log"
  : >"$github_output"
}

run_script() {
  local status=0
  (
    cd "$work/repo"
    env \
      PATH="$fakebin:$PATH" \
      FAKE_LOG="$log" \
      GHCR_USERNAME=test-user \
      GHCR_TOKEN=test-token \
      GITHUB_OUTPUT="$github_output" \
      FAKE_WEB_DIGEST="$web_digest" \
      FAKE_NLP_DIGEST="$nlp_digest" \
      FAKE_CHART_DIGEST="$chart_digest" \
      "$@" \
      "$work/repo/tools/publish-packages.sh" "$version"
  ) >"$work/out" 2>&1 || status=$?
  return "$status"
}

expect_status() {
  local name=$1 want=$2 got=$3
  if [[ $got == "$want" ]]; then
    pass "$name"
  else
    fail "$name: status $got want $want: $(cat "$work/out")"
  fi
}

assert_log_has() {
  local name=$1 needle=$2
  if grep -Fq -- "$needle" "$log"; then
    pass "$name"
  else
    fail "$name: calls lack '$needle': $(cat "$log")"
  fi
}

assert_log_lacks() {
  local name=$1 needle=$2
  if grep -Fq -- "$needle" "$log"; then
    fail "$name: calls unexpectedly contain '$needle': $(cat "$log")"
  else
    pass "$name"
  fi
}

assert_log_empty_of_commands() {
  local name=$1
  if grep -Eq '^(docker|make|helm) ' "$log"; then
    fail "$name: unexpected build/push calls: $(cat "$log")"
  else
    pass "$name"
  fi
}

assert_annotation() {
  local name=$1 key=$2 want=$3
  if grep -qx "  ${key}: \"${want}\"" "$work/repo/deploy/chart/Chart.yaml"; then
    pass "$name"
  else
    fail "$name: chart lacks ${key}: \"${want}\": $(cat "$work/repo/deploy/chart/Chart.yaml")"
  fi
}

assert_no_annotations() {
  local name=$1
  if grep -q '^annotations:' "$work/repo/deploy/chart/Chart.yaml"; then
    fail "$name: chart unexpectedly has annotations: $(cat "$work/repo/deploy/chart/Chart.yaml")"
  else
    pass "$name"
  fi
}

assert_output_digest() {
  local name=$1 key=$2 want=$3
  if grep -qx "${key}=${want}" "$github_output"; then
    pass "$name"
  else
    fail "$name: GITHUB_OUTPUT lacks ${key}=${want}: $(cat "$github_output")"
  fi
}

assert_order() {
  local name=$1
  shift
  local previous=0 pattern line
  for pattern in "$@"; do
    line=$(grep -n -m 1 -F -- "$pattern" "$log" | cut -d: -f1 || true)
    if [[ -z $line ]]; then
      fail "$name: calls lack '$pattern': $(cat "$log")"
      return
    fi
    if ((line <= previous)); then
      fail "$name: '$pattern' is out of order: $(cat "$log")"
      return
    fi
    previous=$line
  done
  pass "$name"
}

web_image="ghcr.io/justin-hayes/mouseion/web:${version}"
nlp_image="ghcr.io/justin-hayes/mouseion/nlp:${version}"

echo "== normal publication in order"
make_repo
reset_case
if run_script; then
  status=0
else
  status=$?
fi
expect_status "normal publication succeeds" 0 "$status"
if grep -qx "web_digest=${web_digest}" "$github_output" &&
  grep -qx "nlp_digest=${nlp_digest}" "$github_output" &&
  grep -qx "chart_digest=${chart_digest}" "$github_output"; then
  pass "GITHUB_OUTPUT records all three digests"
else
  fail "GITHUB_OUTPUT lacks the three digests: $(cat "$github_output")"
fi
if grep -qx "version: ${version}" "$work/repo/deploy/chart/Chart.yaml" &&
  grep -qx "appVersion: \"${version}\"" "$work/repo/deploy/chart/Chart.yaml"; then
  pass "chart defaults are set to the release version"
else
  fail "chart Chart.yaml was not updated"
fi
assert_order "publication runs in order" \
  "curl https://ghcr.io/v2/justin-hayes/mouseion/web/tags/list?n=1000" \
  "curl https://ghcr.io/v2/justin-hayes/mouseion/nlp/tags/list?n=1000" \
  "curl https://ghcr.io/v2/justin-hayes/mouseion/chart/tags/list?n=1000" \
  "docker build $web_image" \
  "docker build $nlp_image" \
  "make container-smoke CONTAINER_SMOKE_WEB_IMAGE=$web_image CONTAINER_SMOKE_NLP_IMAGE=$nlp_image CONTAINER_SMOKE_BUILD=0" \
  "docker push $web_image" \
  "docker push $nlp_image" \
  "docker image inspect $web_image" \
  "docker image inspect $nlp_image" \
  "make chart-check" \
  "helm show chart deploy/chart" \
  "helm template mouseion deploy/chart" \
  "helm package deploy/chart" \
  "helm registry login ghcr.io" \
  "helm push chart-${version}.tgz oci://ghcr.io/justin-hayes/mouseion" \
  "helm registry logout ghcr.io"

echo "== an existing version is refused before building"
for existing_package in web nlp chart; do
  make_repo
  reset_case
  if run_script \
    "FAKE_EXISTING_REPO=justin-hayes/mouseion/${existing_package}" \
    "FAKE_EXISTING_TAG=${version}"; then
    status=0
  else
    status=$?
  fi
  name="existing ${existing_package} version is refused"
  expect_status "$name" 1 "$status"
  if grep -Fq "already exists" "$work/out"; then
    pass "$name names the existing tag"
  else
    fail "$name did not name the existing tag: $(cat "$work/out")"
  fi
  assert_log_empty_of_commands "$name does not build or push"
done

echo "== a failed smoke pushes nothing"
make_repo
reset_case
if run_script "FAKE_SMOKE_FAIL=1"; then
  status=0
else
  status=$?
fi
expect_status "failed smoke fails publication" 1 "$status"
assert_log_has "failed smoke ran container smoke" \
  "make container-smoke CONTAINER_SMOKE_WEB_IMAGE=$web_image CONTAINER_SMOKE_NLP_IMAGE=$nlp_image CONTAINER_SMOKE_BUILD=0"
assert_log_lacks "failed smoke does not push web" "docker push $web_image"
assert_log_lacks "failed smoke does not push NLP" "docker push $nlp_image"
assert_log_lacks "failed smoke does not touch the chart" "helm push"

echo "== a missing image digest stops before the chart push"
make_repo
reset_case
if run_script "FAKE_MISSING_REPO=justin-hayes/mouseion/nlp"; then
  status=0
else
  status=$?
fi
expect_status "missing image digest fails publication" 1 "$status"
if grep -Fq "pushed image digest" "$work/out"; then
  pass "missing image digest names the image digest"
else
  fail "missing image digest output lacks the reason: $(cat "$work/out")"
fi
assert_log_lacks "missing image digest does not check the chart" "make chart-check"
assert_log_lacks "missing image digest does not package the chart" "helm package"
assert_log_lacks "missing image digest does not push the chart" "helm push"

echo "== a missing chart digest fails publication"
make_repo
reset_case
if run_script "FAKE_CHART_DIGEST_MISSING=1"; then
  status=0
else
  status=$?
fi
expect_status "missing chart digest fails publication" 1 "$status"
if grep -Fq "chart digest" "$work/out"; then
  pass "missing chart digest names the chart digest"
else
  fail "missing chart digest output lacks the reason: $(cat "$work/out")"
fi
assert_log_has "missing chart digest reached the chart push" \
  "helm push chart-${version}.tgz oci://ghcr.io/justin-hayes/mouseion"
assert_log_has "missing chart digest logs Helm out" "helm registry logout ghcr.io"
if [[ -s $github_output ]]; then
  fail "failed chart digest wrote outputs: $(cat "$github_output")"
else
  pass "missing chart digest writes no outputs"
fi

echo "== a release publishes without revision labels or chart annotations"
make_repo
reset_case
if run_script; then
  status=0
else
  status=$?
fi
expect_status "release publication without main-build inputs succeeds" 0 "$status"
assert_log_lacks "release publication adds no image revision label" \
  "label=org.opencontainers.image.revision"
assert_log_lacks "release publication pulls no image" "docker pull "
assert_log_lacks "release publication does not start a local registry" "docker run registry:2"
assert_log_lacks "release publication does not tag for a local registry" "docker tag "
assert_no_annotations "release chart has no main-build annotations"

echo "== a main-build chart check failure leaves GHCR untouched"
make_repo
reset_case
if run_script "COMMIT=$commit" "FAKE_CHART_CHECK_FAIL=1"; then
  status=0
else
  status=$?
fi
expect_status "failed main-build chart check fails publication" 1 "$status"
if grep -Fq "chart check failed" "$work/out"; then
  pass "failed main-build chart check names the chart check failure"
else
  fail "failed main-build chart check output lacks the failure reason: $(cat "$work/out")"
fi
assert_log_has "failed main-build chart check built the web image" "docker build $web_image"
assert_log_has "failed main-build chart check built the NLP image" "docker build $nlp_image"
assert_log_has "failed main-build chart check pushed images to the local registry" \
  "docker push localhost:5000/justin-hayes/mouseion/web:${version}"
assert_log_has "failed main-build chart check ran make chart-check" "make chart-check"
assert_log_lacks "failed main-build chart check does not push web to GHCR" "docker push $web_image"
assert_log_lacks "failed main-build chart check does not push NLP to GHCR" "docker push $nlp_image"
assert_log_lacks "failed main-build chart check does not log Helm in" "helm registry login"
assert_log_lacks "failed main-build chart check does not package the chart" "helm package"
assert_log_lacks "failed main-build chart check does not push the chart" "helm push"
if [[ -s $github_output ]]; then
  fail "failed main-build chart check wrote outputs: $(cat "$github_output")"
else
  pass "failed main-build chart check writes no outputs"
fi

echo "== a main build keeps an existing web digest"
make_repo
reset_case
if run_script "COMMIT=$commit" "WEB_DIGEST=$kept_web_digest"; then
  status=0
else
  status=$?
fi
expect_status "kept web digest succeeds" 0 "$status"
assert_log_lacks "kept web digest skips building the web image" "docker build $web_image"
assert_log_lacks "kept web digest skips pushing the web image" "docker push $web_image"
assert_log_lacks "kept web digest skips inspecting the web image" "docker image inspect $web_image"
assert_log_has "kept web digest pulls the web image by digest" \
  "docker pull ghcr.io/justin-hayes/mouseion/web@$kept_web_digest"
assert_log_has "kept web digest builds the NLP image" "docker build $nlp_image"
assert_log_has "kept web digest labels the built NLP image" \
  "docker build $nlp_image label=org.opencontainers.image.revision=$commit"
assert_log_has "kept web digest smokes the kept web image by digest" \
  "make container-smoke CONTAINER_SMOKE_WEB_IMAGE=ghcr.io/justin-hayes/mouseion/web@$kept_web_digest CONTAINER_SMOKE_NLP_IMAGE=$nlp_image CONTAINER_SMOKE_BUILD=0"
assert_order "kept web digest pulls before smoke" \
  "docker pull ghcr.io/justin-hayes/mouseion/web@$kept_web_digest" \
  "make container-smoke"
assert_output_digest "kept web digest writes the kept web digest" web_digest "$kept_web_digest"
assert_output_digest "kept web digest writes the pushed NLP digest" nlp_digest "$nlp_digest"
if grep -Fq "    digest: $kept_web_digest" "$work/repo/deploy/chart/values.yaml"; then
  pass "kept web digest writes the kept digest into the chart"
else
  fail "chart defaults lack the kept web digest: $(cat "$work/repo/deploy/chart/values.yaml")"
fi
assert_annotation "kept web digest chart records the commit" \
  io.github.justin-hayes.mouseion/commit "$commit"
assert_annotation "kept web digest chart records the app migration count" \
  io.github.justin-hayes.mouseion/app-migrations 2
assert_annotation "kept web digest chart records the River version" \
  io.github.justin-hayes.mouseion/river-version v0.51.3

echo "== a main build keeps an existing NLP digest"
make_repo
reset_case
if run_script "COMMIT=$commit" "NLP_DIGEST=$kept_nlp_digest"; then
  status=0
else
  status=$?
fi
expect_status "kept NLP digest succeeds" 0 "$status"
assert_log_lacks "kept NLP digest skips building the NLP image" "docker build $nlp_image"
assert_log_lacks "kept NLP digest skips pushing the NLP image" "docker push $nlp_image"
assert_log_lacks "kept NLP digest skips inspecting the NLP image" "docker image inspect $nlp_image"
assert_log_has "kept NLP digest pulls the NLP image by digest" \
  "docker pull ghcr.io/justin-hayes/mouseion/nlp@$kept_nlp_digest"
assert_log_has "kept NLP digest builds the web image" "docker build $web_image"
assert_log_has "kept NLP digest labels the built web image" \
  "docker build $web_image label=org.opencontainers.image.revision=$commit"
assert_log_has "kept NLP digest smokes the kept NLP image by digest" \
  "make container-smoke CONTAINER_SMOKE_WEB_IMAGE=$web_image CONTAINER_SMOKE_NLP_IMAGE=ghcr.io/justin-hayes/mouseion/nlp@$kept_nlp_digest CONTAINER_SMOKE_BUILD=0"
assert_order "kept NLP digest pulls before smoke" \
  "docker pull ghcr.io/justin-hayes/mouseion/nlp@$kept_nlp_digest" \
  "make container-smoke"
assert_output_digest "kept NLP digest writes the pushed web digest" web_digest "$web_digest"
assert_output_digest "kept NLP digest writes the kept NLP digest" nlp_digest "$kept_nlp_digest"
if grep -Fq "    digest: $kept_nlp_digest" "$work/repo/deploy/chart/values.yaml"; then
  pass "kept NLP digest writes the kept digest into the chart"
else
  fail "chart defaults lack the kept NLP digest: $(cat "$work/repo/deploy/chart/values.yaml")"
fi
assert_annotation "kept NLP digest chart records the commit" \
  io.github.justin-hayes.mouseion/commit "$commit"
assert_annotation "kept NLP digest chart records the app migration count" \
  io.github.justin-hayes.mouseion/app-migrations 2
assert_annotation "kept NLP digest chart records the River version" \
  io.github.justin-hayes.mouseion/river-version v0.51.3

echo "== a main build labels both images and annotates the chart"
make_repo
reset_case
if run_script "COMMIT=$commit"; then
  status=0
else
  status=$?
fi
expect_status "main build with both images succeeds" 0 "$status"
assert_log_has "main build labels the web image" \
  "docker build $web_image label=org.opencontainers.image.revision=$commit"
assert_log_has "main build labels the NLP image" \
  "docker build $nlp_image label=org.opencontainers.image.revision=$commit"
assert_log_lacks "main build pulls no image" "docker pull "
assert_output_digest "main build writes the pushed web digest" web_digest "$web_digest"
assert_output_digest "main build writes the pushed NLP digest" nlp_digest "$nlp_digest"
assert_annotation "main build chart records the commit" \
  io.github.justin-hayes.mouseion/commit "$commit"
assert_annotation "main build chart records the app migration count" \
  io.github.justin-hayes.mouseion/app-migrations 2
assert_annotation "main build chart records the River version" \
  io.github.justin-hayes.mouseion/river-version v0.51.3
assert_order "main build preflights the chart before pushing GHCR tags" \
  "docker build $web_image label=org.opencontainers.image.revision=$commit" \
  "docker build $nlp_image label=org.opencontainers.image.revision=$commit" \
  "make container-smoke" \
  "docker run registry:2" \
  "docker push localhost:5000/justin-hayes/mouseion/web:${version}" \
  "docker push localhost:5000/justin-hayes/mouseion/nlp:${version}" \
  "docker image inspect localhost:5000/justin-hayes/mouseion/web:${version}" \
  "docker image inspect localhost:5000/justin-hayes/mouseion/nlp:${version}" \
  "make chart-check" \
  "helm show chart deploy/chart" \
  "helm template mouseion deploy/chart" \
  "docker push $web_image" \
  "docker push $nlp_image" \
  "docker image inspect $web_image" \
  "docker image inspect $nlp_image" \
  "helm package deploy/chart" \
  "helm registry login ghcr.io" \
  "helm push chart-${version}.tgz oci://ghcr.io/justin-hayes/mouseion" \
  "helm registry logout ghcr.io"

echo "== a main build publishes the GHCR digest when it differs from the local one"
# Docker reuses layer blobs GHCR already holds, so the same image can get
# another manifest digest there than in the empty local registry.
make_repo
reset_case
if run_script "COMMIT=$commit" "FAKE_LOCAL_WEB_DIGEST=$other_digest"; then
  status=0
else
  status=$?
fi
expect_status "differing GHCR digest succeeds" 0 "$status"
assert_output_digest "differing GHCR digest writes the GHCR web digest" web_digest "$web_digest"
assert_output_digest "differing GHCR digest writes the NLP digest" nlp_digest "$nlp_digest"
if grep -Fq "    digest: $web_digest" "$work/repo/deploy/chart/values.yaml" \
  && ! grep -Fq "$other_digest" "$work/repo/deploy/chart/values.yaml"; then
  pass "differing GHCR digest is the one in the chart"
else
  fail "chart defaults lack the GHCR web digest: $(cat "$work/repo/deploy/chart/values.yaml")"
fi
assert_annotation "differing GHCR digest keeps the commit annotation" \
  io.github.justin-hayes.mouseion/commit "$commit"
calls=$(grep -E "^(make chart-check|docker push ghcr\.io/.*/web:|helm push )" "$log" | cut -d ' ' -f 1,2 | paste -sd ,)
if [[ $calls == "make chart-check,docker push,make chart-check,helm push" ]]; then
  pass "differing GHCR digest checks the chart again before pushing it"
else
  fail "differing GHCR digest has the wrong chart check order: $calls"
fi

echo "== invalid main-build inputs fail before building or pushing"
make_repo
reset_case
if run_script "COMMIT=not-a-commit"; then
  status=0
else
  status=$?
fi
expect_status "invalid commit fails publication" 1 "$status"
if grep -Fq "COMMIT" "$work/out"; then
  pass "invalid commit names COMMIT"
else
  fail "invalid commit output lacks COMMIT: $(cat "$work/out")"
fi
assert_log_empty_of_commands "invalid commit does not build or push"

make_repo
reset_case
if run_script "WEB_DIGEST=sha256:123"; then
  status=0
else
  status=$?
fi
expect_status "invalid kept digest fails publication" 1 "$status"
if grep -Fq "WEB_DIGEST" "$work/out"; then
  pass "invalid kept digest names WEB_DIGEST"
else
  fail "invalid kept digest output lacks WEB_DIGEST: $(cat "$work/out")"
fi
assert_log_empty_of_commands "invalid kept digest does not build or push"

if ((failures > 0)); then
  printf '%s publish-packages test(s) failed\n' "$failures" >&2
  exit 1
fi
echo "publish-packages: all cases pass"
