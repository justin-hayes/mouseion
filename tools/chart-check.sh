#!/usr/bin/env bash
# Checks a Mouseion chart without a cluster: Helm lint and render with the
# fixture values, Kubernetes 1.36 strict schema validation with kubeconform,
# and the chart rules (for the web and NLP Deployments and Services):
#
#   1. only Deployment and Service are rendered;
#   2. every container image and image volume reference carries a sha256
#      digest;
#   3. every Deployment Pod meets Kubernetes' restricted Pod Security level and
#      sets automountServiceAccountToken: false;
#   4. no Pod volume mounts a ServiceAccount token, and no Pod permits
#      automounting one;
#   5. every Deployment runs one replica with the Recreate strategy.
#
# Usage: tools/chart-check.sh [CHART-DIR] [VALUES-FILE]
# CHART-DIR defaults to deploy/chart and VALUES-FILE to
# tools/chart-fixtures/valid-values.yaml. Fixtures live in tools/chart-fixtures/.
# Nothing in the chart or tracked files is modified; the render lives in a
# temporary directory.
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

for tool in helm kubeconform; do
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
status=0

helm lint "$chart" -f "$values"
helm template mouseion "$chart" -f "$values" > "$rendered"
mkdir -p "$schema_cache"
kubeconform -kubernetes-version "$kubernetes_version" -strict -summary \
  -cache "$schema_cache" -schema-location "$schema_location" "$rendered"

# Rule 1: only Deployment and Service may be rendered.
if ! awk '
  /^kind:[[:space:]]*/ {
    kind = $2
    gsub(/["\047]/, "", kind)
    if (kind != "Deployment" && kind != "Service") {
      printf "chart-check: rule 1 (forbidden kind): rendered kind %s is not Deployment or Service\n", kind > "/dev/stderr"
      bad = 1
    }
    kinds++
  }
  END {
    if (kinds == 0) {
      print "chart-check: rule 1 (forbidden kind): no rendered resources found" > "/dev/stderr"
      bad = 1
    }
    exit bad
  }
' "$rendered"; then
  status=1
fi

# Rule 2: every container image and image volume reference carries a digest.
if ! awk '
  function trim(s) {
    sub(/^[[:space:]]+/, "", s)
    sub(/[[:space:]]+$/, "", s)
    return s
  }
  function clean(v) {
    v = trim(v)
    sub(/[[:space:]]+#.*$/, "", v)
    v = trim(v)
    if (v ~ /^".*"$/ || v ~ /^\047.*\047$/) v = substr(v, 2, length(v) - 2)
    return v
  }
  function has_digest(v,   at, digest) {
    at = index(v, "@sha256:")
    if (at == 0) return 0
    digest = substr(v, at + 8)
    return length(digest) == 64 && digest ~ /^[a-f0-9]+$/
  }
  /^[[:space:]]*(- )?image:[[:space:]]*[^[:space:]]/ {
    line = $0
    sub(/^[[:space:]]*(- )?image:[[:space:]]*/, "", line)
    line = clean(line)
    found++
    if (!has_digest(line)) {
      printf "chart-check: rule 2 (image digest): image %s does not carry an @sha256:<64 hex> digest\n", line > "/dev/stderr"
      bad = 1
    }
  }
  /^[[:space:]]*(- )?reference:[[:space:]]*[^[:space:]]/ {
    line = $0
    sub(/^[[:space:]]*(- )?reference:[[:space:]]*/, "", line)
    line = clean(line)
    found++
    if (!has_digest(line)) {
      printf "chart-check: rule 2 (image digest): image volume reference %s does not carry an @sha256:<64 hex> digest\n", line > "/dev/stderr"
      bad = 1
    }
  }
  END {
    if (found == 0) {
      print "chart-check: rule 2 (image digest): no container images or image references found" > "/dev/stderr"
      bad = 1
    }
    exit bad
  }
' "$rendered"; then
  status=1
fi

# Rule 5: every Deployment runs one replica with the Recreate strategy.
if ! awk '
  function trim(s) {
    sub(/^[[:space:]]+/, "", s)
    sub(/[[:space:]]+$/, "", s)
    return s
  }
  function keyval(s,   c) {
    c = index(s, ":")
    if (c == 0) {
      key = ""
      val = ""
      return
    }
    key = trim(substr(s, 1, c - 1))
    val = trim(substr(s, c + 1))
    sub(/[[:space:]]+#.*$/, "", val)
    if (val ~ /^".*"$/ || val ~ /^\047.*\047$/) val = substr(val, 2, length(val) - 2)
  }
  function check() {
    if (kind != "Deployment") return
    if (replicas != "1") {
      printf "chart-check: rule 5 (single replica): Deployment %s has replicas %s, want 1\n", ((name == "") ? "<unnamed>" : name), ((replicas == "") ? "<unset>" : replicas) > "/dev/stderr"
      bad = 1
    }
    if (strategy_type != "Recreate") {
      printf "chart-check: rule 5 (single replica): Deployment %s strategy type is %s, want Recreate\n", ((name == "") ? "<unnamed>" : name), ((strategy_type == "") ? "<unset>" : strategy_type) > "/dev/stderr"
      bad = 1
    }
  }
  function reset() {
    check()
    kind = ""
    name = ""
    in_spec = 0
    in_strategy = 0
    replicas = ""
    strategy_type = ""
  }
  BEGIN {
    kind = ""
    name = ""
    in_spec = 0
    in_strategy = 0
    replicas = ""
    strategy_type = ""
    bad = 0
  }
  {
    line = $0
    sub(/\r$/, "", line)
    if (line ~ /^---/) {
      reset()
      next
    }
    if (line ~ /^[[:space:]]*$/ || line ~ /^[[:space:]]*#/) next
    match(line, /^[[:space:]]*/)
    ind = RLENGTH

    if (ind == 0) {
      keyval(line)
      if (key == "kind") {
        kind = val
      } else if (key == "spec") {
        in_spec = 1
        in_strategy = 0
      } else {
        in_spec = 0
        in_strategy = 0
      }
      next
    }
    if (kind != "Deployment") next
    if (!in_spec) {
      if (ind == 2) {
        keyval(line)
        if (key == "name") name = val
      }
      next
    }
    if (ind == 2) {
      keyval(line)
      in_strategy = 0
      if (key == "replicas") replicas = val
      else if (key == "strategy") in_strategy = 1
      next
    }
    if (in_strategy && ind == 4) {
      keyval(line)
      if (key == "type") strategy_type = val
      else in_strategy = 0
      next
    }
    next
  }
  END {
    reset()
    exit bad
  }
' "$rendered"; then
  status=1
fi

# Rules 3 and 4: restricted Pod security and ServiceAccount token handling.
if ! awk '
  function trim(s) {
    sub(/^[[:space:]]+/, "", s)
    sub(/[[:space:]]+$/, "", s)
    return s
  }
  function keyval(s,   c) {
    c = index(s, ":")
    if (c == 0) {
      key = ""
      val = ""
      return
    }
    key = trim(substr(s, 1, c - 1))
    val = trim(substr(s, c + 1))
    sub(/[[:space:]]+#.*$/, "", val)
    if (val ~ /^".*"$/ || val ~ /^\047.*\047$/) val = substr(val, 2, length(val) - 2)
  }
  function err3(msg) {
    printf "chart-check: rule 3 (restricted Pod security): %s\n", msg > "/dev/stderr"
    bad = 1
  }
  function err4(msg) {
    printf "chart-check: rule 4 (service account token): %s\n", msg > "/dev/stderr"
    bad = 1
  }
  function blank_container() {
    container_name = ""
    container_sec = 0
    in_container_sec = 0
    container_ape = ""
    container_ro = ""
    container_drop_all = 0
    container_add_caps = 0
    container_privileged = 0
    in_caps = 0
    cap_list = ""
  }
  function finish_container(   name) {
    if (!in_container) return
    name = container_name
    if (name == "") name = "<unnamed>"
    if (!container_sec) {
      err3("container " name " has no securityContext")
    } else {
      if (container_privileged) err3("container " name " sets privileged: true")
      if (container_ape != "false") err3("container " name " must set allowPrivilegeEscalation: false")
      if (container_ro != "true") err3("container " name " must set readOnlyRootFilesystem: true")
      if (!container_drop_all) err3("container " name " must drop ALL capabilities")
      if (container_add_caps) err3("container " name " must not add capabilities")
    }
    total_containers++
    in_container = 0
    blank_container()
  }
  function handle_container_key(k, v) {
    if (k == "name") {
      container_name = v
      return
    }
    if (k == "securityContext") {
      container_sec = 1
      in_container_sec = 1
      container_ape = ""
      container_ro = ""
      container_drop_all = 0
      container_add_caps = 0
      container_privileged = 0
      in_caps = 0
      cap_list = ""
      return
    }
    in_container_sec = 0
    in_caps = 0
    cap_list = ""
  }
  function parse_caps_inline(cap_key, value,   s, arr, n, i, item) {
    s = value
    gsub(/^\[/, "", s)
    gsub(/\]$/, "", s)
    n = split(s, arr, ",")
    for (i = 1; i <= n; i++) {
      item = trim(arr[i])
      gsub(/["\047]/, "", item)
      if (item == "") continue
      if (cap_key == "drop" && item == "ALL") container_drop_all = 1
      else if (cap_key == "add") container_add_caps = 1
    }
  }
  function finish_pod() {
    if (!in_pod) return
    finish_container()
    if (!pod_sec_seen || pod_run_as_non_root != "true") {
      err3("pod securityContext must set runAsNonRoot: true")
    }
    if (pod_seccomp_type != "RuntimeDefault") {
      err3("pod securityContext.seccompProfile.type must be RuntimeDefault")
    }
    if (!automount_seen || automount_val != "false") {
      err3("pod must set automountServiceAccountToken: false")
      err4("pod permits automounting a service account token (automountServiceAccountToken is true or omitted)")
    }
    if (total_containers == 0) {
      err3("Deployment pod template has no containers")
    }
    in_pod = 0
  }
  function reset_doc() {
    finish_pod()
    doc_kind = ""
    seen_template = 0
  }
  BEGIN {
    in_pod = 0
    in_container = 0
    doc_kind = ""
    seen_template = 0
    total_containers = 0
    pod_indent = 0
    bad = 0
    blank_container()
  }
  {
    line = $0
    sub(/\r$/, "", line)
    if (line ~ /^---/) {
      reset_doc()
      next
    }
    if (line ~ /^[[:space:]]*$/ || line ~ /^[[:space:]]*#/) next
    match(line, /^[[:space:]]*/)
    ind = RLENGTH

    if (!in_pod) {
      if (ind == 0) {
        keyval(line)
        if (key == "kind") doc_kind = val
      }
      if (doc_kind == "Deployment") {
        if (ind == 2) {
          keyval(line)
          if (key == "template") seen_template = 1
        } else if (ind == 4 && seen_template) {
          keyval(line)
          if (key == "spec") {
            in_pod = 1
            pod_indent = ind
            section = ""
            pod_sec_seen = 0
            pod_run_as_non_root = ""
            pod_seccomp_type = ""
            pod_in_seccomp = 0
            automount_seen = 0
            automount_val = ""
            total_containers = 0
            in_container = 0
            blank_container()
          }
        }
      }
      next
    }

    if (ind <= pod_indent) {
      finish_pod()
      next
    }

    if (ind == pod_indent + 2) {
      finish_container()
      s = trim(line)
      keyval(s)
      section = key
      if (key == "containers" || key == "initContainers") {
        section = "containers"
      } else if (key == "securityContext") {
        section = "podSecurity"
        pod_sec_seen = 1
        pod_run_as_non_root = ""
        pod_seccomp_type = ""
        pod_in_seccomp = 0
      } else if (key == "automountServiceAccountToken") {
        automount_seen = 1
        automount_val = val
      } else if (key == "hostNetwork" || key == "hostPID" || key == "hostIPC") {
        if (val == "true") err3("pod sets " key ": true")
      }
      next
    }

    if (section == "containers") {
      item_indent = pod_indent + 4
      if (ind == item_indent && line ~ /^[[:space:]]*- /) {
        finish_container()
        in_container = 1
        blank_container()
        s = trim(line)
        sub(/^-[[:space:]]+/, "", s)
        keyval(s)
        handle_container_key(key, val)
        next
      }
      if (in_container && ind == item_indent + 2) {
        s = trim(line)
        keyval(s)
        handle_container_key(key, val)
        next
      }
      if (in_container && in_container_sec) {
        sec_child = item_indent + 4
        if (ind == sec_child) {
          s = trim(line)
          keyval(s)
          in_caps = 0
          cap_list = ""
          if (key == "allowPrivilegeEscalation") {
            container_ape = val
          } else if (key == "readOnlyRootFilesystem") {
            container_ro = val
          } else if (key == "runAsUser") {
            if (val == "0") {
              err3("container " ((container_name == "") ? "<unnamed>" : container_name) " sets runAsUser: 0")
            }
          } else if (key == "privileged") {
            if (val == "true") container_privileged = 1
          } else if (key == "capabilities") {
            if (val != "") parse_caps_inline("drop", val)
            else in_caps = 1
          }
          next
        }
        if (in_caps) {
          caps_child = sec_child + 2
          if (ind == caps_child) {
            s = trim(line)
            keyval(s)
            if (key == "drop" || key == "add") {
              if (val != "") parse_caps_inline(key, val)
              else cap_list = key
            } else {
              cap_list = ""
            }
            next
          }
          if (ind > caps_child && cap_list != "" && line ~ /^[[:space:]]*- /) {
            s = trim(line)
            sub(/^-[[:space:]]+/, "", s)
            gsub(/["\047]/, "", s)
            if (cap_list == "drop" && s == "ALL") container_drop_all = 1
            else if (cap_list == "add" && s != "") container_add_caps = 1
            next
          }
        }
      }
      next
    }

    if (section == "podSecurity") {
      sec_indent = pod_indent + 4
      if (ind == sec_indent) {
        s = trim(line)
        keyval(s)
        pod_in_seccomp = 0
        if (key == "runAsNonRoot") {
          pod_run_as_non_root = val
        } else if (key == "runAsUser") {
          if (val == "0") err3("pod sets runAsUser: 0")
        } else if (key == "seccompProfile") {
          if (val != "") {
            if (val ~ /RuntimeDefault/) pod_seccomp_type = "RuntimeDefault"
          } else {
            pod_in_seccomp = 1
          }
        }
        next
      }
      if (pod_in_seccomp && ind == sec_indent + 2) {
        s = trim(line)
        keyval(s)
        if (key == "type") pod_seccomp_type = val
        next
      }
      next
    }

    if (section == "volumes") {
      s = trim(line)
      sub(/^-[[:space:]]+/, "", s)
      keyval(s)
      if (key == "hostPath") err3("pod volumes contain hostPath")
      if (key == "serviceAccountToken") err4("pod volumes mount a serviceAccountToken")
      next
    }

    next
  }
  END {
    finish_pod()
    exit bad
  }
' "$rendered"; then
  status=1
fi

if ((status != 0)); then
  printf 'chart-check: failed\n' >&2
  exit 1
fi
printf 'chart-check: passed\n'
