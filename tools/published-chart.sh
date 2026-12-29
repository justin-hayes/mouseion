#!/usr/bin/env bash
# Prints the chart version currently published for the cluster.
#
# Usage:
#   tools/published-chart.sh
#
# Queries the chart registry anonymously (registry token endpoint and the v2
# tag list, following Link pagination) and prints the chosen version to stdout:
# the highest 0.0.0-main.<run>.<attempt> compared numerically by run then
# attempt when any exists; otherwise the highest release SemVer without a
# prerelease part compared numerically by major, minor and patch. Malformed
# tags are ignored. A registry error, malformed response, or a registry with
# neither kind of tag fails non-zero and prints nothing to stdout.
#
# Environment:
#   PUBLISHED_CHART_REPOSITORY  registry repository to query as
#                               REGISTRY/OWNER/NAME or
#                               SCHEME://REGISTRY/OWNER/NAME (the scheme
#                               defaults to https); defaults to
#                               ghcr.io/justin-hayes/mouseion/chart.
set -euo pipefail

if (($# != 0)); then
  echo "published-chart: takes no arguments" >&2
  exit 2
fi

for tool in curl python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    printf 'published-chart: %s is required\n' "$tool" >&2
    exit 1
  fi
done

repo_spec="${PUBLISHED_CHART_REPOSITORY:-ghcr.io/justin-hayes/mouseion/chart}"
scheme=https
if [[ $repo_spec == *://* ]]; then
  scheme="${repo_spec%%://*}"
  rest="${repo_spec#*://}"
else
  rest="$repo_spec"
fi
case "$scheme" in
  http | https) ;;
  *)
    printf 'published-chart: unsupported repository scheme %s\n' "$scheme" >&2
    exit 1
    ;;
esac
registry="${rest%%/*}"
repository="${rest#*/}"
if [[ -z $registry || $rest == "$registry" || -z $repository || $repository != */* ]]; then
  printf 'published-chart: PUBLISHED_CHART_REPOSITORY must be REGISTRY/OWNER/NAME, got %s\n' "$repo_spec" >&2
  exit 1
fi
base_url="${scheme}://${registry}"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

token_file="$work/token.json"
if ! token_status=$(curl -sS \
  -o "$token_file" \
  -w '%{http_code}' \
  "${base_url}/token?service=${registry}&scope=repository:${repository}:pull"); then
  printf 'published-chart: registry token request failed for %s\n' "$repository" >&2
  exit 1
fi
if [[ $token_status != 200 ]]; then
  printf 'published-chart: registry token request for %s failed with HTTP %s\n' "$repository" "$token_status" >&2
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
    sys.exit(f"published-chart: cannot parse registry token response: {error}")
if not isinstance(data, dict):
    sys.exit("published-chart: registry token response is not an object")
token = data.get("token") or data.get("access_token")
if not isinstance(token, str) or not token:
    sys.exit("published-chart: registry token response has no token")
print(token)
PY
); then
  exit 1
fi

tags_file="$work/tags.txt"
: > "$tags_file"
url="${base_url}/v2/${repository}/tags/list?n=1000"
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
    printf 'published-chart: registry tag query failed for %s\n' "$repository" >&2
    exit 1
  fi
  if [[ $status != 200 ]]; then
    printf 'published-chart: registry tag query for %s failed with HTTP %s\n' "$repository" "$status" >&2
    if [[ -f "$body" ]]; then
      cat "$body" >&2 || true
    fi
    exit 1
  fi
  if ! result=$(python3 - "$body" "$headers" "$scheme" "$registry" "$tags_file" <<'PY'
import json
import sys
import urllib.parse

body_path, headers_path, scheme, registry, tags_path = sys.argv[1:6]


def fail(message):
    sys.exit(f"published-chart: {message}")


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

with open(tags_path, "a", encoding="utf-8") as output:
    for tag in tags:
        if "\n" in tag or "\r" in tag:
            continue
        output.write(f"{tag}\n")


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
    print("next:")
    raise SystemExit(0)

if any(char.isspace() or ord(char) < 0x20 or ord(char) == 0x7F for char in next_link):
    fail(f"unsupported registry pagination link {next_link!r}")
parts = urllib.parse.urlsplit(next_link)
if next_link.startswith("/") and not next_link.startswith("//"):
    if parts.scheme or parts.netloc or not parts.path.startswith("/v2/"):
        fail(f"unsupported registry pagination link {next_link}")
    resolved = f"{scheme}://{registry}{next_link}"
else:
    if (
        parts.scheme != scheme
        or parts.netloc != registry
        or not parts.path.startswith("/v2/")
    ):
        fail(f"unsupported registry pagination link {next_link}")
    resolved = next_link
print(f"next:{resolved}")
PY
  ); then
    exit 1
  fi
  case "$result" in
    next:*)
      next_url=${result#next:}
      if [[ -z $next_url ]]; then
        break
      fi
      url=$next_url
      page=$((page + 1))
      ;;
    *)
      printf 'published-chart: unexpected result while listing tags for %s\n' "$repository" >&2
      exit 1
      ;;
  esac
done

if ! version=$(python3 - "$tags_file" <<'PY'
import re
import sys

try:
    with open(sys.argv[1], encoding="utf-8") as source:
        tags = [line.rstrip("\n") for line in source]
except OSError as error:
    sys.exit(f"published-chart: cannot read collected tags: {error}")

main_pattern = re.compile(r"^0\.0\.0-main\.([0-9]+)\.([0-9]+)$")
release_pattern = re.compile(r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$")

main_builds = []
releases = []
for tag in tags:
    main_match = main_pattern.fullmatch(tag)
    if main_match:
        main_builds.append((int(main_match.group(1)), int(main_match.group(2)), tag))
        continue
    release_match = release_pattern.fullmatch(tag)
    if release_match:
        releases.append(
            (
                int(release_match.group(1)),
                int(release_match.group(2)),
                int(release_match.group(3)),
                tag,
            )
        )

if main_builds:
    print(max(main_builds)[2])
elif releases:
    print(max(releases)[3])
else:
    sys.exit("published-chart: no published chart version found")
PY
); then
  exit 1
fi
printf '%s\n' "$version"
