#!/usr/bin/env bash
# Tests tools/chart-release.sh: setting the chart release version and image
# digests, refusing invalid inputs without touching the chart, and checking a
# prepared chart directory or packaged chart renders exactly the release
# digests and chart version.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
script="$repo_root/tools/chart-release.sh"
chart_src="$repo_root/deploy/chart"
version="2.1.0"
web_digest="sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
nlp_digest="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
dictionary_digest="sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
missing_digest="sha256:ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"

if ! command -v helm >/dev/null 2>&1 && [[ -x "$repo_root/bin/mise" ]]; then
  paths="$("$repo_root/bin/mise" bin-paths 2>/dev/null | tr '\n' ':')" || paths=""
  PATH="${paths}${PATH}"
fi
helm_available=1
if ! command -v helm >/dev/null 2>&1; then
  helm_available=0
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failures=0

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

copy_chart() {
  rm -rf "$work/chart"
  cp -R "$chart_src" "$work/chart"
}

expect_pass() {
  local name=$1
  shift
  if "$@" > "$work/out" 2>&1; then
    echo "ok   $name"
  else
    fail "$name: expected success"
    sed 's/^/  /' "$work/out" >&2
  fi
}

expect_fail() {
  local name=$1 needle=$2
  shift 2
  if "$@" > "$work/out" 2>&1; then
    fail "$name: expected failure"
    return
  fi
  if grep -Fq -- "$needle" "$work/out"; then
    echo "ok   $name"
  else
    fail "$name: failure output lacks '$needle'"
    sed 's/^/  /' "$work/out" >&2
  fi
}

if [[ ! -f $script ]]; then
  fail "$script is missing"
  exit 1
fi

# set writes the release version and both image digests into the workspace
# chart defaults, leaving every other default alone.
copy_chart
expect_pass "set writes the release version and both image digests" \
  "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"
if grep -qx "version: $version" "$work/chart/Chart.yaml" &&
  grep -qx "appVersion: \"$version\"" "$work/chart/Chart.yaml"; then
  echo "ok   Chart.yaml version and appVersion are the release version"
else
  fail "Chart.yaml does not carry version/appVersion $version"
  sed 's/^/  /' "$work/chart/Chart.yaml" >&2
fi
if grep -Fq "    digest: $nlp_digest" "$work/chart/values.yaml" &&
  grep -Fq "    digest: $web_digest" "$work/chart/values.yaml" &&
  [[ "$(grep -c '^    digest:' "$work/chart/values.yaml")" -eq 3 ]] &&
  [[ "$(grep -c '^    digest: ""$' "$work/chart/values.yaml")" -eq 1 ]] &&
  grep -qx '  stanzaClaimName: ""' "$work/chart/values.yaml"; then
  echo "ok   values.yaml sets both digests and leaves other defaults unchanged"
else
  fail "values.yaml defaults do not match the expected substitution"
  sed 's/^/  /' "$work/chart/values.yaml" >&2
fi
expect_pass "set is idempotent" \
  "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"

copy_chart
expect_pass "set accepts a prerelease version" \
  "$script" set "$work/chart" "2.1.0-rc.1" "$web_digest" "$nlp_digest"

# Invalid inputs fail before the chart is modified.
copy_chart
cp "$work/chart/Chart.yaml" "$work/original-Chart.yaml"
cp "$work/chart/values.yaml" "$work/original-values.yaml"
expect_fail "set rejects a version with a leading v" "version" \
  "$script" set "$work/chart" "v$version" "$web_digest" "$nlp_digest"
expect_fail "set rejects a version with build metadata" "version" \
  "$script" set "$work/chart" "$version+build.1" "$web_digest" "$nlp_digest"
expect_fail "set rejects a leading-zero numeric component" "version" \
  "$script" set "$work/chart" "01.2.3" "$web_digest" "$nlp_digest"
expect_fail "set rejects an empty prerelease identifier" "version" \
  "$script" set "$work/chart" "1.2.3-alpha..1" "$web_digest" "$nlp_digest"
expect_fail "set rejects a malformed web digest" "web digest" \
  "$script" set "$work/chart" "$version" "sha256:123" "$nlp_digest"
expect_fail "set rejects a malformed NLP digest" "nlp digest" \
  "$script" set "$work/chart" "$version" "$web_digest" "sha256:XYZ"
if cmp -s "$work/chart/Chart.yaml" "$work/original-Chart.yaml" &&
  cmp -s "$work/chart/values.yaml" "$work/original-values.yaml"; then
  echo "ok   rejected inputs leave the chart untouched"
else
  fail "a rejected set modified the chart"
fi

# A chart missing a field to substitute is refused without being modified.
copy_chart
grep -v '^version:' "$work/chart/Chart.yaml" > "$work/missing-version.yaml"
cp "$work/missing-version.yaml" "$work/chart/Chart.yaml"
cp "$work/chart/Chart.yaml" "$work/original-Chart.yaml"
expect_fail "set names a missing Chart.yaml version line" "Chart.yaml version" \
  "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"
if cmp -s "$work/chart/Chart.yaml" "$work/original-Chart.yaml"; then
  echo "ok   missing Chart.yaml version leaves the chart untouched"
else
  fail "failed set modified Chart.yaml"
fi

copy_chart
grep -v '^appVersion:' "$work/chart/Chart.yaml" > "$work/missing-appversion.yaml"
cp "$work/missing-appversion.yaml" "$work/chart/Chart.yaml"
expect_fail "set names a missing Chart.yaml appVersion line" "Chart.yaml appVersion" \
  "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"

copy_chart
awk 'BEGIN { seen = 0 } /^    digest:/ { seen++; if (seen == 1) next } { print }' \
  "$work/chart/values.yaml" > "$work/missing-nlp-digest.yaml"
cp "$work/missing-nlp-digest.yaml" "$work/chart/values.yaml"
expect_fail "set names a missing nlp.image.digest line" "values.yaml nlp.image.digest" \
  "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"

copy_chart
awk 'BEGIN { seen = 0 } /^    digest:/ { seen++; if (seen == 2) next } { print }' \
  "$work/chart/values.yaml" > "$work/missing-web-digest.yaml"
cp "$work/missing-web-digest.yaml" "$work/chart/values.yaml"
expect_fail "set names a missing web.image.digest line" "values.yaml web.image.digest" \
  "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"

if (( ! helm_available )); then
  echo "skip chart-release check tests: helm is not installed (run make tools)"
else
  copy_chart
  expect_pass "prepare chart for check tests" \
    "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"
  cp "$work/chart/Chart.yaml" "$work/original-Chart.yaml"
  cp "$work/chart/values.yaml" "$work/original-values.yaml"

  expect_pass "check accepts a prepared chart directory" \
    "$script" check "$work/chart" "$version" "$web_digest" "$nlp_digest"
  if cmp -s "$work/chart/Chart.yaml" "$work/original-Chart.yaml" &&
    cmp -s "$work/chart/values.yaml" "$work/original-values.yaml"; then
    echo "ok   check leaves the chart untouched"
  else
    fail "check modified the chart"
  fi

  expect_fail "check rejects a web digest different from the release" "missing:" \
    "$script" check "$work/chart" "$version" "$missing_digest" "$nlp_digest"
  expect_fail "check rejects a different chart version" "appVersion" \
    "$script" check "$work/chart" "9.9.9" "$web_digest" "$nlp_digest"

  copy_chart
  expect_pass "prepare chart with an extra dictionary digest" \
    "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"
  awk -v digest="$dictionary_digest" '
    /^    digest:/ {
      seen++
      if (seen == 3) {
        print "    digest: " digest
        next
      }
    }
    { print }
  ' "$work/chart/values.yaml" > "$work/with-dictionary.yaml"
  cp "$work/with-dictionary.yaml" "$work/chart/values.yaml"
  expect_fail "check rejects an extra rendered digest reference" "unexpected:" \
    "$script" check "$work/chart" "$version" "$web_digest" "$nlp_digest"

  copy_chart
  expect_pass "prepare chart for package check" \
    "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"
  mkdir -p "$work/package"
  if helm package "$work/chart" --destination "$work/package" > "$work/out" 2>&1; then
    echo "ok   helm package builds the chart archive"
  else
    fail "helm package failed"
    sed 's/^/  /' "$work/out" >&2
  fi
  expect_pass "check accepts the packaged chart archive" \
    "$script" check "$work/package/chart-${version}.tgz" "$version" "$web_digest" "$nlp_digest"

  copy_chart
  expect_pass "prepare chart with a missing default digest" \
    "$script" set "$work/chart" "$version" "$web_digest" "$nlp_digest"
  awk 'BEGIN { seen = 0 } /^    digest:/ { seen++; if (seen == 2) { print "    digest: \"\""; next } } { print }' \
    "$work/chart/values.yaml" > "$work/empty-web-digest.yaml"
  cp "$work/empty-web-digest.yaml" "$work/chart/values.yaml"
  expect_fail "check fails when the chart does not render" "web.image.digest" \
    "$script" check "$work/chart" "$version" "$web_digest" "$nlp_digest"
fi

if ((failures > 0)); then
  printf '%s chart release test(s) failed\n' "$failures" >&2
  exit 1
fi
echo "chart-release: all cases pass"
