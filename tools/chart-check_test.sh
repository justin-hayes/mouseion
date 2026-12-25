#!/usr/bin/env bash
# Tests tools/chart-check.sh against the chart and mutated temp copies, plus
# the chart's required values, strict schema and rendered structure.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
script="$repo_root/tools/chart-check.sh"
fixtures="$repo_root/tools/chart-fixtures"
chart_src="$repo_root/deploy/chart"
valid_values="$fixtures/valid-values.yaml"

# make check-tools runs this script in the Changes job without mise installed.
# Use the installed mise tool paths when present, and skip when the chart tools
# are absent: `make chart-check` installs them through its `tools` dependency.
if ! command -v helm >/dev/null 2>&1 || ! command -v kubeconform >/dev/null 2>&1; then
  if [[ -x "$repo_root/bin/mise" ]]; then
    paths="$("$repo_root/bin/mise" bin-paths 2>/dev/null | tr '\n' ':')" || paths=""
    PATH="${paths}${PATH}"
  fi
fi
if ! command -v helm >/dev/null 2>&1 || ! command -v kubeconform >/dev/null 2>&1; then
  echo "skip chart-check tests: helm and kubeconform are not installed (run make tools)"
  exit 0
fi
if [[ ! -f $script ]]; then
  echo "FAIL: $script is missing" >&2
  exit 1
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
failures=0

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

# copy_chart replaces $work/chart with a fresh copy of the chart.
copy_chart() {
  rm -rf "$work/chart"
  cp -R "$chart_src" "$work/chart"
}

# expect_chart_check <pass|fail> <description> <chart-dir> [needle...]
expect_chart_check() {
  local want=$1 name=$2 chart=$3 got=pass
  shift 3
  if ! "$script" "$chart" > "$work/out" 2>&1; then got=fail; fi
  if [[ $got != "$want" ]]; then
    fail "$name: got $got, want $want"
    sed 's/^/  /' "$work/out" >&2
    return
  fi
  local needle
  for needle in "$@"; do
    if ! grep -Fq -- "$needle" "$work/out"; then
      fail "$name: output does not name '$needle'"
      sed 's/^/  /' "$work/out" >&2
      return
    fi
  done
  echo "ok   $name"
}

# expect_render_fail <description> <values-file> <needle>
expect_render_fail() {
  local name=$1 values=$2 needle=$3
  if helm template mouseion "$chart_src" -f "$values" > "$work/out" 2>&1; then
    fail "$name: helm template unexpectedly succeeded"
    return
  fi
  if ! grep -Fq -- "$needle" "$work/out"; then
    fail "$name: error does not name '$needle'"
    sed 's/^/  /' "$work/out" >&2
    return
  fi
  echo "ok   $name"
}

# values_without <pattern> <output>: copies valid values without matching lines.
values_without() {
  grep -vE -- "$1" "$valid_values" > "$2"
}

# expect_rendered <description> <needle>
expect_rendered() {
  local name=$1 needle=$2
  if grep -Fq -- "$needle" "$work/rendered.yaml"; then
    echo "ok   rendered $name"
  else
    fail "rendered output lacks $name ('$needle')"
  fi
}

# expect_rendered_count <description> <needle> <minimum>
expect_rendered_count() {
  local name=$1 needle=$2 minimum=$3 count
  count=$(grep -Fc -- "$needle" "$work/rendered.yaml" || true)
  if ((count >= minimum)); then
    echo "ok   rendered $name"
  else
    fail "rendered output has $count of $name ('$needle'), want at least $minimum"
  fi
}

copy_chart
expect_chart_check pass "valid chart passes all checks" "$work/chart"

# Rule 1: only Deployment and Service may be rendered.
copy_chart
cat > "$work/chart/templates/forbidden-configmap.yaml" <<'YAML'
apiVersion: v1
kind: ConfigMap
metadata:
  name: forbidden
data:
  key: value
YAML
expect_chart_check fail "rule 1 rejects a forbidden kind" "$work/chart" "rule 1"

# Rule 2: every image and image volume reference carries a digest.
copy_chart
sed -i 's#image: ghcr.io/justin-hayes/mouseion/nlp@.*#image: ghcr.io/justin-hayes/mouseion/nlp:latest#' \
  "$work/chart/templates/nlp-deployment.yaml"
expect_chart_check fail "rule 2 rejects an image without a digest" "$work/chart" "rule 2"

# Rule 3: the Pod spec meets the restricted Pod Security Standard.
copy_chart
sed -i 's/readOnlyRootFilesystem: true/readOnlyRootFilesystem: false/' \
  "$work/chart/templates/nlp-deployment.yaml"
expect_chart_check fail "rule 3 rejects a restricted Pod violation" "$work/chart" "rule 3"

# Rule 4: no ServiceAccount token is mounted or permitted to automount.
copy_chart
sed -i 's/automountServiceAccountToken: false/automountServiceAccountToken: true/' \
  "$work/chart/templates/nlp-deployment.yaml"
expect_chart_check fail "rule 4 rejects a permitted ServiceAccount token" "$work/chart" "rule 4"

# Rendering without a required value fails and names the value.
sed 's/^[[:space:]]*digest: .*/    digest: ""/' "$valid_values" > "$work/no-digest.yaml"
expect_render_fail "missing image digest names nlp.image.digest" "$work/no-digest.yaml" "nlp.image.digest"
values_without '^[[:space:]]*stanzaClaimName:' "$work/no-stanza.yaml"
expect_render_fail "missing stanza claim names nlp.stanzaClaimName" "$work/no-stanza.yaml" "nlp.stanzaClaimName"
values_without '^[[:space:]]*huggingfaceClaimName:' "$work/no-huggingface.yaml"
expect_render_fail "missing Hugging Face claim names nlp.huggingfaceClaimName" "$work/no-huggingface.yaml" "nlp.huggingfaceClaimName"
values_without '^serviceAccountName:' "$work/no-service-account.yaml"
expect_render_fail "missing ServiceAccount names serviceAccountName" "$work/no-service-account.yaml" "serviceAccountName"

# The strict schema rejects an unknown value.
if helm template mouseion "$chart_src" -f "$fixtures/unknown-values.yaml" > "$work/out" 2>&1; then
  fail "unknown value is rejected by values.schema.json: helm template succeeded"
elif grep -Fq -- "unexpected" "$work/out" || grep -Fq -- "Additional property" "$work/out"; then
  echo "ok   unknown value is rejected by values.schema.json"
else
  fail "unknown value rejection does not name the schema problem"
  sed 's/^/  /' "$work/out" >&2
fi

# The digest pattern rejects a non-empty malformed digest.
sed 's/^[[:space:]]*digest: .*/    digest: sha256:not-a-digest/' "$valid_values" > "$work/bad-digest.yaml"
expect_render_fail "malformed digest is rejected by values.schema.json" "$work/bad-digest.yaml" "digest"

# Check the rendered contract, never the chart source.
if ! helm template mouseion "$chart_src" -f "$valid_values" > "$work/rendered.yaml" 2> "$work/render.err"; then
  fail "chart renders with valid values: $(<"$work/render.err")"
else
  kinds="$(awk '/^kind:/ {print $2}' "$work/rendered.yaml" | sort | tr '\n' ' ')"
  if [[ $kinds == "Deployment Service " ]]; then
    echo "ok   rendered kinds are Deployment and Service"
  else
    fail "rendered kinds are '$kinds', want Deployment and Service"
  fi
  expect_rendered "NLP Deployment and Service name" "name: mouseion-nlp"
  expect_rendered "one replica" "replicas: 1"
  expect_rendered "Recreate strategy" "type: Recreate"
  expect_rendered "ServiceAccount name" "serviceAccountName: mouseion"
  expect_rendered "no ServiceAccount token automount" "automountServiceAccountToken: false"
  expect_rendered "init container entry point" "mouseion_nlp.provision"
  expect_rendered "Stanza cache mount" "mountPath: /opt/stanza_resources"
  expect_rendered "Hugging Face cache mount" "mountPath: /opt/huggingface"
  expect_rendered "writable temp mount" "mountPath: /tmp"
  expect_rendered "configured language" 'value: "it"'
  expect_rendered "idle seconds" 'value: "300"'
  expect_rendered "NLP listen address" "[::]:50051"
  expect_rendered "gRPC port" "containerPort: 50051"
  expect_rendered "Service target port" "targetPort: grpc"
  expect_rendered "Service port" "port: 50051"
  expect_rendered "startup probe allowance" "failureThreshold: 60"
  expect_rendered_count "analyzer health probe service" "service: mouseion.v1.AnalyzerService" 2
  expect_rendered_count "liveness health probe service" 'service: ""' 1
  expect_rendered "NLP user" "runAsUser: 10001"
  expect_rendered "NLP group" "runAsGroup: 10001"
  expect_rendered "non-root pod" "runAsNonRoot: true"
  expect_rendered "RuntimeDefault seccomp" "type: RuntimeDefault"
  expect_rendered_count "read-only root filesystem" "readOnlyRootFilesystem: true" 2
  expect_rendered_count "no privilege escalation" "allowPrivilegeEscalation: false" 2
fi

if ((failures > 0)); then
  echo "$failures chart check test(s) failed" >&2
  exit 1
fi
echo "chart-check: all cases pass"
