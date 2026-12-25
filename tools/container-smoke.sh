#!/usr/bin/env bash
# Exercises the built web and NLP images under the deployment restrictions: a
# read-only root filesystem, all capabilities dropped, no privilege escalation,
# the default seccomp profile and the image's own non-root user. Web must serve
# against disposable PostgreSQL and Garage, refuse an upload over
# calibrepush.MaxEPUBBytes and still pass /healthz; NLP must provision and
# serve Italian. Both must refuse writes outside their allowed directories and
# stop cleanly within 30 seconds of SIGTERM. All containers, the network and
# the work directory are removed on every outcome.
#
# Environment:
#   CONTAINER_SMOKE_WEB_IMAGE  web image reference (default mouseion-web:container-smoke)
#   CONTAINER_SMOKE_NLP_IMAGE  NLP image reference (default mouseion-nlp:container-smoke)
#   CONTAINER_SMOKE_BUILD      1 builds both images from this checkout (default);
#                              0 uses the supplied, already-built images.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
web_image="${CONTAINER_SMOKE_WEB_IMAGE:-mouseion-web:container-smoke}"
nlp_image="${CONTAINER_SMOKE_NLP_IMAGE:-mouseion-nlp:container-smoke}"
build_images="${CONTAINER_SMOKE_BUILD:-1}"

case "$build_images" in
  0 | 1) ;;
  *)
    printf 'container-smoke: CONTAINER_SMOKE_BUILD must be 0 or 1, got %s\n' "$build_images" >&2
    exit 2
    ;;
esac

for tool in docker curl python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'container-smoke: %s is required\n' "$tool" >&2
    exit 1
  fi
done

work=""
network=""
db_container=""
garage_container=""
provision_container=""
nlp_container=""
web_container=""

cleanup() {
  local status=$?
  local container
  if ((status != 0)); then
    for container in "$web_container" "$nlp_container" "$provision_container" "$garage_container" "$db_container"; do
      if [[ -n "$container" ]] && docker inspect "$container" >/dev/null 2>&1; then
        printf '\n==> logs: %s\n' "$container" >&2
        docker logs --tail=200 "$container" >&2 || true
      fi
    done
  fi
  for container in "$web_container" "$nlp_container" "$provision_container" "$garage_container" "$db_container"; do
    if [[ -n "$container" ]]; then
      docker rm --force "$container" >/dev/null 2>&1 || true
    fi
  done
  if [[ -n "$work" && -d "$work" ]]; then
    if [[ -d "$work/stanza" && -d "$work/huggingface" ]] &&
      docker image inspect "$nlp_image" >/dev/null 2>&1; then
      docker run --rm --read-only --cap-drop=ALL --security-opt=no-new-privileges \
        --entrypoint python \
        --volume "$work/stanza:/cleanup-stanza" \
        --volume "$work/huggingface:/cleanup-huggingface" \
        "$nlp_image" \
        -c 'import shutil; shutil.rmtree("/cleanup-stanza", ignore_errors=True); shutil.rmtree("/cleanup-huggingface", ignore_errors=True)' \
        >/dev/null 2>&1 || true
    fi
    rm -rf -- "$work" || printf 'container-smoke: could not remove work directory %s\n' "$work" >&2
  fi
  if [[ -n "$network" ]]; then
    docker network rm "$network" >/dev/null 2>&1 || true
  fi
}
trap cleanup EXIT

fail() {
  printf 'container-smoke: %s\n' "$*" >&2
  exit 1
}

log() {
  printf '==> %s\n' "$*"
}

wait_until() {
  local description=$1
  local timeout_seconds=$2
  shift 2
  local deadline=$((SECONDS + timeout_seconds))
  until "$@"; do
    if ((SECONDS >= deadline)); then
      fail "$description was not ready within ${timeout_seconds}s"
    fi
    sleep 1
  done
}

work="$(mktemp -d)"
suffix="$(basename "$work" | tr -cd 'a-zA-Z0-9')"
restrictions=(--read-only --cap-drop=ALL --security-opt=no-new-privileges)
tmpfs_mount=(--tmpfs '/tmp:rw,size=64m,mode=1777')

if [[ "$build_images" == 1 ]]; then
  log "building web image $web_image"
  docker build --tag "$web_image" --file "$repo_root/Dockerfile" "$repo_root"
  log "building NLP image $nlp_image"
  docker build --tag "$nlp_image" --file "$repo_root/nlp/Dockerfile" "$repo_root"
else
  docker image inspect "$web_image" >/dev/null 2>&1 ||
    fail "web image $web_image is missing; build it or set CONTAINER_SMOKE_BUILD=1"
  docker image inspect "$nlp_image" >/dev/null 2>&1 ||
    fail "NLP image $nlp_image is missing; build it or set CONTAINER_SMOKE_BUILD=1"
fi

web_user="$(docker image inspect --format '{{.Config.User}}' "$web_image")"
[[ "$web_user" == "65532:65532" ]] ||
  fail "web image $web_image Config.User is '$web_user', want 65532:65532"
nlp_user="$(docker image inspect --format '{{.Config.User}}' "$nlp_image")"
[[ "$nlp_user" == "10001:10001" ]] ||
  fail "NLP image $nlp_image Config.User is '$nlp_user', want 10001:10001"
log "image users are non-root (web 65532:65532, NLP 10001:10001)"

mapfile -t generated_secrets < <(python3 - <<'PY'
import secrets

print(secrets.token_hex(16))
print(secrets.token_hex(32))
print(secrets.token_hex(32))
print("GK" + secrets.token_hex(12))
print(secrets.token_hex(32))
PY
)
[[ ${#generated_secrets[@]} -eq 5 ]] || fail "could not generate smoke credentials"
db_password="${generated_secrets[0]}"
garage_rpc_secret="${generated_secrets[1]}"
garage_admin_token="${generated_secrets[2]}"
s3_access_key="${generated_secrets[3]}"
s3_secret_key="${generated_secrets[4]}"

network="mouseion-smoke-$suffix"
docker network create "$network" >/dev/null

db_container="mouseion-smoke-$suffix-db"
log "starting disposable PostgreSQL"
docker run --detach --name "$db_container" --network "$network" --network-alias db \
  --env POSTGRES_USER=mouseion \
  --env POSTGRES_PASSWORD="$db_password" \
  --env POSTGRES_DB=mouseion \
  postgres:19 >/dev/null

garage_container="mouseion-smoke-$suffix-garage"
log "starting disposable Garage"
docker run --detach --name "$garage_container" --network "$network" --network-alias garage \
  --env GARAGE_RPC_SECRET="$garage_rpc_secret" \
  --env GARAGE_ADMIN_TOKEN="$garage_admin_token" \
  --env GARAGE_DEFAULT_ACCESS_KEY="$s3_access_key" \
  --env GARAGE_DEFAULT_SECRET_KEY="$s3_secret_key" \
  --env GARAGE_DEFAULT_BUCKET=mouseion \
  --volume "$repo_root/garage.toml:/etc/garage.toml:ro" \
  dxflrs/garage:v2.6.0 /garage server --single-node --default-bucket >/dev/null

postgres_ready() {
  docker exec "$db_container" pg_isready -U mouseion -d mouseion >/dev/null 2>&1
}

garage_ready() {
  docker exec "$garage_container" /garage status >/dev/null 2>&1
}

wait_until "PostgreSQL" 120 postgres_ready
wait_until "Garage" 120 garage_ready
log "PostgreSQL and Garage are ready"

web_container="mouseion-smoke-$suffix-web"
log "starting restricted web container"
docker run --detach --name "$web_container" --network "$network" \
  "${restrictions[@]}" "${tmpfs_mount[@]}" \
  --publish 127.0.0.1::8080 \
  --env MOUSEION_DATABASE_URL="postgres://mouseion:${db_password}@db:5432/mouseion?sslmode=disable" \
  --env MOUSEION_NLP_ADDR=127.0.0.1:1 \
  --env MOUSEION_S3_ENDPOINT=http://garage:3900 \
  --env MOUSEION_S3_BUCKET=mouseion \
  --env MOUSEION_S3_REGION=garage \
  --env MOUSEION_S3_ACCESS_KEY_ID="$s3_access_key" \
  --env MOUSEION_S3_SECRET_ACCESS_KEY="$s3_secret_key" \
  --env MOUSEION_HTTP_ADDR=:8080 \
  "$web_image" >/dev/null

web_binding="$(docker port "$web_container" 8080/tcp | head -n 1)"
[[ -n "$web_binding" ]] || fail "could not find the published web port"
# The web container speaks plain HTTP behind the deployment's TLS proxy; this
# smoke test reaches it only on a 127.0.0.1 loopback port. The curl calls below
# suppress the clear-text protocol finding for that intentional local test.
web_base="http://$web_binding"

web_health_code() {
  curl --silent --output /dev/null --write-out '%{http_code}' --max-time 5 "$web_base/healthz" 2>/dev/null || true # NOSONAR: intentional 127.0.0.1 loopback HTTP test
}

web_ready() {
  if [[ "$(docker inspect --format '{{.State.Running}}' "$web_container" 2>/dev/null || true)" != "true" ]]; then
    fail "web container exited before /healthz succeeded"
  fi
  [[ "$(web_health_code)" == "200" ]]
}

wait_until "web /healthz" 120 web_ready
log "web /healthz is 200"

csrf_from_page() {
  local page=$1
  python3 - "$page" <<'PY'
import re
import sys

with open(sys.argv[1], encoding="utf-8") as handle:
    body = handle.read()
match = re.search(r'name="csrf_token" value="([^"]+)"', body)
if match is None:
    sys.exit("csrf_token is missing from the page")
print(match.group(1))
PY
}

jar="$work/cookies.txt"
login_page="$work/login.html"
curl --silent --show-error --fail --cookie-jar "$jar" --cookie "$jar" --output "$login_page" "$web_base/login" || fail "GET /login failed" # NOSONAR: intentional 127.0.0.1 loopback HTTP test
csrf="$(csrf_from_page "$login_page")" || fail "could not read the CSRF token from /login"

username=smoke
password='container-smoke-password'
status="$(curl --silent --show-error --cookie-jar "$jar" --cookie "$jar" --output "$work/onboarding.html" --write-out '%{http_code}' --data-urlencode "csrf_token=$csrf" --data-urlencode "username=$username" --data-urlencode "password=$password" "$web_base/onboarding")" || fail "POST /onboarding failed" # NOSONAR: intentional 127.0.0.1 loopback HTTP test
[[ "$status" == "303" ]] || fail "POST /onboarding returned HTTP $status, want 303"

devices_page="$work/devices.html"
curl --silent --show-error --fail --cookie-jar "$jar" --cookie "$jar" --output "$devices_page" "$web_base/devices" || fail "GET /devices failed" # NOSONAR: intentional 127.0.0.1 loopback HTTP test
csrf="$(csrf_from_page "$devices_page")" || fail "could not read the CSRF token from /devices"

library_page="$work/calibre-library.html"
status="$(curl --silent --show-error --cookie-jar "$jar" --cookie "$jar" --output "$library_page" --write-out '%{http_code}' --data-urlencode "csrf_token=$csrf" --data-urlencode "name=Container smoke library" "$web_base/devices/calibre-libraries")" || fail "POST /devices/calibre-libraries failed" # NOSONAR: intentional 127.0.0.1 loopback HTTP test
[[ "$status" == "200" ]] || fail "POST /devices/calibre-libraries returned HTTP $status, want 200"

calibre_credentials="$(python3 - "$library_page" <<'PY'
import re
import sys

with open(sys.argv[1], encoding="utf-8") as handle:
    body = handle.read()
username = re.search(r'id="calibre-username">([^<]+)<', body)
password = re.search(r'id="calibre-password">([^<]+)<', body)
if username is None or password is None:
    sys.exit("Calibre library credentials are missing from the response")
print(username.group(1))
print(password.group(1))
PY
)" || fail "could not read the Calibre library credentials"
calibre_username="$(printf '%s\n' "$calibre_credentials" | sed -n '1p')"
calibre_password="$(printf '%s\n' "$calibre_credentials" | sed -n '2p')"
[[ -n "$calibre_username" && -n "$calibre_password" ]] ||
  fail "Calibre library credentials were empty"

python3 - "$work/metadata.json" <<'PY'
import json
import sys

metadata = {
    "uuid": "1b4e28ba-2fa1-11d2-883f-0016d3cca427",
    "title": "Container smoke oversized EPUB",
    "authors": ["Container Smoke"],
    "languages": ["it"],
    "plugin_version": "0.3.0",
    "main_text_confirmed": True,
}
with open(sys.argv[1], "w", encoding="utf-8") as handle:
    json.dump(metadata, handle)
PY

# calibrepush.MaxEPUBBytes is 100 MiB; one byte over must be refused with 413.
python3 - "$work/oversized.epub" <<'PY'
import sys

with open(sys.argv[1], "wb") as handle:
    handle.truncate(100 * 1024 * 1024 + 1)
PY

push_response="$work/push-response.json"
status="$(curl --silent --show-error --output "$push_response" --write-out '%{http_code}' --header "X-Auth-User: $calibre_username" --header "X-Auth-Key: $calibre_password" --form "metadata=@$work/metadata.json;type=application/json" --form "epub=@$work/oversized.epub;type=application/epub+zip" "$web_base/calibre/v1/books")" || fail "POST /calibre/v1/books failed" # NOSONAR: intentional 127.0.0.1 loopback HTTP test
[[ "$status" == "413" ]] ||
  fail "oversized Calibre push returned HTTP $status, want 413: $(<"$push_response")"
push_reason="$(python3 - "$push_response" <<'PY'
import json
import sys

with open(sys.argv[1], encoding="utf-8") as handle:
    payload = json.load(handle)
print(payload.get("reason", ""))
PY
)" || fail "oversized Calibre push response was not JSON"
[[ "$push_reason" == "file_too_large" ]] ||
  fail "oversized Calibre push reason is '$push_reason', want file_too_large"
[[ "$(web_health_code)" == "200" ]] ||
  fail "web /healthz failed after the oversized Calibre upload"
log "web upload limit and /healthz passed"

mkdir -p "$work/stanza" "$work/huggingface"
chmod 0777 "$work/stanza" "$work/huggingface"
nlp_cache_mounts=(
  --volume "$work/stanza:/opt/stanza_resources"
  --volume "$work/huggingface:/opt/huggingface"
)
nlp_env=(
  --env STANZA_RESOURCES_DIR=/opt/stanza_resources
  --env HF_HOME=/opt/huggingface
  --env MOUSEION_NLP_WARM_LANGUAGES=it
)

uid="$(docker run --rm "${restrictions[@]}" "${tmpfs_mount[@]}" "${nlp_cache_mounts[@]}" \
  --entrypoint python "$nlp_image" -c 'import os; print(os.geteuid())')"
[[ "$uid" == "10001" ]] || fail "NLP container reports euid $uid, want 10001"

provision_container="mouseion-smoke-$suffix-nlp-provision"
log "provisioning Italian NLP models in a restricted container"
if ! docker run --name "$provision_container" "${restrictions[@]}" "${tmpfs_mount[@]}" \
  "${nlp_cache_mounts[@]}" "${nlp_env[@]}" \
  --entrypoint python "$nlp_image" -m mouseion_nlp.provision; then
  fail "NLP model provisioning failed"
fi
docker rm "$provision_container" >/dev/null
provision_container=""

nlp_container="mouseion-smoke-$suffix-nlp"
log "starting restricted NLP container"
docker run --detach --name "$nlp_container" --network "$network" \
  "${restrictions[@]}" "${tmpfs_mount[@]}" "${nlp_cache_mounts[@]}" "${nlp_env[@]}" \
  --env 'MOUSEION_NLP_ADDR=[::]:50051' \
  "$nlp_image" >/dev/null

nlp_euid="$(docker exec "$nlp_container" python -c 'import os; print(os.geteuid())')"
[[ "$nlp_euid" != "0" ]] || fail "NLP container runs as root (euid 0)"

log "waiting for NLP language it to be ready"
if ! docker exec --interactive "$nlp_container" python - <<'PY'
import sys
import time

import grpc
from mouseion.v1 import normalized_corpus_pb2, normalized_corpus_pb2_grpc

deadline = time.monotonic() + 300
last_error = "no capability response"
while time.monotonic() < deadline:
    for target in ("[::1]:50051", "localhost:50051"):
        channel = grpc.insecure_channel(target)
        try:
            stub = normalized_corpus_pb2_grpc.AnalyzerServiceStub(channel)
            response = stub.GetCapabilities(
                normalized_corpus_pb2.GetCapabilitiesRequest(), timeout=3
            )
        except grpc.RpcError as error:
            last_error = f"{target}: {error.code().name}: {error.details()}"
            continue
        finally:
            channel.close()
        capability = next(
            (item for item in response.languages if item.language == "it"), None
        )
        if capability is not None and capability.ready:
            print("NLP language 'it' is ready", flush=True)
            sys.exit(0)
        last_error = f"{target}: language it is not ready"
    time.sleep(1)
print(
    f"NLP language 'it' was not ready within 300s: {last_error}",
    file=sys.stderr,
    flush=True,
)
sys.exit(1)
PY
then
  fail "NLP language it did not become ready"
fi
log "NLP language it is ready"

if ! docker exec --interactive "$nlp_container" python - <<'PY'
import sys

try:
    with open("/etc/forbidden", "w", encoding="utf-8") as handle:
        handle.write("forbidden")
except OSError:
    pass
else:
    print("write to /etc/forbidden succeeded", file=sys.stderr)
    sys.exit(1)

try:
    with open("/tmp/container-smoke-probe", "w", encoding="utf-8") as handle:
        handle.write("ok")
except OSError as error:
    print(f"write to /tmp failed: {error}", file=sys.stderr)
    sys.exit(1)

print("NLP write locations verified")
PY
then
  fail "NLP container wrote outside its allowed directories or could not write /tmp"
fi

probe_file="$work/outside-probe"
printf 'outside probe\n' >"$probe_file"
for container in "$web_container" "$nlp_container"; do
  if docker cp "$probe_file" "$container:/outside-probe" >/dev/null 2>&1; then
    fail "docker cp wrote /outside-probe into $container; the root filesystem must be read-only"
  fi
done
log "write checks passed"

stop_container() {
  local description=$1
  local container=$2
  local started=$SECONDS
  docker stop --time 30 "$container" >/dev/null ||
    fail "$description container did not stop after SIGTERM"
  local elapsed=$((SECONDS - started))
  local exit_code
  exit_code="$(docker inspect --format '{{.State.ExitCode}}' "$container")"
  [[ "$exit_code" == "0" ]] ||
    fail "$description container exited with code $exit_code after SIGTERM, want 0"
  if ((elapsed > 30)); then
    fail "$description container took ${elapsed}s to stop after SIGTERM, want <=30s"
  fi
  log "$description container stopped with exit code 0 in ${elapsed}s"
}

stop_container "web" "$web_container"
stop_container "NLP" "$nlp_container"

log "container smoke passed"
