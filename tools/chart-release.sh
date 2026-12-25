#!/usr/bin/env bash
# Prepares and checks the Helm chart published with a release (#1129).
#
# Usage:
#   tools/chart-release.sh set CHART-DIR VERSION WEB-DIGEST NLP-DIGEST
#   tools/chart-release.sh check CHART-DIR VERSION WEB-DIGEST NLP-DIGEST
#
# set validates VERSION (registry-safe SemVer without a leading v, build
# metadata or leading zeros on numeric components) and both sha256 digests,
# then writes VERSION into CHART-DIR/Chart.yaml version and appVersion and the
# digests into CHART-DIR/values.yaml nlp.image.digest and web.image.digest.
# Every other default is left unchanged and nothing is committed.
#
# check validates that CHART-DIR (a chart directory or packaged .tgz) reports
# VERSION as its chart version and appVersion, renders it with
# tools/chart-fixtures/inherit-values.yaml (which sets no image digests, so
# the chart defaults supply them), and asserts the rendered manifests contain
# exactly the two released web and nlp image digest references and no other
# digest reference. Nothing in the chart is modified.
set -euo pipefail

usage() {
  printf 'Usage: %s set|check CHART-DIR VERSION WEB-DIGEST NLP-DIGEST\n' "$0" >&2
}

if [[ $# -ne 5 ]]; then
  usage
  exit 2
fi

command=$1
chart=$2
version=$3
web_digest=$4
nlp_digest=$5

case $command in
  set | check) ;;
  *)
    usage
    exit 2
    ;;
esac

semver_re='^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$'
digest_re='^sha256:[0-9a-f]{64}$'

if [[ ! "$version" =~ $semver_re ]]; then
  printf "chart-release: version '%s' is not registry-safe SemVer without a leading v (no build metadata or leading zeros)\n" "$version" >&2
  exit 1
fi
if [[ ! "$web_digest" =~ $digest_re ]]; then
  printf "chart-release: web digest '%s' is not sha256:<64 lower-case hex>\n" "$web_digest" >&2
  exit 1
fi
if [[ ! "$nlp_digest" =~ $digest_re ]]; then
  printf "chart-release: nlp digest '%s' is not sha256:<64 lower-case hex>\n" "$nlp_digest" >&2
  exit 1
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

case $command in
  set)
    if [[ ! -d $chart ]]; then
      printf 'chart-release: chart directory %s does not exist\n' "$chart" >&2
      exit 1
    fi
    for file in Chart.yaml values.yaml; do
      if [[ ! -f "$chart/$file" ]]; then
        printf 'chart-release: %s/%s is missing\n' "$chart" "$file" >&2
        exit 1
      fi
    done

    awk -v version="$version" '
      BEGIN { version_lines = 0; appversion_lines = 0; bad = 0 }
      /^version:[[:space:]]*/ {
        print "version: " version
        version_lines++
        next
      }
      /^appVersion:[[:space:]]*/ {
        printf "appVersion: \"%s\"\n", version
        appversion_lines++
        next
      }
      { print }
      END {
        if (version_lines != 1) {
          printf "chart-release: Chart.yaml version must appear exactly once (found %d)\n", version_lines > "/dev/stderr"
          bad = 1
        }
        if (appversion_lines != 1) {
          printf "chart-release: Chart.yaml appVersion must appear exactly once (found %d)\n", appversion_lines > "/dev/stderr"
          bad = 1
        }
        exit bad
      }
    ' "$chart/Chart.yaml" > "$work/Chart.yaml"

    awk -v web="$web_digest" -v nlp="$nlp_digest" '
      BEGIN { nlp_lines = 0; web_lines = 0; bad = 0 }
      /^[^[:space:]#][^:]*:/ {
        top = $0
        sub(/:.*/, "", top)
        subkey = ""
      }
      /^  [^[:space:]#][^:]*:/ {
        subkey = $0
        sub(/^[[:space:]]+/, "", subkey)
        sub(/:.*/, "", subkey)
      }
      /^    digest:[[:space:]]*/ {
        if (top == "nlp" && subkey == "image") {
          print "    digest: " nlp
          nlp_lines++
          next
        }
        if (top == "web" && subkey == "image") {
          print "    digest: " web
          web_lines++
          next
        }
      }
      { print }
      END {
        if (nlp_lines != 1) {
          printf "chart-release: values.yaml nlp.image.digest must appear exactly once (found %d)\n", nlp_lines > "/dev/stderr"
          bad = 1
        }
        if (web_lines != 1) {
          printf "chart-release: values.yaml web.image.digest must appear exactly once (found %d)\n", web_lines > "/dev/stderr"
          bad = 1
        }
        exit bad
      }
    ' "$chart/values.yaml" > "$work/values.yaml"

    cat "$work/Chart.yaml" > "$chart/Chart.yaml"
    cat "$work/values.yaml" > "$chart/values.yaml"
    printf 'chart-release: set %s to version %s with web %s and nlp %s\n' \
      "$chart" "$version" "$web_digest" "$nlp_digest"
    ;;

  check)
    if [[ ! -d $chart && ! -f $chart ]]; then
      printf 'chart-release: chart %s does not exist\n' "$chart" >&2
      exit 1
    fi
    if ! command -v helm >/dev/null 2>&1; then
      printf 'chart-release: helm is required (run make tools)\n' >&2
      exit 1
    fi
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    values="$script_dir/chart-fixtures/inherit-values.yaml"
    if [[ ! -f $values ]]; then
      printf 'chart-release: fixture %s does not exist\n' "$values" >&2
      exit 1
    fi

    helm show chart "$chart" > "$work/metadata.yaml"
    awk -v want="$version" '
      function trim(s) {
        sub(/^[ \t]+/, "", s)
        sub(/[ \t]+$/, "", s)
        return s
      }
      function unquote(s) {
        s = trim(s)
        if (s ~ /^".*"$/ || s ~ /^\047.*\047$/) s = substr(s, 2, length(s) - 2)
        return s
      }
      BEGIN { version_lines = 0; appversion_lines = 0; bad = 0 }
      /^version:[[:space:]]*/ {
        version_lines++
        got_version = unquote(substr($0, index($0, ":") + 1))
      }
      /^appVersion:[[:space:]]*/ {
        appversion_lines++
        got_appversion = unquote(substr($0, index($0, ":") + 1))
      }
      END {
        if (version_lines != 1) {
          printf "chart-release: chart metadata version must appear exactly once (found %d)\n", version_lines > "/dev/stderr"
          bad = 1
        }
        if (appversion_lines != 1) {
          printf "chart-release: chart metadata appVersion must appear exactly once (found %d)\n", appversion_lines > "/dev/stderr"
          bad = 1
        }
        if (version_lines == 1 && got_version != want) {
          printf "chart-release: chart version is %s, want %s\n", (got_version == "" ? "<unset>" : got_version), want > "/dev/stderr"
          bad = 1
        }
        if (appversion_lines == 1 && got_appversion != want) {
          printf "chart-release: chart appVersion is %s, want %s\n", (got_appversion == "" ? "<unset>" : got_appversion), want > "/dev/stderr"
          bad = 1
        }
        exit bad
      }
    ' "$work/metadata.yaml"

    helm template mouseion "$chart" -f "$values" > "$work/rendered.yaml"

    expected="$work/expected-digests"
    actual="$work/actual-digests"
    printf '%s\n%s\n' \
      "ghcr.io/justin-hayes/mouseion/web@$web_digest" \
      "ghcr.io/justin-hayes/mouseion/nlp@$nlp_digest" | sort -u > "$expected"
    grep -oE '[A-Za-z0-9._/:+-]+@sha256:[0-9a-fA-F]+' "$work/rendered.yaml" \
      | sort -u > "$actual" || true
    if ! cmp -s "$expected" "$actual"; then
      printf 'chart-release: rendered image digest references do not match the release\n' >&2
      while IFS= read -r ref; do
        printf '  missing: %s\n' "$ref" >&2
      done < <(comm -23 "$expected" "$actual")
      while IFS= read -r ref; do
        printf '  unexpected: %s\n' "$ref" >&2
      done < <(comm -13 "$expected" "$actual")
      exit 1
    fi
    printf 'chart-release: %s renders exactly the release digests for version %s\n' \
      "$chart" "$version"
    ;;
esac
