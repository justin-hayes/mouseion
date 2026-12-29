#!/usr/bin/env bash
# Tests tools/publish-packages.sh with fake docker, helm, make and registry
# responses on PATH: a normal publication in order, refusal of an existing
# version before anything is built or pushed, a failed smoke test that pushes
# nothing, a missing image digest that stops before the chart push, and a
# missing chart digest.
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
    previous=""
    for arg in "$@"; do
      if [[ $previous == "--tag" ]]; then
        tag=$arg
      fi
      previous=$arg
    done
    printf 'docker build %s\n' "$tag" >>"$log"
    ;;
  push)
    printf 'docker push %s\n' "${2:-}" >>"$log"
    ;;
  image)
    if [[ ${2:-} != "inspect" ]]; then
      echo "fake docker: unsupported image command $*" >&2
      exit 64
    fi
    ref=${*: -1}
    printf 'docker image inspect %s\n' "$ref" >>"$log"
    case $ref in
      */web:* | */web@*)
        repo="ghcr.io/justin-hayes/mouseion/web"
        digest=${FAKE_WEB_DIGEST:-}
        ;;
      */nlp:* | */nlp@*)
        repo="ghcr.io/justin-hayes/mouseion/nlp"
        digest=${FAKE_NLP_DIGEST:-}
        ;;
      *)
        echo "fake docker: unsupported image reference $ref" >&2
        exit 64
        ;;
    esac
    if [[ ${FAKE_MISSING_REPO:-} == "${repo#ghcr.io/}" ]]; then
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
  mkdir -p "$work/repo/tools" "$work/repo/deploy"
  cp "$script_src" "$work/repo/tools/publish-packages.sh"
  cp "$repo_root/tools/ghcr-tag-absent.sh" "$work/repo/tools/ghcr-tag-absent.sh"
  cp "$repo_root/tools/chart-release.sh" "$work/repo/tools/chart-release.sh"
  cp -R "$repo_root/tools/chart-fixtures" "$work/repo/tools/chart-fixtures"
  cp -R "$repo_root/deploy/chart" "$work/repo/deploy/chart"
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

if ((failures > 0)); then
  printf '%s publish-packages test(s) failed\n' "$failures" >&2
  exit 1
fi
echo "publish-packages: all cases pass"
