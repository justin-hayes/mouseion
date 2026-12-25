#!/usr/bin/env bash
# Tests tools/dictionary-image.sh: the image tag derived from index metadata
# and the pre-publish refusal when a GHCR tag already exists.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/dictionary-image.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

pass() {
  echo "ok   $*"
}

write_index() {
  local path=$1 format=$2 dump_date=$3
  python3 - "$path" "$format" "$dump_date" <<'PY'
import sqlite3
import sys

connection = sqlite3.connect(sys.argv[1])
connection.execute("CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL)")
connection.executemany(
    "INSERT INTO metadata VALUES (?, ?)",
    [("index_format", sys.argv[2]), ("dump_date", sys.argv[3])],
)
connection.commit()
connection.close()
PY
}

expect_tag() {
  local name=$1 path=$2 want=$3 got stderr_file=$work/stderr
  if got=$("$script" tag "$path" 2>"$stderr_file") && [[ $got == "$want" ]]; then
    pass "$name"
  else
    fail "$name: got '$got' want '$want': $(cat "$stderr_file")"
  fi
}

expect_tag_failure() {
  local name=$1 path=$2 needle=$3 stderr_file=$work/stderr
  if "$script" tag "$path" >/dev/null 2>"$stderr_file"; then
    fail "$name: unexpectedly succeeded"
  elif ! grep -Fq -- "$needle" "$stderr_file"; then
    fail "$name: stderr did not name '$needle': $(cat "$stderr_file")"
  else
    pass "$name"
  fi
}

echo "== tag from index metadata"
good_index=$work/good.sqlite
write_index "$good_index" 14 2026-12-25
expect_tag "tag is <index format>-<dump date>" "$good_index" "14-2026-12-25"

bad_date=$work/bad-date.sqlite
write_index "$bad_date" 14 "2026/12/25"
expect_tag_failure "rejects a malformed dump date" "$bad_date" "dump_date"

bad_format=$work/bad-format.sqlite
write_index "$bad_format" "fourteen" 2026-12-25
expect_tag_failure "rejects a non-numeric index format" "$bad_format" "index_format"

expect_tag_failure "rejects a missing index" "$work/absent.sqlite" "absent.sqlite"

echo "== refuse an existing GHCR tag"
fakebin=$work/bin
mkdir -p "$fakebin"
cat >"$fakebin/curl" <<'SH'
#!/usr/bin/env bash
set -euo pipefail
args=("$@")
url=${args[${#args[@]}-1]}
output=""
headers=""
print_code=0
status=200
body=""
link=""
for ((i = 0; i < ${#args[@]}; i++)); do
  case "${args[i]}" in
    -o) output=${args[i + 1]} ;;
    -D) headers=${args[i + 1]} ;;
    -w) print_code=1 ;;
  esac
done
if [[ $url == *"/token?"* ]]; then
  if [[ ${FAKE_TOKEN_FAIL:-0} == 1 ]]; then
    echo '{"errors":[{"code":"DENIED"}]}'
    exit 22
  fi
  body='{"token":"registry-token"}'
elif [[ $url == *"/tags/list"* ]]; then
  body=${FAKE_TAGS_BODY:-}
  if [[ -z $body ]]; then body='{"tags":[]}'; fi
  status=${FAKE_TAGS_STATUS:-200}
  if [[ ${FAKE_TAGS_LINK:-} != "" && $url != *"last="* ]]; then
    link=${FAKE_TAGS_LINK}
  fi
  if [[ ${FAKE_TAGS_PAGE2_BODY:-} != "" && $url == *"last="* ]]; then
    body=${FAKE_TAGS_PAGE2_BODY}
  fi
else
  echo "unexpected curl invocation: $*" >&2
  exit 64
fi
if [[ -n $headers ]]; then
  printf 'HTTP/1.1 %s OK\r\n' "$status" >"$headers"
  if [[ -n $link ]]; then printf 'Link: %s\r\n' "$link" >>"$headers"; fi
fi
if [[ -n $output ]]; then
  printf '%s' "$body" >"$output"
  if [[ $print_code == 1 ]]; then printf '%s' "$status"; fi
else
  if [[ $print_code == 1 ]]; then printf '%s\n%s' "$body" "$status"; else printf '%s\n' "$body"; fi
fi
SH
chmod +x "$fakebin/curl"

expect_registry_case() {
  local name=$1 want=$2 needle=$3 status_code=$4 body=$5 token_fail=${6:-0}
  local stderr_file=$work/stderr status=0
  if ! env PATH="$fakebin:$PATH" \
    GHCR_USERNAME=test-user GHCR_TOKEN=test-token \
    FAKE_TAGS_STATUS="$status_code" FAKE_TAGS_BODY="$body" FAKE_TOKEN_FAIL="$token_fail" \
    "$script" require-absent ghcr.io justin-hayes/mouseion/dictionary 14-2026-12-25 \
    >/dev/null 2>"$stderr_file"; then
    status=1
  fi
  if [[ $status != "$want" ]]; then
    fail "$name: status $status want $want: $(cat "$stderr_file")"
  elif [[ -n $needle ]] && ! grep -Fq -- "$needle" "$stderr_file"; then
    fail "$name: stderr did not name '$needle': $(cat "$stderr_file")"
  else
    pass "$name"
  fi
}

expect_registry_case "absent tag is allowed" 0 "" 200 \
  '{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-24"]}'
expect_registry_case "absent package is allowed" 0 "" 404 \
  '{"errors":[{"code":"NAME_UNKNOWN","message":"repository name not known to registry"}]}'
expect_registry_case "existing tag is refused" 1 "already exists" 200 \
  '{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-25","14-2026-12-24"]}'
expect_registry_case "an empty tag list is allowed" 0 "" 200 \
  '{"name":"justin-hayes/mouseion/dictionary","tags":[]}'
expect_registry_case "null tags fails closed" 1 "tag list" 200 \
  '{"name":"justin-hayes/mouseion/dictionary","tags":null}'
expect_registry_case "missing tags fails closed" 1 "no tags list" 200 \
  '{"name":"justin-hayes/mouseion/dictionary"}'
expect_registry_case "unexpected registry status fails" 1 "500" 500 \
  '{"errors":[{"code":"UNKNOWN"}]}'
expect_registry_case "malformed registry response fails" 1 "response" 200 \
  'not-json'
expect_registry_case "registry token failure fails" 1 "token" 200 \
  '{"tags":[]}' 1

expect_paginated_case() {
  local name=$1 want=$2 needle=$3 page2=$4
  local stderr_file=$work/stderr status=0
  if ! env PATH="$fakebin:$PATH" \
    GHCR_USERNAME=test-user GHCR_TOKEN=test-token \
    FAKE_TAGS_STATUS=200 FAKE_TAGS_BODY='{"tags":["14-2026-12-24"]}' \
    FAKE_TAGS_LINK='</v2/justin-hayes/mouseion/dictionary/tags/list?last=14-2026-12-24&n=1000>; rel="next"' \
    FAKE_TAGS_PAGE2_BODY="$page2" \
    "$script" require-absent ghcr.io justin-hayes/mouseion/dictionary 14-2026-12-25 \
    >/dev/null 2>"$stderr_file"; then
    status=1
  fi
  if [[ $status != "$want" ]]; then
    fail "$name: status $status want $want: $(cat "$stderr_file")"
  elif [[ -n $needle ]] && ! grep -Fq -- "$needle" "$stderr_file"; then
    fail "$name: stderr did not name '$needle': $(cat "$stderr_file")"
  else
    pass "$name"
  fi
}

expect_paginated_case "existing tag on a later page is refused" 1 "already exists" \
  '{"tags":["14-2026-12-25"]}'
expect_paginated_case "absent tag across pages is allowed" 0 "" \
  '{"tags":["14-2026-12-23"]}'

stderr_file=$work/stderr
status=0
if ! env -u GHCR_USERNAME -u GHCR_TOKEN PATH="$fakebin:$PATH" \
  "$script" require-absent ghcr.io justin-hayes/mouseion/dictionary 14-2026-12-25 \
  >/dev/null 2>"$stderr_file"; then
  status=1
fi
if [[ $status != 1 ]] || ! grep -Fq "GHCR_USERNAME" "$stderr_file"; then
  fail "missing credentials are named: status $status: $(cat "$stderr_file")"
else
  pass "missing credentials are named"
fi

if ((failures > 0)); then
  echo "dictionary-image_test: $failures failure(s)" >&2
  exit 1
fi
echo "dictionary-image_test: ok"
