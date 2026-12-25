#!/usr/bin/env bash
# Checks a Mouseion chart without a cluster: Helm lint and render with the
# fixture values, Kubernetes 1.36 strict schema validation with kubeconform,
# then the chart rules over the parsed objects (Deployment and Service only,
# image digests, restricted Pod security, ServiceAccount token handling, and
# one replica with Recreate):
#
#   1. only Deployment and Service are rendered;
#   2. every container image and image volume reference carries a sha256
#      digest;
#   3. every Deployment Pod meets Kubernetes' restricted Pod Security level and
#      sets automountServiceAccountToken: false;
#   4. no Pod volume or projection contains a serviceAccountToken source, and
#      no Pod permits automounting a token;
#   5. every Deployment runs one replica with the Recreate strategy.
#
# Usage: tools/chart-check.sh [CHART-DIR] [VALUES-FILE]
# CHART-DIR defaults to deploy/chart and VALUES-FILE to
# tools/chart-fixtures/valid-values.yaml. Fixtures live in tools/chart-fixtures/.
# Nothing in the chart or tracked files is modified; the render lives in a
# temporary directory.
#
# Requires helm, kubeconform, yq and python3. yq converts the rendered YAML to
# one JSON array without contacting a cluster, and python3 validates the parsed
# objects with the standard library, so the rules do not depend on YAML
# indentation or quoting.
#
# Schemas come from yannh/kubernetes-json-schema at the commit pinned in
# schema_commit, through the jsDelivr CDN, because raw.githubusercontent.com
# rate limits CI runners. Downloads are kept in KUBECONFORM_CACHE_DIR (default:
# the ignored .tmp/kubeconform-schema), so later runs need no network for them.
# Cache entries are keyed by URL, so a new pin never reads old schemas; delete
# the directory if an interrupted download leaves a damaged entry. To validate
# another Kubernetes version, change kubernetes_version and, if the pinned
# commit lacks that version, schema_commit.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
chart="${1:-$repo_root/deploy/chart}"
fixtures="$repo_root/tools/chart-fixtures"
values="${2:-$fixtures/valid-values.yaml}"
kubernetes_version=1.36.0
schema_commit=d1c4696e4196b30341bd6831f1eaead0585ce936
# The path after the commit is kubeconform's own default layout.
schema_location="https://cdn.jsdelivr.net/gh/yannh/kubernetes-json-schema@$schema_commit/{{ .NormalizedKubernetesVersion }}-standalone{{ .StrictSuffix }}/{{ .ResourceKind }}{{ .KindSuffix }}.json"
schema_cache="${KUBECONFORM_CACHE_DIR:-$repo_root/.tmp/kubeconform-schema}"

for tool in helm kubeconform yq python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'chart-check: %s is required (run make tools)\n' "$tool" >&2
    exit 1
  fi
done
if [[ ! -d $chart ]]; then
  printf 'chart-check: chart directory %s does not exist\n' "$chart" >&2
  exit 1
fi
if [[ ! -f $values ]]; then
  printf 'chart-check: fixture values %s does not exist\n' "$values" >&2
  exit 1
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
rendered="$work/rendered.yaml"
objects="$work/rendered.json"
status=0

helm lint "$chart" -f "$values"
helm template mouseion "$chart" -f "$values" > "$rendered"
mkdir -p "$schema_cache"
kubeconform -kubernetes-version "$kubernetes_version" -strict -summary \
  -cache "$schema_cache" -schema-location "$schema_location" "$rendered"

# Documents holding only comments parse as null and create no object, so they
# are dropped. explode resolves YAML aliases and merge keys, and the flag makes
# explicit keys win over merged ones, as the YAML specification says.
if ! yq eval-all --yaml-fix-merge-anchor-to-spec -o=json \
  'explode(.) | [select(. != null)]' "$rendered" > "$objects"; then
  printf 'chart-check: could not convert rendered YAML to JSON with yq\n' >&2
  exit 1
fi

if ! python3 - "$objects" <<'PY'
import json
import re
import sys


def show(value):
    if value is None:
        return "<unset>"
    return json.dumps(value)


errors = []


def fail(rule, label, message):
    errors.append(f"chart-check: rule {rule} ({label}): {message}")


with open(sys.argv[1], encoding="utf-8") as handle:
    documents = json.load(handle)

objects = []
for obj in documents:
    if isinstance(obj, dict) and obj.get("kind") == "List":
        objects.extend(item for item in obj.get("items") or [] if isinstance(item, dict))
    else:
        objects.append(obj)

# Rule 1: only Deployment and Service may be rendered.
if not objects:
    fail(1, "forbidden kind", "no rendered resources found")
for obj in objects:
    kind = obj.get("kind") if isinstance(obj, dict) else None
    if kind not in ("Deployment", "Service"):
        fail(1, "forbidden kind", f"rendered kind {show(kind)} is not Deployment or Service")

deployments = [obj for obj in objects if isinstance(obj, dict) and obj.get("kind") == "Deployment"]

# Rule 2: every container image and image volume reference carries a digest.
digest = re.compile(r"@sha256:[a-f0-9]{64}$")
images_found = 0


def check_image(source, value):
    global images_found
    images_found += 1
    if not isinstance(value, str) or not digest.search(value):
        fail(
            2,
            "image digest",
            f"{source} {show(value)} does not carry an @sha256:<64 hex> digest",
        )


for obj in deployments:
    name = ((obj.get("metadata") or {}).get("name")) or "<unnamed>"
    template = ((obj.get("spec") or {}).get("template")) or {}
    pod = (template.get("spec")) or {}
    for field in ("initContainers", "containers"):
        for container in pod.get(field) or []:
            if not isinstance(container, dict):
                continue
            container_name = container.get("name") or "<unnamed>"
            check_image(
                f"Deployment {show(name)} container {show(container_name)} image",
                container.get("image"),
            )
    for volume in pod.get("volumes") or []:
        if not isinstance(volume, dict):
            continue
        image_volume = volume.get("image")
        if image_volume is not None:
            volume_name = volume.get("name") or "<unnamed>"
            reference = image_volume.get("reference") if isinstance(image_volume, dict) else None
            check_image(
                f"Deployment {show(name)} image volume {show(volume_name)} reference",
                reference,
            )
if images_found == 0:
    fail(2, "image digest", "no container images or image references found")

# Rules 3 and 4: restricted Pod security and ServiceAccount token handling.
allowed_volume_types = {
    "configMap",
    "csi",
    "downwardAPI",
    "emptyDir",
    "ephemeral",
    "image",
    "persistentVolumeClaim",
    "projected",
    "secret",
}
allowed_seccomp = {"RuntimeDefault", "Localhost"}


def is_zero(value):
    return type(value) is int and value == 0


for obj in deployments:
    name = ((obj.get("metadata") or {}).get("name")) or "<unnamed>"
    spec = obj.get("spec") or {}
    template = spec.get("template") or {}
    pod = template.get("spec") or {}
    prefix = f"Deployment {show(name)}"

    # Rule 5: one replica with the Recreate strategy.
    replicas = spec.get("replicas")
    if not (type(replicas) is int and replicas == 1):
        fail(5, "single replica", f"{prefix} has replicas {show(replicas)}, want 1")
    strategy = spec.get("strategy") if isinstance(spec.get("strategy"), dict) else {}
    strategy_type = strategy.get("type")
    if strategy_type != "Recreate":
        fail(5, "single replica", f"{prefix} strategy type is {show(strategy_type)}, want Recreate")

    pod_security = pod.get("securityContext") if isinstance(pod.get("securityContext"), dict) else {}
    pod_run_as_non_root = pod_security.get("runAsNonRoot")
    pod_seccomp = pod_security.get("seccompProfile")
    pod_seccomp_type = pod_seccomp.get("type") if isinstance(pod_seccomp, dict) else None
    if is_zero(pod_security.get("runAsUser")):
        fail(3, "restricted Pod security", f"{prefix} pod sets runAsUser 0")
    for field in ("hostNetwork", "hostPID", "hostIPC"):
        value = pod.get(field)
        if value is not None and value is not False:
            fail(3, "restricted Pod security", f"{prefix} sets {field}: {show(value)}")

    automount = pod.get("automountServiceAccountToken")
    if automount is not False:
        fail(
            3,
            "restricted Pod security",
            f"{prefix} automountServiceAccountToken is {show(automount)}, want false",
        )
        fail(
            4,
            "service account token",
            f"{prefix} permits automounting a service account token "
            f"(automountServiceAccountToken is {show(automount)}, want false)",
        )

    volumes = pod.get("volumes") or []
    for volume in volumes:
        if not isinstance(volume, dict):
            continue
        volume_name = volume.get("name") or "<unnamed>"
        types = [key for key in volume if key != "name"]
        if not types:
            fail(
                3,
                "restricted Pod security",
                f"{prefix} volume {show(volume_name)} has no volume type",
            )
        for volume_type in types:
            if volume_type not in allowed_volume_types:
                fail(
                    3,
                    "restricted Pod security",
                    f"{prefix} volume {show(volume_name)} type {show(volume_type)} "
                    "is not allowed by restricted Pod security",
                )
        if "serviceAccountToken" in volume:
            fail(
                4,
                "service account token",
                f"{prefix} volume {show(volume_name)} contains a serviceAccountToken source",
            )
        projected = volume.get("projected")
        if isinstance(projected, dict):
            for source in projected.get("sources") or []:
                if isinstance(source, dict) and "serviceAccountToken" in source:
                    fail(
                        4,
                        "service account token",
                        f"{prefix} volume {show(volume_name)} projection contains a "
                        "serviceAccountToken source",
                    )

    containers = []
    for field in ("initContainers", "containers"):
        for container in pod.get(field) or []:
            if isinstance(container, dict):
                containers.append(container)
    if not containers:
        fail(3, "restricted Pod security", f"{prefix} pod template has no containers")

    for container in containers:
        container_name = container.get("name") or "<unnamed>"
        container_prefix = f"{prefix} container {show(container_name)}"
        security = container.get("securityContext")
        security = security if isinstance(security, dict) else {}

        if "runAsNonRoot" in security:
            effective_run_as_non_root = security.get("runAsNonRoot")
        else:
            effective_run_as_non_root = pod_run_as_non_root
        if effective_run_as_non_root is not True:
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} runAsNonRoot is {show(effective_run_as_non_root)}, want true",
            )

        container_seccomp = security.get("seccompProfile")
        if isinstance(container_seccomp, dict):
            effective_seccomp = container_seccomp.get("type")
        elif container_seccomp is not None:
            effective_seccomp = None
        else:
            effective_seccomp = pod_seccomp_type
        if effective_seccomp not in allowed_seccomp:
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} seccompProfile.type is {show(effective_seccomp)}, "
                "want RuntimeDefault or Localhost",
            )

        if security.get("allowPrivilegeEscalation") is not False:
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} allowPrivilegeEscalation is "
                f"{show(security.get('allowPrivilegeEscalation'))}, want false",
            )
        if security.get("readOnlyRootFilesystem") is not True:
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} readOnlyRootFilesystem is "
                f"{show(security.get('readOnlyRootFilesystem'))}, want true",
            )

        capabilities = security.get("capabilities")
        capabilities = capabilities if isinstance(capabilities, dict) else {}
        drop = capabilities.get("drop")
        if not isinstance(drop, list) or "ALL" not in drop:
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} capabilities.drop is {show(drop)}, want it to contain ALL",
            )
        added = capabilities.get("add")
        if added is not None and not (isinstance(added, list) and len(added) == 0):
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} capabilities.add is {show(added)}, want no added capabilities",
            )

        privileged = security.get("privileged")
        if privileged is not None and privileged is not False:
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} privileged is {show(privileged)}, want false or unset",
            )
        proc_mount = security.get("procMount")
        if proc_mount is not None and proc_mount != "Default":
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} procMount is {show(proc_mount)}, want Default or unset",
            )
        if is_zero(security.get("runAsUser")):
            fail(
                3,
                "restricted Pod security",
                f"{container_prefix} sets runAsUser 0",
            )

        for port in container.get("ports") or []:
            if not isinstance(port, dict):
                continue
            host_port = port.get("hostPort")
            if host_port is not None and not is_zero(host_port):
                fail(
                    3,
                    "restricted Pod security",
                    f"{container_prefix} port sets hostPort {show(host_port)}",
                )

if errors:
    for error in errors:
        print(error, file=sys.stderr)
    sys.exit(1)
PY
then
  status=1
fi

if ((status != 0)); then
  printf 'chart-check: failed\n' >&2
  exit 1
fi
printf 'chart-check: passed\n'
