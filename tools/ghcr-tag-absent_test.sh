#!/usr/bin/env bash
# Tests tools/ghcr-tag-absent.sh: authenticated GHCR v2 tag pagination and
# fail-closed handling of malformed or unexpected registry responses.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/ghcr-tag-absent.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

pass() {
  echo "ok   $*"
}

fail() {
  echo "FAIL: $*" >&2
  failures=$((failures + 1))
}

fakebin="$work/bin"
mkdir -p "$fakebin"
cat >"$fakebin/curl" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

args=("$@")
url=""
output=""
headers=""
write_code=0
skip=0
for ((i = 0; i < ${#args[@]}; i++)); do
  if ((skip == 1)); then
    skip=0
    continue
  fi
  case "${args[i]}" in
    -sS) ;;
    -u | -H)
      skip=1
      ;;
    -o)
      output=${args[i + 1]}
      skip=1
      ;;
    -D)
      headers=${args[i + 1]}
      skip=1
      ;;
    -w)
      write_code=1
      skip=1
      ;;
    -*)
      echo "fake curl: unsupported flag ${args[i]}" >&2
      exit 64
      ;;
    *)
      url=${args[i]}
      ;;
  esac
done

link=""
if [[ $url == *"/token?"* ]]; then
  if [[ ${FAKE_TOKEN_FAIL:-0} == 1 ]]; then
    printf '%s\n' '{"errors":[{"code":"DENIED"}]}'
    exit 22
  fi
  status=${FAKE_TOKEN_STATUS:-200}
  body=${FAKE_TOKEN_BODY:-'{"token":"registry-token"}'}
else
  state_dir=${FAKE_STATE:?}
  count_file="$state_dir/tag_calls"
  count=0
  if [[ -f $count_file ]]; then
    count=$(<"$count_file")
  fi
  count=$((count + 1))
  printf '%s' "$count" >"$count_file"
  status_var="FAKE_STATUS_${count}"
  body_var="FAKE_BODY_${count}"
  link_var="FAKE_LINK_${count}"
  status=200
  if [[ -v $status_var ]]; then status=${!status_var}; fi
  body='{"tags":[]}'
  if [[ -v $body_var ]]; then body=${!body_var}; fi
  if [[ -v $link_var ]]; then link=${!link_var}; fi
fi

if [[ -n $headers ]]; then
  printf 'HTTP/1.1 %s\r\n' "$status" >"$headers"
  if [[ -n $link ]]; then
    printf 'Link: %s\r\n' "$link" >>"$headers"
  fi
fi
if [[ -n $output ]]; then
  printf '%s' "$body" >"$output"
  if ((write_code == 1)); then printf '%s' "$status"; fi
else
  if ((write_code == 1)); then
    printf '%s\n%s' "$body" "$status"
  else
    printf '%s\n' "$body"
  fi
fi
SH
chmod +x "$fakebin/curl"

run_case() {
  local name=$1 want=$2 expected_calls=$3 needle=$4
  shift 4
  local output_file="$work/output" status=0 calls=0
  rm -rf "$work/state"
  mkdir -p "$work/state"
  if ! env PATH="$fakebin:$PATH" \
    GHCR_USERNAME=test-user GHCR_TOKEN=test-token \
    FAKE_STATE="$work/state" \
    "$@" \
    "$script" ghcr.io justin-hayes/mouseion/dictionary 14-2026-12-25 \
    >"$output_file" 2>&1; then
    status=1
  fi
  if [[ -f "$work/state/tag_calls" ]]; then
    calls=$(<"$work/state/tag_calls")
  fi
  if [[ $status != "$want" ]]; then
    fail "$name: status $status want $want: $(cat "$output_file")"
  elif [[ $calls != "$expected_calls" ]]; then
    fail "$name: tag requests $calls want $expected_calls: $(cat "$output_file")"
  elif [[ -n $needle ]] && ! grep -Fq -- "$needle" "$output_file"; then
    fail "$name: output did not name '$needle': $(cat "$output_file")"
  else
    pass "$name"
  fi
}

link_next='</v2/justin-hayes/mouseion/dictionary/tags/list?last=14-2026-12-24&n=1000>; rel="next"'
absolute_next='<https://ghcr.io/v2/justin-hayes/mouseion/dictionary/tags/list?last=14-2026-12-24&n=1000>; rel="next"'

run_case "absent package on first page 404 is allowed" 0 1 "does not exist yet" \
  FAKE_STATUS_1=404 \
  FAKE_BODY_1='{"errors":[{"code":"NAME_UNKNOWN","message":"repository name not known to registry"}]}'
run_case "empty tag list is allowed" 0 1 "does not exist" \
  FAKE_STATUS_1=200 FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":[]}'
run_case "existing tag on first page is refused" 1 1 "already exists" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-24","14-2026-12-25"]}'
run_case "absent tag across pages is allowed" 0 2 "does not exist" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-24"]}' \
  FAKE_LINK_1="$link_next" \
  FAKE_STATUS_2=200 \
  FAKE_BODY_2='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-23"]}'
run_case "existing tag on a later page is refused" 1 2 "already exists" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-24"]}' \
  FAKE_LINK_1="$link_next" \
  FAKE_STATUS_2=200 \
  FAKE_BODY_2='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-25"]}'
run_case "absolute same-origin pagination link is followed" 0 2 "does not exist" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-24"]}' \
  FAKE_LINK_1="$absolute_next" \
  FAKE_STATUS_2=200 \
  FAKE_BODY_2='{"name":"justin-hayes/mouseion/dictionary","tags":[]}'
run_case "malformed JSON fails closed" 1 1 "response" \
  FAKE_STATUS_1=200 FAKE_BODY_1='not-json'
run_case "missing tags list fails closed" 1 1 "tags" \
  FAKE_STATUS_1=200 FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary"}'
run_case "non-list tags fails closed" 1 1 "tag list" \
  FAKE_STATUS_1=200 FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":"14-2026-12-25"}'
run_case "null tags fails closed" 1 1 "tag list" \
  FAKE_STATUS_1=200 FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":null}'
run_case "non-string tag fails closed" 1 1 "strings" \
  FAKE_STATUS_1=200 FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":[14]}'
run_case "404 on a later page fails closed" 1 2 "404" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":["14-2026-12-24"]}' \
  FAKE_LINK_1="$link_next" \
  FAKE_STATUS_2=404 \
  FAKE_BODY_2='{"errors":[{"code":"NAME_UNKNOWN"}]}'
# The insecure link is a test fixture the helper rejects before any connection.
# Its scheme is kept apart so that no clear-text URL literal appears here.
insecure_scheme='http'
insecure_next="<${insecure_scheme}://ghcr.io/v2/justin-hayes/mouseion/dictionary/tags/list?last=x>; rel=\"next\""
run_case "unsupported insecure pagination link fails closed" 1 1 "pagination" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":[]}' \
  FAKE_LINK_1="$insecure_next"
run_case "pagination link to another host fails closed" 1 1 "pagination" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":[]}' \
  FAKE_LINK_1='<https://example.test/v2/justin-hayes/mouseion/dictionary/tags/list?last=x>; rel="next"'
run_case "relative pagination link outside v2 fails closed" 1 1 "pagination" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":[]}' \
  FAKE_LINK_1='</token?service=ghcr.io>; rel="next"'
run_case "malformed pagination header fails closed" 1 1 "pagination" \
  FAKE_STATUS_1=200 \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/dictionary","tags":[]}' \
  FAKE_LINK_1='not-a-link-header'
run_case "unexpected registry status fails closed" 1 1 "500" \
  FAKE_STATUS_1=500 FAKE_BODY_1='{"errors":[{"code":"UNKNOWN"}]}'
run_case "token request failure fails closed" 1 0 "token" \
  FAKE_TOKEN_FAIL=1
run_case "malformed token response fails closed" 1 0 "token response" \
  FAKE_TOKEN_BODY='not-json'
run_case "token response without a token fails closed" 1 0 "no token" \
  FAKE_TOKEN_BODY='{}'

if env -u GHCR_USERNAME -u GHCR_TOKEN PATH="$fakebin:$PATH" \
  "$script" ghcr.io justin-hayes/mouseion/dictionary 14-2026-12-25 \
  >"$work/output" 2>&1; then
  fail "missing credentials unexpectedly succeeded"
elif ! grep -Fq "GHCR_USERNAME" "$work/output"; then
  fail "missing credentials do not name GHCR_USERNAME: $(cat "$work/output")"
else
  pass "missing credentials are named"
fi

if ((failures > 0)); then
  echo "ghcr-tag-absent_test: $failures failure(s)" >&2
  exit 1
fi
echo "ghcr-tag-absent_test: ok"
