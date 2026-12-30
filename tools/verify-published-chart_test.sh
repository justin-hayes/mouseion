#!/usr/bin/env bash
# Tests tools/verify-published-chart.sh with a fake helm on PATH: anonymous
# pull with empty Docker and Helm config, credential and cache directories
# that ignore seeded HOME credentials, digest and version validation, and
# failure when the chart renders another digest.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
script_src="$repo_root/tools/verify-published-chart.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

version="2.1.1"
web_digest="sha256:c5089625c041b0ccbcb49b5681ec964d4016d65541f6ae8af3cf630d57163b28"
nlp_digest="sha256:1fb119aafc639e9cfe3c8252e32b220f2083cf17d2ebf63c3007e8b729f4fe5e"
other_digest="sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"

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
state="$work/state"
home="$work/home"
mkdir -p "$home/.config/helm/registry" "$home/.docker"
printf '{"auths":{"ghcr.io":{"auth":"c2VjcmV0"}}}\n' \
  >"$home/.config/helm/registry/config.json"
printf '{"auths":{"ghcr.io":{"auth":"c2VjcmV0"}}}\n' \
  >"$home/.docker/config.json"

cat >"$fakebin/helm" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

log=${FAKE_LOG:?}

check_anonymous_env() {
  for var in DOCKER_CONFIG HELM_CONFIG_HOME HELM_CACHE_HOME HELM_DATA_HOME \
    HELM_CONTENT_CACHE XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME; do
    val=${!var:-}
    if [[ -z $val || ! -d $val ]]; then
      echo "fake helm: $var is not a directory" >&2
      exit 65
    fi
    if [[ -n $(ls -A "$val") ]]; then
      echo "fake helm: $var is not empty" >&2
      exit 65
    fi
    if [[ -n ${HOME:-} && ($val == "$HOME" || $val == "$HOME"/*) ]]; then
      echo "fake helm: $var points into HOME" >&2
      exit 65
    fi
  done
  for var in HELM_REGISTRY_CONFIG HELM_REPOSITORY_CONFIG \
    HELM_REPOSITORY_CACHE HELM_PLUGINS; do
    val=${!var:-}
    if [[ -z $val ]]; then
      echo "fake helm: $var is not set" >&2
      exit 65
    fi
    if [[ -e $val ]]; then
      echo "fake helm: $var already exists at $val" >&2
      exit 65
    fi
    if [[ -n ${HOME:-} && ($val == "$HOME" || $val == "$HOME"/*) ]]; then
      echo "fake helm: $var points into HOME" >&2
      exit 65
    fi
  done
  if [[ -n ${HOME:-} ]]; then
    if [[ ${HELM_REGISTRY_CONFIG:-} == "$HOME/.config/helm/registry/config.json" ||
      ${DOCKER_CONFIG:-} == "$HOME/.docker" ]]; then
      echo "fake helm: existing credentials under HOME were used" >&2
      exit 65
    fi
  fi
}

check_anonymous_env
case ${1:-} in
  pull)
    repo=$2
    shift 2
    pull_version=""
    destination=""
    while (($# > 0)); do
      case $1 in
        --version)
          pull_version=$2
          shift 2
          ;;
        --destination)
          destination=$2
          shift 2
          ;;
        *)
          echo "fake helm pull: unexpected argument $1" >&2
          exit 64
          ;;
      esac
    done
    printf 'helm pull %s %s\n' "$repo" "$pull_version" >>"$log"
    if [[ ${FAKE_PULL_FAIL:-0} == 1 ]]; then
      echo "fake helm pull: pull failed" >&2
      exit 1
    fi
    printf 'ok\n' >"${FAKE_STATE:?}/anonymous-env-ok"
    mkdir -p "$destination"
    : >"$destination/chart-${pull_version}.tgz"
    ;;
  show)
    if [[ ${2:-} != "chart" ]]; then
      echo "fake helm show: unsupported subcommand $*" >&2
      exit 64
    fi
    chart=$3
    printf 'helm show chart %s\n' "$(basename "$chart")" >>"$log"
    printf 'apiVersion: v2\nname: chart\nversion: %s\nappVersion: "%s"\n' \
      "${FAKE_CHART_VERSION:?}" "${FAKE_CHART_VERSION:?}"
    ;;
  template)
    if [[ ${2:-} != "mouseion" ]]; then
      echo "fake helm template: unexpected release name $*" >&2
      exit 64
    fi
    chart=$3
    printf 'helm template %s %s\n' "$2" "$(basename "$chart")" >>"$log"
    printf 'kind: Deployment\n'
    printf 'image: ghcr.io/justin-hayes/mouseion/web@%s\n' "${FAKE_RENDER_WEB_DIGEST:?}"
    printf 'image: ghcr.io/justin-hayes/mouseion/nlp@%s\n' "${FAKE_RENDER_NLP_DIGEST:?}"
    ;;
  *)
    echo "fake helm: unsupported command $*" >&2
    exit 64
    ;;
esac
SH
chmod +x "$fakebin/helm"

make_repo() {
  rm -rf "$work/repo"
  mkdir -p "$work/repo/tools"
  cp "$script_src" "$work/repo/tools/verify-published-chart.sh"
  cp "$repo_root/tools/chart-release.sh" "$work/repo/tools/chart-release.sh"
  cp -R "$repo_root/tools/chart-fixtures" "$work/repo/tools/chart-fixtures"
  chmod +x "$work/repo/tools/verify-published-chart.sh" \
    "$work/repo/tools/chart-release.sh"
}

reset_case() {
  : >"$log"
  rm -rf "$state"
  mkdir -p "$state"
}

run_script() {
  local status=0
  (
    cd "$work/repo"
    env \
      PATH="$fakebin:$PATH" \
      HOME="$home" \
      FAKE_LOG="$log" \
      FAKE_STATE="$state" \
      FAKE_CHART_VERSION="$version" \
      FAKE_RENDER_WEB_DIGEST="$web_digest" \
      FAKE_RENDER_NLP_DIGEST="$nlp_digest" \
      "$@" \
      "$work/repo/tools/verify-published-chart.sh" \
      "$version" "$web_digest" "$nlp_digest"
  ) >"$work/out" 2>&1 || status=$?
  return "$status"
}

run_arguments() {
  local status=0
  (
    cd "$work/repo"
    env \
      PATH="$fakebin:$PATH" \
      HOME="$home" \
      FAKE_LOG="$log" \
      FAKE_STATE="$state" \
      FAKE_CHART_VERSION="$version" \
      FAKE_RENDER_WEB_DIGEST="$web_digest" \
      FAKE_RENDER_NLP_DIGEST="$nlp_digest" \
      "$work/repo/tools/verify-published-chart.sh" "$@"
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

echo "== verify a published chart"
make_repo
reset_case
if run_script; then
  status=0
else
  status=$?
fi
expect_status "matching chart verifies successfully" 0 "$status"
assert_order "verify pulls and checks the chart in order" \
  "helm pull oci://ghcr.io/justin-hayes/mouseion/chart ${version}" \
  "helm show chart chart-${version}.tgz" \
  "helm template mouseion chart-${version}.tgz"
if [[ -f "$state/anonymous-env-ok" ]]; then
  pass "anonymous pull uses empty Docker and Helm config, credential and cache directories"
else
  fail "anonymous pull did not isolate Docker and Helm from HOME credentials"
fi

echo "== a chart rendering another digest fails"
make_repo
reset_case
if run_script "FAKE_RENDER_WEB_DIGEST=${other_digest}"; then
  status=0
else
  status=$?
fi
expect_status "chart rendering another digest fails verification" 1 "$status"
if grep -Fq "do not match" "$work/out"; then
  pass "wrong rendered digest failure names the mismatch"
else
  fail "wrong rendered digest failure lacks the reason: $(cat "$work/out")"
fi

echo "== invalid inputs fail before pulling"
make_repo
reset_case
if run_arguments "v${version}" "$web_digest" "$nlp_digest"; then
  status=0
else
  status=$?
fi
expect_status "a leading v in the version is rejected" 1 "$status"
if [[ -s $log ]]; then
  fail "invalid version still called helm: $(cat "$log")"
else
  pass "invalid version fails before helm pull"
fi

make_repo
reset_case
if run_arguments "$version" "sha256:123" "$nlp_digest"; then
  status=0
else
  status=$?
fi
expect_status "a malformed web digest is rejected" 1 "$status"
if [[ -s $log ]]; then
  fail "invalid web digest still called helm: $(cat "$log")"
else
  pass "invalid web digest fails before helm pull"
fi

make_repo
reset_case
if run_arguments "$version" "$web_digest" "sha256:XYZ"; then
  status=0
else
  status=$?
fi
expect_status "a malformed NLP digest is rejected" 1 "$status"
if [[ -s $log ]]; then
  fail "invalid NLP digest still called helm: $(cat "$log")"
else
  pass "invalid NLP digest fails before helm pull"
fi

if ((failures > 0)); then
  printf '%s verify-published-chart test(s) failed\n' "$failures" >&2
  exit 1
fi
echo "verify-published-chart: all cases pass"
