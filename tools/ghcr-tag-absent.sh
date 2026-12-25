#!/usr/bin/env bash
# Refuse an existing registry tag before building or pushing an image.
#
# Usage:
#   tools/ghcr-tag-absent.sh REGISTRY REPOSITORY TAG
#
# Requires GHCR_USERNAME and GHCR_TOKEN. Queries the registry v2 tag list with
# pagination and exits non-zero when TAG exists or the response is malformed or
# unexpected. A 404 on the first page means the package does not exist yet and
# TAG is absent; a 404 on any later page fails closed.
set -euo pipefail

usage() {
  cat <<'EOF' >&2
Usage:
  tools/ghcr-tag-absent.sh REGISTRY REPOSITORY TAG
EOF
}

if (($# != 3)); then
  usage
  exit 2
fi

registry=$1
repository=$2
tag=$3
: "${GHCR_USERNAME:?GHCR_USERNAME is required}"
: "${GHCR_TOKEN:?GHCR_TOKEN is required}"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

token_file="$work/token.json"
if ! token_status=$(curl -sS \
  -u "${GHCR_USERNAME}:${GHCR_TOKEN}" \
  -o "$token_file" \
  -w '%{http_code}' \
  "https://${registry}/token?service=${registry}&scope=repository:${repository}:pull"); then
  echo "ghcr-tag-absent: registry token request failed for ${registry}/${repository}" >&2
  exit 1
fi
if [[ "$token_status" != 200 ]]; then
  echo "ghcr-tag-absent: registry token request for ${registry}/${repository} failed with HTTP ${token_status}" >&2
  if [[ -f "$token_file" ]]; then
    cat "$token_file" >&2 || true
  fi
  exit 1
fi
if ! token=$(python3 - "$token_file" <<'PY'
import json
import sys

try:
    with open(sys.argv[1], encoding="utf-8") as source:
        data = json.load(source)
except (OSError, json.JSONDecodeError) as error:
    sys.exit(f"ghcr-tag-absent: cannot parse registry token response: {error}")
if not isinstance(data, dict):
    sys.exit("ghcr-tag-absent: registry token response is not an object")
token = data.get("token") or data.get("access_token")
if not isinstance(token, str) or not token:
    sys.exit("ghcr-tag-absent: registry token response has no token")
print(token)
PY
); then
  exit 1
fi

url="https://${registry}/v2/${repository}/tags/list?n=1000"
page=0
while :; do
  headers="$work/headers-${page}"
  body="$work/tags-${page}.json"
  if ! status=$(curl -sS \
    -D "$headers" \
    -o "$body" \
    -w '%{http_code}' \
    -H "Authorization: Bearer ${token}" \
    -H 'Accept: application/json' \
    "$url"); then
    echo "ghcr-tag-absent: registry tag query failed for ${registry}/${repository}" >&2
    exit 1
  fi
  case "$status" in
    200)
      if ! result=$(python3 - "$body" "$tag" "$headers" "$registry" <<'PY'
import json
import sys
import urllib.parse

body_path, tag, headers_path, registry = sys.argv[1:5]


def fail(message):
    sys.exit(f"ghcr-tag-absent: {message}")


try:
    with open(body_path, encoding="utf-8") as source:
        data = json.load(source)
except (OSError, json.JSONDecodeError) as error:
    fail(f"cannot parse registry tag response: {error}")

if not isinstance(data, dict):
    fail("registry tag response is not an object")
if "tags" not in data:
    fail("registry tag response has no tags list")
tags = data["tags"]
if not isinstance(tags, list):
    fail("registry tag response has no tag list")
if not all(isinstance(item, str) for item in tags):
    fail("registry tag response tags is not a list of strings")
if tag in tags:
    print("present")
    raise SystemExit(0)


def parse_next_link(value):
    links = []
    index = 0
    length = len(value)
    while index < length:
        while index < length and value[index] in " \t,":
            index += 1
        if index >= length:
            break
        if value[index] != "<":
            fail("malformed registry pagination link header")
        end = value.find(">", index + 1)
        if end == -1:
            fail("malformed registry pagination link header")
        url = value[index + 1 : end].strip()
        if not url:
            fail("malformed registry pagination link header")
        index = end + 1
        params = []
        while index < length and value[index] != ",":
            if value[index] == ";":
                index += 1
                start = index
                in_quotes = False
                while index < length and (in_quotes or value[index] not in ";,"):
                    char = value[index]
                    if char == '"':
                        if in_quotes and index + 1 < length and value[index + 1] == '"':
                            index += 1
                        else:
                            in_quotes = not in_quotes
                    elif char == "\\" and in_quotes and index + 1 < length:
                        index += 1
                    index += 1
                if in_quotes:
                    fail("malformed registry pagination link header")
                params.append(value[start:index].strip())
            elif value[index] in " \t":
                index += 1
            else:
                fail("malformed registry pagination link header")
        for param in params:
            if "=" not in param:
                fail("malformed registry pagination link header")
            name, raw_value = param.split("=", 1)
            name = name.strip().lower()
            raw_value = raw_value.strip()
            if len(raw_value) >= 2 and raw_value[0] == raw_value[-1] == '"':
                raw_value = raw_value[1:-1]
            if name == "rel" and "next" in raw_value.split():
                links.append(url)
        if index < length and value[index] == ",":
            index += 1
    if len(links) > 1:
        fail("registry Link header has multiple next links")
    return links[0] if links else None


next_link = None
try:
    with open(headers_path, encoding="utf-8", errors="replace") as headers:
        for line in headers:
            raw = line.rstrip("\r\n")
            if not raw.lower().startswith("link:"):
                continue
            candidate = parse_next_link(raw.split(":", 1)[1].strip())
            if candidate:
                if next_link is not None:
                    fail("registry sent multiple next links")
                next_link = candidate
except OSError as error:
    fail(f"cannot read registry headers: {error}")

if next_link is None:
    print("absent:")
    raise SystemExit(0)

if any(char.isspace() or ord(char) < 0x20 or ord(char) == 0x7F for char in next_link):
    fail(f"unsupported registry pagination link {next_link!r}")
parts = urllib.parse.urlsplit(next_link)
if next_link.startswith("/") and not next_link.startswith("//"):
    if parts.scheme or parts.netloc or not parts.path.startswith("/v2/"):
        fail(f"unsupported registry pagination link {next_link}")
    resolved = f"https://{registry}{next_link}"
else:
    if (
        parts.scheme != "https"
        or parts.netloc != registry
        or not parts.path.startswith("/v2/")
    ):
        fail(f"unsupported registry pagination link {next_link}")
    resolved = next_link
print(f"absent:{resolved}")
PY
      ); then
        exit 1
      fi
      case "$result" in
        present)
          echo "ghcr-tag-absent: tag ${tag} already exists in ${registry}/${repository}; refusing to overwrite" >&2
          exit 1
          ;;
        absent:*)
          next_url=${result#absent:}
          if [[ -z "$next_url" ]]; then
            echo "ghcr-tag-absent: tag ${tag} does not exist in ${registry}/${repository}"
            exit 0
          fi
          url=$next_url
          page=$((page + 1))
          ;;
        *)
          echo "ghcr-tag-absent: unexpected result while checking ${registry}/${repository}" >&2
          exit 1
          ;;
      esac
      ;;
    404)
      if ((page == 0)); then
        echo "ghcr-tag-absent: package ${registry}/${repository} does not exist yet; tag ${tag} is absent"
        exit 0
      fi
      echo "ghcr-tag-absent: registry returned HTTP 404 on tag page ${page} for ${registry}/${repository}; refusing to treat it as absence" >&2
      exit 1
      ;;
    *)
      echo "ghcr-tag-absent: unexpected registry status ${status} querying tags for ${registry}/${repository}" >&2
      if [[ -f "$body" ]]; then
        cat "$body" >&2 || true
      fi
      exit 1
      ;;
  esac
done
