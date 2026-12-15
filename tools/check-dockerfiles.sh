#!/usr/bin/env bash
# Fails when the Dockerfiles drift from their sources of truth (ADR 0189 §9):
#  - The root Dockerfile's Go build image is older than go.mod's go directive.
#    The official golang images set GOTOOLCHAIN=local, so an older image cannot
#    build the module and the container build fails at `go mod download`. CI's
#    Go jobs read their version from go.mod and never see the mismatch. A newer
#    image is fine; Renovate proposes it on its own.
#  - nlp/Dockerfile's python image major.minor differs from .python-version's.
#  - nlp/Dockerfile installs a uv other than mise.toml's [tools] uv.
#
# Usage: tools/check-dockerfiles.sh [ROOT]
# ROOT defaults to this script's repository root.
set -euo pipefail

root=${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}
gomod=$root/go.mod
dockerfile=$root/Dockerfile
python_version=$root/.python-version
nlp_dockerfile=$root/nlp/Dockerfile
mise_toml=$root/mise.toml

if [[ ! -f $gomod ]]; then
  echo "missing $gomod; add go.mod with the module's go directive" >&2
  exit 1
fi
if [[ ! -f $dockerfile ]]; then
  echo "missing $dockerfile; add the root Dockerfile with a FROM golang image" >&2
  exit 1
fi
if [[ ! -f $python_version ]]; then
  echo "missing $python_version; record the exact Python version in .python-version (for example 3.13.18)" >&2
  exit 1
fi
if [[ ! -f $nlp_dockerfile ]]; then
  echo "missing $nlp_dockerfile; add the NLP Dockerfile with FROM python:<major.minor>" >&2
  exit 1
fi
if [[ ! -f $mise_toml ]]; then
  echo "missing $mise_toml; add mise.toml with uv under [tools]" >&2
  exit 1
fi

required=$(sed -nE 's/^go ([0-9][0-9.]*)[[:space:]]*$/\1/p' "$gomod")
image=$(sed -nE 's/^FROM golang:([0-9][0-9.]*)([-@[:space:]].*)?$/\1/p' "$dockerfile")

if [[ -z "$required" ]]; then
  echo "no go directive found in $gomod" >&2
  exit 1
fi
if [[ -z "$image" ]]; then
  echo "no versioned FROM golang:<version> line found in $dockerfile" >&2
  exit 1
fi

if [[ "$(printf '%s\n%s\n' "$required" "$image" | sort -V | head -n1)" != "$required" ]]; then
  echo "$dockerfile builds with golang:$image, but $gomod requires go >= $required." >&2
  echo "Bump the FROM golang image in $dockerfile to at least $required." >&2
  exit 1
fi
echo "$dockerfile golang:$image satisfies $gomod go $required"

python_full=$(tr -d '[:space:]' < "$python_version")
if [[ ! $python_full =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "$python_version holds '$python_full', not an exact Python version; write a single major.minor.patch version (for example 3.13.18) to $python_version" >&2
  exit 1
fi
python_minor=${python_full%.*}

python_image=$(sed -nE 's/^FROM python:([0-9]+\.[0-9]+)(\.[0-9]+)?([-@[:space:]].*)?$/\1/p' "$nlp_dockerfile")
if [[ -z "$python_image" ]]; then
  echo "no versioned FROM python:<major.minor> line found in $nlp_dockerfile; pin the Python image tag to $python_minor to match $python_version" >&2
  exit 1
fi
if [[ "$python_image" != "$python_minor" ]]; then
  echo "$nlp_dockerfile builds with python:$python_image, but $python_version pins $python_full (Python $python_minor.x)." >&2
  echo "Set the FROM python image in $nlp_dockerfile to a $python_minor tag, or update $python_version." >&2
  exit 1
fi
echo "$nlp_dockerfile python:$python_image satisfies $python_version Python $python_minor.x"

uv_mise=$(awk '
  /^[[:space:]]*\[/ {
    in_tools = ($0 ~ /^[[:space:]]*\[tools\][[:space:]]*(#.*)?$/)
    next
  }
  in_tools && /^[[:space:]]*uv[[:space:]]*=/ {
    value = $0
    sub(/^[^=]*=[[:space:]]*/, "", value)
    if (value ~ /^"[^"]*"[[:space:]]*(#.*)?$/) {
      sub(/^"/, "", value)
      sub(/".*$/, "", value)
      print value
      exit
    }
  }
' "$mise_toml")
if [[ -z "$uv_mise" ]]; then
  echo "no uv = \"<version>\" line found under [tools] in $mise_toml; add uv with the exact version the NLP image installs" >&2
  exit 1
fi
if [[ ! $uv_mise =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "$mise_toml pins uv = \"$uv_mise\", not an exact major.minor.patch version; write uv = \"<major.minor.patch>\" under [tools] in $mise_toml" >&2
  exit 1
fi

# Only a uv== requirement on an actual pip install command counts: comments,
# ENV/LABEL values and other non-install text cannot satisfy the check.
uv_matches=$(awk '
  function trim(s) {
    sub(/^[[:space:]]+/, "", s)
    sub(/[[:space:]]+$/, "", s)
    return s
  }
  function strip_comment(s,   i, n, q, c) {
    n = length(s); q = ""
    for (i = 1; i <= n; i++) {
      c = substr(s, i, 1)
      if (q == "") {
        if (c == "\"" || c == "\047") q = c
        else if (c == "#" && (i == 1 || substr(s, i - 1, 1) ~ /[[:space:]]/)) return substr(s, 1, i - 1)
      } else if (q == "\"" && c == "\\") {
        i++
      } else if (c == q) {
        q = ""
      }
    }
    return s
  }
  function pip_install_tokens(cmd,   segs, nseg, s, segment, tok, ntok, i, j, t) {
    cmd = strip_comment(cmd)
    nseg = split(cmd, segs, /[;&|]+/)
    for (s = 1; s <= nseg; s++) {
      segment = trim(segs[s])
      if (segment == "") continue
      ntok = split(segment, tok, /[[:space:]]+/)
      i = 1
      while (i <= ntok && (tok[i] ~ /^[A-Za-z_][A-Za-z0-9_]*=/ || tok[i] ~ /^--[A-Za-z]/)) i++
      if (i > ntok) continue
      if (tok[i] ~ /(^|\/)pip[0-9]*(\.[0-9]+)?$/ && tok[i + 1] == "install") {
        j = i + 2
      } else if (tok[i] ~ /(^|\/)python[0-9]*(\.[0-9]+)?$/ && tok[i + 1] == "-m" && tok[i + 2] ~ /^pip[0-9]*(\.[0-9]+)?$/ && tok[i + 3] == "install") {
        j = i + 4
      } else {
        continue
      }
      for (; j <= ntok; j++) {
        t = tok[j]
        if (t ~ /^#/) break
        gsub(/^["\047]+|["\047]+$/, "", t)
        if (t ~ /^uv==./) print t
      }
    }
  }
  function handle_instruction(inst,   low, cmd) {
    low = tolower(inst)
    if (low !~ /^[[:space:]]*run([[:space:]]|$)/) return
    match(low, /^[[:space:]]*run/)
    cmd = substr(inst, RLENGTH + 1)
    pip_install_tokens(cmd)
  }
  {
    line = $0
    sub(/\r$/, "", line)
    if (line ~ /^[[:space:]]*#/) next
    if (line ~ /\\[[:space:]]*$/) {
      sub(/\\[[:space:]]*$/, "", line)
      buf = buf line
      next
    }
    buf = buf line
    handle_instruction(buf)
    buf = ""
  }
  END {
    if (buf != "") handle_instruction(buf)
  }
' "$nlp_dockerfile" || true)
if [[ -z "$uv_matches" ]]; then
  echo "no uv==<version> install found in $nlp_dockerfile; install uv==$uv_mise to match $mise_toml" >&2
  exit 1
fi
uv_count=0
uv_image=""
while IFS= read -r match; do
  [[ -n "$match" ]] || continue
  image=${match#uv==}
  uv_count=$((uv_count + 1))
  uv_image="$image"
  if [[ ! $image =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "$nlp_dockerfile installs uv==$image, not an exact major.minor.patch version; set it to uv==$uv_mise to match $mise_toml" >&2
    exit 1
  fi
  if [[ "$image" != "$uv_mise" ]]; then
    echo "$nlp_dockerfile installs uv==$image, but $mise_toml pins uv = \"$uv_mise\"." >&2
    echo "Set the uv== pin in $nlp_dockerfile to uv==$uv_mise, or update [tools] uv in $mise_toml." >&2
    exit 1
  fi
done <<<"$uv_matches"
if ((uv_count > 1)); then
  echo "multiple uv== pins found in $nlp_dockerfile; keep a single uv==$uv_mise install matching $mise_toml" >&2
  exit 1
fi
echo "$nlp_dockerfile uv==$uv_image satisfies $mise_toml uv $uv_mise"
