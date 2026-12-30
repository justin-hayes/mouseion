#!/usr/bin/env bash
# Tests tools/copy-registry-image.sh against two local fake registries: a
# manifest and an index arrive byte for byte with their media types, blobs are
# followed through a redirect without the token, blobs already in the target
# are not sent again, and registry errors and digest mismatches fail.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/copy-registry-image.sh"
work=$(mktemp -d)
server_pid=""
cleanup() {
  if [[ -n $server_pid ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf "$work"
}
trap cleanup EXIT
failures=0

pass() {
  echo "ok   $*"
}

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

cat >"$work/registry.py" <<'PY'
"""One fake server per role; state lives in files so the test can read it."""

import hashlib
import json
import pathlib
import sys
import threading
import urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

root = pathlib.Path(sys.argv[1])
MANIFEST = "application/vnd.docker.distribution.manifest.v2+json"
INDEX = "application/vnd.oci.image.index.v1+json"


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


blobs, manifests = {}, {}


def blob(data):
    blobs[digest(data)] = data
    return {"digest": digest(data), "size": len(data)}


def manifest(name, content, media_type):
    # Unusual spacing: rewriting the JSON would change the digest.
    data = (json.dumps(content, indent=3) + "\n\n").encode()
    manifests[digest(data)] = (data, media_type)
    (root / name).write_text(digest(data))
    return {"digest": digest(data), "size": len(data)}


base = blob(b"base layer")
image = manifest("image", {"config": blob(b"{}"), "layers": [base, blob(b"app")]}, MANIFEST)
other = manifest("other", {"config": blob(b"{ }"), "layers": [base]}, MANIFEST)
manifest("index", {"manifests": [image, other]}, INDEX)
missing = {"digest": digest(b"never stored"), "size": 1}
manifest("missing-blob", {"config": base, "layers": [missing]}, MANIFEST)
corrupt = {"digest": digest(b"expected"), "size": 8}
blobs[corrupt["digest"]] = b"tampered"
manifest("corrupt-blob", {"config": base, "layers": [corrupt]}, MANIFEST)
altered = digest(b"another manifest")
manifests[altered] = (b"{}", MANIFEST)
(root / "corrupt-manifest").write_text(altered)


class Base(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def reply(self, status, data=b"", **headers):
        self.send_response(status)
        for name, value in headers.items():
            self.send_header(name.replace("_", "-"), value)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        if self.command != "HEAD":
            self.wfile.write(data)


class Storage(Base):
    def do_GET(self):
        if self.headers.get("Authorization"):
            self.reply(400)
            return
        self.reply(200, blobs[self.path[1:]])


class Source(Base):
    def do_GET(self):
        if self.path.startswith("/token?"):
            if (root / "refuse-token").exists():
                self.reply(403)
                return
            self.reply(200, b'{"token":"pull-token"}')
            return
        if self.headers.get("Authorization") != "Bearer pull-token":
            self.reply(401)
            return
        kind, key = self.path.removeprefix("/v2/team/app/").split("/")
        if kind == "manifests" and key in manifests:
            data, media_type = manifests[key]
            self.reply(200, data, Content_Type=media_type)
        elif kind == "blobs" and key in blobs:
            # localhost, not 127.0.0.1: another host, as GHCR redirects to.
            self.reply(307, Location=f"http://localhost:{storage.server_port}/{key}")
        else:
            self.reply(404)


class Target(Base):
    def path_for(self, kind, key):
        return root / "target" / kind / key

    def do_GET(self):
        kind, key = self.path.removeprefix("/v2/copy/app/").split("/")
        path = self.path_for(kind, key)
        if not path.exists():
            self.reply(404)
            return
        data = path.read_bytes()
        if (root / "rewrite").exists() and kind == "manifests":
            data += b" "
        self.reply(200, data)

    do_HEAD = do_GET

    def do_POST(self):
        if (root / "refuse-start").exists():
            self.reply(403)
            return
        self.reply(202, Location="/v2/copy/app/upload?state=1")

    def do_PUT(self):
        data = self.rfile.read(int(self.headers["Content-Length"]))
        url = urllib.parse.urlsplit(self.path)
        if url.path.endswith("/upload"):
            query = urllib.parse.parse_qs(url.query)
            kind, key = "blobs", query["digest"][0]
            valid = query["state"] == ["1"]
        else:
            kind, key = url.path.removeprefix("/v2/copy/app/").split("/")
            content = json.loads(data)
            children = content.get("manifests")
            child_kind = "manifests" if children else "blobs"
            children = children or [content["config"], *content["layers"]]
            valid = all(self.path_for(child_kind, c["digest"]).exists() for c in children)
        refused = (root / f"refuse-{kind}").exists()
        if refused or not valid or digest(data) != key:
            self.reply(400)
            return
        self.path_for(kind, key).write_bytes(data)
        with (root / "puts").open("a") as log:
            log.write(f"{kind} {key} {self.headers.get('Content-Type')}\n")
        self.reply(201)


storage, source, target = (
    ThreadingHTTPServer(("127.0.0.1", 0), handler) for handler in (Storage, Source, Target)
)
for server in (storage, source):
    threading.Thread(target=server.serve_forever, daemon=True).start()
(root / "ports.tmp").write_text(f"{source.server_port} {target.server_port}\n")
(root / "ports.tmp").rename(root / "ports")
target.serve_forever()
PY

python3 "$work/registry.py" "$work" &
server_pid=$!
for ((i = 0; i < 100; i++)); do
  [[ -f "$work/ports" ]] && break
  sleep 0.1
done
[[ -f "$work/ports" ]] || {
  echo "copy-registry-image_test: fake registry did not start" >&2
  exit 1
}
read -r source_port target_port <"$work/ports"
source_repo="http://127.0.0.1:${source_port}/team/app"
target_repo="http://127.0.0.1:${target_port}/copy/app"

reset_target() {
  rm -rf "$work/target" "$work/rewrite" "$work"/refuse-*
  mkdir -p "$work/target/blobs" "$work/target/manifests"
  : >"$work/puts"
}

copy() {
  env -u http_proxy -u HTTP_PROXY -u all_proxy -u ALL_PROXY \
    "$script" "$source_repo" "$target_repo" "$1" >"$work/output" 2>&1
}

expect_copy() {
  local name=$1 digest=$2 want_blobs=$3 want_manifests=$4 media_type=$5 got_blobs got_manifests
  if ! copy "$digest"; then
    fail "$name: copy failed: $(cat "$work/output")"
    return
  fi
  got_blobs=$(grep -c '^blobs ' "$work/puts" || true)
  got_manifests=$(grep -c '^manifests ' "$work/puts" || true)
  if [[ "sha256:$(sha256sum <"$work/target/manifests/$digest" | cut -d ' ' -f 1)" != "$digest" ]]; then
    fail "$name: the target manifest is not the source manifest"
  elif [[ $got_blobs != "$want_blobs" || $got_manifests != "$want_manifests" ]]; then
    fail "$name: sent $got_blobs blobs and $got_manifests manifests, want $want_blobs and $want_manifests"
  elif ! grep -Fxq "manifests $digest $media_type" "$work/puts"; then
    fail "$name: manifest media type was not kept: $(cat "$work/puts")"
  else
    pass "$name"
  fi
}

expect_failure() {
  local name=$1 digest=$2 needle=$3
  if copy "$digest"; then
    fail "$name: copy unexpectedly succeeded"
  elif ! grep -Fq -- "$needle" "$work/output"; then
    fail "$name: output did not name '$needle': $(cat "$work/output")"
  else
    pass "$name"
  fi
}

docker_manifest='application/vnd.docker.distribution.manifest.v2+json'
oci_index='application/vnd.oci.image.index.v1+json'

reset_target
expect_copy "a manifest is copied byte for byte" "$(<"$work/image")" 3 1 "$docker_manifest"
: >"$work/puts"
expect_copy "blobs already in the target are not sent again" "$(<"$work/image")" 0 1 "$docker_manifest"
reset_target
expect_copy "an index is copied with its manifests" "$(<"$work/index")" 4 3 "$oci_index"

for case in missing-blob corrupt-blob corrupt-manifest; do
  reset_target
  case "$case" in
    missing-blob) needle="HTTP 404 for blob" ;;
    corrupt-blob) needle="downloaded blob has digest" ;;
    corrupt-manifest) needle="downloaded manifest has digest" ;;
  esac
  expect_failure "$case fails" "$(<"$work/$case")" "$needle"
  if [[ -n "$(ls "$work/target/manifests")" ]]; then
    fail "$case: a manifest was sent to the target"
  fi
done

reset_target
expect_failure "a missing manifest fails" "sha256:$(printf '0%.0s' {1..64})" "HTTP 404 for manifest"
expect_failure "a malformed digest fails" "sha256:abc" "digest must be"
reset_target
touch "$work/rewrite"
expect_failure "a target that rewrites the manifest fails" "$(<"$work/image")" "digest changed while copying"

for case in token start blobs manifests; do
  reset_target
  touch "$work/refuse-$case"
  case "$case" in
    token) needle="source token request failed with HTTP 403" ;;
    start) needle="HTTP 403 starting the upload" ;;
    blobs) needle="HTTP 400 uploading blob" ;;
    manifests) needle="HTTP 400 uploading manifest" ;;
  esac
  expect_failure "a refused $case request fails" "$(<"$work/image")" "$needle"
done

if ((failures > 0)); then
  echo "copy-registry-image_test: $failures failure(s)" >&2
  exit 1
fi
echo "copy-registry-image_test: ok"
