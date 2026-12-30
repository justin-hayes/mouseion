#!/usr/bin/env bash
# Tests tools/published-chart.sh: anonymous GHCR v2 tag pagination and version
# selection, malformed tags ignored, registry errors failing non-zero and the
# repository environment override.
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/published-chart.sh"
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
    -H)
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

state_dir=${FAKE_STATE:?}
printf '%s\n' "$url" >> "$state_dir/urls"

link=""
if [[ $url == *"/token?"* ]]; then
  if [[ ${FAKE_TOKEN_FAIL:-0} == 1 ]]; then
    printf '%s\n' '{"errors":[{"code":"DENIED"}]}'
    exit 22
  fi
  status=${FAKE_TOKEN_STATUS:-200}
  body=${FAKE_TOKEN_BODY:-'{"token":"registry-token"}'}
else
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
  local name=$1 want=$2 expected_version=$3 expected_calls=$4 needle=$5
  shift 5
  local stdout_file="$work/stdout" stderr_file="$work/stderr" status=0 calls=0
  rm -rf "$work/state"
  mkdir -p "$work/state"
  if ! env -u GHCR_USERNAME -u GHCR_TOKEN PATH="$fakebin:$PATH" \
    FAKE_STATE="$work/state" \
    "$@" \
    "$script" >"$stdout_file" 2>"$stderr_file"; then
    status=1
  fi
  if [[ -f "$work/state/tag_calls" ]]; then
    calls=$(<"$work/state/tag_calls")
  fi
  if [[ $status != "$want" ]]; then
    fail "$name: status $status want $want: $(cat "$stderr_file")"
  elif [[ $calls != "$expected_calls" ]]; then
    fail "$name: tag requests $calls want $expected_calls: $(cat "$stderr_file")"
  elif [[ -n $expected_version ]]; then
    if [[ -s $stdout_file && "$(cat "$stdout_file")" != "$expected_version" ]]; then
      fail "$name: stdout was [$(cat "$stdout_file")], want [$expected_version]"
    elif [[ ! -s $stdout_file ]]; then
      fail "$name: expected stdout [$expected_version], got none"
    else
      pass "$name"
    fi
  elif [[ -s $stdout_file ]]; then
    fail "$name: failure printed stdout [$(cat "$stdout_file")]"
  elif [[ -n $needle ]] && ! grep -Fq -- "$needle" "$stderr_file"; then
    fail "$name: stderr did not name '$needle': $(cat "$stderr_file")"
  else
    pass "$name"
  fi
}

link_next='</v2/justin-hayes/mouseion/chart/tags/list?last=2.1.0&n=1000>; rel="next"'
absolute_next='<https://ghcr.io/v2/justin-hayes/mouseion/chart/tags/list?last=2.1.0&n=1000>; rel="next"'

run_case "run 10 sorts after run 9" 0 "0.0.0-main.10.1" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["0.0.0-main.9.1","0.0.0-main.10.1"]}'
run_case "attempt 2 sorts after attempt 1" 0 "0.0.0-main.5.2" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["0.0.0-main.5.1","0.0.0-main.5.2"]}'
run_case "main build wins over a release" 0 "0.0.0-main.1.1" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.1","0.0.0-main.1.1"]}'
run_case "release chosen when there is no main build" 0 "2.1.1" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.0","2.1.1","2.0.9"]}'
run_case "release versions compare numerically" 0 "2.10.0" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.9.9","2.10.0"]}'
run_case "malformed tags are ignored" 0 "2.1.0" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.0","latest","v9.9.9","2.1.0-rc.1","02.1.0","2.1.1+build","0.0.0-main.bad.1","0.0.0-main.1","2.1","3"]}'
run_case "malformed main builds are ignored" 0 "0.0.0-main.3.1" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["0.0.0-main.3.1","0.0.0-main.3","0.0.0-main.x.1","0.0.0-main.3.1.2"]}'
run_case "leading-zero main build tags are ignored" 0 "0.0.0-main.3.1" 1 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["0.0.0-main.3.1","0.0.0-main.011.1","0.0.0-main.9.01"]}'
run_case "only leading-zero main build tags fail" 1 "" 1 "no published chart version" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["0.0.0-main.011.1"]}'
run_case "second page is followed" 0 "0.0.0-main.5.1" 2 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.1","0.0.0-main.4.1"]}' \
  FAKE_LINK_1="$link_next" \
  FAKE_BODY_2='{"name":"justin-hayes/mouseion/chart","tags":["0.0.0-main.5.1"]}'
run_case "absolute same-origin pagination link is followed" 0 "2.1.2" 2 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.1"]}' \
  FAKE_LINK_1="$absolute_next" \
  FAKE_BODY_2='{"name":"justin-hayes/mouseion/chart","tags":["2.1.2"]}'
relative_next='<?n=1000&last=2.1.0>; rel="next"'
run_case "relative pagination link is followed" 0 "2.1.2" 2 "" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.1"]}' \
  FAKE_LINK_1="$relative_next" \
  FAKE_BODY_2='{"name":"justin-hayes/mouseion/chart","tags":["2.1.2"]}'
if grep -Fxq -- "https://ghcr.io/v2/justin-hayes/mouseion/chart/tags/list?n=1000&last=2.1.0" "$work/state/urls"; then
  pass "relative pagination link resolves against the request URL"
else
  fail "relative pagination link URL: $(cat "$work/state/urls")"
fi
run_case "HTTP error on the tag page fails" 1 "" 1 "HTTP 500" \
  FAKE_STATUS_1=500 FAKE_BODY_1='{"errors":[{"code":"UNKNOWN"}]}'
run_case "HTTP 404 on the tag page fails" 1 "" 1 "HTTP 404" \
  FAKE_STATUS_1=404 FAKE_BODY_1='{"errors":[{"code":"NAME_UNKNOWN"}]}'
run_case "token request failure fails" 1 "" 0 "token" \
  FAKE_TOKEN_FAIL=1
run_case "token HTTP error fails" 1 "" 0 "HTTP 503" \
  FAKE_TOKEN_STATUS=503
run_case "malformed token response fails" 1 "" 0 "token response" \
  FAKE_TOKEN_BODY='not-json'
run_case "token response without a token fails" 1 "" 0 "no token" \
  FAKE_TOKEN_BODY='{}'
run_case "malformed tag response JSON fails" 1 "" 1 "response" \
  FAKE_BODY_1='not-json'
run_case "missing tags list fails" 1 "" 1 "tags" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart"}'
run_case "non-string tag fails" 1 "" 1 "strings" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":[14]}'
run_case "malformed pagination header fails" 1 "" 1 "pagination" \
  FAKE_BODY_1='{"tags":[]}' FAKE_LINK_1='not-a-link-header'
run_case "pagination link to another host fails" 1 "" 1 "pagination" \
  FAKE_BODY_1='{"tags":[]}' \
  FAKE_LINK_1='<https://example.test/v2/justin-hayes/mouseion/chart/tags/list?last=x>; rel="next"'
run_case "empty tag list fails" 1 "" 1 "no published chart version" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":[]}'
run_case "only prerelease releases fail" 1 "" 1 "no published chart version" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.0-rc.1","2.2.0-alpha.1"]}'
run_case "second page HTTP error fails" 1 "" 2 "HTTP 403" \
  FAKE_BODY_1='{"name":"justin-hayes/mouseion/chart","tags":["2.1.1"]}' \
  FAKE_LINK_1="$link_next" \
  FAKE_STATUS_2=403 FAKE_BODY_2='{"errors":[{"code":"DENIED"}]}'

# The repository override changes the queried registry paths.
rm -rf "$work/state"
mkdir -p "$work/state"
if env -u GHCR_USERNAME -u GHCR_TOKEN PATH="$fakebin:$PATH" \
  FAKE_STATE="$work/state" \
  PUBLISHED_CHART_REPOSITORY=example.test/acme/chart \
  "$script" >"$work/stdout" 2>"$work/stderr"; then
  fail "override case unexpectedly succeeded with no matching tags"
else
  if [[ -s "$work/stdout" ]]; then
    fail "override case printed stdout [$(cat "$work/stdout")]"
  elif ! grep -Fxq -- "https://example.test/token?service=example.test&scope=repository:acme/chart:pull" "$work/state/urls"; then
    fail "override case did not query the token endpoint: $(cat "$work/state/urls")"
  elif ! grep -Fxq -- "https://example.test/v2/acme/chart/tags/list?n=1000" "$work/state/urls"; then
    fail "override case did not query the tag list: $(cat "$work/state/urls")"
  else
    pass "repository override is queried"
  fi
fi

# A scheme-prefixed repository override uses that scheme and registry.
rm -rf "$work/state"
mkdir -p "$work/state"
if env -u GHCR_USERNAME -u GHCR_TOKEN PATH="$fakebin:$PATH" \
  FAKE_STATE="$work/state" \
  PUBLISHED_CHART_REPOSITORY=http://127.0.0.1:5000/team/chart \
  "$script" >"$work/stdout" 2>"$work/stderr"; then
  fail "scheme override case unexpectedly succeeded with no matching tags"
else
  if [[ -s "$work/stdout" ]]; then
    fail "scheme override case printed stdout [$(cat "$work/stdout")]"
  elif ! grep -Fxq -- "http://127.0.0.1:5000/token?service=127.0.0.1:5000&scope=repository:team/chart:pull" "$work/state/urls"; then
    fail "scheme override case did not query the token endpoint: $(cat "$work/state/urls")"
  elif ! grep -Fxq -- "http://127.0.0.1:5000/v2/team/chart/tags/list?n=1000" "$work/state/urls"; then
    fail "scheme override case did not query the tag list: $(cat "$work/state/urls")"
  else
    pass "scheme-prefixed repository override is queried"
  fi
fi

if ((failures > 0)); then
  echo "published-chart_test: $failures failure(s)" >&2
  exit 1
fi
echo "published-chart_test: ok"
