#!/usr/bin/env bash
# Runs the chart against a disposable kind cluster: a local registry receives the
# built NLP, web and dictionary images, and the chart is installed into a
# namespace whose Pod Security labels enforce Kubernetes' restricted level.
# First installs the chart currently published for the cluster with its own
# default image digests against TLS PostgreSQL and a TLS object store reached by
# host aliases, waits for its web Pod, inserts a learner record into
# public.users, then upgrades to this checkout's chart and images and requires
# the new web Pod to be ready with the record unchanged. The NLP Pod must report
# Italian as ready through the Service, the web Pod must report ready and
# healthy through its Service and stay healthy across a Pod restart with no
# migration failure. With CHART_CLUSTER_BREAK_MIGRATION=1 it marks
# schema_migrations dirty before the upgrade and requires the upgrade to fail
# with "web did not become ready after the upgrade". Provisions real Italian
# models, so local runs are heavy. The kind cluster, registry container and
# temporary directory are removed on every outcome.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
registry_port=5001
registry_image="registry:2"
kind_node_image="kindest/node:v1.36.1"
namespace="mouseion-test"
platform_namespace="mouseion-platform-test"
release="mouseion"
web_timeout="10m"

for tool in docker kind kubectl helm python3 openssl curl; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'chart-cluster-test: %s is required\n' "$tool" >&2
    exit 1
  fi
done
if ! docker info >/dev/null 2>&1; then
  printf 'chart-cluster-test: Docker daemon is unavailable\n' >&2
  exit 1
fi

work="$(mktemp -d)"
suffix="$(basename "$work" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9' | tail -c 6)"
cluster_name="mouseion-chart-${suffix}"
registry_name="mouseion-chart-registry-${suffix}"
context="kind-${cluster_name}"
image_ref="localhost:${registry_port}/justin-hayes/mouseion/nlp:cluster-test"
web_image_ref="localhost:${registry_port}/justin-hayes/mouseion/web:cluster-test"
dictionary_image_ref="localhost:${registry_port}/justin-hayes/mouseion/dictionary:cluster-test"

cleanup() {
  local status=$?
  if ((status != 0)); then
    printf '\n==> cluster state for %s\n' "$cluster_name" >&2
    kubectl --context "$context" -n "$namespace" get pods -o wide >&2 2>&1 || true
    kubectl --context "$context" -n "$namespace" describe pods >&2 2>&1 || true
    kubectl --context "$context" -n "$namespace" logs \
      -l app.kubernetes.io/component=nlp --all-containers --tail=200 >&2 2>&1 || true
    kubectl --context "$context" -n "$namespace" logs \
      -l app.kubernetes.io/component=web --all-containers --tail=200 >&2 2>&1 || true
    kubectl --context "$context" -n "$platform_namespace" get pods -o wide >&2 2>&1 || true
    kubectl --context "$context" -n "$platform_namespace" describe pods >&2 2>&1 || true
  fi
  kind delete cluster --name "$cluster_name" >/dev/null 2>&1 || true
  docker rm --force "$registry_name" >/dev/null 2>&1 || true
  local ref
  for ref in "$image_ref" "$web_image_ref" "$dictionary_image_ref"; do
    docker image rm "$ref" >/dev/null 2>&1 || true
  done
  if [[ -n $work && -d $work ]]; then
    # The model caches are written by UID 10001, so remove their contents from
    # a root container before removing the host-owned work directory.
    docker run --rm --entrypoint /bin/sh --volume "$work:/cleanup" "$registry_image" \
      -c 'rm -rf /cleanup/* /cleanup/.[!.]* /cleanup/..?*' >/dev/null 2>&1 || true
    rm -rf -- "$work" || printf 'chart-cluster-test: could not remove %s\n' "$work" >&2
  fi
}
trap cleanup EXIT

fail() {
  printf 'chart-cluster-test: %s\n' "$*" >&2
  exit 1
}

log() {
  printf '==> %s\n' "$*"
}

k() {
  kubectl --context "$context" "$@"
}

published_version="$("$repo_root/tools/published-chart.sh")" ||
  fail "could not determine the published chart version"
[[ -n $published_version ]] || fail "published chart version is empty"
log "upgrading from published version $published_version"

if ! docker network inspect kind >/dev/null 2>&1; then
  docker network create kind >/dev/null
fi

log "starting local registry $registry_name on localhost:$registry_port"
docker run --detach --name "$registry_name" --network kind \
  --publish "127.0.0.1:${registry_port}:5000" "$registry_image" >/dev/null

mkdir -p "$work/cache/stanza" "$work/cache/huggingface"
chmod 0777 "$work/cache" "$work/cache/stanza" "$work/cache/huggingface"

cat > "$work/kind.yaml" <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    image: $kind_node_image
    extraMounts:
      - hostPath: $work/cache
        containerPath: /var/mouseion-chart-test
containerdConfigPatches:
  - |-
    [plugins."io.containerd.grpc.v1.cri".registry.mirrors."ghcr.io"]
      endpoint = ["http://$registry_name:5000"]
EOF

log "creating kind cluster $cluster_name with node image $kind_node_image"
kind create cluster --name "$cluster_name" --config "$work/kind.yaml" --wait 120s

log "building NLP image $image_ref"
docker build --file "$repo_root/nlp/Dockerfile" --tag "$image_ref" "$repo_root"

log "pushing $image_ref to the local registry"
docker push "$image_ref"
digest_line="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image_ref" |
  grep -E "^localhost:${registry_port}/justin-hayes/mouseion/nlp@sha256:[a-f0-9]{64}$" | head -n 1 || true)"
[[ -n $digest_line ]] || fail "could not read the pushed manifest digest for $image_ref"
digest="${digest_line#*@}"
log "pushed NLP image digest is $digest"

cat > "$work/platform.yaml" <<'YAML'
apiVersion: v1
kind: Namespace
metadata:
  name: mouseion-test
  labels:
    pod-security.kubernetes.io/enforce: restricted
    pod-security.kubernetes.io/enforce-version: latest
    pod-security.kubernetes.io/audit: restricted
    pod-security.kubernetes.io/audit-version: latest
    pod-security.kubernetes.io/warn: restricted
    pod-security.kubernetes.io/warn-version: latest
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: mouseion
  namespace: mouseion-test
---
apiVersion: v1
kind: PersistentVolume
metadata:
  name: mouseion-chart-stanza
spec:
  capacity:
    storage: 2Gi
  accessModes:
    - ReadWriteOnce
  persistentVolumeReclaimPolicy: Retain
  storageClassName: ""
  hostPath:
    path: /var/mouseion-chart-test/stanza
    type: Directory
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: mouseion-stanza
  namespace: mouseion-test
spec:
  accessModes:
    - ReadWriteOnce
  storageClassName: ""
  volumeName: mouseion-chart-stanza
  resources:
    requests:
      storage: 2Gi
---
apiVersion: v1
kind: PersistentVolume
metadata:
  name: mouseion-chart-huggingface
spec:
  capacity:
    storage: 2Gi
  accessModes:
    - ReadWriteOnce
  persistentVolumeReclaimPolicy: Retain
  storageClassName: ""
  hostPath:
    path: /var/mouseion-chart-test/huggingface
    type: Directory
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: mouseion-huggingface
  namespace: mouseion-test
spec:
  accessModes:
    - ReadWriteOnce
  storageClassName: ""
  volumeName: mouseion-chart-huggingface
  resources:
    requests:
      storage: 2Gi
YAML
log "creating the restricted namespace and platform-supplied objects"
k apply -f "$work/platform.yaml" >/dev/null
enforce="$(k get namespace "$namespace" -o jsonpath='{.metadata.labels.pod-security\.kubernetes\.io/enforce}')"
[[ $enforce == "restricted" ]] ||
  fail "namespace $namespace enforce label is '$enforce', want restricted"
k -n "$namespace" wait --for=jsonpath='{.status.phase}'=Bound \
  pvc/mouseion-stanza pvc/mouseion-huggingface --timeout=60s >/dev/null

log "building web image $web_image_ref"
docker build --file "$repo_root/Dockerfile" --tag "$web_image_ref" "$repo_root"

log "pushing $web_image_ref to the local registry"
docker push "$web_image_ref"
web_digest_line="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$web_image_ref" |
  grep -E "^localhost:${registry_port}/justin-hayes/mouseion/web@sha256:[a-f0-9]{64}$" | head -n 1 || true)"
[[ -n $web_digest_line ]] || fail "could not read the pushed manifest digest for $web_image_ref"
web_digest="${web_digest_line#*@}"
log "pushed web image digest is $web_digest"

log "creating a synthetic dictionary index and scratch image build context"
dictionary_context="$work/dictionary-context"
mkdir -p "$dictionary_context"
python3 - "$dictionary_context/dictionary-index.sqlite" <<'PY'
import sqlite3
import sys

path = sys.argv[1]
connection = sqlite3.connect(path)
try:
    connection.executescript(
        """
        CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
        CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, h_status TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
        CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL);
        CREATE TABLE greek_noun_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, genitives_json TEXT NOT NULL, genders_json TEXT NOT NULL, plural_only INTEGER NOT NULL);
        CREATE TABLE greek_adjective_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, feminines_json TEXT NOT NULL, neuters_json TEXT NOT NULL);
        CREATE TABLE greek_verb_forms (headword TEXT NOT NULL, etymology_number TEXT NOT NULL, future TEXT NOT NULL, aorist TEXT NOT NULL, perfect_active TEXT NOT NULL, perfect_middle_passive TEXT NOT NULL, aorist_passive TEXT NOT NULL);
        CREATE TABLE german_adjectival_nouns (weak TEXT NOT NULL, masculine TEXT NOT NULL, female_equivalent INTEGER NOT NULL);
        """
    )
    connection.executemany(
        "INSERT INTO metadata (key, value) VALUES (?, ?)",
        (
            ("provider_version", "chart-cluster-test-v1"),
            ("index_format", "16"),
            ("dump_date", "2026-12-25"),
            ("extraction_date", "2026-12-25"),
        ),
    )
    connection.commit()
finally:
    connection.close()
PY
cat > "$dictionary_context/ATTRIBUTION" <<'EOF'
Mouseion synthetic dictionary index attribution
================================================

This file accompanies the synthetic dictionary index built by
tools/chart-cluster-test.sh for the chart cluster test. The index carries the
schema tables an index format 16 opens with and no source dictionary data; the
licence files under /licenses are the repository's committed dictionary licence
texts.
EOF
cp -R "$repo_root/deploy/dictionary/licenses" "$dictionary_context/licenses"
chmod 0644 "$dictionary_context/dictionary-index.sqlite" "$dictionary_context/ATTRIBUTION"
chmod -R a+rX "$dictionary_context/licenses"

log "building dictionary image $dictionary_image_ref"
docker build --file "$repo_root/deploy/dictionary/Dockerfile" \
  --tag "$dictionary_image_ref" "$dictionary_context"

log "pushing $dictionary_image_ref to the local registry"
docker push "$dictionary_image_ref"
dictionary_digest_line="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$dictionary_image_ref" |
  grep -E "^localhost:${registry_port}/justin-hayes/mouseion/dictionary@sha256:[a-f0-9]{64}$" | head -n 1 || true)"
[[ -n $dictionary_digest_line ]] || fail "could not read the pushed manifest digest for $dictionary_image_ref"
dictionary_digest="${dictionary_digest_line#*@}"
log "pushed dictionary image digest is $dictionary_digest"

mapfile -t generated_secrets < <(python3 - <<'PY'
import secrets

print(secrets.token_hex(16))
print(secrets.token_hex(32))
print(secrets.token_hex(32))
print("GK" + secrets.token_hex(12))
print(secrets.token_hex(32))
PY
)
[[ ${#generated_secrets[@]} -eq 5 ]] || fail "could not generate platform credentials"
db_password="${generated_secrets[0]}"
garage_rpc_secret="${generated_secrets[1]}"
garage_admin_token="${generated_secrets[2]}"
s3_access_key="${generated_secrets[3]}"
s3_secret_key="${generated_secrets[4]}"

certs="$work/certs"
mkdir -p "$certs"
log "generating the platform CA and TLS server certificate"
openssl req -x509 -newkey rsa:2048 -nodes \
  -keyout "$certs/ca.key" -out "$certs/ca.crt" -days 2 \
  -subj "/CN=Mouseion chart test CA" >/dev/null 2>&1 ||
  fail "generating the CA certificate failed"
cat > "$certs/server-ext.cnf" <<'EOF'
subjectAltName=DNS:db.mouseion.test,DNS:s3.mouseion.test
extendedKeyUsage=serverAuth
EOF
openssl req -newkey rsa:2048 -nodes \
  -keyout "$certs/server.key" -out "$certs/server.csr" \
  -subj "/CN=db.mouseion.test" >/dev/null 2>&1 ||
  fail "generating the server certificate request failed"
openssl x509 -req -in "$certs/server.csr" \
  -CA "$certs/ca.crt" -CAkey "$certs/ca.key" -CAcreateserial \
  -out "$certs/server.crt" -days 2 -extfile "$certs/server-ext.cnf" >/dev/null 2>&1 ||
  fail "signing the server certificate failed"

cat > "$work/proxy.py" <<'PY'
import os
import socket
import ssl
import threading

listen_port = int(os.environ.get("LISTEN_PORT", "8443"))
backend_host = os.environ.get("BACKEND_HOST", "garage")
backend_port = int(os.environ.get("BACKEND_PORT", "3900"))

context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/tls/server.crt", "/tls/server.key")


def relay(source, destination):
    try:
        while True:
            chunk = source.recv(65536)
            if not chunk:
                break
            destination.sendall(chunk)
    except OSError:
        pass
    finally:
        try:
            destination.shutdown(socket.SHUT_WR)
        except OSError:
            pass


def handle(connection):
    try:
        tls = context.wrap_socket(connection, server_side=True)
    except (OSError, ssl.SSLError):
        connection.close()
        return
    try:
        with tls, socket.create_connection((backend_host, backend_port), timeout=30) as backend:
            to_backend = threading.Thread(target=relay, args=(tls, backend), daemon=True)
            to_client = threading.Thread(target=relay, args=(backend, tls), daemon=True)
            to_backend.start()
            to_client.start()
            to_backend.join()
            to_client.join()
    except OSError:
        pass


listener = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
listener.bind(("0.0.0.0", listen_port))
listener.listen(128)
while True:
    client, _ = listener.accept()
    threading.Thread(target=handle, args=(client,), daemon=True).start()
PY

log "creating the platform test namespace, Secrets and ConfigMaps"
k create namespace "$platform_namespace" >/dev/null
k -n "$platform_namespace" create secret generic mouseion-tls \
  --from-file=server.crt="$certs/server.crt" \
  --from-file=server.key="$certs/server.key" \
  --from-file=ca.crt="$certs/ca.crt" >/dev/null
k -n "$platform_namespace" create configmap garage-config \
  --from-file=garage.toml="$repo_root/garage.toml" >/dev/null
k -n "$platform_namespace" create configmap mouseion-s3-proxy \
  --from-file=proxy.py="$work/proxy.py" >/dev/null
k -n "$namespace" create configmap mouseion-ca \
  --from-file=ca.crt="$certs/ca.crt" >/dev/null
k -n "$namespace" create secret generic mouseion-db-password \
  --from-literal=password="$db_password" >/dev/null
k -n "$namespace" create secret generic mouseion-s3 \
  --from-literal=secret-access-key="$s3_secret_key" >/dev/null

cat > "$work/web-platform.yaml" <<EOF
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mouseion-pg
  namespace: $platform_namespace
spec:
  replicas: 1
  selector:
    matchLabels:
      app: mouseion-pg
  template:
    metadata:
      labels:
        app: mouseion-pg
    spec:
      initContainers:
        - name: stage-tls
          image: postgres:19
          command:
            - /bin/sh
            - -ec
            - cp /tls-src/server.crt /tls/server.crt && cp /tls-src/server.key /tls/server.key && cp /tls-src/ca.crt /tls/ca.crt && chown -R postgres:postgres /tls && chmod 0600 /tls/server.key && chmod 0644 /tls/server.crt /tls/ca.crt
          volumeMounts:
            - name: tls-source
              mountPath: /tls-src
            - name: tls
              mountPath: /tls
      containers:
        - name: postgres
          image: postgres:19
          env:
            - name: POSTGRES_USER
              value: mouseion
            - name: POSTGRES_PASSWORD
              value: "$db_password"
            - name: POSTGRES_DB
              value: mouseion
          args:
            - -c
            - "listen_addresses=*"
            - -c
            - ssl=on
            - -c
            - ssl_cert_file=/tls/server.crt
            - -c
            - ssl_key_file=/tls/server.key
            - -c
            - ssl_ca_file=/tls/ca.crt
          ports:
            - name: postgres
              containerPort: 5432
          readinessProbe:
            exec:
              command: ["pg_isready", "-U", "mouseion", "-d", "mouseion"]
            periodSeconds: 2
            failureThreshold: 30
          volumeMounts:
            - name: tls
              mountPath: /tls
              readOnly: true
      volumes:
        - name: tls-source
          secret:
            secretName: mouseion-tls
        - name: tls
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: mouseion-pg
  namespace: $platform_namespace
spec:
  type: ClusterIP
  selector:
    app: mouseion-pg
  ports:
    - name: postgres
      port: 5432
      targetPort: postgres
      protocol: TCP
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: garage
  namespace: $platform_namespace
spec:
  replicas: 1
  selector:
    matchLabels:
      app: garage
  template:
    metadata:
      labels:
        app: garage
    spec:
      containers:
        - name: garage
          image: dxflrs/garage:v2.6.0
          command: ["/garage", "server", "--single-node", "--default-bucket"]
          env:
            - name: GARAGE_RPC_SECRET
              value: "$garage_rpc_secret"
            - name: GARAGE_ADMIN_TOKEN
              value: "$garage_admin_token"
            - name: GARAGE_DEFAULT_ACCESS_KEY
              value: "$s3_access_key"
            - name: GARAGE_DEFAULT_SECRET_KEY
              value: "$s3_secret_key"
            - name: GARAGE_DEFAULT_BUCKET
              value: mouseion
          ports:
            - name: s3
              containerPort: 3900
          readinessProbe:
            exec:
              command: ["/garage", "status"]
            periodSeconds: 2
            failureThreshold: 30
          volumeMounts:
            - name: config
              mountPath: /etc/garage.toml
              subPath: garage.toml
              readOnly: true
            - name: meta
              mountPath: /var/lib/garage/meta
            - name: data
              mountPath: /var/lib/garage/data
      volumes:
        - name: config
          configMap:
            name: garage-config
        - name: meta
          emptyDir: {}
        - name: data
          emptyDir: {}
---
apiVersion: v1
kind: Service
metadata:
  name: garage
  namespace: $platform_namespace
spec:
  type: ClusterIP
  selector:
    app: garage
  ports:
    - name: s3
      port: 3900
      targetPort: s3
      protocol: TCP
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mouseion-s3-proxy
  namespace: $platform_namespace
spec:
  replicas: 1
  selector:
    matchLabels:
      app: mouseion-s3-proxy
  template:
    metadata:
      labels:
        app: mouseion-s3-proxy
    spec:
      containers:
        - name: proxy
          image: ghcr.io/justin-hayes/mouseion/nlp@$digest
          command: ["python", "/proxy/proxy.py"]
          env:
            - name: LISTEN_PORT
              value: "8443"
            - name: BACKEND_HOST
              value: garage
            - name: BACKEND_PORT
              value: "3900"
          ports:
            - name: https
              containerPort: 8443
          readinessProbe:
            tcpSocket:
              port: https
            periodSeconds: 2
            failureThreshold: 30
          volumeMounts:
            - name: tls
              mountPath: /tls
              readOnly: true
            - name: proxy
              mountPath: /proxy
              readOnly: true
      volumes:
        - name: tls
          secret:
            secretName: mouseion-tls
        - name: proxy
          configMap:
            name: mouseion-s3-proxy
---
apiVersion: v1
kind: Service
metadata:
  name: mouseion-s3
  namespace: $platform_namespace
spec:
  type: ClusterIP
  selector:
    app: mouseion-s3-proxy
  ports:
    - name: https
      port: 443
      targetPort: https
      protocol: TCP
EOF

log "creating TLS PostgreSQL, Garage and the TLS reverse proxy platform fixtures"
k apply -f "$work/web-platform.yaml" >/dev/null
k -n "$platform_namespace" rollout status deployment/mouseion-pg --timeout=5m
k -n "$platform_namespace" rollout status deployment/garage --timeout=5m
k -n "$platform_namespace" rollout status deployment/mouseion-s3-proxy --timeout=5m

pg_ip="$(k -n "$platform_namespace" get service mouseion-pg -o jsonpath='{.spec.clusterIP}')"
s3_ip="$(k -n "$platform_namespace" get service mouseion-s3 -o jsonpath='{.spec.clusterIP}')"
[[ -n $pg_ip ]] || fail "could not read the PostgreSQL Service ClusterIP"
[[ -n $s3_ip ]] || fail "could not read the object store proxy Service ClusterIP"

mkdir -p "$work/docker-config" "$work/helm-config" "$work/helm-cache" \
  "$work/helm-data" "$work/helm-content-cache" "$work/xdg-config" \
  "$work/xdg-cache" "$work/xdg-data"
helm_pull_env=(
  DOCKER_CONFIG="$work/docker-config"
  HELM_CONFIG_HOME="$work/helm-config"
  HELM_CACHE_HOME="$work/helm-cache"
  HELM_DATA_HOME="$work/helm-data"
  HELM_CONTENT_CACHE="$work/helm-content-cache"
  HELM_REGISTRY_CONFIG="$work/helm-config/registry/config.json"
  HELM_REPOSITORY_CONFIG="$work/helm-config/repositories.yaml"
  HELM_REPOSITORY_CACHE="$work/helm-cache/repository"
  HELM_PLUGINS="$work/helm-data/plugins"
  XDG_CONFIG_HOME="$work/xdg-config"
  XDG_CACHE_HOME="$work/xdg-cache"
  XDG_DATA_HOME="$work/xdg-data"
)
published_tgz="$work/chart-${published_version}.tgz"
# Pull anonymously: empty temporary Docker and Helm credential, config and
# cache locations ensure a pre-existing login cannot satisfy the request.
if ! env "${helm_pull_env[@]}" helm pull \
  oci://ghcr.io/justin-hayes/mouseion/chart \
  --version "$published_version" \
  --destination "$work" >/dev/null; then
  fail "could not pull published chart $published_version anonymously"
fi
[[ -f $published_tgz ]] || fail "published chart archive $published_tgz was not written"
log "pulled published chart $published_version anonymously"
published_chart="$work/chart"
tar -xzf "$published_tgz" -C "$work"
[[ -f "$published_chart/values.yaml" ]] ||
  fail "published chart $published_version has no values.yaml"
published_chart_version="$(helm show chart "$published_tgz" |
  awk '/^version:[[:space:]]*/ { print $2; exit }')"
[[ $published_chart_version == "$published_version" ]] ||
  fail "published chart archive reports version '$published_chart_version', want $published_version"

published_values="$(helm show values "$published_tgz")"
published_digest() {
  local component=$1
  awk -v component="$component" '
    /^[^[:space:]#][^:]*:/ {
      top = $0
      sub(/:.*/, "", top)
      section = ""
    }
    /^  [^[:space:]#][^:]*:/ {
      if ($0 ~ /^  image:/) {
        section = "image"
      } else {
        section = ""
      }
    }
    /^    digest:/ && top == component && section == "image" {
      print $2
      exit
    }
  ' <<<"$published_values"
}
published_nlp_digest="$(published_digest nlp)"
published_web_digest="$(published_digest web)"
for pair in "nlp:${published_nlp_digest}" "web:${published_web_digest}"; do
  component=${pair%%:*}
  published_image_digest=${pair#*:}
  [[ $published_image_digest =~ ^sha256:[a-f0-9]{64}$ ]] ||
    fail "published chart $published_version $component image digest is '$published_image_digest', want sha256:<64 lower-case hex>"
done
log "published chart $published_version defaults to nlp $published_nlp_digest and web $published_web_digest"

registry_has_manifest() {
  local repo=$1 digest=$2 status
  if ! status=$(curl -sS -o /dev/null -w '%{http_code}' \
    -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json' \
    "http://127.0.0.1:${registry_port}/v2/${repo}/manifests/${digest}"); then
    fail "could not query the local registry for ${repo}@${digest}"
  fi
  case "$status" in
    200) return 0 ;;
    404) return 1 ;;
    *) fail "local registry answered HTTP $status for ${repo}@${digest}" ;;
  esac
}

ensure_published_image() {
  local component=$1 digest=$2
  local repo="justin-hayes/mouseion/${component}"
  if registry_has_manifest "$repo" "$digest"; then
    log "published $component image $digest is already in the local registry"
    return 0
  fi
  log "copying published $component image $digest into the local registry"
  # Not docker pull, tag and push: a push may rewrite the manifest and change
  # the digest the chart names.
  if ! "$repo_root/tools/copy-registry-image.sh" "https://ghcr.io/${repo}" \
    "http://127.0.0.1:${registry_port}/${repo}" "$digest"; then
    fail "could not copy published $component image ghcr.io/${repo}@${digest} into the local registry"
  fi
  registry_has_manifest "$repo" "$digest" ||
    fail "published $component image $digest is not in the local registry after copying"
  log "copied published $component image with digest $digest into the local registry"
}

ensure_published_image nlp "$published_nlp_digest"
ensure_published_image web "$published_web_digest"

# The published chart's install values are built from stable platform fields
# rather than the checkout's valid-values.yaml fixture, so a key that a future
# candidate chart adds to that fixture cannot make the old published chart
# reject the install. The checkout fixture is used only for the upgrade.
cat > "$work/published-values.yaml" <<EOF
serviceAccountName: mouseion
nlp:
  image:
    digest: $published_nlp_digest
  resources: {}
  languages:
    - it
  idleSeconds: 300
  stanzaClaimName: mouseion-stanza
  huggingfaceClaimName: mouseion-huggingface
web:
  image:
    digest: $published_web_digest
  publicUrl: https://mouseion.test
  hostAliases:
    - ip: $pg_ip
      hostnames:
        - db.mouseion.test
    - ip: $s3_ip
      hostnames:
        - s3.mouseion.test
  caConfigMapName: mouseion-ca
  database:
    host: db.mouseion.test
    name: mouseion
    user: mouseion
    passwordSecretName: mouseion-db-password
    passwordSecretKey: password
  objectStore:
    endpoint: https://s3.mouseion.test
    bucket: mouseion
    region: garage
    accessKeyId: $s3_access_key
    secretAccessKeySecretName: mouseion-s3
    secretAccessKeySecretKey: secret-access-key
  llm:
    enabled: false
dictionary:
  image:
    digest: ""
EOF

log "installing the published chart $published_version"
helm --kube-context "$context" install "$release" "$published_chart" \
  --namespace "$namespace" \
  --values "$work/published-values.yaml"

log "waiting for the published web Deployment to become ready (startup allowance $web_timeout)"
if ! k -n "$namespace" rollout status deployment/${release}-web --timeout="$web_timeout"; then
  fail "published web did not become ready"
fi
published_web_pod="$(k -n "$namespace" get pods -l app.kubernetes.io/component=web \
  -o jsonpath='{.items[0].metadata.name}')"
[[ -n $published_web_pod ]] || fail "no published web Pod was found"
published_web_uid="$(k -n "$namespace" get pod "$published_web_pod" \
  -o jsonpath='{.metadata.uid}')"
published_ready="$(k -n "$namespace" get pod "$published_web_pod" \
  -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')"
[[ $published_ready == "True" ]] ||
  fail "published web Pod $published_web_pod Ready status is '$published_ready', want True"
log "published web Pod $published_web_pod from chart $published_version is Ready against TLS PostgreSQL and the TLS object store"

pg_pod="$(k -n "$platform_namespace" get pods -l app=mouseion-pg \
  -o jsonpath='{.items[0].metadata.name}')"
[[ -n $pg_pod ]] || fail "no PostgreSQL Pod was found"

run_psql() {
  k -n "$platform_namespace" exec "$pg_pod" -- \
    env PGPASSWORD="$db_password" psql -U mouseion -d mouseion \
    -q -AtX -v ON_ERROR_STOP=1 "$@"
}

test_username="chart-cluster-test-learner"
run_psql -c "INSERT INTO public.users (username) VALUES ('$test_username');"
row_before="$(run_psql -c "SELECT row_to_json(u)::text FROM (SELECT id, username, created_at, password_hash, active_study_language, ereader_step_skipped_at FROM public.users WHERE username = '$test_username') u")"
[[ -n $row_before ]] || fail "could not read the learner record inserted before the upgrade"
log "inserted learner record $test_username into public.users before the upgrade"

cat > "$work/cluster-values.yaml" <<EOF
nlp:
  image:
    digest: $digest
web:
  image:
    digest: $web_digest
  hostAliases:
    - ip: $pg_ip
      hostnames:
        - db.mouseion.test
    - ip: $s3_ip
      hostnames:
        - s3.mouseion.test
  objectStore:
    accessKeyId: $s3_access_key
dictionary:
  image:
    digest: $dictionary_digest
EOF

if [[ ${CHART_CLUSTER_BREAK_MIGRATION:-0} == 1 ]]; then
  run_psql -c 'UPDATE schema_migrations SET dirty = true;'
  log "marked schema_migrations dirty before the upgrade"
fi

log "upgrading the chart with the web image, TLS platform values and host aliases"
helm --kube-context "$context" upgrade "$release" "$repo_root/deploy/chart" \
  --namespace "$namespace" \
  --values "$repo_root/tools/chart-fixtures/valid-values.yaml" \
  --values "$work/cluster-values.yaml"

log "waiting for the upgraded web Deployment to become ready (startup allowance $web_timeout)"
if ! k -n "$namespace" rollout status deployment/${release}-web --timeout="$web_timeout"; then
  printf 'web did not become ready after the upgrade\n' >&2
  exit 1
fi

web_pod="$(k -n "$namespace" get pods -l app.kubernetes.io/component=web \
  -o jsonpath='{.items[0].metadata.name}')"
[[ -n $web_pod ]] || fail "no web Pod was found"
web_uid="$(k -n "$namespace" get pod "$web_pod" \
  -o jsonpath='{.metadata.uid}')"
[[ $web_uid != "$published_web_uid" ]] ||
  fail "web Pod $web_pod was not replaced by the upgrade"
web_ready="$(k -n "$namespace" get pod "$web_pod" \
  -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')"
[[ $web_ready == "True" ]] || fail "web Pod $web_pod Ready status is '$web_ready', want True"
log "web Pod $web_pod is Ready against TLS PostgreSQL and the TLS object store after the upgrade"

row_after="$(run_psql -c "SELECT row_to_json(u)::text FROM (SELECT id, username, created_at, password_hash, active_study_language, ereader_step_skipped_at FROM public.users WHERE username = '$test_username') u")"
[[ $row_after == "$row_before" ]] ||
  fail "learner record $test_username changed across the upgrade: before=$row_before after=$row_after"
log "learner record $test_username in public.users is unchanged after the upgrade"

dictionary_env="$(k -n "$namespace" get deployment/${release}-web \
  -o jsonpath='{.spec.template.spec.containers[0].env[?(@.name=="MOUSEION_DICTIONARY_INDEX")].value}')"
[[ $dictionary_env == "/opt/mouseion/dictionary/dictionary-index.sqlite" ]] ||
  fail "web Deployment MOUSEION_DICTIONARY_INDEX is '$dictionary_env', want /opt/mouseion/dictionary/dictionary-index.sqlite"
dictionary_mount="$(k -n "$namespace" get deployment/${release}-web \
  -o jsonpath='{.spec.template.spec.containers[0].volumeMounts[?(@.name=="dictionary")].mountPath}')"
[[ $dictionary_mount == "/opt/mouseion/dictionary" ]] ||
  fail "web Deployment dictionary mountPath is '$dictionary_mount', want /opt/mouseion/dictionary"
dictionary_read_only="$(k -n "$namespace" get deployment/${release}-web \
  -o jsonpath='{.spec.template.spec.containers[0].volumeMounts[?(@.name=="dictionary")].readOnly}')"
[[ $dictionary_read_only == "true" ]] ||
  fail "web Deployment dictionary volumeMount is not readOnly"
dictionary_reference="$(k -n "$namespace" get deployment/${release}-web \
  -o jsonpath='{.spec.template.spec.volumes[?(@.name=="dictionary")].image.reference}')"
[[ $dictionary_reference == "ghcr.io/justin-hayes/mouseion/dictionary@${dictionary_digest}" ]] ||
  fail "web Deployment dictionary image reference is '$dictionary_reference', want ghcr.io/justin-hayes/mouseion/dictionary@${dictionary_digest}"
web_logs="$(k -n "$namespace" logs "$web_pod" --tail=500)"
if ! grep -Fq -- "dictionary index loaded" <<<"$web_logs"; then
  fail "web Pod $web_pod did not log that the dictionary index loaded"
fi
log "web Pod $web_pod mounted and loaded the synthetic dictionary index"

log "waiting for the NLP Deployment to become ready (startup allowance 10m)"
k -n "$namespace" rollout status deployment/${release}-nlp --timeout=15m

pod="$(k -n "$namespace" get pods -l app.kubernetes.io/component=nlp \
  -o jsonpath='{.items[0].metadata.name}')"
[[ -n $pod ]] || fail "no NLP Pod was found"
ready="$(k -n "$namespace" get pod "$pod" -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')"
[[ $ready == "True" ]] || fail "NLP Pod $pod Ready status is '$ready', want True"
log "NLP Pod $pod is Ready under the restricted namespace"

log "checking service health and Italian language readiness through the Service"
if ! k -n "$namespace" exec -i deployment/${release}-nlp -- python - <<'PY'
import sys
import time

import grpc
from grpc_health.v1 import health_pb2, health_pb2_grpc
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

target = "mouseion-nlp:50051"
deadline = time.monotonic() + 120
last_error = "no response"
while time.monotonic() < deadline:
    channel = grpc.insecure_channel(target)
    try:
        health = health_pb2_grpc.HealthStub(channel)
        check = health.Check(
            health_pb2.HealthCheckRequest(service="mouseion.v1.AnalyzerService"),
            timeout=5,
        )
        capabilities = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel).GetCapabilities(
            normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=5
        )
    except grpc.RpcError as error:
        last_error = f"{error.code().name}: {error.details()}"
        channel.close()
        time.sleep(2)
        continue
    channel.close()
    if check.status != health_pb2.HealthCheckResponse.SERVING:
        status = health_pb2.HealthCheckResponse.ServingStatus.Name(check.status)
        last_error = f"health status is {status}"
        time.sleep(2)
        continue
    capability = next(
        (item for item in capabilities.languages if item.language == "it"), None
    )
    if capability is None or not capability.ready:
        last_error = "language it is not ready"
        time.sleep(2)
        continue
    print("NLP service health is SERVING and language 'it' is ready", flush=True)
    sys.exit(0)
print(f"NLP service was not ready: {last_error}", file=sys.stderr, flush=True)
sys.exit(1)
PY
then
  fail "NLP service health or language it readiness check failed"
fi
log "NLP service is SERVING and language 'it' is ready"

check_web_service() {
  if ! k -n "$namespace" exec -i deployment/${release}-nlp -- \
    python - "http://${release}-web:8080" <<'PY'
import sys
import time
import urllib.error
import urllib.request

base = sys.argv[1]
deadline = time.monotonic() + 120
last_error = "no response"
while time.monotonic() < deadline:
    statuses = {}
    try:
        for path in ("/readyz", "/healthz"):
            with urllib.request.urlopen(base + path, timeout=5) as response:
                statuses[path] = response.status
    except (OSError, urllib.error.URLError) as error:
        last_error = str(error)
        time.sleep(2)
        continue
    if statuses == {"/readyz": 200, "/healthz": 200}:
        print("web /readyz and /healthz are 200 through the Service", flush=True)
        sys.exit(0)
    last_error = f"statuses were {statuses}"
    time.sleep(2)
print(f"web Service endpoints were not ready: {last_error}", file=sys.stderr, flush=True)
sys.exit(1)
PY
  then
    fail "web Service /readyz or /healthz check failed"
  fi
}

log "checking web /readyz and /healthz through its Service"
check_web_service
log "web /readyz and /healthz are 200 through the Service"

old_uid="$(k -n "$namespace" get pod "$web_pod" -o jsonpath='{.metadata.uid}')"
log "deleting web Pod $web_pod to verify restart and migrations"
k -n "$namespace" delete pod "$web_pod" --wait=true --timeout=120s >/dev/null

new_web_pod=""
new_uid=""
deadline=$((SECONDS + 600))
while ((SECONDS < deadline)); do
  candidate="$(k -n "$namespace" get pods -l app.kubernetes.io/component=web \
    -o jsonpath='{.items[0].metadata.name}' 2>/dev/null || true)"
  if [[ -n $candidate ]]; then
    candidate_uid="$(k -n "$namespace" get pod "$candidate" \
      -o jsonpath='{.metadata.uid}' 2>/dev/null || true)"
    candidate_ready="$(k -n "$namespace" get pod "$candidate" \
      -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}' 2>/dev/null || true)"
    if [[ -n $candidate_uid && $candidate_uid != "$old_uid" && $candidate_ready == "True" ]]; then
      new_web_pod="$candidate"
      new_uid="$candidate_uid"
      break
    fi
  fi
  sleep 2
done
[[ -n $new_web_pod ]] ||
  fail "web Pod did not become Ready again within 10m after deletion"
log "replacement web Pod $new_web_pod (uid $new_uid) is Ready"

web_logs="$(k -n "$namespace" logs "$new_web_pod" --tail=500)"
if grep -Eq 'apply migrations:|apply River migrations:|initialize migrations:' <<<"$web_logs"; then
  fail "replacement web Pod logged a migration failure"
fi
if ! grep -Fq -- "mouseion web server listening" <<<"$web_logs"; then
  fail "replacement web Pod did not log that the server is listening"
fi
if ! grep -Fq -- "dictionary index loaded" <<<"$web_logs"; then
  fail "replacement web Pod did not log that the dictionary index loaded"
fi
log "replacement web Pod logged no migration failure and loaded the dictionary index"

check_web_service
log "web Service still answers /readyz and /healthz after the restart"
log "chart cluster test passed"
