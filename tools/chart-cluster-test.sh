#!/usr/bin/env bash
# Runs the chart against a disposable kind cluster: a local registry receives the
# built NLP image so the chart pulls it by digest; the chart is installed into a
# namespace whose Pod Security labels enforce Kubernetes' restricted level; and
# the NLP Pod must become ready and report Italian as ready through the Service.
# Provisions real Italian models, so local runs are heavy. The kind cluster,
# registry container and temporary directory are removed on every outcome.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
registry_port=5001
registry_image="registry:2"
kind_node_image="kindest/node:v1.36.1"
namespace="mouseion-test"
release="mouseion"

for tool in docker kind kubectl helm python3; do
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

cleanup() {
  local status=$?
  if ((status != 0)); then
    printf '\n==> cluster state for %s\n' "$cluster_name" >&2
    kubectl --context "$context" -n "$namespace" get pods -o wide >&2 2>&1 || true
    kubectl --context "$context" -n "$namespace" describe pods >&2 2>&1 || true
    kubectl --context "$context" -n "$namespace" logs \
      -l app.kubernetes.io/component=nlp --all-containers --tail=200 >&2 2>&1 || true
  fi
  kind delete cluster --name "$cluster_name" >/dev/null 2>&1 || true
  docker rm --force "$registry_name" >/dev/null 2>&1 || true
  docker image rm "$image_ref" >/dev/null 2>&1 || true
  if [[ -n "$work" && -d "$work" ]]; then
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
[[ -n "$digest_line" ]] || fail "could not read the pushed manifest digest for $image_ref"
digest="${digest_line#*@}"
log "pushed image digest is $digest"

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
[[ "$enforce" == "restricted" ]] ||
  fail "namespace $namespace enforce label is '$enforce', want restricted"
k -n "$namespace" wait --for=jsonpath='{.status.phase}'=Bound \
  pvc/mouseion-stanza pvc/mouseion-huggingface --timeout=60s >/dev/null

cat > "$work/values.yaml" <<EOF
nlp:
  image:
    digest: $digest
EOF

log "installing the chart"
helm --kube-context "$context" install "$release" "$repo_root/deploy/chart" \
  --namespace "$namespace" \
  --values "$repo_root/tools/chart-fixtures/valid-values.yaml" \
  --values "$work/values.yaml"

log "waiting for the NLP Deployment to become ready (startup allowance 10m)"
k -n "$namespace" rollout status deployment/${release}-nlp --timeout=15m

pod="$(k -n "$namespace" get pods -l app.kubernetes.io/component=nlp \
  -o jsonpath='{.items[0].metadata.name}')"
[[ -n "$pod" ]] || fail "no NLP Pod was found"
ready="$(k -n "$namespace" get pod "$pod" -o jsonpath='{.status.conditions[?(@.type=="Ready")].status}')"
[[ "$ready" == "True" ]] || fail "NLP Pod $pod Ready status is '$ready', want True"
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
log "chart cluster test passed"
