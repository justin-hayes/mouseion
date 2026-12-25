#!/usr/bin/env bash
# Build-time helpers for the dictionary index image.
#
# Usage:
#   tools/dictionary-image.sh tag INDEX_FILE
#   tools/dictionary-image.sh require-absent REGISTRY REPOSITORY TAG
#
# `tag` prints `<index format>-<dump date>` from the built index's metadata.
# `require-absent` queries the registry's v2 tag list with GHCR_USERNAME and
# GHCR_TOKEN and exits non-zero when TAG already exists or the registry
# response is unexpected, so a publish refuses before building or pushing.
set -euo pipefail

usage() {
  cat <<'EOF' >&2
Usage:
  tools/dictionary-image.sh tag INDEX_FILE
  tools/dictionary-image.sh require-absent REGISTRY REPOSITORY TAG
EOF
}

if (($# == 0)); then
  usage
  exit 2
fi

command=$1
shift
case "$command" in
  tag)
    (($# == 1)) || {
      usage
      exit 2
    }
    index=$1
    python3 - "$index" <<'PY'
import re
import sqlite3
import sys
from contextlib import closing
from pathlib import Path

path = Path(sys.argv[1])
if not path.is_file():
    sys.exit(f"dictionary-image: index not found: {path}")
try:
    with closing(
        sqlite3.connect(f"file:{path.resolve().as_posix()}?mode=ro", uri=True)
    ) as connection:
        metadata = {
            str(key): str(value)
            for key, value in connection.execute("SELECT key, value FROM metadata")
        }
except sqlite3.Error as error:
    sys.exit(f"dictionary-image: cannot read index metadata: {error}")
index_format = metadata.get("index_format", "").strip()
dump_date = metadata.get("dump_date", "").strip()
if not index_format.isdigit():
    sys.exit("dictionary-image: index metadata has no numeric index_format")
if not re.fullmatch(r"\d{4}-\d{2}-\d{2}", dump_date):
    sys.exit("dictionary-image: index metadata has no YYYY-MM-DD dump_date")
print(f"{index_format}-{dump_date}")
PY
    ;;
  require-absent)
    (($# == 3)) || {
      usage
      exit 2
    }
    registry=$1
    repository=$2
    tag=$3
    : "${GHCR_USERNAME:?GHCR_USERNAME is required}"
    : "${GHCR_TOKEN:?GHCR_TOKEN is required}"
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    if ! curl -fsS -o "$work/token.json" -u "$GHCR_USERNAME:$GHCR_TOKEN" \
      "https://$registry/token?service=$registry&scope=repository:$repository:pull"; then
      echo "dictionary-image: registry token request failed" >&2
      exit 1
    fi
    if ! token=$(python3 - "$work/token.json" <<'PY'
import json
import sys

try:
    with open(sys.argv[1], encoding="utf-8") as source:
        data = json.load(source)
except (OSError, json.JSONDecodeError) as error:
    sys.exit(f"dictionary-image: cannot parse registry token response: {error}")
token = data.get("token") or data.get("access_token") if isinstance(data, dict) else ""
if not token:
    sys.exit("dictionary-image: registry token response has no token")
print(token)
PY
    ); then
      exit 1
    fi
    url="https://$registry/v2/$repository/tags/list?n=1000"
    if ! code=$(curl -sS -D "$work/headers" -o "$work/tags.json" -w '%{http_code}' \
      -H "Authorization: Bearer $token" "$url"); then
      echo "dictionary-image: registry tag query failed" >&2
      exit 1
    fi
    while :; do
      case "$code" in
        200)
          if ! result=$(python3 - "$work/tags.json" "$tag" "$work/headers" <<'PY'
import json
import sys

try:
    with open(sys.argv[1], encoding="utf-8") as source:
        data = json.load(source)
except (OSError, json.JSONDecodeError) as error:
    sys.exit(f"dictionary-image: cannot parse registry tag response: {error}")
if not isinstance(data, dict):
    sys.exit("dictionary-image: registry tag response is not an object")
tags = data.get("tags")
if tags is None:
    tags = []
if not isinstance(tags, list):
    sys.exit("dictionary-image: registry tag response has no tag list")
if sys.argv[2] in tags:
    print("present")
    raise SystemExit(0)
next_url = ""
try:
    with open(sys.argv[3], encoding="utf-8", errors="replace") as headers:
        for line in headers:
            if not line.lower().startswith("link:"):
                continue
            for part in line.split(":", 1)[1].split(","):
                if "next" not in part:
                    continue
                start = part.find("<")
                end = part.find(">")
                if start != -1 and end > start:
                    next_url = part[start + 1 : end].strip()
                    break
except OSError as error:
    sys.exit(f"dictionary-image: cannot read registry headers: {error}")
print(f"absent:{next_url}")
PY
          ); then
            exit 1
          fi
          if [[ $result == present ]]; then
            echo "dictionary-image: tag $tag already exists in $registry/$repository; refusing to overwrite" >&2
            exit 1
          fi
          next=${result#absent:}
          if [[ -z $next ]]; then
            echo "dictionary-image: tag $tag does not exist in $registry/$repository"
            exit 0
          fi
          case "$next" in
            http://* | https://*) url=$next ;;
            /*) url="https://$registry$next" ;;
            *)
              echo "dictionary-image: unsupported registry pagination link $next" >&2
              exit 1
              ;;
          esac
          if ! code=$(curl -sS -D "$work/headers" -o "$work/tags.json" -w '%{http_code}' \
            -H "Authorization: Bearer $token" "$url"); then
            echo "dictionary-image: registry tag query failed" >&2
            exit 1
          fi
          ;;
        404)
          echo "dictionary-image: package $registry/$repository does not exist yet; tag $tag is absent"
          exit 0
          ;;
        *)
          echo "dictionary-image: unexpected registry status $code querying tags" >&2
          exit 1
          ;;
      esac
    done
    ;;
  *)
    usage
    exit 2
    ;;
esac
