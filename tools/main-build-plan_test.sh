#!/usr/bin/env bash
# Tests tools/main-build-plan.sh with fixture git repositories, a fake registry
# served through a fake curl and a fake helm, and checks that the script's input
# lists cover every COPY source without --from in both Dockerfiles.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$repo_root"
script="$repo_root/tools/main-build-plan.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

pass() {
  echo "ok   $*"
}

fail() {
  echo "FAIL $*" >&2
  failures=$((failures + 1))
}

fakebin="$work/bin"
mkdir -p "$fakebin"
charts_dir="$work/charts"
mkdir -p "$charts_dir"
state_dir="$work/state"
log="$work/calls"
# A fake home holding pre-existing Docker and Helm credentials: the scripts
# must never let these satisfy an anonymous pull.
fake_home="$work/home"
mkdir -p "$fake_home/.docker" "$fake_home/.config/helm/registry"
printf '{"auths":{"ghcr.io":{"auth":"c2VjcmV0"}}}\n' \
  >"$fake_home/.docker/config.json"
printf '{"auths":{"ghcr.io":{"auth":"c2VjcmV0"}}}\n' \
  >"$fake_home/.config/helm/registry/config.json"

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

printf '%s\n' "$url" >>"${FAKE_LOG:?}"
status=200
if [[ $url == *"/token?"* ]]; then
  body='{"token":"registry-token"}'
elif [[ -f "${FAKE_STATE:?}/tags.json" ]]; then
  body=$(<"$FAKE_STATE/tags.json")
else
  body='{"name":"chart","tags":[]}'
fi

if [[ -n $headers ]]; then
  printf 'HTTP/1.1 %s OK\r\n' "$status" >"$headers"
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

cat >"$fakebin/helm" <<'SH'
#!/usr/bin/env bash
set -euo pipefail

log=${FAKE_LOG:?}
charts=${FAKE_CHARTS:?}
case ${1:-} in
  pull)
    shift
    repo=$1
    shift
    version=""
    destination=""
    plain_http=0
    while (($# > 0)); do
      case $1 in
        --version)
          version=$2
          shift 2
          ;;
        --destination)
          destination=$2
          shift 2
          ;;
        --plain-http)
          plain_http=1
          shift
          ;;
        *)
          echo "fake helm pull: unexpected argument $1" >&2
          exit 64
          ;;
      esac
    done
    printf 'helm pull %s %s plain-http=%s\n' "$repo" "$version" "$plain_http" >>"$log"
    for var in DOCKER_CONFIG HELM_CONFIG_HOME HELM_CACHE_HOME HELM_DATA_HOME \
      XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME; do
      val=${!var:-}
      if [[ -z $val || ! -d $val ]]; then
        echo "fake helm pull: $var is not a directory" >&2
        exit 65
      fi
      if [[ -n $(ls -A "$val") ]]; then
        echo "fake helm pull: $var is not empty" >&2
        exit 65
      fi
      if [[ -n ${HOME:-} ]]; then
        if [[ $val == "$HOME" || $val == "$HOME"/* ]]; then
          echo "fake helm pull: $var points into HOME" >&2
          exit 65
        fi
      fi
    done
    for var in HELM_REGISTRY_CONFIG HELM_REPOSITORY_CONFIG \
      HELM_REPOSITORY_CACHE HELM_PLUGINS; do
      val=${!var:-}
      if [[ -z $val ]]; then
        echo "fake helm pull: $var is not set" >&2
        exit 65
      fi
      if [[ -e $val ]]; then
        echo "fake helm pull: $var already exists at $val" >&2
        exit 65
      fi
      if [[ -n ${HOME:-} ]]; then
        if [[ $val == "$HOME" || $val == "$HOME"/* ]]; then
          echo "fake helm pull: $var points into HOME" >&2
          exit 65
        fi
      fi
    done
    if [[ ! -f "$charts/$version.chart.yaml" || ! -f "$charts/$version.values.yaml" ]]; then
      echo "fake helm pull: no fixture chart for $version" >&2
      exit 66
    fi
    mkdir -p "$destination"
    printf '%s\n' "$version" \
      >"$destination/${FAKE_CHART_ARCHIVE_PREFIX:-chart}-${version}.tgz"
    ;;
  show)
    kind=${2:-}
    if [[ $kind != chart && $kind != values ]]; then
      echo "fake helm show: unexpected subcommand $kind" >&2
      exit 64
    fi
    chart=$3
    version=$(<"$chart")
    printf 'helm show %s %s\n' "$kind" "$version" >>"$log"
    if [[ $kind == chart ]]; then
      cat "$charts/$version.chart.yaml"
    else
      cat "$charts/$version.values.yaml"
    fi
    ;;
  *)
    echo "fake helm: unsupported command $*" >&2
    exit 64
    ;;
esac
SH

chmod +x "$fakebin/curl" "$fakebin/helm"

web_digest="sha256:$(printf 'a%.0s' {1..64})"
nlp_digest="sha256:$(printf 'b%.0s' {1..64})"
main_version="0.0.0-main.7.1"
release_version="2.1.1"
default_repository="ghcr.io/justin-hayes/mouseion/chart"
current_repository=$default_repository
current_tags='{"name":"chart","tags":[]}'
chart_archive_prefix=chart

fixture_git() {
  git -C "$1" -c user.name=test -c user.email=test@example.com \
    -c commit.gpgsign=false -c tag.gpgsign=false "${@:2}"
}

new_repo() {
  local name=$1 dir
  dir="$work/repo-$name"
  rm -rf "$dir"
  mkdir -p "$dir"
  git -C "$dir" init -q -b main
  printf 'base\n' >"$dir/README.md"
  printf '%s\n' "$dir"
}

commit_base() {
  local dir=$1
  fixture_git "$dir" add -A
  fixture_git "$dir" commit -q -m base
}

commit_all() {
  local dir=$1
  fixture_git "$dir" add -A
  fixture_git "$dir" commit -q -m change
}

change() {
  local dir=$1 path=$2
  mkdir -p "$dir/$(dirname "$path")"
  printf 'change\n' >"$dir/$path"
  commit_all "$dir"
}

write_chart() {
  local version=$1 annotation=$2 web=${3:-$web_digest} nlp=${4:-$nlp_digest}
  {
    printf 'apiVersion: v2\nname: chart\ntype: application\nversion: %s\nappVersion: "%s"\n' \
      "$version" "$version"
    if [[ -n $annotation ]]; then
      printf 'annotations:\n  io.github.justin-hayes.mouseion/commit: %s\n' "$annotation"
    fi
  } >"$charts_dir/$version.chart.yaml"
  printf 'web:\n  image:\n    digest: %s\nnlp:\n  image:\n    digest: %s\n' "$web" "$nlp" \
    >"$charts_dir/$version.values.yaml"
}

new_main_repo() {
  local name=$1
  dir=$(new_repo "$name")
  commit_base "$dir"
  base=$(git -C "$dir" rev-parse HEAD)
  write_chart "$main_version" "$base"
  current_repository=$default_repository
  current_tags=$(printf '{"name":"chart","tags":["%s"]}' "$main_version")
}

run_plan() {
  local repo=$1
  shift
  rm -rf "$state_dir"
  mkdir -p "$state_dir"
  printf '%s' "$current_tags" >"$state_dir/tags.json"
  : >"$log"
  out_file="$work/out"
  err_file="$work/err"
  status=0
  (
    cd "$repo"
    env \
      HOME="$fake_home" \
      PATH="$fakebin:$PATH" \
      FAKE_STATE="$state_dir" \
      FAKE_LOG="$log" \
      FAKE_CHARTS="$charts_dir" \
      FAKE_CHART_ARCHIVE_PREFIX="$chart_archive_prefix" \
      PUBLISHED_CHART_REPOSITORY="$current_repository" \
      "$script" "$@"
  ) >"$out_file" 2>"$err_file" || status=$?
  out=$(<"$out_file")
  err=$(<"$err_file")
}

expect_plan() {
  local name=$1 want_publish=$2 want_web=$3 want_nlp=$4 want_chart=$5
  local want_base=${6:-$main_version}
  local want_web_digest=${7:-$web_digest}
  local want_nlp_digest=${8:-$nlp_digest}
  if [[ $status -ne 0 ]]; then
    fail "$name: exit $status: $err"
    return
  fi
  local pair key want
  for pair in "publish:$want_publish" "web:$want_web" "nlp:$want_nlp" \
    "chart:$want_chart" "base_version:$want_base" \
    "web_digest:$want_web_digest" "nlp_digest:$want_nlp_digest"; do
    key=${pair%%:*}
    want=${pair#*:}
    if ! grep -Fxq -- "$key=$want" <<<"$out"; then
      fail "$name: missing $key=$want: stdout [$out] stderr [$err]"
      return
    fi
  done
  local lines
  lines=$(printf '%s\n' "$out" | wc -l | tr -d ' ')
  if [[ $lines -ne 7 ]]; then
    fail "$name: expected exactly 7 output lines, got $lines: [$out]"
    return
  fi
  pass "$name"
}

expect_failure() {
  local name=$1
  shift
  if [[ $status -eq 0 ]]; then
    fail "$name: unexpectedly succeeded: [$out]"
    return
  fi
  if [[ -n $out ]]; then
    fail "$name: printed stdout on failure: [$out]"
    return
  fi
  local needle
  for needle in "$@"; do
    if [[ $err != *"$needle"* ]]; then
      fail "$name: stderr lacks '$needle': [$err]"
      return
    fi
  done
  pass "$name"
}

expect_stderr() {
  local name=$1 needle=$2
  if [[ $err == *"$needle"* ]]; then
    pass "$name"
  else
    fail "$name: stderr lacks '$needle': [$err]"
  fi
}

echo "== planning cases"
new_main_repo docs
change "$dir" doc/features/example.md
run_plan "$dir"
expect_plan "documentation only publishes nothing" false false false false
expect_stderr "documentation reason names the path" "doc/features/example.md"

new_main_repo web
change "$dir" cmd/server/main.go
run_plan "$dir"
expect_plan "web-only change rebuilds web" true true false false
expect_stderr "web-only reason names the path" "cmd/server/main.go"

new_main_repo quoted-path
change "$dir" $'cmd/server/tab\tfile.go'
run_plan "$dir"
expect_plan "a path Git quotes is matched as a web input" true true false false
expect_stderr "quoted path reason names the unquoted path" $'cmd/server/tab\tfile.go'

new_main_repo nlp
change "$dir" nlp/src/mouseion_nlp/server.py
run_plan "$dir"
expect_plan "NLP-only change rebuilds NLP" true false true false
expect_stderr "NLP-only reason names the path" "nlp/src/mouseion_nlp/server.py"

new_main_repo both
change "$dir" proto/mouseion/v1/normalized_corpus.proto
run_plan "$dir"
expect_plan "a proto change rebuilds both images" true true true false
expect_stderr "both-image reason names the path" "proto/mouseion/v1/normalized_corpus.proto"

new_main_repo chart
change "$dir" deploy/chart/values.yaml
run_plan "$dir"
expect_plan "chart-only change publishes the chart" true false false true
expect_stderr "chart-only reason names the path" "deploy/chart/values.yaml"

new_main_repo dockerignore
change "$dir" .dockerignore
run_plan "$dir"
expect_plan ".dockerignore change rebuilds both images" true true true false
expect_stderr ".dockerignore reason names the path" ".dockerignore"

dir=$(new_repo moved-out)
mkdir -p "$dir/cmd" "$dir/doc"
printf 'package main\n' >"$dir/cmd/moved.go"
commit_base "$dir"
base=$(git -C "$dir" rev-parse HEAD)
write_chart "$main_version" "$base"
current_repository=$default_repository
current_tags=$(printf '{"name":"chart","tags":["%s"]}' "$main_version")
git -C "$dir" mv cmd/moved.go doc/moved.go
commit_all "$dir"
run_plan "$dir"
expect_plan "a file moved out of a web input directory rebuilds web" true true false false
expect_stderr "moved-out reason names the removed input path" "cmd/moved.go"

new_main_repo same
run_plan "$dir" "$base"
expect_plan "the same commit again publishes nothing" false false false false

dir=$(new_repo older)
commit_base "$dir"
old=$(git -C "$dir" rev-parse HEAD)
change "$dir" cmd/server/main.go
base=$(git -C "$dir" rev-parse HEAD)
write_chart "$main_version" "$base"
current_repository=$default_repository
current_tags=$(printf '{"name":"chart","tags":["%s"]}' "$main_version")
run_plan "$dir" "$old"
expect_plan "an older commit publishes nothing" false false false false

dir=$(new_repo unrelated)
commit_base "$dir"
git -C "$dir" checkout -q --orphan unrelated
fixture_git "$dir" rm -rf -q .
printf 'other\n' >"$dir/other.txt"
fixture_git "$dir" add -A
fixture_git "$dir" commit -q -m unrelated
other=$(git -C "$dir" rev-parse HEAD)
git -C "$dir" checkout -q main
write_chart "$main_version" "$other"
current_repository=$default_repository
current_tags=$(printf '{"name":"chart","tags":["%s"]}' "$main_version")
run_plan "$dir"
expect_failure "an unrelated base commit fails" "unrelated histories"

dir=$(new_repo release)
commit_base "$dir"
base=$(git -C "$dir" rev-parse HEAD)
fixture_git "$dir" tag -a "v${release_version}" -m release "$base"
write_chart "$release_version" ""
current_repository=$default_repository
current_tags=$(printf '{"name":"chart","tags":["%s"]}' "$release_version")
change "$dir" cmd/server/main.go
run_plan "$dir"
expect_plan "a release chart uses tag v<version> as its base" \
  true true false false "$release_version"
expect_stderr "release base reason names the path" "cmd/server/main.go"

write_chart "2.1.2" ""
current_tags='{"name":"chart","tags":["2.1.2"]}'
run_plan "$dir"
expect_failure "a release chart with no matching tag fails" "v2.1.2"

new_main_repo no-annotation
write_chart "$main_version" ""
run_plan "$dir"
expect_failure "a main-build chart without a commit annotation fails" \
  "io.github.justin-hayes.mouseion/commit"

new_main_repo empty-registry
current_tags='{"name":"chart","tags":[]}'
run_plan "$dir"
expect_failure "a registry with no published chart fails" "no published chart version"

new_main_repo leading-zero
current_tags='{"name":"chart","tags":["0.0.0-main.09.1","0.0.0-main.7.1"]}'
change "$dir" cmd/server/main.go
run_plan "$dir"
expect_plan "a leading-zero main build tag is ignored" true true false false

new_main_repo leading-zero-only
current_tags='{"name":"chart","tags":["0.0.0-main.011.1"]}'
run_plan "$dir"
expect_failure "a registry with only leading-zero main build tags fails" \
  "no published chart version"

new_main_repo bad-digest
write_chart "$main_version" "$base" "not-a-digest" "$nlp_digest"
run_plan "$dir"
expect_failure "a malformed default image digest fails" "web image digest"

new_main_repo override
current_repository="http://127.0.0.1:5000/team/chart"
current_tags=$(printf '{"name":"team/chart","tags":["%s"]}' "$main_version")
chart_archive_prefix=mouseion
change "$dir" cmd/server/main.go
run_plan "$dir"
expect_plan "repository override queries and pulls that registry" true true false false
if grep -Fq -- "helm pull oci://127.0.0.1:5000/team/chart $main_version plain-http=1" "$log" &&
  grep -Fxq -- "http://127.0.0.1:5000/token?service=127.0.0.1:5000&scope=repository:team/chart:pull" "$log" &&
  grep -Fxq -- "http://127.0.0.1:5000/v2/team/chart/tags/list?n=1000" "$log"; then
  pass "repository override uses its scheme, registry and plain HTTP"
else
  fail "repository override calls: $(cat "$log")"
fi

echo "== Dockerfile COPY inputs"
dockerfile_copy_sources() {
  python3 - "$1" <<'PY'
import json
import re
import shlex
import sys

path = sys.argv[1]


def die(message):
    sys.exit(f"Dockerfile COPY parse error: {message}")


try:
    with open(path, encoding="utf-8") as source:
        raw_lines = source.read().splitlines()
except OSError as error:
    die(f"cannot read {path}: {error}")

instructions = []
current = ""
start_line = 0
for number, raw in enumerate(raw_lines, 1):
    stripped = raw.strip()
    if not current:
        if not stripped or stripped.startswith("#"):
            continue
        start_line = number
    elif stripped.startswith("#") or not stripped:
        # Dockerfile ignores comment and blank lines inside continuations.
        continue
    if raw.rstrip().endswith("\\"):
        current += raw.rstrip()[:-1]
        continue
    current += raw
    instructions.append((start_line, current))
    current = ""
if current:
    die(f"line {start_line}: unterminated line continuation")

for line_no, instruction in instructions:
    stripped = instruction.strip()
    parts = stripped.split(None, 1)
    if not parts or parts[0].upper() != "COPY":
        continue
    if len(parts) < 2:
        die(f"line {line_no}: COPY has no arguments")
    rest = parts[1].strip()
    from_stage = False
    while rest.startswith("--"):
        flag_match = re.match(r"(\S+)(?:\s+(.*))?$", rest, re.S)
        flag = flag_match.group(1)
        remainder = flag_match.group(2) or ""
        if flag in ("--link", "--parents", "--keep-git-dir"):
            rest = remainder.lstrip()
            continue
        if flag.startswith(("--chown=", "--chmod=", "--exclude=", "--from=")):
            if flag.startswith("--from="):
                from_stage = True
            rest = remainder.lstrip()
            continue
        die(f"line {line_no}: unsupported COPY flag {flag}")
    if not rest:
        die(f"line {line_no}: COPY has no arguments")
    if rest.startswith("["):
        try:
            args = json.loads(rest)
        except json.JSONDecodeError as error:
            die(f"line {line_no}: cannot parse COPY JSON form: {error}")
        if not isinstance(args, list) or not all(isinstance(arg, str) for arg in args):
            die(f"line {line_no}: COPY JSON form is not a list of strings")
    else:
        try:
            args = shlex.split(rest, comments=False, posix=True)
        except ValueError as error:
            die(f"line {line_no}: cannot parse COPY arguments: {error}")
    if len(args) < 2:
        die(f"line {line_no}: COPY needs at least one source and a destination")
    if any(not arg for arg in args):
        die(f"line {line_no}: COPY has an empty argument")
    if any(arg.startswith("<<") for arg in args):
        die(f"line {line_no}: COPY heredoc syntax is not supported")
    if from_stage:
        continue
    for source in args[:-1]:
        print(source)
PY
}

script_inputs() {
  awk -v name="$1" '
    $0 == name "=(" { inside = 1; next }
    inside && $0 == ")" { exit }
    inside {
      gsub(/^[[:space:]]+/, "")
      gsub(/[[:space:]]+$/, "")
      if ($0 != "") print
    }
  ' "$script"
}

missing_dockerfile_sources() {
  local dockerfile=$1 list_name=$2 list sources source missing=0
  list=$(script_inputs "$list_name") || return 2
  if ! sources=$(dockerfile_copy_sources "$dockerfile"); then
    return 2
  fi
  while IFS= read -r source; do
    if [[ -z $source ]]; then continue; fi
    if ! grep -Fxq -- "$source" <<<"$list"; then
      printf '%s\n' "$source"
      missing=1
    fi
  done <<<"$sources"
  return "$missing"
}

while IFS=: read -r dockerfile list_name; do
  rc=0
  missing=$(missing_dockerfile_sources "$dockerfile" "$list_name") || rc=$?
  if ((rc == 0)); then
    pass "$list_name lists every COPY source in $dockerfile"
  elif ((rc == 2)); then
    fail "$dockerfile could not be parsed for COPY sources"
  else
    fail "$list_name is missing COPY sources from $dockerfile: $missing"
  fi
done <<'EOF'
Dockerfile:WEB_INPUTS
nlp/Dockerfile:NLP_INPUTS
EOF

web_inputs=$(script_inputs WEB_INPUTS)
nlp_inputs=$(script_inputs NLP_INPUTS)
if grep -Fxq -- Dockerfile <<<"$web_inputs" &&
  grep -Fxq -- .dockerignore <<<"$web_inputs" &&
  grep -Fxq -- nlp/Dockerfile <<<"$nlp_inputs" &&
  grep -Fxq -- .dockerignore <<<"$nlp_inputs"; then
  pass "both input lists include their Dockerfile and .dockerignore"
else
  fail "an input list lacks its Dockerfile or .dockerignore"
fi

expect_fixture_missing() {
  local name=$1 dockerfile=$2 list_name=$3
  shift 3
  local rc=0 missing source
  missing=$(missing_dockerfile_sources "$dockerfile" "$list_name") || rc=$?
  if ((rc != 1)); then
    fail "$name: expected missing sources (status 1), got status $rc: [$missing]"
    return
  fi
  for source in "$@"; do
    if ! grep -Fxq -- "$source" <<<"$missing"; then
      fail "$name: did not flag [$source], flagged [$missing]"
      return
    fi
  done
  pass "$name"
}

fixture_dockerfile="$work/Dockerfile.fixture"
cp Dockerfile "$fixture_dockerfile"
printf 'COPY fixture-added-dir/ ./fixture-added-dir/\n' >>"$fixture_dockerfile"
if missing=$(missing_dockerfile_sources "$fixture_dockerfile" WEB_INPUTS); then
  fail "fixture Dockerfile with an added source was not flagged"
elif [[ $missing == "fixture-added-dir/" ]]; then
  pass "fixture Dockerfile with an added source is flagged as missing"
else
  fail "fixture Dockerfile flagged [$missing] instead of fixture-added-dir/"
fi

fixture_dockerfile="$work/Dockerfile.lowercase"
cp Dockerfile "$fixture_dockerfile"
printf 'copy fixture-lowercase-dir/ ./fixture-lowercase-dir/\n' >>"$fixture_dockerfile"
expect_fixture_missing "a lowercase copy instruction is checked" \
  "$fixture_dockerfile" WEB_INPUTS fixture-lowercase-dir/

fixture_dockerfile="$work/Dockerfile.continuation"
cp Dockerfile "$fixture_dockerfile"
printf 'COPY \\\n  fixture-continued-dir/ \\\n  fixture-continued-file.txt \\\n  ./fixture/\n' \
  >>"$fixture_dockerfile"
expect_fixture_missing "a continued COPY instruction is checked" \
  "$fixture_dockerfile" WEB_INPUTS fixture-continued-dir/ fixture-continued-file.txt

fixture_dockerfile="$work/Dockerfile.json-form"
cp Dockerfile "$fixture_dockerfile"
printf 'COPY ["fixture-json-dir/", "./fixture-json-dir/"]\n' >>"$fixture_dockerfile"
expect_fixture_missing "a JSON-form COPY instruction is checked" \
  "$fixture_dockerfile" WEB_INPUTS fixture-json-dir/

fixture_dockerfile="$work/Dockerfile.unparseable"
cp Dockerfile "$fixture_dockerfile"
printf 'COPY fixture-only-destination\n' >>"$fixture_dockerfile"
rc=0
missing=$(missing_dockerfile_sources "$fixture_dockerfile" WEB_INPUTS) || rc=$?
if ((rc == 2)); then
  pass "an unparseable COPY instruction fails the check"
else
  fail "an unparseable COPY instruction returned status $rc: [$missing]"
fi

if ((failures > 0)); then
  echo "main-build-plan_test: $failures failure(s)" >&2
  exit 1
fi
echo "main-build-plan_test: ok"
