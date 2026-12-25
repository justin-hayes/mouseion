#!/usr/bin/env bash
# Build-time helpers for the dictionary index image.
#
# Usage:
#   tools/dictionary-image.sh tag INDEX_FILE
#   tools/dictionary-image.sh require-absent REGISTRY REPOSITORY TAG
#
# `tag` prints `<index format>-<dump date>` from the built index's metadata.
# `require-absent` delegates to tools/ghcr-tag-absent.sh (with GHCR_USERNAME
# and GHCR_TOKEN) and exits non-zero when TAG already exists or the registry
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
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    exec "$script_dir/ghcr-tag-absent.sh" "$registry" "$repository" "$tag"
    ;;
  *)
    usage
    exit 2
    ;;
esac
