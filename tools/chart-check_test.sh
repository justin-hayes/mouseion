#!/usr/bin/env bash
# Tests tools/chart-check.sh against the chart and mutated temp copies, plus
# the chart's required values, strict schema and rendered structure.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
script="$repo_root/tools/chart-check.sh"
fixtures="$repo_root/tools/chart-fixtures"
chart_src="$repo_root/deploy/chart"
valid_values="$fixtures/valid-values.yaml"
nlp_digest="sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
web_digest="sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

# make check-tools runs this script in the Changes job without mise installed.
# Use the installed mise tool paths when present, and skip when the chart tools
# are absent: `make chart-check` installs them through its `tools` dependency.
if ! command -v helm >/dev/null 2>&1 || ! command -v kubeconform >/dev/null 2>&1 ||
  ! command -v kubectl >/dev/null 2>&1 || ! command -v python3 >/dev/null 2>&1; then
  if [[ -x "$repo_root/bin/mise" ]]; then
    paths="$("$repo_root/bin/mise" bin-paths 2>/dev/null | tr '\n' ':')" || paths=""
    PATH="${paths}${PATH}"
  fi
fi
if ! command -v helm >/dev/null 2>&1 || ! command -v kubeconform >/dev/null 2>&1 ||
  ! command -v kubectl >/dev/null 2>&1 || ! command -v python3 >/dev/null 2>&1; then
  echo "skip chart-check tests: helm, kubeconform, kubectl and python3 are not installed (run make tools)"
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

# expect_chart_check_values <pass|fail> <description> <chart-dir> <values-file> [needle...]
expect_chart_check_values() {
  local want=$1 name=$2 chart=$3 values=$4 got=pass
  shift 4
  if ! "$script" "$chart" "$values" > "$work/out" 2>&1; then got=fail; fi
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

# expect_missing_value <description> <pattern> <needle>
expect_missing_value() {
  local name=$1 pattern=$2 needle=$3
  values_without "$pattern" "$work/missing.yaml"
  expect_render_fail "$name" "$work/missing.yaml" "$needle"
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

# expect_rendered_absent <description> <needle>
expect_rendered_absent() {
  local name=$1 needle=$2
  if grep -Fq -- "$needle" "$work/rendered.yaml"; then
    fail "rendered output unexpectedly contains $name ('$needle')"
  else
    echo "ok   rendered output omits $name"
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

# expect_env_value <env-name> <expected-value>
expect_env_value() {
  local name=$1 expected=$2
  if awk -v name="$name" -v expected="$expected" '
    $0 ~ "^[[:space:]]*- name: " name "$" { in_env = 1; next }
    in_env && /^[[:space:]]*value: / {
      sub(/^[[:space:]]*value: /, "")
      gsub(/^"|"$/, "", $0)
      if ($0 == expected) ok = 1
      in_env = 0
      next
    }
    in_env && /^[[:space:]]*- name: / { in_env = 0 }
    END { exit ok ? 0 : 1 }
  ' "$work/rendered.yaml"; then
    echo "ok   env $name is '$expected'"
  else
    fail "env $name is not '$expected'"
  fi
}

# expect_env_secret <env-name> <secret-name> <secret-key>
expect_env_secret() {
  local name=$1 secret=$2 key=$3
  if awk -v name="$name" -v secret="$secret" -v key="$key" '
    $0 ~ "^[[:space:]]*- name: " name "$" {
      in_env = 1
      in_ref = 0
      got_secret = 0
      got_key = 0
      next
    }
    in_env && /^[[:space:]]*secretKeyRef:/ { in_ref = 1; next }
    in_env && in_ref && /^[[:space:]]*name: / {
      sub(/^[[:space:]]*name: /, "")
      gsub(/^"|"$/, "", $0)
      got_secret = ($0 == secret)
      next
    }
    in_env && in_ref && /^[[:space:]]*key: / {
      sub(/^[[:space:]]*key: /, "")
      gsub(/^"|"$/, "", $0)
      got_key = ($0 == key)
      if (got_secret && got_key) ok = 1
      in_env = 0
      in_ref = 0
      next
    }
    in_env && /^[[:space:]]*- name: / { in_env = 0; in_ref = 0 }
    END { exit ok ? 0 : 1 }
  ' "$work/rendered.yaml"; then
    echo "ok   env $name reads $secret/$key"
  else
    fail "env $name does not read $secret/$key"
  fi
}

copy_chart
expect_chart_check pass "valid chart passes all checks" "$work/chart"
# An unreachable proxy blocks downloads, so this passes only from the cache the
# case above filled.
HTTPS_PROXY=http://127.0.0.1:1 expect_chart_check pass \
  "a repeated run reads schemas from the cache" "$work/chart"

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
sed -i 's#^          image: .*#          image: "ghcr.io/justin-hayes/mouseion/nlp:latest"#' \
  "$work/chart/templates/nlp-deployment.yaml"
expect_chart_check fail "rule 2 rejects an NLP image without a digest" "$work/chart" \
  "rule 2" "nlp:latest"

copy_chart
sed -i 's#^          image: .*#          image: "ghcr.io/justin-hayes/mouseion/web:latest"#' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 2 rejects a web image without a digest" "$work/chart" \
  "rule 2" "web:latest"

copy_chart
sed -i 's#^            reference: .*#            reference: "ghcr.io/justin-hayes/mouseion/dictionary:latest"#' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check_values fail "rule 2 rejects a dictionary image volume without a digest" \
  "$work/chart" "$fixtures/dictionary-llm-values.yaml" "rule 2" "dictionary:latest"

# Rule 3: the Pod spec meets the restricted Pod Security Standard.
copy_chart
sed -i 's/readOnlyRootFilesystem: true/readOnlyRootFilesystem: false/' \
  "$work/chart/templates/nlp-deployment.yaml"
expect_chart_check fail "rule 3 rejects a restricted Pod violation" "$work/chart" \
  "rule 3" "readOnlyRootFilesystem"

copy_chart
sed -i 's/allowPrivilegeEscalation: false/allowPrivilegeEscalation: true/' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects a web restricted Pod violation" "$work/chart" \
  "rule 3" "allowPrivilegeEscalation"

copy_chart
sed -i '/^          securityContext:/a\            runAsNonRoot: false' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects container-level runAsNonRoot false" "$work/chart" \
  "rule 3" "runAsNonRoot"

copy_chart
sed -i '/^          securityContext:/a\            seccompProfile:\n              type: Unconfined' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects a container seccomp override" "$work/chart" \
  "rule 3" "seccompProfile"

copy_chart
sed -i '/^            capabilities:/a\              add:\n                - NET_RAW' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects an added capability" "$work/chart" \
  "rule 3" "capabilities.add"

copy_chart
sed -i '/^          securityContext:/a\            privileged: true' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects a privileged container" "$work/chart" \
  "rule 3" "privileged"

copy_chart
sed -i 's|^          emptyDir: {}|          hostPath:\n            path: /tmp|' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects a hostPath volume" "$work/chart" \
  "rule 3" "hostPath"

copy_chart
sed -i 's/runAsUser: 65532/runAsUser: 0/' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 3 rejects runAsUser 0" "$work/chart" \
  "rule 3" "runAsUser 0"

# Rule 4: no ServiceAccount token is mounted or permitted to automount.
copy_chart
sed -i 's/automountServiceAccountToken: false/automountServiceAccountToken: true/' \
  "$work/chart/templates/nlp-deployment.yaml"
expect_chart_check fail "rule 4 rejects a permitted ServiceAccount token" "$work/chart" \
  "rule 4" "automountServiceAccountToken"

copy_chart
sed -i '/^        - name: "tmp"$/i\        - name: "sa-token"\n          projected:\n            sources:\n              - serviceAccountToken:\n                  path: token' \
  "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 4 rejects a projected ServiceAccount token" "$work/chart" \
  "rule 4" "serviceAccountToken"

# Rule 5: every Deployment runs one replica with the Recreate strategy.
copy_chart
sed -i 's/replicas: 1/replicas: 2/' "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 5 rejects multiple replicas" "$work/chart" "rule 5" "replicas"

copy_chart
sed -i 's/type: Recreate/type: RollingUpdate/' "$work/chart/templates/web-deployment.yaml"
expect_chart_check fail "rule 5 rejects the RollingUpdate strategy" "$work/chart" \
  "rule 5" "RollingUpdate"

# Rendering without a required value fails and names the value.
sed 's/^    digest: sha256:aaaa.*/    digest: ""/' "$valid_values" > "$work/no-digest.yaml"
expect_render_fail "missing image digest names nlp.image.digest" "$work/no-digest.yaml" "nlp.image.digest"
values_without '^[[:space:]]*stanzaClaimName:' "$work/no-stanza.yaml"
expect_render_fail "missing stanza claim names nlp.stanzaClaimName" "$work/no-stanza.yaml" "nlp.stanzaClaimName"
values_without '^[[:space:]]*huggingfaceClaimName:' "$work/no-huggingface.yaml"
expect_render_fail "missing Hugging Face claim names nlp.huggingfaceClaimName" "$work/no-huggingface.yaml" "nlp.huggingfaceClaimName"
values_without '^serviceAccountName:' "$work/no-service-account.yaml"
expect_render_fail "missing ServiceAccount names serviceAccountName" "$work/no-service-account.yaml" "serviceAccountName"

sed 's/^    digest: sha256:cccc.*/    digest: ""/' "$valid_values" > "$work/no-web-digest.yaml"
expect_render_fail "missing web image digest names web.image.digest" "$work/no-web-digest.yaml" "web.image.digest"
expect_missing_value "missing public URL names web.publicUrl" \
  '^  publicUrl:' "web.publicUrl"
expect_missing_value "missing CA ConfigMap name names web.caConfigMapName" \
  '^  caConfigMapName:' "web.caConfigMapName"
expect_missing_value "missing database host names web.database.host" \
  '^    host: db\.mouseion\.test$' "web.database.host"
expect_missing_value "missing database name names web.database.name" \
  '^    name: mouseion$' "web.database.name"
expect_missing_value "missing database user names web.database.user" \
  '^    user: mouseion$' "web.database.user"
expect_missing_value "missing database password Secret name names web.database.passwordSecretName" \
  '^    passwordSecretName:' "web.database.passwordSecretName"
expect_missing_value "missing database password Secret key names web.database.passwordSecretKey" \
  '^    passwordSecretKey:' "web.database.passwordSecretKey"
expect_missing_value "missing object store endpoint names web.objectStore.endpoint" \
  '^    endpoint:' "web.objectStore.endpoint"
expect_missing_value "missing object store bucket names web.objectStore.bucket" \
  '^    bucket:' "web.objectStore.bucket"
expect_missing_value "missing object store region names web.objectStore.region" \
  '^    region:' "web.objectStore.region"
expect_missing_value "missing object store access key id names web.objectStore.accessKeyId" \
  '^    accessKeyId:' "web.objectStore.accessKeyId"
expect_missing_value "missing object store secret name names web.objectStore.secretAccessKeySecretName" \
  '^    secretAccessKeySecretName:' "web.objectStore.secretAccessKeySecretName"
expect_missing_value "missing object store secret key names web.objectStore.secretAccessKeySecretKey" \
  '^    secretAccessKeySecretKey:' "web.objectStore.secretAccessKeySecretKey"

sed 's/^    model: gpt-test$/    model: ""/' \
  "$fixtures/dictionary-llm-values.yaml" > "$work/no-llm-model.yaml"
expect_render_fail "missing LLM model names web.llm.model" "$work/no-llm-model.yaml" "web.llm.model"
sed 's/^    apiKeySecretName: mouseion-llm-api-key$/    apiKeySecretName: ""/' \
  "$fixtures/dictionary-llm-values.yaml" > "$work/no-llm-secret-name.yaml"
expect_render_fail "missing LLM API key Secret name names web.llm.apiKeySecretName" \
  "$work/no-llm-secret-name.yaml" "web.llm.apiKeySecretName"
sed 's/^    apiKeySecretKey: api-key$/    apiKeySecretKey: ""/' \
  "$fixtures/dictionary-llm-values.yaml" > "$work/no-llm-secret-key.yaml"
expect_render_fail "missing LLM API key Secret key names web.llm.apiKeySecretKey" \
  "$work/no-llm-secret-key.yaml" "web.llm.apiKeySecretKey"

# The strict schema rejects an unknown value.
if helm template mouseion "$chart_src" -f "$fixtures/unknown-values.yaml" > "$work/out" 2>&1; then
  fail "unknown value is rejected by values.schema.json: helm template succeeded"
elif grep -Fq -- "unexpected" "$work/out" || grep -Fq -- "Additional property" "$work/out"; then
  echo "ok   unknown value is rejected by values.schema.json"
else
  fail "unknown value rejection does not name the schema problem"
  sed 's/^/  /' "$work/out" >&2
fi

# The strict schema rejects a password placed in values.
if helm template mouseion "$chart_src" -f "$fixtures/password-values.yaml" > "$work/out" 2>&1; then
  fail "password in values is rejected by values.schema.json: helm template succeeded"
elif grep -Fq -- "password" "$work/out" && grep -Fq -- "not allowed" "$work/out"; then
  echo "ok   password in values is rejected by values.schema.json"
else
  fail "password rejection does not name the schema problem"
  sed 's/^/  /' "$work/out" >&2
fi

# The digest pattern rejects a non-empty malformed digest.
sed 's/^[[:space:]]*digest: .*/    digest: sha256:not-a-digest/' "$valid_values" > "$work/bad-digest.yaml"
expect_render_fail "malformed digest is rejected by values.schema.json" "$work/bad-digest.yaml" "digest"

# The schema accepts only an absolute https public URL without a path, query or
# fragment, and only URI-safe database components.
expect_render_fail "http public URL is rejected by values.schema.json" \
  "$fixtures/http-public-url-values.yaml" "/web/publicUrl"
expect_render_fail "database host with URI delimiters is rejected by values.schema.json" \
  "$fixtures/bad-database-host-values.yaml" "/web/database/host"
expect_render_fail "database user with a URI delimiter is rejected by values.schema.json" \
  "$fixtures/bad-database-user-values.yaml" "/web/database/user"
expect_render_fail "database name with a URI delimiter is rejected by values.schema.json" \
  "$fixtures/bad-database-name-values.yaml" "/web/database/name"

# Check the rendered contract, never the chart source.
if ! helm template mouseion "$chart_src" -f "$valid_values" > "$work/rendered.yaml" 2> "$work/render.err"; then
  fail "chart renders with valid values: $(<"$work/render.err")"
else
  kinds="$(awk '/^kind:/ {print $2}' "$work/rendered.yaml" | sort -u | tr '\n' ' ')"
  if [[ $kinds == "Deployment Service " ]]; then
    echo "ok   rendered kinds are Deployment and Service"
  else
    fail "rendered kinds are '$kinds', want Deployment and Service"
  fi
  deployments="$(grep -c '^kind: Deployment$' "$work/rendered.yaml" || true)"
  services="$(grep -c '^kind: Service$' "$work/rendered.yaml" || true)"
  if [[ $deployments == 2 && $services == 2 ]]; then
    echo "ok   rendered output has two Deployments and two Services"
  else
    fail "rendered output has $deployments Deployments and $services Services, want 2 and 2"
  fi
  for forbidden in Secret ConfigMap Ingress HTTPRoute PersistentVolumeClaim Role RoleBinding Namespace; do
    if grep -Fq -- "kind: $forbidden" "$work/rendered.yaml"; then
      fail "rendered output contains forbidden kind $forbidden"
    fi
  done
  echo "ok   rendered output contains no forbidden kinds"
  expect_rendered "NLP Deployment and Service name" 'name: "mouseion-nlp"'
  expect_rendered "web Deployment and Service name" 'name: "mouseion-web"'
  expect_rendered_count "one replica per Deployment" "replicas: 1" 2
  expect_rendered_count "Recreate strategy" "type: Recreate" 2
  expect_rendered_count "ServiceAccount name" 'serviceAccountName: "mouseion"' 2
  expect_rendered_count "no ServiceAccount token automount" "automountServiceAccountToken: false" 2
  expect_rendered "init container entry point" "mouseion_nlp.provision"
  expect_rendered "Stanza cache mount" "mountPath: /opt/stanza_resources"
  expect_rendered "Hugging Face cache mount" "mountPath: /opt/huggingface"
  expect_rendered "writable temp mount" "mountPath: /tmp"
  expect_rendered "configured language" 'value: "it"'
  expect_rendered "idle seconds" 'value: "300"'
  expect_rendered "NLP listen address" "[::]:50051"
  expect_rendered "gRPC port" "containerPort: 50051"
  expect_rendered "NLP Service target port" "targetPort: grpc"
  expect_rendered "NLP Service port" "port: 50051"
  expect_rendered "web port" "containerPort: 8080"
  expect_rendered "web Service target port" "targetPort: http"
  expect_rendered "web Service port" "port: 8080"
  expect_rendered "startup probe allowance" "failureThreshold: 60"
  expect_rendered_count "analyzer health probe service" "service: mouseion.v1.AnalyzerService" 2
  expect_rendered_count "liveness health probe service" 'service: ""' 1
  expect_rendered "NLP user" "runAsUser: 10001"
  expect_rendered "NLP group" "runAsGroup: 10001"
  expect_rendered "web user" "runAsUser: 65532"
  expect_rendered "web group" "runAsGroup: 65532"
  expect_rendered_count "non-root pod" "runAsNonRoot: true" 2
  expect_rendered_count "RuntimeDefault seccomp" "type: RuntimeDefault" 2
  expect_rendered_count "read-only root filesystem" "readOnlyRootFilesystem: true" 3
  expect_rendered_count "no privilege escalation" "allowPrivilegeEscalation: false" 3
  expect_rendered_count "all capabilities dropped" "- ALL" 3
  expect_rendered_count "web startup and liveness healthz probes" "path: /healthz" 2
  expect_rendered_count "web readiness probe" "path: /readyz" 1

  expect_env_secret "MOUSEION_DB_PASSWORD" "mouseion-db-password" "password"
  expect_env_value "MOUSEION_DATABASE_URL" \
    "postgres://mouseion:\$(MOUSEION_DB_PASSWORD)@db.mouseion.test:5432/mouseion?sslmode=verify-full&sslrootcert=/etc/mouseion/ca/ca.crt"
  expect_env_value "MOUSEION_DATABASE_MAX_CONNS" "10"
  expect_env_value "MOUSEION_NLP_ADDR" "mouseion-nlp:50051"
  expect_env_value "MOUSEION_PUBLIC_URL" "https://mouseion.test"
  expect_env_value "MOUSEION_S3_ENDPOINT" "https://s3.mouseion.test"
  expect_env_value "MOUSEION_S3_BUCKET" "mouseion"
  expect_env_value "MOUSEION_S3_REGION" "garage"
  expect_env_value "MOUSEION_S3_ACCESS_KEY_ID" "GK0123456789abcdef01234567"
  expect_env_secret "MOUSEION_S3_SECRET_ACCESS_KEY" "mouseion-s3" "secret-access-key"
  expect_env_value "AWS_CA_BUNDLE" "/etc/mouseion/ca/ca.crt"

  password_line="$(grep -nF -- "- name: MOUSEION_DB_PASSWORD" "$work/rendered.yaml" | head -n 1 | cut -d: -f1)"
  url_line="$(grep -nF -- "- name: MOUSEION_DATABASE_URL" "$work/rendered.yaml" | head -n 1 | cut -d: -f1)"
  if [[ -n $password_line && -n $url_line && $password_line -lt $url_line ]]; then
    echo "ok   MOUSEION_DB_PASSWORD precedes MOUSEION_DATABASE_URL"
  else
    fail "MOUSEION_DB_PASSWORD must precede MOUSEION_DATABASE_URL"
  fi
  expect_rendered_absent "SSL_CERT_FILE" "SSL_CERT_FILE"
  expect_rendered "CA ConfigMap name" 'name: "mouseion-ca"'
  expect_rendered "CA ConfigMap key" 'key: "ca.crt"'
  expect_rendered "CA ConfigMap path" 'path: "ca.crt"'
  expect_rendered "CA mount path" "mountPath: /etc/mouseion/ca"
  expect_rendered "CA mount is read-only" "readOnly: true"
  expect_rendered_absent "empty host aliases" "hostAliases:"
  expect_rendered_absent "dictionary image reference without a digest" \
    "ghcr.io/justin-hayes/mouseion/dictionary@"
  expect_rendered_absent "dictionary index setting without a digest" "MOUSEION_DICTIONARY_INDEX"
  expect_rendered_absent "dictionary mount without a digest" "/opt/mouseion/dictionary"
  expect_rendered_absent "LLM settings when disabled" "MOUSEION_LLM_"
  expect_rendered_absent "idiom card languages when LLM is disabled" "MOUSEION_IDIOM_CARD_LANGUAGES"
fi

# Rendering with the optional dictionary and LLM values keeps both features
# and passes every chart-check rule and schema validation.
expect_chart_check_values pass "chart-check passes with dictionary and LLM values" \
  "$chart_src" "$fixtures/dictionary-llm-values.yaml"
if ! helm template mouseion "$chart_src" -f "$fixtures/dictionary-llm-values.yaml" \
  > "$work/rendered.yaml" 2> "$work/render.err"; then
  fail "chart renders with dictionary and LLM values: $(<"$work/render.err")"
else
  echo "ok   chart renders with dictionary and LLM values"
  expect_rendered "dictionary image reference" \
    "ghcr.io/justin-hayes/mouseion/dictionary@sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
  expect_env_value "MOUSEION_DICTIONARY_INDEX" \
    "/opt/mouseion/dictionary/dictionary-index.sqlite"
  expect_rendered "dictionary mount path" "mountPath: /opt/mouseion/dictionary"
  expect_rendered "dictionary image pull policy" "pullPolicy: IfNotPresent"
  expect_env_value "MOUSEION_LLM_ENABLED" "true"
  expect_env_value "MOUSEION_LLM_MODEL" "gpt-test"
  expect_env_secret "MOUSEION_LLM_API_KEY" "mouseion-llm-api-key" "api-key"
  expect_env_value "MOUSEION_LLM_BASE_URL" "https://llm.mouseion.test/v1"
  expect_env_value "MOUSEION_LLM_TIMEOUT" "45s"
  expect_env_value "MOUSEION_LLM_REASONING_EFFORT" "high"
  expect_env_value "MOUSEION_LLM_IDIOM_REASONING_EFFORT" "medium"
  expect_env_value "MOUSEION_LLM_SUPPORTS_REASONING_EFFORT" "true"
  expect_env_value "MOUSEION_IDIOM_CARD_LANGUAGES" "it"
  expect_rendered "host alias IP" 'ip: "10.0.0.10"'
  expect_rendered "database host alias" '- "db.mouseion.test"'
  expect_rendered "object store host alias" '- "s3.mouseion.test"'
fi

# Numeric-looking platform names and values render as YAML strings, including
# the release name in labels and metadata names.
if ! helm template 12345 "$chart_src" -f "$fixtures/numeric-names-values.yaml" \
  > "$work/numeric.yaml" 2> "$work/render.err"; then
  fail "chart renders with numeric-looking names: $(<"$work/render.err")"
elif ! kubectl create --dry-run=client --validate=false -o json -f "$work/numeric.yaml" \
  > "$work/numeric.json" 2> "$work/render.err"; then
  fail "numeric-looking render converts to JSON: $(<"$work/render.err")"
elif python3 - "$work/numeric.json" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as handle:
    text = handle.read()
decoder = json.JSONDecoder()
objects = []
position = 0
while position < len(text):
    while position < len(text) and text[position].isspace():
        position += 1
    if position >= len(text):
        break
    obj, position = decoder.raw_decode(text, position)
    objects.append(obj)

problems = []
for obj in objects:
    kind = obj.get("kind")
    metadata = obj.get("metadata") or {}
    name = metadata.get("name")
    if not isinstance(name, str):
        problems.append(f"{kind} metadata.name is {name!r}, want a string")
    instance = (metadata.get("labels") or {}).get("app.kubernetes.io/instance")
    if instance != "12345" or not isinstance(instance, str):
        problems.append(f"{kind} {name} label instance is {instance!r}, want string '12345'")
    if kind != "Deployment":
        continue
    pod = ((obj.get("spec") or {}).get("template") or {}).get("spec") or {}
    service_account = pod.get("serviceAccountName")
    if service_account != "12345":
        problems.append(f"Deployment {name} serviceAccountName is {service_account!r}")
    for volume in pod.get("volumes") or []:
        volume_name = volume.get("name")
        if not isinstance(volume_name, str):
            problems.append(f"Deployment {name} volume name is {volume_name!r}, want a string")
        if "persistentVolumeClaim" in volume:
            claim = volume["persistentVolumeClaim"].get("claimName")
            if claim != "12345":
                problems.append(
                    f"Deployment {name} volume {volume_name} claimName is {claim!r}"
                )
        if "configMap" in volume:
            config_name = volume["configMap"].get("name")
            if config_name != "12345":
                problems.append(
                    f"Deployment {name} volume {volume_name} configMap name is {config_name!r}"
                )
    for field in ("initContainers", "containers"):
        for container in pod.get(field) or []:
            for env in container.get("env") or []:
                env_name = env.get("name")
                if "value" in env and not isinstance(env["value"], str):
                    problems.append(
                        f"Deployment {name} {field} {container.get('name')} "
                        f"env {env_name} value is {env['value']!r}, want a string"
                    )
                secret = (env.get("valueFrom") or {}).get("secretKeyRef") or {}
                if secret:
                    if secret.get("name") != "12345":
                        problems.append(
                            f"Deployment {name} env {env_name} secret name is {secret.get('name')!r}"
                        )
                    if secret.get("key") != "12345":
                        problems.append(
                            f"Deployment {name} env {env_name} secret key is {secret.get('key')!r}"
                        )
if problems:
    for problem in problems:
        print(problem, file=sys.stderr)
    sys.exit(1)
PY
then
  echo "ok   numeric-looking names and values render as strings"
else
  fail "numeric-looking names or values did not render as strings"
fi

# The release fixture omits image digests so the chart defaults can supply
# them; with defaults present it renders both released digests.
if grep -Eq '^[[:space:]]*digest:' "$fixtures/inherit-values.yaml"; then
  fail "inherit-values.yaml must omit image digests"
else
  echo "ok   inherit-values.yaml omits image digests"
fi
copy_chart
# Replace the first two default digests (nlp then web) whether they are empty
# or already hold a release's digests, so this test also passes on the chart
# the release workflow prepared.
awk -v nlp="$nlp_digest" -v web="$web_digest" '
  /^    digest:/ {
    seen++
    if (seen == 1) {
      print "    digest: " nlp
      next
    }
    if (seen == 2) {
      print "    digest: " web
      next
    }
  }
  { print }
' "$work/chart/values.yaml" > "$work/chart/values.yaml.tmp"
mv "$work/chart/values.yaml.tmp" "$work/chart/values.yaml"
if helm template mouseion "$work/chart" -f "$fixtures/inherit-values.yaml" \
  > "$work/inherit.yaml" 2> "$work/inherit.err"; then
  if grep -Fq -- "ghcr.io/justin-hayes/mouseion/nlp@$nlp_digest" "$work/inherit.yaml" &&
    grep -Fq -- "ghcr.io/justin-hayes/mouseion/web@$web_digest" "$work/inherit.yaml"; then
    echo "ok   inherit-values.yaml inherits both image digests from chart defaults"
  else
    fail "inherit-values.yaml render lacks the default image digests"
  fi
else
  fail "inherit-values.yaml does not render with default digests: $(<"$work/inherit.err")"
fi

if ((failures > 0)); then
  echo "$failures chart check test(s) failed" >&2
  exit 1
fi
echo "chart-check: all cases pass"
